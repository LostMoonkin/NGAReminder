package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ngareminder/service/internal/infrastructure"
	"ngareminder/service/internal/repository"
	"ngareminder/service/internal/service"
)

type noticeFixture struct {
	nga                          *ngaFixture
	mu                           sync.Mutex
	barkFail                     bool
	barkCalls, feishuCalls       int
	message                      string
	imageUploadOK                bool
	imageDownloads, imageUploads int
	resourceDownloads            map[string]int
}

func noticeResponse(body string) *http.Response {
	response := fixtureResponse(body)
	response.Header.Set("Content-Type", "application/json")
	return response
}

func (f *noticeFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "bbs.nga.cn" {
		return f.nga.RoundTrip(r)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Host == "bark.example.invalid":
		f.barkCalls++
		body, _ := io.ReadAll(r.Body)
		f.message = string(body)
		if f.barkFail {
			return noticeResponse(`{"code":500}`), nil
		}
		return noticeResponse(`{"code":200}`), nil
	case strings.Contains(r.URL.Path, "tenant_access_token"):
		return noticeResponse(`{"code":0,"tenant_access_token":"fixture-tenant-secret","expire":7200}`), nil
	case strings.HasSuffix(r.URL.Path, "/images"):
		f.imageUploads++
		if f.imageUploadOK {
			return noticeResponse(`{"code":0,"data":{"image_key":"fixture-image-key"}}`), nil
		}
		return noticeResponse(`{"code":123}`), nil
	case strings.HasSuffix(r.URL.Path, "/messages"):
		f.feishuCalls++
		body, _ := io.ReadAll(r.Body)
		f.message = string(body)
		return noticeResponse(`{"code":0,"data":{"message_id":"fixture"}}`), nil
	case r.URL.Host == "img.nga.cn":
		f.imageDownloads++
		if f.resourceDownloads == nil {
			f.resourceDownloads = map[string]int{}
		}
		f.resourceDownloads[r.URL.String()]++
		if r.URL.Path == "/image.png" {
			var data bytes.Buffer
			_ = png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1)))
			response := noticeResponse(data.String())
			response.Header.Set("Content-Type", "image/png")
			return response, nil
		}
		response := noticeResponse("not found")
		response.StatusCode = http.StatusNotFound
		return response, nil
	}
	return nil, fmt.Errorf("unexpected notification fixture endpoint")
}
func TestNotificationsMatchingDeliveryAndRestart(t *testing.T) {
	cfg := testConfig(t)
	cfg.BackgroundEnabled = true
	var logs bytes.Buffer
	f := &noticeFixture{nga: fixtureNGA(t)}
	router, store, m := openAppWithTransport(t, cfg, &logs, f)
	ctx := context.Background()
	expectStatus(t, send(t, router, "PUT", "/api/v1/nga-account", cfg.APIToken, service.AccountInput{PassportUID: "2001", PassportCID: "fixture-valid-secret"}), 200)
	response := send(t, router, "POST", "/api/v1/channels", cfg.APIToken, service.ChannelInput{Name: "Bark", Kind: "bark", Enabled: true, ChannelTarget: infrastructure.ChannelTarget{ServerURL: "https://bark.example.invalid", DeviceKey: "fixture-device-secret"}})
	expectStatus(t, response, 201)
	bark := payload[repository.Channel](t, response)
	expectStatus(t, send(t, router, "POST", "/api/v1/feishu-app", cfg.APIToken, infrastructure.AppCredentials{AppID: "cli_fixture", AppSecret: "fixture-app-secret"}), 200)
	response = send(t, router, "POST", "/api/v1/channels", cfg.APIToken, service.ChannelInput{Name: "Feishu", Kind: "feishu", Enabled: true, ChannelTarget: infrastructure.ChannelTarget{ReceiveID: "fixture-recipient-secret", ReceiveIDType: "chat_id"}})
	expectStatus(t, response, 201)
	feishu := payload[repository.Channel](t, response)
	response = send(t, router, "POST", "/api/v1/watches", cfg.APIToken, service.WatchInput{TID: 1001, InitMode: "full", ChannelIDs: []int64{bark.ID, feishu.ID}, AuthorUIDs: []int64{2005}})
	expectStatus(t, response, 201)
	watch := payload[repository.Watch](t, response)
	if run := runWatch(t, router, cfg.APIToken, watch.ID); run.Status != "success" {
		t.Fatal(run)
	}
	events, err := store.Inbox(ctx, 1)
	if err != nil || len(events) != 0 {
		t.Fatal("baseline produced events", events, err)
	}
	f.nga.mu.Lock()
	f.nga.newPosts = true
	f.nga.mu.Unlock()
	if run := runWatch(t, router, cfg.APIToken, watch.ID); run.Status != "success" {
		t.Fatal(run)
	}
	events, err = store.Inbox(ctx, 1)
	if err != nil || len(events) != 2 {
		t.Fatal("matching increment did not produce events", events, err)
	}
	for _, event := range events {
		if len(event.Deliveries) != 2 || event.Post.AuthorUID != 2005 {
			t.Fatal("incorrect matching", event)
		}
	}
	uidWatch := repository.Watch{Kind: "uid", UID: 2005, State: "ready", InitMode: "from_now", ChannelIDs: []int64{bark.ID, feishu.ID}}
	if err = store.SaveWatch(ctx, &uidWatch); err != nil {
		t.Fatal(err)
	}
	if err = store.Transaction(ctx, func(ctx context.Context, tx *repository.Store) error {
		return m.Notifications().Record(ctx, tx, uidWatch, []repository.Post{events[0].Post}, false)
	}); err != nil {
		t.Fatal(err)
	}
	merged, err := store.Event(ctx, events[0].ID)
	if err != nil || len(merged.Sources) != 2 || len(merged.Deliveries) != 2 {
		t.Fatal("cross-watch deduplication failed", merged, err)
	}
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/api/v1/channels/%d/delete", bark.ID), cfg.APIToken, nil), 400)
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/api/v1/channels/%d/disable", bark.ID), cfg.APIToken, nil), 200)
	now := time.Now().Add(time.Hour)
	if err = m.Notifications().Deliver(ctx, now); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	bc, fc := f.barkCalls, f.feishuCalls
	f.barkFail = true
	f.mu.Unlock()
	if bc != 0 || fc != 1 {
		t.Fatal("disabled channel retried or Feishu failed", bc, fc)
	}
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/api/v1/channels/%d/enable", bark.ID), cfg.APIToken, nil), 200)
	for i := 0; i < 12; i++ {
		if err = m.Notifications().Deliver(ctx, now.Add(time.Duration(i)*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	merged, _ = store.Event(ctx, events[0].ID)
	failedID := int64(0)
	for _, d := range merged.Deliveries {
		if d.ChannelID == bark.ID {
			if d.Status != "failed" || d.Attempts != 5 || d.Error == "" {
				t.Fatal("retry limit not enforced", d)
			}
			failedID = d.ID
		}
	}
	if failedID == 0 {
		t.Fatal("missing failed delivery")
	}
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/api/v1/deliveries/%d/retry", failedID), cfg.APIToken, nil), 200)
	f.mu.Lock()
	f.barkFail = false
	f.mu.Unlock()
	if err = m.Notifications().Deliver(ctx, now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	delivered, _ := store.Delivery(ctx, failedID)
	if delivered.Status != "sent" {
		t.Fatal(delivered)
	}
	// 白名单外新增内容仍保存；关闭渠道后匹配内容不为该渠道新增投递。
	blocked := repository.Post{TID: 1001, PID: 6000, Key: "pid:6000", Kind: "reply", AuthorUID: 3000, Body: "unmatched"}
	if err = store.Transaction(ctx, func(ctx context.Context, tx *repository.Store) error {
		if _, e := tx.InsertPosts(ctx, []repository.Post{blocked}); e != nil {
			return e
		}
		return m.Notifications().Record(ctx, tx, watch, []repository.Post{blocked}, false)
	}); err != nil {
		t.Fatal(err)
	}
	unchanged, _ := store.Inbox(ctx, 1)
	if len(unchanged) != 2 {
		t.Fatal("author whitelist admitted unmatched content")
	}
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/api/v1/channels/%d/disable", bark.ID), cfg.APIToken, nil), 200)
	blocked.PID, blocked.Key, blocked.AuthorUID = 6001, "pid:6001", 2005
	if err = store.Transaction(ctx, func(ctx context.Context, tx *repository.Store) error {
		if _, e := tx.InsertPosts(ctx, []repository.Post{blocked}); e != nil {
			return e
		}
		return m.Notifications().Record(ctx, tx, watch, []repository.Post{blocked}, false)
	}); err != nil {
		t.Fatal(err)
	}
	latest, _ := store.Inbox(ctx, 1)
	if len(latest) != 3 || len(latest[0].Deliveries) != 1 || latest[0].Deliveries[0].ChannelID != feishu.ID {
		t.Fatal("disabled channel received a new delivery")
	}
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/api/v1/inbox/%d/read", events[0].ID), cfg.APIToken, nil), 200)
	expectStatus(t, send(t, router, "POST", "/api/v1/feishu-app", cfg.APIToken, infrastructure.AppCredentials{AppID: "cli_fixture_updated"}), 200)
	appCredentials, err := m.Notifications().AppCredentials(ctx)
	if err != nil || appCredentials.AppID != "cli_fixture_updated" || appCredentials.AppSecret != "fixture-app-secret" {
		t.Fatal("application update did not preserve the existing secret", err)
	}
	page := request(t, router, "GET", "/admin/notifications", "")
	expectStatus(t, page, 200)
	response = request(t, router, "GET", "/api/v1/notifications", cfg.APIToken)
	expectStatus(t, response, 200)
	if app := payload[service.NotificationOverview](t, response).App; !app.Configured || app.AppID != "cli_fixture_updated" {
		t.Fatal("configured application ID is missing from the overview")
	}
	m.Close()
	for _, secret := range []string{"fixture-device-secret", "fixture-app-secret", "fixture-recipient-secret", "fixture-tenant-secret"} {
		if bytes.Contains(logs.Bytes(), []byte(secret)) || strings.Contains(response.Body.String(), secret) || strings.Contains(page.Body.String(), secret) {
			t.Fatal("notification secret leaked", secret)
		}
	}
	if err = store.Close(ctx); err != nil {
		t.Fatal(err)
	}
	reopenedRouter, reopened, _ := openAppWithTransport(t, cfg, io.Discard, f)
	response = request(t, reopenedRouter, "GET", "/api/v1/notifications", cfg.APIToken)
	expectStatus(t, response, 200)
	if app := payload[service.NotificationOverview](t, response).App; !app.Configured || app.AppID != "cli_fixture_updated" {
		t.Fatal("application ID lost on restart")
	}
	restored, err := reopened.Event(ctx, events[0].ID)
	if err != nil || !restored.Read {
		t.Fatal("read state lost on restart", err)
	}
	delivered, _ = reopened.Delivery(ctx, failedID)
	if delivered.Status != "sent" {
		t.Fatal("delivery result lost on restart")
	}
}
func TestFeishuImageFailureKeepsText(t *testing.T) {
	f := &noticeFixture{}
	n := infrastructure.NewNotifier(f)
	defer n.Close()
	err := n.Send(context.Background(), "feishu", infrastructure.ChannelTarget{ReceiveID: "fixture", ReceiveIDType: "chat_id"}, infrastructure.AppCredentials{AppID: "cli_image_fixture", AppSecret: "fixture"}, infrastructure.Notice{Title: "Fixture", Text: "Readable text[img]https://img.nga.cn/image.png[/img][img]https://img.nga.cn/invalid.png[/img]", URL: "https://bbs.nga.cn/read.php?tid=1&pid=2"}, "image-test")
	if err != nil {
		t.Fatal(err)
	}
	if f.feishuCalls != 1 || !strings.Contains(f.message, "Readable text") || !strings.Contains(f.message, "pid=2") {
		t.Fatal("image failure prevented text or reply link delivery", f.message)
	}
	card := decodeFeishuCard(t, f.message)
	if len(card.Elements) != 3 || card.Elements[0].Text.Content != "Readable text\n" || card.Elements[1].Text.Content != "[图片 1](https://img.nga.cn/image.png) · [图片 2](https://img.nga.cn/invalid.png)" || f.imageUploads != 1 {
		t.Fatalf("image fallback diverged from Rust: card=%+v uploads=%d", card, f.imageUploads)
	}
}

type anonymousThreadFixture struct {
	notice *noticeFixture
	mu     sync.Mutex
	posts  []map[string]any
}

func (f *anonymousThreadFixture) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "bbs.nga.cn" || r.URL.Path != "/app_api.php" {
		return f.notice.RoundTrip(r)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	body, err := json.Marshal(map[string]any{
		"code":        0,
		"msg":         "操作成功",
		"currentPage": 1,
		"totalPage":   1,
		"perPage":     20,
		"vrows":       len(f.posts),
		"fid":         100,
		"forum_name":  "测试版面",
		"tsubject":    "匿名监控测试主题",
		"tauthorid":   2001,
		"tauthor":     "楼主",
		"result":      f.posts,
	})
	if err != nil {
		return nil, err
	}
	return noticeResponse(string(body)), nil
}

func anonymousPostJSON(tid, pid, floor, uid int64, username, annoy, content string, comments ...map[string]any) map[string]any {
	author := map[string]any{"uid": uid, "username": username}
	if annoy != "" {
		author["annoy"] = annoy
	}
	post := map[string]any{
		"tid":               tid,
		"pid":               pid,
		"lou":               floor,
		"postdatetimestamp": 1797660000 + floor*10,
		"subject":           "",
		"content":           content,
		"author":            author,
	}
	if len(comments) > 0 {
		post["comments"] = comments
	}
	return post
}

func TestAnonymousNameWatchConfigurationAndMatching(t *testing.T) {
	cfg := testConfig(t)
	cfg.BackgroundEnabled = true
	notice := &noticeFixture{nga: fixtureNGA(t)}
	thread := &anonymousThreadFixture{
		notice: notice,
		posts: []map[string]any{
			anonymousPostJSON(48130763, 0, 0, 2001, "楼主", "", "主楼"),
			anonymousPostJSON(48130763, 9001, 1, -1, "壬程娄辰迟武", "#anony_82dc84efd6185ce105a0f0205b3e644a", "基线匿名回复"),
		},
	}
	router, store, m := openAppWithTransport(t, cfg, io.Discard, thread)
	ctx := context.Background()

	expectStatus(t, send(t, router, "PUT", "/api/v1/nga-account", cfg.APIToken, service.AccountInput{PassportUID: "2001", PassportCID: "fixture-valid-secret"}), 200)
	resp := send(t, router, "POST", "/api/v1/channels", cfg.APIToken, service.ChannelInput{
		Name: "Bark", Kind: "bark", Enabled: true,
		ChannelTarget: infrastructure.ChannelTarget{ServerURL: "https://bark.example.invalid", DeviceKey: "fixture-device-secret"},
	})
	expectStatus(t, resp, 201)
	bark := payload[repository.Channel](t, resp)
	expectStatus(t, send(t, router, "POST", "/api/v1/feishu-app", cfg.APIToken, infrastructure.AppCredentials{AppID: "cli_fixture", AppSecret: "fixture-app-secret"}), 200)
	resp = send(t, router, "POST", "/api/v1/channels", cfg.APIToken, service.ChannelInput{
		Name: "Feishu", Kind: "feishu", Enabled: true,
		ChannelTarget: infrastructure.ChannelTarget{ReceiveID: "fixture-recipient-secret", ReceiveIDType: "chat_id"},
	})
	expectStatus(t, resp, 201)
	feishu := payload[repository.Channel](t, resp)

	// 校验非法匿名编码、空问号项以及 UID 监控传入非空匿名白名单均返回 400。
	expectStatus(t, send(t, router, "POST", "/api/v1/watches", cfg.APIToken, service.WatchInput{
		Kind: "tid", TID: 48130763, InitMode: "full", AnonymousNames: []string{"#anony_short"},
	}), 400)
	expectStatus(t, send(t, router, "POST", "/api/v1/watches", cfg.APIToken, service.WatchInput{
		Kind: "tid", TID: 48130763, InitMode: "full", AnonymousNames: []string{"?"},
	}), 400)
	expectStatus(t, send(t, router, "POST", "/api/v1/watches", cfg.APIToken, service.WatchInput{
		Kind: "uid", UID: 2001, AnonymousNames: []string{"壬程娄辰迟武"},
	}), 400)
	uidResp := send(t, router, "POST", "/api/v1/watches", cfg.APIToken, service.WatchInput{
		Kind: "uid", UID: 2001,
	})
	expectStatus(t, uidResp, 201)
	if !strings.Contains(uidResp.Body.String(), `"anonymous_names":[]`) {
		t.Fatalf("omitted anonymous_names did not serialize as empty JSON array: %s", uidResp.Body.String())
	}
	uidWatch := payload[repository.Watch](t, uidResp)
	expectStatus(t, send(t, router, "PUT", fmt.Sprintf("/api/v1/watches/%d", uidWatch.ID), cfg.APIToken, service.WatchInput{
		Kind: "uid", UID: 2001, AnonymousNames: []string{"壬程娄辰迟武"},
	}), 400)
	uidDetailPage := request(t, router, "GET", fmt.Sprintf("/admin/watches/%d", uidWatch.ID), "")
	expectStatus(t, uidDetailPage, 200)
	if strings.Contains(uidDetailPage.Body.String(), `name="anonymous_names"`) {
		t.Fatal("UID detail form must not display anonymous_names input")
	}

	// 验证 Web 表单新建 TID 监控（含英文逗号、中文逗号、空格与项间换行分隔）及回显。
	createForm := url.Values{
		"kind":                  {"tid"},
		"tid":                   {"48130763"},
		"init_mode":             {"full"},
		"label":                 {"表单新建"},
		"notifications_present": {"1"},
		"channel_ids":           {fmt.Sprint(bark.ID), fmt.Sprint(feishu.ID)},
		"author_uids":           {""},
		"anonymous_names":       {"壬程娄辰迟武?, #anony_82dc84efd6185ce105a0f0205b3e644a，\n己梅韩辛沙沙？ 子和麦辛邵成"},
	}
	createReq := httptest.NewRequest("POST", "/admin/watches", strings.NewReader(createForm.Encode()))
	createReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	createRec := httptest.NewRecorder()
	router.ServeHTTP(createRec, createReq)
	expectStatus(t, createRec, 303)
	watches, err := store.Watches(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var watch repository.Watch
	for _, item := range watches {
		if item.Kind == "tid" && item.TID == 48130763 {
			watch = item
			break
		}
	}
	if watch.ID == 0 || !slices.Equal(watch.AnonymousNames, []string{"壬程娄辰迟武", "己梅韩辛沙沙", "子和麦辛邵成"}) {
		t.Fatalf("web form create did not normalize anonymous_names: %+v", watch)
	}

	// 验证 API 规范化与去重，并校验 TID->UID 切换携带残留匿名白名单时返回 400。
	resp = send(t, router, "PUT", fmt.Sprintf("/api/v1/watches/%d", watch.ID), cfg.APIToken, service.WatchInput{
		Kind:           "tid",
		TID:            48130763,
		InitMode:       "full",
		ChannelIDs:     []int64{bark.ID, feishu.ID},
		AnonymousNames: []string{"壬程娄辰迟武?", " #anony_82dc84efd6185ce105a0f0205b3e644a ", "己梅韩辛沙沙？", "  "},
	})
	expectStatus(t, resp, 200)
	watch = payload[repository.Watch](t, resp)
	if !slices.Equal(watch.AnonymousNames, []string{"壬程娄辰迟武", "己梅韩辛沙沙"}) {
		t.Fatalf("unexpected normalized anonymous_names: %+v", watch.AnonymousNames)
	}
	expectStatus(t, send(t, router, "PUT", fmt.Sprintf("/api/v1/watches/%d", watch.ID), cfg.APIToken, map[string]any{
		"kind": "uid", "uid": 2009,
	}), 400)

	// 验证管理页渲染：TID 新建/详情页使用 textarea 展示并回显，UID 新建页不展示。
	newTIDPage := request(t, router, "GET", "/admin/watches/new?kind=tid", "")
	expectStatus(t, newTIDPage, 200)
	if !strings.Contains(newTIDPage.Body.String(), `<textarea name="anonymous_names"`) {
		t.Fatal("TID new-watch form is missing anonymous_names textarea")
	}
	newUIDPage := request(t, router, "GET", "/admin/watches/new?kind=uid", "")
	expectStatus(t, newUIDPage, 200)
	if strings.Contains(newUIDPage.Body.String(), `name="anonymous_names"`) {
		t.Fatal("UID new-watch form must not display anonymous_names input")
	}
	detailPage := request(t, router, "GET", fmt.Sprintf("/admin/watches/%d", watch.ID), "")
	expectStatus(t, detailPage, 200)
	if !strings.Contains(detailPage.Body.String(), `<textarea name="anonymous_names"`) || !strings.Contains(detailPage.Body.String(), `>壬程娄辰迟武,己梅韩辛沙沙</textarea>`) {
		t.Fatal("TID detail form did not echo normalized anonymous_names in textarea")
	}

	// 基线初始化保持静默，不触发匿名通知。
	if run := runWatch(t, router, cfg.APIToken, watch.ID); run.Status != "success" {
		t.Fatal(run)
	}
	if events, err := store.Inbox(ctx, 1); err != nil || len(events) != 0 {
		t.Fatalf("baseline produced events: %+v %v", events, err)
	}

	// 更新时省略 anonymous_names 保留原值且不重置基线/水位。
	resp = send(t, router, "PUT", fmt.Sprintf("/api/v1/watches/%d", watch.ID), cfg.APIToken, map[string]any{
		"kind": "tid", "tid": 48130763, "init_mode": "full", "label": "已更新备注",
	})
	expectStatus(t, resp, 200)
	watch = payload[repository.Watch](t, resp)
	if !slices.Equal(watch.AnonymousNames, []string{"壬程娄辰迟武", "己梅韩辛沙沙"}) || !watch.BaselineComplete || watch.CursorFloor != 1 {
		t.Fatalf("omitting anonymous_names altered whitelist or cursor: %+v", watch)
	}

	// Web 表单清空 anonymous_names 后生效，再重新配置为单条规范化结果，且均不重置水位。
	clearForm := url.Values{
		"kind":                  {"tid"},
		"tid":                   {"48130763"},
		"init_mode":             {"full"},
		"label":                 {"表单清空"},
		"notifications_present": {"1"},
		"channel_ids":           {fmt.Sprint(bark.ID), fmt.Sprint(feishu.ID)},
		"author_uids":           {""},
		"anonymous_names":       {""},
	}
	clearReq := httptest.NewRequest("POST", fmt.Sprintf("/admin/watches/%d", watch.ID), strings.NewReader(clearForm.Encode()))
	clearReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	clearRec := httptest.NewRecorder()
	router.ServeHTTP(clearRec, clearReq)
	expectStatus(t, clearRec, 303)
	savedWatch, err := store.Watch(ctx, watch.ID)
	if err != nil || len(savedWatch.AnonymousNames) != 0 || !savedWatch.BaselineComplete || savedWatch.CursorFloor != 1 {
		t.Fatalf("web form clear did not empty anonymous_names or reset cursor: %+v %v", savedWatch, err)
	}

	formValues := url.Values{
		"kind":                  {"tid"},
		"tid":                   {"48130763"},
		"init_mode":             {"full"},
		"label":                 {"表单更新"},
		"notifications_present": {"1"},
		"channel_ids":           {fmt.Sprint(bark.ID), fmt.Sprint(feishu.ID)},
		"author_uids":           {""},
		"anonymous_names":       {"壬程娄辰迟武?,#anony_82dc84efd6185ce105a0f0205b3e644a\n 壬程娄辰迟武？"},
	}
	formReq := httptest.NewRequest("POST", fmt.Sprintf("/admin/watches/%d", watch.ID), strings.NewReader(formValues.Encode()))
	formReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	formRec := httptest.NewRecorder()
	router.ServeHTTP(formRec, formReq)
	expectStatus(t, formRec, 303)
	savedWatch, err = store.Watch(ctx, watch.ID)
	if err != nil || !slices.Equal(savedWatch.AnonymousNames, []string{"壬程娄辰迟武"}) || !savedWatch.BaselineComplete || savedWatch.CursorFloor != 1 {
		t.Fatalf("web form update did not normalize anonymous_names or reset cursor: %+v %v", savedWatch, err)
	}

	// 场景 1：仅配置 anonymous_names=["壬程娄辰迟武"]。
	// 增量包含：命中匿名回复(2楼)、命中匿名楼中楼(原始 #anony_ 作者)、未命中匿名回复(3楼)、同名实名用户(4楼)、缺失5楼形成缺口、同一匿名用户再次回复(6楼)。
	thread.mu.Lock()
	thread.posts = append(thread.posts,
		anonymousPostJSON(48130763, 9002, 2, -1, "壬程娄辰迟武", "#anony_82dc84efd6185ce105a0f0205b3e644a", "匿名回复一",
			anonymousPostJSON(48130763, 9021, 0, -1, "#anony_82dc84efd6185ce105a0f0205b3e644a", "#anony_82dc84efd6185ce105a0f0205b3e644a", "匿名楼中楼"),
		),
		anonymousPostJSON(48130763, 9003, 3, -1, "己梅韩辛沙沙", "#anony_5921ca7ebeb0a93d5afeb4f7a84bdcb4", "其他匿名回复"),
		anonymousPostJSON(48130763, 9004, 4, 2005, "壬程娄辰迟武", "", "同名实名回复"),
		anonymousPostJSON(48130763, 9006, 6, -1, "壬程娄辰迟武", "#anony_82dc84efd6185ce105a0f0205b3e644a", "匿名回复二"),
	)
	thread.mu.Unlock()
	if run := runWatch(t, router, cfg.APIToken, watch.ID); run.Status != "success" {
		t.Fatal(run)
	}
	events, err := store.Inbox(ctx, 1)
	if err != nil || len(events) != 3 {
		t.Fatalf("expected 3 matched anonymous events (reply, comment, second reply), got %d (%v)", len(events), err)
	}
	matchedPIDs := []int64{events[0].Post.PID, events[1].Post.PID, events[2].Post.PID}
	slices.Sort(matchedPIDs)
	if !slices.Equal(matchedPIDs, []int64{9002, 9006, 9021}) {
		t.Fatalf("unexpected matched PIDs: %v", matchedPIDs)
	}
	for _, ev := range events {
		if len(ev.Deliveries) != 2 {
			t.Fatalf("expected Bark and Feishu deliveries for matched anonymous event: %+v", ev)
		}
	}
	// 验证未命中内容仍正常保存。
	if _, err = store.PostByKey(ctx, 48130763, "pid:9003"); err != nil {
		t.Fatal("unmatched anonymous post was not saved", err)
	}
	if _, err = store.PostByKey(ctx, 48130763, "pid:9004"); err != nil {
		t.Fatal("same-name real author post was not saved", err)
	}

	// 投递通知并验证 Bark 与 Feishu 均成功送达。
	deliverAt := time.Now().Add(time.Hour)
	for i := 0; i < 6; i++ {
		if err = m.Notifications().Deliver(ctx, deliverAt.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	notice.mu.Lock()
	bc, fc := notice.barkCalls, notice.feishuCalls
	notice.mu.Unlock()
	if bc != 3 || fc != 3 {
		t.Fatalf("expected 3 Bark and 3 Feishu deliveries, got bark=%d feishu=%d", bc, fc)
	}

	// 场景 2：缺口补偿恢复第 5 楼匿名发言，按当前 anonymous_names 正常触发通知。
	gaps, err := store.FloorGaps(ctx, watch.ID)
	if err != nil || len(gaps) != 1 || gaps[0].Floor != 5 {
		t.Fatalf("expected floor 5 gap, got %+v %v", gaps, err)
	}
	savedWatch, _ = store.Watch(ctx, watch.ID)
	future := time.Now().Add(24 * time.Hour)
	savedWatch.NextRunAt = &future
	if err = store.SaveWatch(ctx, &savedWatch); err != nil {
		t.Fatal(err)
	}
	thread.mu.Lock()
	thread.posts = append(thread.posts,
		anonymousPostJSON(48130763, 9005, 5, -1, "壬程娄辰迟武", "#anony_82dc84efd6185ce105a0f0205b3e644a", "缺口恢复匿名回复"),
	)
	thread.mu.Unlock()
	gapRun := tickRun(t, m, store, watch.ID, gaps[0].FirstSeen.Add(5*time.Minute))
	if gapRun.Source != "gap_recovery" || gapRun.Status != "success" || gapRun.Saved != 1 {
		t.Fatalf("unexpected gap recovery run: %+v", gapRun)
	}
	events, _ = store.Inbox(ctx, 1)
	if len(events) != 4 || events[0].Post.PID != 9005 {
		t.Fatalf("recovered anonymous floor did not match inbox: %+v", events)
	}

	// 场景 3：同时配置 author_uids=[2005] 与 anonymous_names=["壬程娄辰迟武"]（OR 并集）。
	expectStatus(t, send(t, router, "PUT", fmt.Sprintf("/api/v1/watches/%d", watch.ID), cfg.APIToken, service.WatchInput{
		Kind:           "tid",
		TID:            48130763,
		InitMode:       "full",
		AuthorUIDs:     []int64{2005},
		AnonymousNames: []string{"壬程娄辰迟武"},
	}), 200)
	thread.mu.Lock()
	thread.posts = append(thread.posts,
		anonymousPostJSON(48130763, 9007, 7, 2005, "实名关注", "", "命中 UID"),
		anonymousPostJSON(48130763, 9008, 8, -1, "壬程娄辰迟武", "#anony_82dc84efd6185ce105a0f0205b3e644a", "命中匿名"),
		anonymousPostJSON(48130763, 9009, 9, 2006, "其他实名", "", "未命中实名"),
		anonymousPostJSON(48130763, 9010, 10, -1, "子和麦辛邵成", "#anony_ae5c6b75a9b178927b017dfacde3c29e", "未命中匿名"),
	)
	thread.mu.Unlock()
	if run := runWatch(t, router, cfg.APIToken, watch.ID); run.Status != "success" {
		t.Fatal(run)
	}
	events, _ = store.Inbox(ctx, 1)
	if len(events) != 6 {
		t.Fatalf("expected 6 total events after union match, got %d", len(events))
	}
	recentPIDs := []int64{events[0].Post.PID, events[1].Post.PID}
	slices.Sort(recentPIDs)
	if !slices.Equal(recentPIDs, []int64{9007, 9008}) {
		t.Fatalf("union match selected wrong PIDs: %v", recentPIDs)
	}

	// 场景 4：通过 API 传 [] 清空 author_uids 与 anonymous_names，之后实名与匿名作者全部命中。
	resp = send(t, router, "PUT", fmt.Sprintf("/api/v1/watches/%d", watch.ID), cfg.APIToken, map[string]any{
		"kind": "tid", "tid": 48130763, "init_mode": "full",
		"author_uids": []int64{}, "anonymous_names": []string{},
	})
	expectStatus(t, resp, 200)
	cleared := payload[repository.Watch](t, resp)
	if len(cleared.AuthorUIDs) != 0 || len(cleared.AnonymousNames) != 0 {
		t.Fatalf("failed to clear whitelists: %+v", cleared)
	}
	thread.mu.Lock()
	thread.posts = append(thread.posts,
		anonymousPostJSON(48130763, 9011, 11, -1, "子和麦辛邵成", "#anony_ae5c6b75a9b178927b017dfacde3c29e", "全量匿名"),
		anonymousPostJSON(48130763, 9012, 12, 2006, "其他实名", "", "全量实名"),
	)
	thread.mu.Unlock()
	if run := runWatch(t, router, cfg.APIToken, watch.ID); run.Status != "success" {
		t.Fatal(run)
	}
	events, _ = store.Inbox(ctx, 1)
	if len(events) != 8 {
		t.Fatalf("expected 8 total events when both whitelists are empty, got %d", len(events))
	}

	// 重置基线后，重新初始化期间出现的新匿名回复保持静默。
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/api/v1/watches/%d/reset", watch.ID), cfg.APIToken, map[string]any{"init_mode": "full"}), 200)
	thread.mu.Lock()
	thread.posts = append(thread.posts,
		anonymousPostJSON(48130763, 9013, 13, -1, "壬程娄辰迟武", "#anony_82dc84efd6185ce105a0f0205b3e644a", "重置基线期间匿名回复"),
	)
	thread.mu.Unlock()
	if run := runWatch(t, router, cfg.APIToken, watch.ID); run.Status != "success" || !run.Silent {
		t.Fatalf("expected silent baseline run after reset, got %+v", run)
	}
	events, _ = store.Inbox(ctx, 1)
	if len(events) != 8 {
		t.Fatalf("reset baseline produced unexpected events: %d", len(events))
	}
}
