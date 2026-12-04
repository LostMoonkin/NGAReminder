package handler

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http/httptest"
	"net/url"
	"ngareminder/service/internal/infrastructure"
	"ngareminder/service/internal/repository"
	"ngareminder/service/internal/service"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestContentExportAndResourceMaintenance(t *testing.T) {
	cfg := testConfig(t)
	cfg.BackgroundEnabled = true
	var logs bytes.Buffer
	f := &noticeFixture{nga: fixtureNGA(t)}
	router, store, m := openAppWithTransport(t, cfg, &logs, f)
	ctx := context.Background()
	imageURL := "https://img.nga.cn/image.png"
	missingURL := "https://img.nga.cn/missing.png"
	ignoredURL := "https://img.nga.cn/ignored.png"
	now := time.Now().UTC()
	posts := []repository.Post{}
	for i := 0; i < 215; i++ {
		uid, tid := int64(2001), int64(1001)
		if i >= 205 {
			tid = 1002
		}
		if i == 214 {
			uid = 9000
		}
		posts = append(posts, repository.Post{TID: tid, Key: fmt.Sprintf("pid:%d", 4000+i), PID: int64(4000 + i), Kind: "reply", Floor: int64(i), AuthorUID: uid, Author: "fixture author", Body: fmt.Sprintf("[b]entry-%03d[/b] [quote]quoted[/quote][code]<script>fixture</script>[/code][img]%s[/img]", i, imageURL), PublishedAt: &now, SourceURL: fmt.Sprintf("https://bbs.nga.cn/read.php?tid=%d&pid=%d", tid, 4000+i), Resources: []string{imageURL, missingURL, ignoredURL}})
	}
	if _, err := store.InsertPosts(ctx, posts); err != nil {
		t.Fatal(err)
	}
	// 下载关闭时仍能完整导出；读取不会访问 NGA。
	m.Resources().Collect(ctx, posts[:1])
	scan, err := m.Resources().Scan(ctx)
	if err != nil || len(scan.Missing) != 3 {
		t.Fatal("missing remote resources were not visible", err)
	}
	response := request(t, router, "GET", "/admin/resources", "")
	expectStatus(t, response, 200)
	if !strings.Contains(response.Body.String(), "data-select-all") || !strings.Contains(response.Body.String(), "data-invert-selection") || !strings.Contains(response.Body.String(), "KiB") {
		t.Fatal("resource page is missing readable sizes or selection controls")
	}
	response = send(t, router, "GET", "/api/v1/users/2001/posts?page=2", cfg.APIToken, nil)
	expectStatus(t, response, 200)
	if !strings.Contains(response.Body.String(), "entry-050") || strings.Contains(response.Body.String(), "entry-214") {
		t.Fatal("UID pagination included wrong content")
	}
	response = send(t, router, "GET", "/admin/users/2001", "", nil)
	expectStatus(t, response, 200)
	if strings.Contains(response.Body.String(), "<script>fixture</script>") || !strings.Contains(response.Body.String(), "<blockquote>") {
		t.Fatal("unsafe or missing rich content")
	}
	response = send(t, router, "GET", "/api/v1/exports/users/2001?format=markdown", cfg.APIToken, nil)
	expectStatus(t, response, 200)
	first := response.Body.String()
	if strings.Count(first, "## ") != 214 || strings.Count(first, "# TID 1001") != 1 || strings.Count(first, "# TID 1002") != 1 || strings.Contains(first, "entry-214") {
		t.Fatal("multi-batch UID export was incomplete or not grouped")
	}
	response = send(t, router, "GET", "/api/v1/exports/users/2001?format=markdown", cfg.APIToken, nil)
	if response.Body.String() != first {
		t.Fatal("Markdown order was unstable")
	}
	expectStatus(t, send(t, router, "POST", "/api/v1/resources", cfg.APIToken, map[string]bool{"download_enabled": true}), 200)
	expectStatus(t, send(t, router, "POST", "/api/v1/resources/redownload", cfg.APIToken, nil), 400)
	expectStatus(t, send(t, router, "POST", "/admin/resources/ignore", "", url.Values{}), 400)
	expectStatus(t, send(t, router, "POST", "/api/v1/resources/redownload", cfg.APIToken, map[string][]string{"urls": {"https://img.nga.cn/unreferenced.png"}}), 400)
	expectStatus(t, send(t, router, "POST", "/api/v1/resources/redownload", cfg.APIToken, map[string][]string{"urls": {imageURL}}), 200)
	resource, err := store.Resource(ctx, imageURL)
	if err != nil || resource.Path == "" {
		t.Fatal("supported image did not download", err)
	}
	parts := strings.Split(resource.Path, "/")
	if len(parts) != 2 || len(parts[0]) != 2 || !strings.HasPrefix(parts[1], parts[0]) {
		t.Fatalf("downloaded asset did not use 2-char hash shard directory: %q", resource.Path)
	}
	expectStatus(t, request(t, router, "GET", "/admin/assets/"+resource.Path, ""), 200)
	expectStatus(t, send(t, router, "GET", "/api/v1/assets/"+resource.Path, cfg.APIToken, nil), 200)
	pending, err := store.Resource(ctx, missingURL)
	if err != nil || pending.HTTPStatus != 0 || pending.Path != "" {
		t.Fatal("unselected resource was downloaded", pending, err)
	}
	expectStatus(t, send(t, router, "POST", "/api/v1/resources/ignore", cfg.APIToken, map[string][]string{"urls": {ignoredURL}}), 200)
	expectStatus(t, send(t, router, "POST", "/api/v1/resources/redownload", cfg.APIToken, map[string][]string{"urls": {missingURL}}), 200)
	notFound, err := store.Resource(ctx, missingURL)
	if err != nil || notFound.HTTPStatus != 404 || notFound.Ignored {
		t.Fatal("resource 404 was not recorded", notFound, err)
	}
	ignored, err := store.Resource(ctx, ignoredURL)
	if err != nil || !ignored.Ignored || ignored.HTTPStatus != 0 {
		t.Fatal("ignored resource was not recorded", ignored, err)
	}
	scan, err = m.Resources().Scan(ctx)
	if err != nil || len(scan.Missing) != 0 || scan.NotFoundCount != 1 || scan.IgnoredCount != 1 {
		t.Fatal("404 and ignored resources were not reduced to counts", scan, err)
	}
	f.mu.Lock()
	beforeSkipped := map[string]int{missingURL: f.resourceDownloads[missingURL], ignoredURL: f.resourceDownloads[ignoredURL]}
	f.mu.Unlock()
	m.Resources().Collect(ctx, posts[:1])
	f.mu.Lock()
	if f.resourceDownloads[missingURL] != beforeSkipped[missingURL] || f.resourceDownloads[ignoredURL] != beforeSkipped[ignoredURL] {
		f.mu.Unlock()
		t.Fatal("404 or ignored resource was downloaded again")
	}
	f.mu.Unlock()
	response = send(t, router, "GET", "/api/v1/exports/users/2001?format=zip", cfg.APIToken, nil)
	expectStatus(t, response, 200)
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) != 3 {
		t.Fatal("ZIP did not deduplicate shared resources", len(archive.File))
	}
	for _, entry := range archive.File {
		if entry.Name == "content.md" {
			reader, _ := entry.Open()
			raw, _ := io.ReadAll(reader)
			_ = reader.Close()
			if !bytes.Contains(raw, []byte("assets/"+resource.Path)) || !bytes.Contains(raw, []byte(missingURL)) {
				t.Fatal("ZIP links did not point to packaged and remote resources")
			}
		}
	}
	files, err := os.ReadDir(cfg.AssetsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range files {
		if strings.HasPrefix(entry.Name(), ".export-") {
			t.Fatal("completed export left a temporary file")
		}
	}
	// 中断生成与中断发送均清理临时文件。
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = m.Export(cancelled, "users", 2001, service.ExportInput{Format: "zip"}); err == nil {
		t.Fatal("cancelled export succeeded")
	}
	file, err := m.Export(ctx, "users", 2001, service.ExportInput{Format: "zip"})
	if err != nil {
		t.Fatal(err)
	}
	if err = m.SendExport(ctx, failingWriter{}, file); err == nil {
		t.Fatal("broken stream was accepted")
	}
	if err = m.RemoveExport(ctx, file); err != nil {
		t.Fatal(err)
	}
	// 老旧但仍有引用的文件保留；扫描及清理都不跟随符号链接。
	old := time.Now().Add(-48 * time.Hour)
	referenced := filepath.Join(cfg.AssetsPath, resource.Path)
	if err = os.Chtimes(referenced, old, old); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"orphan.bin", ".export-abandoned.zip", "recent.bin"} {
		path := filepath.Join(cfg.AssetsPath, name)
		if err = os.WriteFile(path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		if name != "recent.bin" {
			_ = os.Chtimes(path, old, old)
		}
	}
	outside := filepath.Join(t.TempDir(), "keep.bin")
	_ = os.WriteFile(outside, []byte("keep"), 0600)
	_ = os.Chtimes(outside, old, old)
	if err = os.Symlink(outside, filepath.Join(cfg.AssetsPath, "outside-link")); err != nil {
		t.Fatal(err)
	}
	scan, err = m.Resources().Scan(ctx)
	if err != nil || len(scan.Files) != 2 || len(scan.Temporary) != 1 || scan.NotFoundCount != 1 || scan.IgnoredCount != 1 {
		t.Fatal("read-only scan did not classify files", err, scan)
	}
	referencedInfo, err := os.Stat(referenced)
	if err != nil {
		t.Fatal(err)
	}
	expectedAssetsBytes := referencedInfo.Size() + 3*int64(len("fixture"))
	if scan.AssetsBytes != expectedAssetsBytes || scan.AssetsCount != 4 {
		t.Fatalf("asset usage = %d bytes across %d files, want %d bytes across 4 files", scan.AssetsBytes, scan.AssetsCount, expectedAssetsBytes)
	}
	if scan.DatabaseBytes <= 0 {
		t.Fatalf("database usage = %d, want a positive size", scan.DatabaseBytes)
	}
	response = send(t, router, "GET", "/api/v1/resources", cfg.APIToken, nil)
	expectStatus(t, response, 200)
	var usage struct {
		DatabaseBytes int64 `json:"database_bytes"`
		AssetsBytes   int64 `json:"assets_bytes"`
		AssetsCount   int64 `json:"assets_count"`
		NotFoundCount int64 `json:"not_found_count"`
		IgnoredCount  int64 `json:"ignored_count"`
		Missing       []any `json:"missing"`
	}
	if err = json.Unmarshal(response.Body.Bytes(), &usage); err != nil {
		t.Fatal(err)
	}
	if usage.DatabaseBytes != scan.DatabaseBytes || usage.AssetsBytes != expectedAssetsBytes || usage.AssetsCount != 4 || usage.NotFoundCount != 1 || usage.IgnoredCount != 1 || len(usage.Missing) != 0 {
		t.Fatalf("resource API returned incorrect storage usage: %+v", usage)
	}
	if _, err = os.Stat(filepath.Join(cfg.AssetsPath, "orphan.bin")); err != nil {
		t.Fatal("scan modified a file")
	}
	expectStatus(t, send(t, router, "POST", "/api/v1/resources/cleanup", cfg.APIToken, map[string]bool{"confirm": false}), 400)
	response = send(t, router, "POST", "/api/v1/resources/cleanup", cfg.APIToken, map[string]bool{"confirm": true})
	expectStatus(t, response, 200)
	for _, path := range []string{outside, referenced, filepath.Join(cfg.AssetsPath, "recent.bin"), filepath.Join(cfg.AssetsPath, "outside-link")} {
		if _, err = os.Lstat(path); err != nil {
			t.Fatal("cleanup removed a protected file", path, err)
		}
	}
	if _, err = os.Stat(filepath.Join(cfg.AssetsPath, "orphan.bin")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("old orphan was not removed")
	}
	// 删除被引用文件后，可重新下载；正文和其他资源仍保留。
	if err = os.Remove(referenced); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Resources().Redownload(ctx, []string{imageURL}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(referenced); err != nil {
		t.Fatal("missing resource was not restored")
	}
	response = request(t, router, "GET", "/admin/resources", "")
	expectStatus(t, response, 200)
	if !strings.Contains(response.Body.String(), "SQLite 占用") || !strings.Contains(response.Body.String(), "assets 共 2 个文件") || !strings.Contains(response.Body.String(), "已确认 404 1 项") || !strings.Contains(response.Body.String(), "已忽略 1 项") || strings.Contains(response.Body.String(), " 字节") {
		t.Fatal("resource page is missing storage usage")
	}
	if !strings.Contains(logs.String(), "Resource download failed") && !strings.Contains(logs.String(), "Missing resource download failed") {
		t.Fatal("resource failures were not logged")
	}
}

func TestContentExportTimeRange(t *testing.T) {
	cfg := testConfig(t)
	router, store, _ := openAppWithTransport(t, cfg, io.Discard, exportNoNetwork{t})
	ctx := context.Background()
	at := func(value string) *time.Time {
		t.Helper()
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			t.Fatal(err)
		}
		return &parsed
	}
	posts := []repository.Post{
		{TID: 1001, Key: "pid:1", PID: 1, Kind: "reply", Floor: 1, AuthorUID: 2001, Author: "writer", Body: "before-range", PublishedAt: at("2026-09-20T00:59:59Z")},
		{TID: 1001, Key: "pid:2", PID: 2, Kind: "reply", Floor: 2, AuthorUID: 2001, Author: "writer", Body: "start-boundary", PublishedAt: at("2026-09-20T01:00:00Z")},
		{TID: 1001, Key: "pid:3", PID: 3, Kind: "reply", Floor: 3, AuthorUID: 2001, Author: "writer", Body: "middle-range", PublishedAt: at("2026-09-20T01:00:01Z")},
		{TID: 1001, Key: "pid:4", PID: 4, Kind: "reply", Floor: 4, AuthorUID: 2001, Author: "writer", Body: "end-boundary", PublishedAt: at("2026-09-20T01:00:02Z")},
		{TID: 1001, Key: "pid:5", PID: 5, Kind: "reply", Floor: 5, AuthorUID: 2001, Author: "writer", Body: "after-range", PublishedAt: at("2026-09-20T01:00:03Z")},
		{TID: 1001, Key: "pid:6", PID: 6, Kind: "reply", Floor: 6, AuthorUID: 2001, Author: "writer", Body: "unknown-time"},
		{TID: 1001, Key: "pid:7", PID: 7, Kind: "reply", Floor: 7, AuthorUID: 9000, Author: "other", Body: "other-author", PublishedAt: at("2026-09-20T01:00:01Z")},
	}
	if _, err := store.InsertPosts(ctx, posts); err != nil {
		t.Fatal(err)
	}

	export := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		response := send(t, router, "GET", path, cfg.APIToken, nil)
		expectStatus(t, response, 200)
		return response
	}
	query := url.Values{"format": {"markdown"}, "start_at": {"2026-09-20T01:00:00Z"}, "end_at": {"2026-09-20T01:00:02Z"}}
	uid := export("/api/v1/exports/users/2001?" + query.Encode()).Body.String()
	for _, included := range []string{"start-boundary", "middle-range", "end-boundary"} {
		if !strings.Contains(uid, included) {
			t.Error("closed time range omitted", included)
		}
	}
	for _, excluded := range []string{"before-range", "after-range", "unknown-time", "other-author"} {
		if strings.Contains(uid, excluded) {
			t.Error("UID time range included", excluded)
		}
	}

	localQuery := url.Values{"format": {"markdown"}, "start_at": {"2026-09-20T09:00:00"}, "end_at": {"2026-09-20T09:00:02"}}
	if local := export("/api/v1/exports/users/2001?" + localQuery.Encode()).Body.String(); local != uid {
		t.Fatal("configured timezone range differed from equivalent RFC3339 range")
	}
	minuteQuery := url.Values{"format": {"markdown"}, "start_at": {"2026-09-20T09:00"}, "end_at": {"2026-09-20T09:00"}}
	minute := export("/api/v1/exports/users/2001?" + minuteQuery.Encode()).Body.String()
	if !strings.Contains(minute, "start-boundary") || strings.Contains(minute, "middle-range") {
		t.Fatal("normalized datetime-local minute value did not mean second zero")
	}

	query.Set("format", "zip")
	response := export("/api/v1/exports/threads/1001?" + query.Encode())
	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var zipped string
	for _, entry := range archive.File {
		if entry.Name != "content.md" {
			continue
		}
		reader, openErr := entry.Open()
		if openErr != nil {
			t.Fatal(openErr)
		}
		raw, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			t.Fatal(readErr, closeErr)
		}
		zipped = string(raw)
	}
	if !strings.Contains(zipped, "other-author") || strings.Contains(zipped, "before-range") || strings.Contains(zipped, "unknown-time") {
		t.Fatal("TID ZIP did not apply the closed time range")
	}

	oneSided := url.Values{"format": {"markdown"}, "start_at": {"2026-09-20T01:00:02Z"}}
	result := export("/api/v1/exports/users/2001?" + oneSided.Encode()).Body.String()
	if !strings.Contains(result, "end-boundary") || !strings.Contains(result, "after-range") || strings.Contains(result, "middle-range") || strings.Contains(result, "unknown-time") {
		t.Fatal("one-sided start range was not inclusive")
	}
	full := export("/api/v1/exports/users/2001?format=markdown").Body.String()
	if !strings.Contains(full, "before-range") || !strings.Contains(full, "unknown-time") {
		t.Fatal("empty range parameters changed full export")
	}

	for _, path := range []string{
		"/api/v1/exports/users/2001?format=markdown&start_at=invalid",
		"/api/v1/exports/users/2001?format=markdown&start_at=2026-09-20T01%3A00%3A00.5Z",
		"/api/v1/exports/users/2001?format=markdown&start_at=2026-09-20T01%3A00%3A00.000Z",
		"/api/v1/exports/users/2001?format=markdown&start_at=2026-09-20T01%3A00%3A02Z&end_at=2026-09-20T01%3A00%3A00Z",
		"/api/v1/exports/users/2001?format=markdown&start_at=2099-09-20T01%3A00%3A00Z",
	} {
		expectStatus(t, send(t, router, "GET", path, cfg.APIToken, nil), 400)
	}
	files, err := os.ReadDir(cfg.AssetsPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range files {
		if strings.HasPrefix(entry.Name(), ".export-") {
			t.Fatal("failed time range export left a temporary file")
		}
	}

	page := request(t, router, "GET", "/admin/threads/1001", "")
	expectStatus(t, page, 200)
	for _, marker := range []string{"data-open-export", "data-export-dialog", `type="datetime-local"`, "Asia/Shanghai", "首尾均包含", "no-js-only"} {
		if !strings.Contains(page.Body.String(), marker) {
			t.Error("export UI missing", marker)
		}
	}
	if strings.Contains(page.Body.String(), "下载 Markdown") || strings.Contains(page.Body.String(), "导出 ZIP") {
		t.Fatal("content page retained separate export buttons")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("fixture disconnected client") }
func TestAssetRootRejectsSymlinkAndTraversal(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	files := infrastructure.Assets{Path: root}
	if err := os.WriteFile(filepath.Join(outside, "keep"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "directory-link")); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Open(context.Background(), "../keep"); err == nil {
		t.Fatal("asset traversal accepted")
	}
	if removed, err := files.RemoveUnreferenced(context.Background(), "directory-link/keep", time.Now().Add(time.Hour)); err != nil || removed {
		t.Fatal("cleanup followed a directory symlink", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "keep")); err != nil {
		t.Fatal("cleanup crossed the resource root")
	}
}
func TestCollectionRetainsContentOnResourceFailure(t *testing.T) {
	cfg := testConfig(t)
	cfg.BackgroundEnabled = true
	f := &noticeFixture{nga: fixtureNGA(t)}
	router, store, m := openAppWithTransport(t, cfg, io.Discard, f)
	f.nga.page1["result"].([]any)[0].(map[string]any)["content"] = "[img]https://img.nga.cn/missing.png[/img]"
	expectStatus(t, send(t, router, "PUT", "/api/v1/nga-account", cfg.APIToken, map[string]string{"passport_uid": "2001", "passport_cid": "fixture-valid-secret"}), 200)
	if err := m.Resources().SaveSettings(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	watch := createWatch(t, router, cfg.APIToken, 1001, "full")
	if run := runWatch(t, router, cfg.APIToken, watch.ID); run.Status != "success" || run.Saved == 0 {
		t.Fatal("resource failure interrupted content collection", run)
	}
	state, err := store.Watch(context.Background(), watch.ID)
	if err != nil || !state.BaselineComplete {
		t.Fatal("resource failure prevented baseline completion", err)
	}
}

func TestContentExportUIDFilter(t *testing.T) {
	cfg := testConfig(t)
	router, store, _ := openAppWithTransport(t, cfg, io.Discard, exportNoNetwork{t})
	ctx := context.Background()
	at := func(value string) *time.Time {
		t.Helper()
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			t.Fatal(err)
		}
		return &parsed
	}
	// 写入本地资源文件，避免测试依赖网络，同时验证 ZIP 只打包命中作者引用的资源。
	assets := infrastructure.Assets{Path: cfg.AssetsPath}
	mainAsset, err := assets.Save(ctx, []byte("main-image-bytes"), "image/png", "https://img.nga.cn/main.png")
	if err != nil {
		t.Fatal(err)
	}
	otherAsset, err := assets.Save(ctx, []byte("other-image-bytes"), "image/png", "https://img.nga.cn/other.png")
	if err != nil {
		t.Fatal(err)
	}
	commentAsset, err := assets.Save(ctx, []byte("comment-image-bytes"), "image/png", "https://img.nga.cn/comment.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, res := range []repository.Resource{
		{URL: "https://img.nga.cn/main.png", Path: mainAsset, MIME: "image/png", Size: 16},
		{URL: "https://img.nga.cn/other.png", Path: otherAsset, MIME: "image/png", Size: 17},
		{URL: "https://img.nga.cn/comment.png", Path: commentAsset, MIME: "image/png", Size: 19},
	} {
		if err = store.SaveResource(ctx, &res); err != nil {
			t.Fatal(err)
		}
	}
	posts := []repository.Post{
		{TID: 1001, Key: "main", PID: 10, Kind: "main", Floor: 0, AuthorUID: 2001, Author: "op", Subject: "长帖标题", Body: "main-body [img]https://img.nga.cn/main.png[/img]", PublishedAt: at("2026-09-20T01:00:00Z"), SourceURL: "https://bbs.nga.cn/read.php?tid=1001", Resources: []string{"https://img.nga.cn/main.png"}},
		{TID: 1001, Key: "pid:20", PID: 20, Kind: "reply", Floor: 1, AuthorUID: 9000, Author: "other", Body: "excluded-body [img]https://img.nga.cn/other.png[/img]", PublishedAt: at("2026-09-20T01:00:01Z"), SourceURL: "https://bbs.nga.cn/read.php?tid=1001&pid=20", Resources: []string{"https://img.nga.cn/other.png"}},
		{TID: 1001, Key: "pid:21", PID: 21, Kind: "reply", Floor: 2, AuthorUID: 2001, Author: "op", Body: "[quote][pid=20,1001,1]Reply[/pid] <b>Post by [uid=9000]other[/uid] (2026-09-20 09:00):</b>quoted-excluded[/quote]\n[quote][pid=10,1001,1]Reply[/pid] <b>Post by [uid=2001]op[/uid] (2026-09-20 09:00):</b>quoted-main[/quote]\nreply-by-2001", PublishedAt: at("2026-09-20T01:00:02Z"), SourceURL: "https://bbs.nga.cn/read.php?tid=1001&pid=21"},
		{TID: 1001, Key: "pid:22", PID: 22, Kind: "comment", Floor: 0, ParentKey: "pid:20", ParentFloor: 1, AuthorUID: 2002, Author: "commenter", Body: "[quote][pid=21,1001,1]Reply[/pid] <b>Post by [uid=2001]op[/uid] (2026-09-20 09:00):</b>quoted-included[/quote]\ncomment-by-2002 [img]https://img.nga.cn/comment.png[/img]", PublishedAt: at("2026-09-20T01:00:03Z"), SourceURL: "https://bbs.nga.cn/read.php?tid=1001&pid=22", Resources: []string{"https://img.nga.cn/comment.png"}},
		{TID: 1001, Key: "pid:23", PID: 23, Kind: "reply", Floor: 3, AuthorUID: 2002, Author: "commenter", Body: "later-by-2002", PublishedAt: at("2026-09-20T02:00:00Z"), SourceURL: "https://bbs.nga.cn/read.php?tid=1001&pid=23"},
	}
	if _, err = store.InsertPosts(ctx, posts); err != nil {
		t.Fatal(err)
	}

	// 未传 uids 保持原有全量行为。
	full := send(t, router, "GET", "/api/v1/exports/threads/1001?format=markdown", cfg.APIToken, nil)
	expectStatus(t, full, 200)
	if !strings.Contains(full.Body.String(), "excluded-body") || !strings.Contains(full.Body.String(), "comment-by-2002") {
		t.Fatal("full thread export without UID filter omitted expected posts")
	}

	// 支持多分隔符、重复值与重复查询参数，排序保持原有楼层/楼中楼顺序。
	filteredQuery := url.Values{"format": {"markdown"}, "uids": {"2002， 2001,2002", "2001"}}
	filtered := send(t, router, "GET", "/api/v1/exports/threads/1001?"+filteredQuery.Encode(), cfg.APIToken, nil)
	expectStatus(t, filtered, 200)
	md := filtered.Body.String()
	for _, included := range []string{"main-body", "reply-by-2001", "comment-by-2002", "later-by-2002"} {
		if !strings.Contains(md, included) {
			t.Errorf("UID filtered Markdown omitted %q", included)
		}
	}
	if strings.Contains(md, "excluded-body") {
		t.Fatal("UID filtered Markdown included excluded author")
	}
	if !(strings.Index(md, "main-body") < strings.Index(md, "comment-by-2002") && strings.Index(md, "comment-by-2002") < strings.Index(md, "reply-by-2001") && strings.Index(md, "reply-by-2001") < strings.Index(md, "later-by-2002")) {
		t.Fatal("UID filtered export changed original floor/comment ordering")
	}
	// 引用被过滤掉作者的帖子回退到原帖链接；引用命中作者的帖子保留文内锚点。
	if strings.Contains(md, "[jump](#tid1001-pid20)") || !strings.Contains(md, "[jump](https://bbs.nga.cn/read.php?tid=1001&pid=20)") {
		t.Fatalf("reference to excluded post did not fall back to NGA URL: %s", md)
	}
	if !strings.Contains(md, "[jump](#tid1001-pid21)") || !strings.Contains(md, "[jump](#tid1001-pid10)") {
		t.Fatalf("reference to included post lost internal anchor: %s", md)
	}

	// UID 过滤与时段筛选组合取交集，且 ZIP 只打包命中帖子的资源并在 metadata.json 记录 author_uids。
	zipQuery := url.Values{"format": {"zip"}, "uids": {"2001,2002"}, "start_at": {"2026-09-20T01:00:00Z"}, "end_at": {"2026-09-20T01:00:03Z"}}
	zipResp := send(t, router, "GET", "/api/v1/exports/threads/1001?"+zipQuery.Encode(), cfg.APIToken, nil)
	expectStatus(t, zipResp, 200)
	archive, err := zip.NewReader(bytes.NewReader(zipResp.Body.Bytes()), int64(zipResp.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string][]byte{}
	for _, entry := range archive.File {
		r, openErr := entry.Open()
		if openErr != nil {
			t.Fatal(openErr)
		}
		raw, readErr := io.ReadAll(r)
		_ = r.Close()
		if readErr != nil {
			t.Fatal(readErr)
		}
		entries[entry.Name] = raw
	}
	if _, ok := entries["assets/"+mainAsset]; !ok {
		t.Fatal("ZIP omitted included main asset")
	}
	if _, ok := entries["assets/"+commentAsset]; !ok {
		t.Fatal("ZIP omitted included comment asset")
	}
	if _, ok := entries["assets/"+otherAsset]; ok {
		t.Fatal("ZIP packed asset belonging to excluded author")
	}
	if bytes.Contains(entries["content.md"], []byte("later-by-2002")) || bytes.Contains(entries["content.md"], []byte("excluded-body")) {
		t.Fatal("ZIP did not intersect UID filter and time range")
	}
	var meta struct {
		PostCount  int64   `json:"post_count"`
		AuthorUIDs []int64 `json:"author_uids"`
	}
	if err = json.Unmarshal(entries["metadata.json"], &meta); err != nil {
		t.Fatal(err)
	}
	if meta.PostCount != 3 || len(meta.AuthorUIDs) != 2 || meta.AuthorUIDs[0] != 2001 || meta.AuthorUIDs[1] != 2002 {
		t.Fatalf("unexpected ZIP metadata: %+v", meta)
	}

	// 参数校验：非法 UID、空结果、以及对 UID 导出传 UID 过滤均返回 400。
	for _, badPath := range []string{
		"/api/v1/exports/threads/1001?format=markdown&uids=abc",
		"/api/v1/exports/threads/1001?format=markdown&uids=0",
		"/api/v1/exports/threads/1001?format=markdown&uids=-1",
		"/api/v1/exports/threads/1001?format=markdown&uids=,",
		"/api/v1/exports/threads/1001?format=markdown&uids=2001,bad",
		"/api/v1/exports/threads/1001?format=markdown&uids=777777",
		"/api/v1/exports/users/2001?format=markdown&uids=2001",
	} {
		expectStatus(t, send(t, router, "GET", badPath, cfg.APIToken, nil), 400)
	}
	// UID 导出空 uids 参数视为未填写。
	expectStatus(t, send(t, router, "GET", "/api/v1/exports/users/2001?format=markdown&uids=", cfg.APIToken, nil), 200)

	// 管理页：TID 页展示 UID 过滤输入框，UID 页不展示。
	tidPage := request(t, router, "GET", "/admin/threads/1001", "")
	expectStatus(t, tidPage, 200)
	if strings.Count(tidPage.Body.String(), `name="uids"`) != 3 {
		t.Fatalf("expected UID filter input in dialog and two no-JS forms, got %d", strings.Count(tidPage.Body.String(), `name="uids"`))
	}
	uidPage := request(t, router, "GET", "/admin/users/2001", "")
	expectStatus(t, uidPage, 200)
	if strings.Contains(uidPage.Body.String(), `name="uids"`) {
		t.Fatal("UID content page must not display UID filter input")
	}
}

func TestAsyncContentExportLifecycle(t *testing.T) {
	cfg := testConfig(t)
	cfg.BackgroundEnabled = true
	cfg.AsyncExportThreshold = 3
	cfg.ExportRetentionDays = 7
	var logs bytes.Buffer
	router, store, m := openAppWithTransport(t, cfg, &logs, exportNoNetwork{t})
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	assets := infrastructure.Assets{Path: cfg.AssetsPath}
	savedAsset, err := assets.Save(ctx, []byte("async-zip-asset"), "image/png", "https://img.nga.cn/async.png")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SaveResource(ctx, &repository.Resource{URL: "https://img.nga.cn/async.png", Path: savedAsset, MIME: "image/png", Size: 15}); err != nil {
		t.Fatal(err)
	}
	posts := []repository.Post{}
	for i := 1; i <= 5; i++ {
		uid := int64(2001)
		if i > 3 {
			uid = 9000
		}
		posts = append(posts, repository.Post{
			TID: 1001, Key: fmt.Sprintf("pid:%d", 100+i), PID: int64(100 + i), Kind: "reply", Floor: int64(i),
			AuthorUID: uid, Author: "author", Body: fmt.Sprintf("post-%d [img]https://img.nga.cn/async.png[/img]", i),
			PublishedAt: &now, SourceURL: fmt.Sprintf("https://bbs.nga.cn/read.php?tid=1001&pid=%d", 100+i),
			Resources: []string{"https://img.nga.cn/async.png"},
		})
	}
	if _, err = store.InsertPosts(ctx, posts); err != nil {
		t.Fatal(err)
	}

	// 运行设置页与 API 展示生效阈值与保留天数。
	settingsResp := send(t, router, "GET", "/api/v1/settings", cfg.APIToken, nil)
	expectStatus(t, settingsResp, 200)
	if !strings.Contains(settingsResp.Body.String(), `"async_export_threshold":3`) || !strings.Contains(settingsResp.Body.String(), `"export_retention_days":7`) {
		t.Fatalf("settings API missing async export settings: %s", settingsResp.Body.String())
	}
	runtimePage := request(t, router, "GET", "/admin/settings/runtime", "")
	expectStatus(t, runtimePage, 200)
	if !strings.Contains(runtimePage.Body.String(), "3 条") || !strings.Contains(runtimePage.Body.String(), "7 天") {
		t.Fatal("runtime settings page missing async export settings")
	}

	// 匹配条数 <= 阈值（UID 2001 共 3 条）保持同步导出。
	syncResp := send(t, router, "GET", "/api/v1/exports/threads/1001?format=markdown&uids=2001", cfg.APIToken, nil)
	expectStatus(t, syncResp, 200)
	if !strings.Contains(syncResp.Body.String(), "post-3") || strings.Contains(syncResp.Body.String(), "post-4") {
		t.Fatal("sync export within threshold returned unexpected content")
	}

	// 匹配条数 > 阈值（共 5 条）自动转为异步导出并返回 202。
	asyncResp := send(t, router, "GET", "/api/v1/exports/threads/1001?format=zip&uids=2001,9000", cfg.APIToken, nil)
	expectStatus(t, asyncResp, 202)
	var created repository.ExportTask
	if err = json.Unmarshal(asyncResp.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID <= 0 || created.PostCount != 5 || created.StatusURL == "" || created.DownloadURL == "" || asyncResp.Header().Get("Location") != created.StatusURL {
		t.Fatalf("unexpected async export response: %+v, Location=%q", created, asyncResp.Header().Get("Location"))
	}

	// 等待后台任务完成。
	var task repository.ExportTask
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		poll := send(t, router, "GET", created.StatusURL, cfg.APIToken, nil)
		expectStatus(t, poll, 200)
		if err = json.Unmarshal(poll.Body.Bytes(), &task); err != nil {
			t.Fatal(err)
		}
		if task.Status == "completed" || task.Status == "failed" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if task.Status != "completed" || task.FileSize <= 0 || task.ExpiresAt == nil || task.FinishedAt == nil {
		t.Fatalf("async export task did not complete cleanly: %+v", task)
	}
	if diff := task.ExpiresAt.Sub(*task.FinishedAt); diff < 6*24*time.Hour || diff > 8*24*time.Hour {
		t.Fatalf("unexpected retention window: %v", diff)
	}

	// 有效期内可多次下载，ZIP 内容完整。
	for attempt := 0; attempt < 2; attempt++ {
		dl := send(t, router, "GET", task.DownloadURL, cfg.APIToken, nil)
		expectStatus(t, dl, 200)
		if dl.Header().Get("Content-Type") != "application/zip" || !strings.Contains(dl.Header().Get("Content-Disposition"), "threads-1001.zip") {
			t.Fatalf("unexpected download headers: %v", dl.Header())
		}
		archive, zipErr := zip.NewReader(bytes.NewReader(dl.Body.Bytes()), int64(dl.Body.Len()))
		if zipErr != nil {
			t.Fatal(zipErr)
		}
		if len(archive.File) != 3 {
			t.Fatalf("expected 3 ZIP entries, got %d", len(archive.File))
		}
	}

	// 管理后台提交超阈值导出时跳转到导出任务页，并可浏览与下载。
	webExport := request(t, router, "GET", "/admin/exports/threads/1001?format=markdown&uids=2001,9000", "")
	expectStatus(t, webExport, 303)
	loc := webExport.Header().Get("Location")
	if !strings.HasPrefix(loc, "/admin/exports?created=") {
		t.Fatalf("web async export redirect = %q", loc)
	}
	var secondID int64
	if _, err = fmt.Sscanf(loc, "/admin/exports?created=%d", &secondID); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) {
		item, _ := store.ExportTask(ctx, secondID)
		if item.Status == "completed" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	tasksPage := request(t, router, "GET", loc, "")
	expectStatus(t, tasksPage, 200)
	body := tasksPage.Body.String()
	for _, want := range []string{"导出任务", fmt.Sprintf("#%d", secondID), "作者 UID：2001,9000", fmt.Sprintf("/admin/exports/tasks/%d/download", secondID)} {
		if !strings.Contains(body, want) {
			t.Errorf("exports admin page missing %q", want)
		}
	}
	webDL := request(t, router, "GET", fmt.Sprintf("/admin/exports/tasks/%d/download", secondID), "")
	expectStatus(t, webDL, 200)
	if !strings.Contains(webDL.Body.String(), "post-5") {
		t.Fatal("web async export download returned wrong content")
	}

	// 资源维护页的 24 小时清理不会误删未过期的异步导出文件。
	stored, err := store.ExportTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	exportFilePath := filepath.Join(infrastructure.ExportsDir(cfg.DatabasePath), stored.FileName)
	old := time.Now().Add(-48 * time.Hour)
	if err = os.Chtimes(exportFilePath, old, old); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, send(t, router, "POST", "/api/v1/resources/cleanup", cfg.APIToken, map[string]bool{"confirm": true}), 200)
	if _, err = os.Stat(exportFilePath); err != nil {
		t.Fatal("resource cleanup deleted an active async export file", err)
	}
	expectStatus(t, send(t, router, "GET", task.DownloadURL, cfg.APIToken, nil), 200)

	// 未完成任务下载返回 409，不存在任务返回 404。
	queued := repository.ExportTask{Kind: "threads", TargetID: 1001, Format: "markdown", Status: "queued", PostCount: 5, DownloadName: "threads-1001.md"}
	if err = store.CreateExportTask(ctx, &queued); err != nil {
		t.Fatal(err)
	}
	expectStatus(t, send(t, router, "GET", fmt.Sprintf("/api/v1/export-tasks/%d/download", queued.ID), cfg.APIToken, nil), 409)
	expectStatus(t, send(t, router, "GET", "/api/v1/export-tasks/999999", cfg.APIToken, nil), 404)
	expectStatus(t, send(t, router, "GET", "/api/v1/export-tasks/999999/download", cfg.APIToken, nil), 404)

	// 超过 7 天后自动清理本地过期文件，下载返回 410。
	expiredCount, err := m.Exports().CleanupExpired(ctx, time.Now().UTC().Add(8*24*time.Hour))
	if err != nil || expiredCount != 2 {
		t.Fatalf("CleanupExpired = %d, %v; want 2, nil", expiredCount, err)
	}
	if _, err = os.Stat(exportFilePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired export file was not removed")
	}
	expectStatus(t, send(t, router, "GET", task.DownloadURL, cfg.APIToken, nil), 410)
	expiredPage := request(t, router, "GET", "/admin/exports", "")
	expectStatus(t, expiredPage, 200)
	if strings.Contains(expiredPage.Body.String(), fmt.Sprintf("/admin/exports/tasks/%d/download", task.ID)) {
		t.Fatal("expired export task still displayed a download link")
	}

	// 重启时将遗留排队/运行中任务标记为中断，并清理未完成的 .tmp-* 文件。
	abandonedTmp := filepath.Join(infrastructure.ExportsDir(cfg.DatabasePath), ".tmp-abandoned.md")
	if err = os.WriteFile(abandonedTmp, []byte("incomplete"), 0600); err != nil {
		t.Fatal(err)
	}
	m.Close()
	if err = store.Close(ctx); err != nil {
		t.Fatal(err)
	}
	_, reopenedStore, _ := openAppWithTransport(t, cfg, &logs, exportNoNetwork{t})
	interrupted, err := reopenedStore.ExportTask(ctx, queued.ID)
	if err != nil || interrupted.Status != "interrupted" || interrupted.FinishedAt == nil {
		t.Fatalf("leftover queued task was not marked interrupted on restart: %+v, %v", interrupted, err)
	}
	if _, err = os.Stat(abandonedTmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("abandoned temp export file was not cleaned on restart")
	}
}

func TestSavedPostPaginationAndAuthorSearch(t *testing.T) {
	cfg := testConfig(t)
	var logs bytes.Buffer
	router, store, _ := openAppWithTransport(t, cfg, &logs, exportNoNetwork{t})
	ctx := context.Background()
	now := time.Now().UTC()

	// 构造 125 条主题 1001 帖子（3 页）：
	// - UID 2001（昵称 "老王"）：1 条主楼 + 58 条普通回复 + 1 条楼中楼评论 = 60 条（2 页）
	// - UID 2002（昵称 "老王头"）：10 条回复（验证精确匹配不误命中子串）
	// - UID 2003（昵称 "A&B 空格"）：55 条回复（2 页，验证特殊字符 URL 编码保留）
	posts := make([]repository.Post, 0, 125)
	posts = append(posts, repository.Post{
		TID: 1001, Key: "main", PID: 0, Kind: "main", Floor: 0,
		AuthorUID: 2001, Author: "老王", Subject: "测试长帖", Body: "main-2001",
		PublishedAt: &now, SourceURL: "https://bbs.nga.cn/read.php?tid=1001",
	})
	floor := int64(1)
	for i := 0; i < 58; i++ {
		pid := int64(10000 + i)
		posts = append(posts, repository.Post{
			TID: 1001, Key: fmt.Sprintf("pid:%d", pid), PID: pid, Kind: "reply", Floor: floor,
			AuthorUID: 2001, Author: "老王", Body: fmt.Sprintf("reply-2001-%02d", i),
			PublishedAt: &now, SourceURL: fmt.Sprintf("https://bbs.nga.cn/read.php?tid=1001&pid=%d", pid),
		})
		floor++
	}
	posts = append(posts, repository.Post{
		TID: 1001, Key: "pid:19999", PID: 19999, Kind: "comment", Floor: 0, ParentKey: "pid:10000", ParentFloor: 1,
		AuthorUID: 2001, Author: "老王", Body: "comment-2001",
		PublishedAt: &now, SourceURL: "https://bbs.nga.cn/read.php?tid=1001&pid=19999",
	})
	for i := 0; i < 10; i++ {
		pid := int64(20000 + i)
		posts = append(posts, repository.Post{
			TID: 1001, Key: fmt.Sprintf("pid:%d", pid), PID: pid, Kind: "reply", Floor: floor,
			AuthorUID: 2002, Author: "老王头", Body: fmt.Sprintf("reply-2002-%02d", i),
			PublishedAt: &now, SourceURL: fmt.Sprintf("https://bbs.nga.cn/read.php?tid=1001&pid=%d", pid),
		})
		floor++
	}
	for i := 0; i < 55; i++ {
		pid := int64(30000 + i)
		posts = append(posts, repository.Post{
			TID: 1001, Key: fmt.Sprintf("pid:%d", pid), PID: pid, Kind: "reply", Floor: floor,
			AuthorUID: 2003, Author: "A&B 空格", Body: fmt.Sprintf("reply-2003-%02d", i),
			PublishedAt: &now, SourceURL: fmt.Sprintf("https://bbs.nga.cn/read.php?tid=1001&pid=%d", pid),
		})
		floor++
	}
	if _, err := store.InsertPosts(ctx, posts); err != nil {
		t.Fatal(err)
	}

	// 1. 主题分页：第 1 页、跳到第 2 页、直达末页（第 3 页）、超出总页数保留空列表行为。
	page1 := request(t, router, "GET", "/admin/threads/1001", "")
	expectStatus(t, page1, 200)
	body := page1.Body.String()
	for _, needle := range []string{
		"第 1 / 3 页",
		`href="?page=2"`,
		`href="?page=3">末页（3）</a>`,
		`class="pagination-jump"`,
		`name="search_by"`,
		`name="q"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("thread page 1 missing %q", needle)
		}
	}
	if strings.Contains(body, ">首页</a>") || strings.Contains(body, "← 上一页") {
		t.Fatal("thread page 1 must not show first/previous links")
	}

	page2 := request(t, router, "GET", "/admin/threads/1001?page=2", "")
	expectStatus(t, page2, 200)
	body = page2.Body.String()
	for _, needle := range []string{"第 2 / 3 页", `href="?page=1">首页</a>`, `href="?page=1">← 上一页</a>`, `href="?page=3">下一页 →</a>`, `href="?page=3">末页（3）</a>`} {
		if !strings.Contains(body, needle) {
			t.Fatalf("thread page 2 missing %q", needle)
		}
	}

	pageLast := request(t, router, "GET", "/admin/threads/1001?page=3", "")
	expectStatus(t, pageLast, 200)
	body = pageLast.Body.String()
	if !strings.Contains(body, "第 3 / 3 页") || !strings.Contains(body, "reply-2003-54") || !strings.Contains(body, `href="?page=1">首页</a>`) || !strings.Contains(body, `href="?page=2">← 上一页</a>`) {
		t.Fatal("thread last page content or controls incorrect")
	}
	if strings.Contains(body, "下一页 →") || strings.Contains(body, "末页（3）") {
		t.Fatal("thread last page must not show next/last links")
	}

	pageOut := request(t, router, "GET", "/admin/threads/1001?page=99", "")
	expectStatus(t, pageOut, 200)
	body = pageOut.Body.String()
	if !strings.Contains(body, "第 99 / 3 页") || !strings.Contains(body, "当前页没有内容") || !strings.Contains(body, `href="?page=1">首页</a>`) || !strings.Contains(body, `href="?page=3">末页（3）</a>`) {
		t.Fatal("out-of-range page did not preserve empty state and recovery links")
	}
	expectStatus(t, request(t, router, "GET", "/admin/threads/1001?page=0", ""), 400)
	expectStatus(t, request(t, router, "GET", "/admin/threads/1001?page=-1", ""), 400)
	expectStatus(t, request(t, router, "GET", "/admin/threads/1001?page=99999999999999999999", ""), 400)
	expectStatus(t, request(t, router, "GET", "/admin/threads/1001?page=abc", ""), 400)

	// 空主题（0 条）与单页主题（1 页）不展示多余跳转；单页越界可返回首页。
	emptyThread := request(t, router, "GET", "/admin/threads/9999", "")
	expectStatus(t, emptyThread, 200)
	if !strings.Contains(emptyThread.Body.String(), "还没有保存内容") || strings.Contains(emptyThread.Body.String(), `class="pagination-jump"`) {
		t.Fatal("empty thread rendered unexpected state or jump form")
	}
	if _, err := store.InsertPosts(ctx, []repository.Post{
		{TID: 1002, Key: "main", Kind: "main", Floor: 0, AuthorUID: 2004, Author: "A+B", Body: "single-page-post", PublishedAt: &now, SourceURL: "https://bbs.nga.cn/read.php?tid=1002"},
	}); err != nil {
		t.Fatal(err)
	}
	singlePage := request(t, router, "GET", "/admin/threads/1002", "")
	expectStatus(t, singlePage, 200)
	if !strings.Contains(singlePage.Body.String(), "第 1 / 1 页") || strings.Contains(singlePage.Body.String(), "末页") || strings.Contains(singlePage.Body.String(), `class="pagination-jump"`) {
		t.Fatal("single-page thread showed redundant pagination controls")
	}
	singlePageOut := request(t, router, "GET", "/admin/threads/1002?page=2", "")
	expectStatus(t, singlePageOut, 200)
	if !strings.Contains(singlePageOut.Body.String(), "当前页没有内容") || !strings.Contains(singlePageOut.Body.String(), `href="?page=1">首页</a>`) {
		t.Fatal("single-page out-of-range did not preserve recovery link")
	}
	plusAuthor := send(t, router, "GET", "/api/v1/threads/1002/posts?"+url.Values{"search_by": {"author"}, "q": {"A+B"}}.Encode(), cfg.APIToken, nil)
	expectStatus(t, plusAuthor, 200)
	var plusData service.SavedContent
	if err := json.Unmarshal(plusAuthor.Body.Bytes(), &plusData); err != nil {
		t.Fatal(err)
	}
	if plusData.Total != 1 || plusData.SearchQuery != "A+B" {
		t.Fatalf("plus sign author search failed: %+v", plusData)
	}

	// 2. 主题 API 返回 total_pages，超出页码返回空 posts 且保持原页码。
	apiResp := send(t, router, "GET", "/api/v1/threads/1001/posts?page=99", cfg.APIToken, nil)
	expectStatus(t, apiResp, 200)
	var apiData service.SavedContent
	if err := json.Unmarshal(apiResp.Body.Bytes(), &apiData); err != nil {
		t.Fatal(err)
	}
	if apiData.Page != 99 || apiData.TotalPages != 3 || apiData.Total != 125 || len(apiData.Posts) != 0 {
		t.Fatalf("unexpected out-of-range API payload: %+v", apiData)
	}

	// 3. 帖子内按 UID 精确搜索（含主楼、回复与楼中楼）并跨页保留搜索条件。
	uidSearch1 := request(t, router, "GET", "/admin/threads/1001?search_by=uid&q=2001", "")
	expectStatus(t, uidSearch1, 200)
	body = uidSearch1.Body.String()
	if !strings.Contains(body, "共 60 条") || !strings.Contains(body, "第 1 / 2 页") || !strings.Contains(body, "main-2001") || !strings.Contains(body, "comment-2001") {
		t.Fatal("UID search page 1 missing main/comment or counts")
	}
	if strings.Contains(body, "reply-2002-") || strings.Contains(body, "reply-2003-") {
		t.Fatal("UID search leaked posts from other authors")
	}
	wantNext := url.Values{"search_by": {"uid"}, "q": {"2001"}, "page": {"2"}}.Encode()
	if !strings.Contains(body, `href="?`+strings.ReplaceAll(wantNext, "&", "&amp;")+`"`) || !strings.Contains(body, `name="search_by" value="uid"`) || !strings.Contains(body, `name="q" value="2001"`) || !strings.Contains(body, `href="/admin/threads/1001">重置</a>`) {
		t.Fatal("UID search pagination/jump/reset controls did not preserve search params")
	}
	uidSearchAPI2 := send(t, router, "GET", "/api/v1/threads/1001/posts?search_by=uid&q=2001&page=2", cfg.APIToken, nil)
	expectStatus(t, uidSearchAPI2, 200)
	if err := json.Unmarshal(uidSearchAPI2.Body.Bytes(), &apiData); err != nil {
		t.Fatal(err)
	}
	if apiData.Total != 60 || apiData.TotalPages != 2 || len(apiData.Posts) != 10 || apiData.SearchBy != "uid" || apiData.SearchQuery != "2001" {
		t.Fatalf("unexpected UID search API page 2: %+v", apiData)
	}
	// 搜索生效且有匹配结果时请求越界页，不能误报“没有找到匹配的帖子”。
	uidSearchOut := request(t, router, "GET", "/admin/threads/1001?search_by=uid&q=2001&page=99", "")
	expectStatus(t, uidSearchOut, 200)
	body = uidSearchOut.Body.String()
	if !strings.Contains(body, "共 60 条") || !strings.Contains(body, "第 99 / 2 页") || !strings.Contains(body, "当前页没有内容") || strings.Contains(body, "没有找到匹配的帖子") {
		t.Fatal("out-of-range page during active search showed contradictory empty state")
	}

	// 4. 帖子内按昵称精确搜索：不误命中子串 "老王头"，裁剪首尾空白，且正确 URL 编码特殊字符昵称。
	authorExact := send(t, router, "GET", "/api/v1/threads/1001/posts?"+url.Values{"search_by": {"author"}, "q": {" 老王 "}}.Encode(), cfg.APIToken, nil)
	expectStatus(t, authorExact, 200)
	if err := json.Unmarshal(authorExact.Body.Bytes(), &apiData); err != nil {
		t.Fatal(err)
	}
	if apiData.Total != 60 || apiData.TotalPages != 2 || apiData.SearchBy != "author" || apiData.SearchQuery != "老王" {
		t.Fatalf("exact author search matched wrong count (must exclude 老王头): %+v", apiData)
	}
	specialAuthor := request(t, router, "GET", "/admin/threads/1001?"+url.Values{"search_by": {"author"}, "q": {"A&B 空格"}}.Encode(), "")
	expectStatus(t, specialAuthor, 200)
	body = specialAuthor.Body.String()
	wantSpecialNext := url.Values{"search_by": {"author"}, "q": {"A&B 空格"}, "page": {"2"}}.Encode()
	if !strings.Contains(body, "共 55 条") || !strings.Contains(body, "第 1 / 2 页") || !strings.Contains(html.UnescapeString(body), `href="?`+wantSpecialNext+`"`) {
		t.Fatalf("special-char author search did not encode pagination query properly; want=%q", wantSpecialNext)
	}
	specialAuthorPage2 := request(t, router, "GET", "/admin/threads/1001?"+wantSpecialNext, "")
	expectStatus(t, specialAuthorPage2, 200)
	if !strings.Contains(specialAuthorPage2.Body.String(), "第 2 / 2 页") || !strings.Contains(specialAuthorPage2.Body.String(), "reply-2003-54") {
		t.Fatal("following encoded special-char author pagination link failed")
	}

	// 5. 空搜索词回退全帖，无匹配结果显示独立空状态，非法搜索参数返回 400。
	blankSearch := send(t, router, "GET", "/api/v1/threads/1001/posts?search_by=author&q=%20%20", cfg.APIToken, nil)
	expectStatus(t, blankSearch, 200)
	var blankData service.SavedContent
	if err := json.Unmarshal(blankSearch.Body.Bytes(), &blankData); err != nil {
		t.Fatal(err)
	}
	if blankData.Total != 125 || blankData.TotalPages != 3 || blankData.SearchBy != "" || blankData.SearchQuery != "" {
		t.Fatalf("blank query should not filter: %+v", blankData)
	}
	emptySearch := request(t, router, "GET", "/admin/threads/1001?"+url.Values{"search_by": {"author"}, "q": {"不存在昵称"}}.Encode(), "")
	expectStatus(t, emptySearch, 200)
	if !strings.Contains(emptySearch.Body.String(), "没有找到匹配的帖子") || !strings.Contains(emptySearch.Body.String(), "查看全部帖子") {
		t.Fatal("empty author search did not show dedicated empty state")
	}
	for _, bad := range []string{
		"/api/v1/threads/1001/posts?search_by=uid&q=abc",
		"/api/v1/threads/1001/posts?search_by=uid&q=0",
		"/api/v1/threads/1001/posts?search_by=uid&q=-1",
		"/api/v1/threads/1001/posts?search_by=unknown&q=2001",
		"/api/v1/threads/1001/posts?q=2001",
		"/admin/threads/1001?search_by=uid&q=abc",
	} {
		if strings.HasPrefix(bad, "/api/") {
			expectStatus(t, send(t, router, "GET", bad, cfg.APIToken, nil), 400)
		} else {
			expectStatus(t, request(t, router, "GET", bad, ""), 400)
		}
	}

	// 6. 用户内容页支持分页跳转与末页，但不展示搜索框，且拒绝作者搜索参数（返回 400）。
	userPage := request(t, router, "GET", "/admin/users/2001", "")
	expectStatus(t, userPage, 200)
	body = userPage.Body.String()
	if !strings.Contains(body, "第 1 / 2 页") || !strings.Contains(body, `href="?page=2">末页（2）</a>`) || !strings.Contains(body, `class="pagination-jump"`) {
		t.Fatal("user content page missing total pages, last page, or jump form")
	}
	if strings.Contains(body, `class="post-search"`) {
		t.Fatal("user content page must not render thread author search form")
	}
	userAPI := send(t, router, "GET", "/api/v1/users/2001/posts?page=2", cfg.APIToken, nil)
	expectStatus(t, userAPI, 200)
	var userData service.SavedContent
	if err := json.Unmarshal(userAPI.Body.Bytes(), &userData); err != nil {
		t.Fatal(err)
	}
	if userData.Total != 60 || userData.TotalPages != 2 || len(userData.Posts) != 10 {
		t.Fatalf("unexpected user API page 2: %+v", userData)
	}
	expectStatus(t, request(t, router, "GET", "/admin/users/2001?search_by=uid&q=2001", ""), 400)
	expectStatus(t, request(t, router, "GET", "/admin/users/2001?search_by=", ""), 400)
	expectStatus(t, request(t, router, "GET", "/admin/users/2001?q=2001", ""), 400)
	expectStatus(t, send(t, router, "GET", "/api/v1/users/2001/posts?search_by=author&q=%E8%80%81%E7%8E%8B", cfg.APIToken, nil), 400)
	expectStatus(t, send(t, router, "GET", "/api/v1/users/2001/posts?q=%20", cfg.APIToken, nil), 400)
}

func TestLegacyResourceMigration(t *testing.T) {
	cfg := testConfig(t)
	router, store, _ := openAppWithTransport(t, cfg, io.Discard, exportNoNetwork{t})
	ctx := context.Background()
	now := time.Now().UTC()

	shaHex := func(data []byte) string {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}

	singleData := []byte("single-legacy-image")
	singleHash := shaHex(singleData)
	singleFlat := singleHash + ".png"
	singleSharded := singleHash[:2] + "/" + singleFlat

	sharedData := []byte("shared-legacy-image")
	sharedHash := shaHex(sharedData)
	sharedFlat := sharedHash + ".jpg"
	sharedSharded := sharedHash[:2] + "/" + sharedFlat

	customData := []byte("custom-flat-name-image")
	customHash := shaHex(customData)
	customFlat := "legacy-photo.PNG"
	customSharded := customHash[:2] + "/" + customHash + ".png"

	dupData := []byte("duplicate-already-sharded")
	dupHash := shaHex(dupData)
	dupFlat := dupHash + ".webp"
	dupSharded := dupHash[:2] + "/" + dupFlat

	resumedData := []byte("resumed-sharded-file")
	resumedHash := shaHex(resumedData)
	resumedFlat := resumedHash + ".gif"
	resumedSharded := resumedHash[:2] + "/" + resumedFlat

	missingHash := strings.Repeat("e", 64)
	missingFlat := missingHash + ".png"

	conflictHash := strings.Repeat("f", 64)
	conflictFlat := conflictHash + ".png"
	conflictSharded := conflictHash[:2] + "/" + conflictFlat

	// Prepare disk files.
	writeAsset := func(rel string, data []byte) {
		t.Helper()
		full := filepath.Join(cfg.AssetsPath, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeAsset(singleFlat, singleData)
	writeAsset(sharedFlat, sharedData)
	writeAsset(customFlat, customData)
	writeAsset(dupFlat, dupData)
	writeAsset(dupSharded, dupData)
	writeAsset(resumedSharded, resumedData)
	writeAsset(conflictFlat, []byte("legacy-conflict-source"))
	writeAsset(conflictSharded, []byte("existing-different-target"))
	writeAsset("untracked-orphan.bin", []byte("orphan"))

	singleURL := "https://img.nga.cn/single.png"
	sharedURL1 := "https://img.nga.cn/shared-1.jpg"
	sharedURL2 := "https://img.nga.cn/shared-2.jpg"
	customURL := "https://img.nga.cn/custom.png"
	dupURL := "https://img.nga.cn/dup.webp"
	resumedURL := "https://img.nga.cn/resumed.gif"
	missingURL := "https://img.nga.cn/missing.png"
	conflictURL := "https://img.nga.cn/conflict.png"

	post := repository.Post{
		TID: 3001, Key: "main", PID: 0, Kind: "main", Floor: 0, AuthorUID: 4001, Author: "tester", Subject: "Legacy Migration",
		Body: fmt.Sprintf("[img]%s[/img] [img]%s[/img] [img]%s[/img] [img]%s[/img] [img]%s[/img] [img]%s[/img] [img]%s[/img]",
			singleURL, sharedURL1, sharedURL2, customURL, dupURL, resumedURL, missingURL),
		Resources:   []string{singleURL, sharedURL1, sharedURL2, customURL, dupURL, resumedURL, missingURL},
		PublishedAt: &now,
	}
	if _, err := store.InsertPosts(ctx, []repository.Post{post}); err != nil {
		t.Fatal(err)
	}
	for _, res := range []repository.Resource{
		{URL: singleURL, Path: singleFlat, MIME: "image/png", Size: int64(len(singleData))},
		{URL: sharedURL1, Path: sharedFlat, MIME: "image/jpeg", Size: int64(len(sharedData))},
		{URL: sharedURL2, Path: sharedFlat, MIME: "image/jpeg", Size: int64(len(sharedData))},
		{URL: customURL, Path: customFlat, MIME: "image/png", Size: int64(len(customData))},
		{URL: dupURL, Path: dupFlat, MIME: "image/webp", Size: int64(len(dupData))},
		{URL: resumedURL, Path: resumedFlat, MIME: "image/gif", Size: int64(len(resumedData))},
		{URL: missingURL, Path: missingFlat, MIME: "image/png", Size: 10},
		{URL: conflictURL, Path: conflictFlat, MIME: "image/png", Size: 22},
	} {
		item := res
		if err := store.SaveResource(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}

	// Scan reports 7 migratable records (single, shared x2, custom, dup, resumed, conflict); missingFlat is excluded.
	apiScanResp := send(t, router, "GET", "/api/v1/resources", cfg.APIToken, nil)
	expectStatus(t, apiScanResp, 200)
	var scanData struct {
		LegacyFlatCount int64 `json:"legacy_flat_count"`
		Missing         []any `json:"missing"`
	}
	if err := json.Unmarshal(apiScanResp.Body.Bytes(), &scanData); err != nil {
		t.Fatal(err)
	}
	if scanData.LegacyFlatCount != 7 {
		t.Fatalf("legacy_flat_count = %d, want 7", scanData.LegacyFlatCount)
	}

	pageResp := request(t, router, "GET", "/admin/resources", "")
	expectStatus(t, pageResp, 200)
	pageHTML := pageResp.Body.String()
	if !strings.Contains(pageHTML, "待迁移历史扁平资源 7 项") || !strings.Contains(pageHTML, `action="/admin/resources/migrate"`) || strings.Contains(pageHTML, `disabled>按 Hash 前两位迁移历史资源`) {
		t.Fatal("admin resources page did not render active legacy migration button and count")
	}

	// API migration requires Bearer token.
	expectStatus(t, send(t, router, "POST", "/api/v1/resources/migrate", "", nil), 401)

	// Run migration via API.
	migrateResp := send(t, router, "POST", "/api/v1/resources/migrate", cfg.APIToken, nil)
	expectStatus(t, migrateResp, 200)
	var result service.ResourceMigrationResult
	if err := json.Unmarshal(migrateResp.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	// MigratedFiles: single(moved) + shared(moved) + custom(moved) + dup(duplicate removed) = 4.
	// UpdatedRecords: single + shared1 + shared2 + custom + dup + resumed = 6.
	// Skipped: missing(1) + conflict(1) = 2.
	if result.MigratedFiles != 4 || result.UpdatedRecords != 6 || result.Skipped != 2 {
		t.Fatalf("unexpected migration result: %+v, want {MigratedFiles:4 UpdatedRecords:6 Skipped:2}", result)
	}

	// Verify DB paths and disk files.
	wantDB := map[string]string{
		singleURL:   singleSharded,
		sharedURL1:  sharedSharded,
		sharedURL2:  sharedSharded,
		customURL:   customSharded,
		dupURL:      dupSharded,
		resumedURL:  resumedSharded,
		missingURL:  missingFlat,
		conflictURL: conflictFlat,
	}
	for u, wantPath := range wantDB {
		got, err := store.Resource(ctx, u)
		if err != nil || got.Path != wantPath {
			t.Fatalf("resource %s path = %q, err=%v; want %q", u, got.Path, err, wantPath)
		}
	}
	for _, removedFlat := range []string{singleFlat, sharedFlat, customFlat, dupFlat} {
		if _, err := os.Stat(filepath.Join(cfg.AssetsPath, removedFlat)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("migrated flat file still exists: %s (err=%v)", removedFlat, err)
		}
	}
	// Conflict target must not be overwritten, conflict source and untracked orphan must remain intact.
	if got, err := os.ReadFile(filepath.Join(cfg.AssetsPath, filepath.FromSlash(conflictSharded))); err != nil || string(got) != "existing-different-target" {
		t.Fatalf("conflict target was altered: %q, err=%v", string(got), err)
	}
	if got, err := os.ReadFile(filepath.Join(cfg.AssetsPath, conflictFlat)); err != nil || string(got) != "legacy-conflict-source" {
		t.Fatalf("conflict source was altered: %q, err=%v", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(cfg.AssetsPath, "untracked-orphan.bin")); err != nil {
		t.Fatalf("untracked orphan file was unexpectedly moved or deleted: %v", err)
	}

	// Verify migrated assets are served via HTTP and packaged cleanly in ZIP export.
	for _, sharded := range []string{singleSharded, sharedSharded, customSharded, dupSharded, resumedSharded} {
		expectStatus(t, request(t, router, "GET", "/admin/assets/"+sharded, ""), 200)
		expectStatus(t, send(t, router, "GET", "/api/v1/assets/"+sharded, cfg.APIToken, nil), 200)
	}
	zipResp := send(t, router, "GET", "/api/v1/exports/threads/3001?format=zip", cfg.APIToken, nil)
	expectStatus(t, zipResp, 200)
	archive, err := zip.NewReader(bytes.NewReader(zipResp.Body.Bytes()), int64(zipResp.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]bool{}
	var mdBody string
	for _, entry := range archive.File {
		entries[entry.Name] = true
		if entry.Name == "content.md" {
			rc, _ := entry.Open()
			raw, _ := io.ReadAll(rc)
			_ = rc.Close()
			mdBody = string(raw)
		} else if strings.HasPrefix(entry.Name, "assets/") {
			rel := strings.TrimPrefix(entry.Name, "assets/")
			parts := strings.Split(rel, "/")
			if len(parts) != 2 || len(parts[0]) != 2 {
				t.Fatalf("ZIP asset entry is not sharded: %s", entry.Name)
			}
		}
	}
	for _, sharded := range []string{singleSharded, sharedSharded, customSharded, dupSharded, resumedSharded} {
		if !entries["assets/"+sharded] || !strings.Contains(mdBody, "assets/"+sharded) {
			t.Fatalf("ZIP missing migrated asset or Markdown link for %s", sharded)
		}
	}

	// Resolve conflict by aligning target content and trigger migration via admin HTML form.
	writeAsset(conflictSharded, []byte("legacy-conflict-source"))
	formResp := send(t, router, "POST", "/admin/resources/migrate", "", url.Values{})
	expectStatus(t, formResp, 303)
	if loc := formResp.Header().Get("Location"); loc != "/admin/resources" {
		t.Fatalf("admin migrate redirect = %q, want /admin/resources", loc)
	}
	gotConflict, err := store.Resource(ctx, conflictURL)
	if err != nil || gotConflict.Path != conflictSharded {
		t.Fatalf("conflict resource was not migrated after resolving target: %+v, err=%v", gotConflict, err)
	}

	// After all migratable flat records are done, legacy_flat_count is 0, button is disabled, and API is idempotent.
	apiScanResp = send(t, router, "GET", "/api/v1/resources", cfg.APIToken, nil)
	expectStatus(t, apiScanResp, 200)
	if err := json.Unmarshal(apiScanResp.Body.Bytes(), &scanData); err != nil {
		t.Fatal(err)
	}
	if scanData.LegacyFlatCount != 0 {
		t.Fatalf("legacy_flat_count after migration = %d, want 0", scanData.LegacyFlatCount)
	}
	pageResp = request(t, router, "GET", "/admin/resources", "")
	expectStatus(t, pageResp, 200)
	if !strings.Contains(pageResp.Body.String(), "disabled>按 Hash 前两位迁移历史资源") {
		t.Fatal("admin migration button should be disabled when legacy_flat_count is 0")
	}
	idemResp := send(t, router, "POST", "/api/v1/resources/migrate", cfg.APIToken, nil)
	expectStatus(t, idemResp, 200)
	var idemResult service.ResourceMigrationResult
	if err := json.Unmarshal(idemResp.Body.Bytes(), &idemResult); err != nil {
		t.Fatal(err)
	}
	if idemResult.MigratedFiles != 0 || idemResult.UpdatedRecords != 0 || idemResult.Skipped != 1 {
		// Only missingFlat remains in DB as flat path and is skipped.
		t.Fatalf("unexpected idempotent migration result: %+v", idemResult)
	}
}
