package handler

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"strings"
	"testing"

	"ngareminder/service/internal/repository"
)

func TestFormatBytes(t *testing.T) {
	for value, want := range map[int64]string{
		0:           "0 B",
		1023:        "1023 B",
		1024:        "1 KiB",
		1536:        "1.5 KiB",
		63751016:    "60.8 MiB",
		104857600:   "100 MiB",
		432515319:   "412.5 MiB",
		10737418240: "10 GiB",
	} {
		if got := formatBytes(value); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", value, got, want)
		}
	}
}

func TestInboxFiltersBeforePaginationAndPreservesReturnContext(t *testing.T) {
	router, store := openApp(t, testConfig(t), io.Discard)
	ctx := context.Background()
	watch := repository.Watch{ID: 1, Kind: "tid", TID: 1001, Label: "fixture watch"}
	for i := int64(1); i <= 60; i++ {
		post := repository.Post{ID: i, TID: 1001, Key: fmt.Sprintf("pid:%d", i), PID: i, Kind: "reply", Subject: fmt.Sprintf("message-%02d", i), Body: "fixture content"}
		if _, err := store.InsertPosts(ctx, []repository.Post{post}); err != nil {
			t.Fatal(err)
		}
		event, err := store.MatchEvent(ctx, i, watch)
		if err != nil {
			t.Fatal(err)
		}
		if i > 5 {
			if err = store.MarkRead(ctx, event.ID, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	// 两个待处理投递属于同一旧事件；不能重复消息，也不能被前 50 条已读消息挡住。
	for _, delivery := range []repository.Delivery{
		{EventID: 1, ChannelID: 1, Status: "pending"},
		{EventID: 1, ChannelID: 2, Status: "failed"},
		{EventID: 2, ChannelID: 1, Status: "sent"},
		{EventID: 3, ChannelID: 1, Status: "cancelled"},
	} {
		if err := store.SaveDelivery(ctx, &delivery); err != nil {
			t.Fatal(err)
		}
	}
	unread, err := store.FilteredInbox(ctx, 1, "unread")
	if err != nil || len(unread) != 5 || unread[0].ID != 5 {
		t.Fatalf("unread filter was applied after pagination: %+v, %v", unread, err)
	}
	deliveries, err := store.FilteredInbox(ctx, 1, "delivery")
	if err != nil || len(deliveries) != 1 || deliveries[0].ID != 1 {
		t.Fatalf("delivery filter duplicated or omitted the event: %+v, %v", deliveries, err)
	}
	response := request(t, router, "GET", "/admin/inbox?filter=unread&event=1", "")
	expectStatus(t, response, 200)
	if !strings.Contains(response.Body.String(), "message-01") || strings.Contains(response.Body.String(), "message-60") {
		t.Fatal("web inbox did not render the filtered messages")
	}
	expectStatus(t, request(t, router, "GET", "/admin/inbox?filter=unknown", ""), 400)
	expectStatus(t, request(t, router, "GET", "/admin/inbox?filter=delivery", ""), 200)
	response = send(t, router, "POST", "/admin/inbox/1/read", "", url.Values{
		"return_page": {"2"}, "return_filter": {"unread"}, "return_event": {"1"},
	})
	expectStatus(t, response, 303)
	if response.Header().Get("Location") != "/admin/inbox?page=2&filter=unread&event=1" {
		t.Fatal("mark-read action lost the inbox context")
	}
	response = send(t, router, "POST", "/admin/inbox/1/unread", "", url.Values{
		"return_page": {"-1"}, "return_filter": {"https://example.invalid"}, "return_event": {"-9"},
	})
	expectStatus(t, response, 303)
	if response.Header().Get("Location") != "/admin/inbox?page=1&filter=all&event=0" {
		t.Fatal("inbox return context was not restricted to a local route")
	}
}

func TestSpec25BentoAdminUIRoutesAndControls(t *testing.T) {
	cfg := testConfig(t)
	cfg.BackgroundEnabled = false
	router, store := openApp(t, cfg, io.Discard)
	ctx := context.Background()

	tidWatch := repository.Watch{
		Kind: "tid", TID: 1001, Title: "冬季硬件装机楼", Label: "硬件跟踪",
		InitMode: "full", IntervalSeconds: 180, State: "ready", BaselineComplete: true, CursorFloor: 12,
	}
	if err := store.SaveWatch(ctx, &tidWatch); err != nil {
		t.Fatal(err)
	}
	uidWatch := repository.Watch{
		Kind: "uid", UID: 2001, Title: "观测者", Label: "用户关注",
		IntervalSeconds: 300, State: "ready", Paused: true, BaselineComplete: true,
	}
	if err := store.SaveWatch(ctx, &uidWatch); err != nil {
		t.Fatal(err)
	}
	if _, err := store.InsertPosts(ctx, []repository.Post{
		{TID: 1001, Key: "main", PID: 10, Floor: 0, Kind: "main", Author: "楼主", AuthorUID: 6001, Subject: "主楼标题", Body: "主楼正文"},
		{TID: 1001, Key: "pid:11", PID: 11, Floor: 1, Kind: "reply", Author: "回复者", AuthorUID: 2001, Body: "一楼回复"},
		{TID: 1001, Key: "pid:12", PID: 12, Floor: 1, ParentFloor: 1, ParentKey: "pid:11", Kind: "comment", Author: "楼主", AuthorUID: 6001, Body: "楼中楼评论"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.MatchEvent(ctx, 2, tidWatch); err != nil {
		t.Fatal(err)
	}

	// 验证静态资源包含方案 3 与现代 Web 关键样式和脚本。
	cssResp := request(t, router, "GET", "/admin/static/admin.css", "")
	expectStatus(t, cssResp, 200)
	for _, token := range []string{"color-scheme: light dark", "light-dark(", "dialog.inspector", "position-area: block-end", "@media (forced-colors: active)"} {
		if !strings.Contains(cssResp.Body.String(), token) {
			t.Errorf("admin.css missing %q", token)
		}
	}
	jsResp := request(t, router, "GET", "/admin/static/admin.js", "")
	expectStatus(t, jsResp, 200)
	for _, token := range []string{"nga-admin-color-scheme", "watch-inspector", "data-quick-uid", "closedBy"} {
		if !strings.Contains(jsResp.Body.String(), token) {
			t.Errorf("admin.js missing %q", token)
		}
	}

	// 验证全部管理台路由可正常渲染且共享胶囊导航与外观三态 Popover。
	routes := []string{
		"/admin",
		"/admin/watches",
		"/admin/watches/new?kind=tid",
		"/admin/watches/new?kind=uid",
		fmt.Sprintf("/admin/watches/%d", tidWatch.ID),
		fmt.Sprintf("/admin/watches/%d", uidWatch.ID),
		"/admin/library",
		"/admin/users",
		"/admin/threads/1001",
		"/admin/users/2001",
		"/admin/exports",
		"/admin/inbox",
		"/admin/inbox?filter=unread",
		"/admin/inbox?filter=delivery",
		"/admin/inbox?filter=alerts",
		"/admin/notifications",
		"/admin/channels",
		"/admin/settings",
		"/admin/renewal",
		"/admin/bot",
		"/admin/resources",
		"/admin/settings/runtime",
	}
	sharedMarkers := []string{
		`<meta name="color-scheme" content="light dark">`,
		`id="theme-popover"`,
		`data-theme-radio`,
		`href="/admin"`,
		`href="/admin/watches"`,
		`href="/admin/library"`,
		`href="/admin/inbox"`,
		`href="/admin/channels"`,
		`href="/admin/settings"`,
		`id="confirmation"`,
		`closedby="any"`,
	}
	for _, route := range routes {
		resp := request(t, router, "GET", route, "")
		expectStatus(t, resp, 200)
		body := resp.Body.String()
		for _, marker := range sharedMarkers {
			if !strings.Contains(body, marker) {
				t.Errorf("route %s missing shared marker %q", route, marker)
			}
		}
	}

	// 验证概览 Bento 拼图与右侧检查抽屉。
	overview := request(t, router, "GET", "/admin", "").Body.String()
	for _, marker := range []string{
		`bento-hero`,
		`id="watch-inspector"`,
		`data-open-inspector`,
		`data-watch-posts-url="/admin/threads/1001"`,
		`data-watch-posts-url="/admin/users/2001"`,
	} {
		if !strings.Contains(overview, marker) {
			t.Errorf("/admin missing %q", marker)
		}
	}

	// 验证帖子卡片流主楼/楼中楼区分与快捷 UID 搜索。
	threadPage := request(t, router, "GET", "/admin/threads/1001", "").Body.String()
	for _, marker := range []string{`class="post is-main"`, `class="post is-comment"`, `data-quick-uid="6001"`, `data-quick-uid="2001"`} {
		if !strings.Contains(threadPage, marker) {
			t.Errorf("/admin/threads/1001 missing %q", marker)
		}
	}
	userPage := request(t, router, "GET", "/admin/users/2001", "").Body.String()
	if strings.Contains(userPage, "data-quick-uid") {
		t.Error("/admin/users/2001 should not render thread-only quick UID filter button")
	}

	// 验证错误页同样使用新外壳。
	problem := request(t, router, "GET", "/admin/watches/999999", "")
	expectStatus(t, problem, 404)
	if !strings.Contains(problem.Body.String(), `id="theme-popover"`) || !strings.Contains(problem.Body.String(), "操作未完成") {
		t.Error("problem page did not render expected layout")
	}

	// 验证抽屉关联的暂停/恢复/删除 POST 路由可正常执行。
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/admin/watches/%d/pause", tidWatch.ID), "", nil), 303)
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/admin/watches/%d/resume", tidWatch.ID), "", nil), 303)
	expectStatus(t, send(t, router, "POST", fmt.Sprintf("/admin/watches/%d/delete", uidWatch.ID), "", nil), 303)
}
