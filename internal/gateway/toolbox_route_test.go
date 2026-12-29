package gateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"007-super-agent/internal/config"
)

type fakeToolboxView struct {
	lastReq ToolboxInstallRequest
	calls   int
	err     error
}

func (f *fakeToolboxView) Check() any {
	return map[string]any{
		"summary":    map[string]any{"total": 36, "missing": 34, "ok": 2},
		"categories": []string{"逆向", "修改", "游戏", "编译", "运环", "系统"},
		"items":      []map[string]any{{"id": "re-ghidra", "title": "Ghidra", "status": "ok"}},
	}
}

func (f *fakeToolboxView) Install(req ToolboxInstallRequest) error {
	f.calls++
	f.lastReq = req
	return f.err
}

func TestToolboxRoutes(t *testing.T) {
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	gw := New(cfg, nil, func(Envelope) string { return "done" })
	view := &fakeToolboxView{}
	gw.SetToolboxView(view)

	// GET /toolbox/check
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/toolbox/check", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"total":36`) || !strings.Contains(rec.Body.String(), "re-ghidra") {
		t.Fatalf("GET /toolbox/check = %d %s", rec.Code, rec.Body.String())
	}

	// POST /toolbox/install {ids:[...]}
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/toolbox/install", strings.NewReader(`{"ids":["re-ghidra","runtime-7zip"]}`)))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"started":true`) || view.calls != 1 {
		t.Fatalf("POST /toolbox/install = %d %s calls=%d", rec.Code, rec.Body.String(), view.calls)
	}
	if len(view.lastReq.IDs) != 2 || view.lastReq.IDs[0] != "re-ghidra" || view.lastReq.AllMissing {
		t.Fatalf("install args = %+v", view.lastReq)
	}

	// POST all_missing
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/toolbox/install", strings.NewReader(`{"all_missing":true}`)))
	if rec.Code != 200 || !view.lastReq.AllMissing || view.calls != 2 {
		t.Fatalf("POST all_missing = %d req=%+v calls=%d", rec.Code, view.lastReq, view.calls)
	}

	// POST all（一键安装全部，含安装器）
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/toolbox/install", strings.NewReader(`{"all":true}`)))
	if rec.Code != 200 || !view.lastReq.All || view.calls != 3 {
		t.Fatalf("POST all = %d req=%+v calls=%d", rec.Code, view.lastReq, view.calls)
	}

	// POST download_only（仅下载安装包）
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/toolbox/install", strings.NewReader(`{"ids":["runtime-7zip"],"download_only":true}`)))
	if rec.Code != 200 || !view.lastReq.DownloadOnly || len(view.lastReq.IDs) != 1 || view.calls != 4 {
		t.Fatalf("POST download_only = %d req=%+v calls=%d", rec.Code, view.lastReq, view.calls)
	}

	// 空请求 → 400 中文提示
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/toolbox/install", strings.NewReader(`{}`)))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "请选择要安装的工具") {
		t.Fatalf("empty install = %d %s", rec.Code, rec.Body.String())
	}

	// view 报错 → 400 + 错误文本
	view.err = errors.New("已有工具安装任务在运行，请等待完成")
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/toolbox/install", strings.NewReader(`{"ids":["re-ghidra"]}`)))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "已有工具安装任务在运行") {
		t.Fatalf("install error = %d %s", rec.Code, rec.Body.String())
	}

	// 未注入 → 404
	gw2 := New(cfg, nil, func(Envelope) string { return "done" })
	rec = httptest.NewRecorder()
	gw2.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/toolbox/check", nil))
	if rec.Code != 404 {
		t.Fatalf("GET /toolbox/check without view = %d", rec.Code)
	}
}

func TestPublishToolboxEvent(t *testing.T) {
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	gw := New(cfg, nil, func(Envelope) string { return "done" })
	ch := gw.events.subscribe()
	defer gw.events.unsubscribe(ch)
	gw.PublishToolboxEvent(map[string]any{"id": "re-ghidra", "stage": "download", "message": "正在下载", "percent": 40})
	select {
	case msg := <-ch:
		s := string(msg)
		for _, want := range []string{`"type":"toolbox"`, `"id":"re-ghidra"`, `"stage":"download"`, `"percent":40`} {
			if !strings.Contains(s, want) {
				t.Fatalf("toolbox SSE missing %q: %s", want, s)
			}
		}
	default:
		t.Fatal("no toolbox event published")
	}
}
