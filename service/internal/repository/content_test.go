package repository

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

func TestResourceStatePersists(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "resources.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	items := []Resource{
		{URL: "https://img.nga.cn/missing.png", HTTPStatus: 404, Error: "not found"},
		{URL: "https://img.nga.cn/ignored.png", Ignored: true},
	}
	for i := range items {
		if err = store.SaveResource(ctx, &items[i]); err != nil {
			t.Fatal(err)
		}
	}
	if err = store.Close(ctx); err != nil {
		t.Fatal(err)
	}
	store, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(ctx)
	missing, err := store.Resource(ctx, items[0].URL)
	if err != nil || missing.HTTPStatus != 404 || missing.Ignored {
		t.Fatalf("404 state did not persist: %+v %v", missing, err)
	}
	ignored, err := store.Resource(ctx, items[1].URL)
	if err != nil || !ignored.Ignored || ignored.HTTPStatus != 0 {
		t.Fatalf("ignored state did not persist: %+v %v", ignored, err)
	}
}

func TestPostsAuthorIndexesAndQueryPlan(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "posts-indexes.db")
	store, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	posts := []Post{
		{TID: 1001, Key: "main", Kind: "main", Floor: 0, AuthorUID: 2001, Author: "老王", Body: "main"},
		{TID: 1001, Key: "pid:4001", PID: 4001, Kind: "reply", Floor: 1, AuthorUID: 2002, Author: "老王头", Body: "reply"},
		{TID: 1001, Key: "pid:4002", PID: 4002, Kind: "comment", ParentFloor: 1, AuthorUID: 2001, Author: "老王", Body: "comment"},
		{TID: 1002, Key: "pid:5001", PID: 5001, Kind: "reply", Floor: 1, AuthorUID: 2001, Author: "老王", Body: "other thread"},
	}
	if _, err = store.InsertPosts(ctx, posts); err != nil {
		t.Fatal(err)
	}

	assertIndexes := func(s *Store) {
		t.Helper()
		for _, want := range []struct {
			name    string
			columns string
		}{
			{name: "idx_posts_tid_author", columns: "`tid`,`author_uid`"},
			{name: "idx_posts_tid_author_name", columns: "`tid`,`author`"},
		} {
			var ddl string
			err := s.db.WithContext(ctx).Raw("SELECT COALESCE(sql, '') FROM sqlite_master WHERE type = 'index' AND tbl_name = 'posts' AND name = ?", want.name).Scan(&ddl).Error
			if err != nil || !strings.Contains(strings.ReplaceAll(ddl, " ", ""), want.columns) {
				t.Fatalf("index %s missing or wrong columns: ddl=%q err=%v", want.name, ddl, err)
			}
		}
		for _, tc := range []struct {
			query string
			args  []any
			index string
		}{
			{query: "EXPLAIN QUERY PLAN SELECT id FROM posts WHERE tid = ? AND author_uid = ?", args: []any{1001, 2001}, index: "idx_posts_tid_author"},
			{query: "EXPLAIN QUERY PLAN SELECT id FROM posts WHERE tid = ? AND author = ?", args: []any{1001, "老王"}, index: "idx_posts_tid_author_name"},
		} {
			rows, err := s.db.WithContext(ctx).Raw(tc.query, tc.args...).Rows()
			if err != nil {
				t.Fatal(err)
			}
			var details []string
			for rows.Next() {
				var id, parent, notused int
				var detail string
				if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
					rows.Close()
					t.Fatal(err)
				}
				details = append(details, detail)
			}
			rows.Close()
			plan := strings.Join(details, "; ")
			if !strings.Contains(plan, tc.index) {
				t.Fatalf("query plan did not use %s: %s", tc.index, plan)
			}
		}
	}
	assertIndexes(store)

	// 验证精确昵称筛选不误命中子串，也不跨主题。
	total, maxID, err := store.ContentStats(ctx, ContentFilter{TID: 1001, AuthorName: "老王"})
	if err != nil || total != 2 {
		t.Fatalf("exact author name count = %d, %v; want 2", total, err)
	}
	matched, err := store.ContentBatch(ctx, ContentFilter{TID: 1001, AuthorName: "老王"}, 0, 50, maxID)
	if err != nil || len(matched) != 2 {
		t.Fatalf("exact author name rows = %d, %v; want 2", len(matched), err)
	}
	for _, p := range matched {
		if p.TID != 1001 || p.Author != "老王" {
			t.Fatalf("unexpected row matched exact author filter: %+v", p)
		}
	}

	// 模拟升级旧库（缺失两个联合索引），重新打开后应自动补齐。
	if err = store.Close(ctx); err != nil {
		t.Fatal(err)
	}
	rawDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{"DROP INDEX idx_posts_tid_author", "DROP INDEX idx_posts_tid_author_name"} {
		if _, err = rawDB.Exec(stmt); err != nil {
			rawDB.Close()
			t.Fatal(stmt, err)
		}
	}
	if err = rawDB.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close(ctx)
	assertIndexes(upgraded)
}
