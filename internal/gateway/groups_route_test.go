package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"007-super-agent/internal/config"
)

type fakeSubagentView struct {
	lastPostRoot string
	lastPostText string
	interrupted  string
}

func (f *fakeSubagentView) GroupDetail(rootID string) any {
	return map[string]any{
		"group_id": rootID,
		"members":  []map[string]any{{"id": rootID, "label": "主智能体", "kind": "main"}},
		"events":   []map[string]any{{"seq": 1, "kind": "system", "text": "子智能体启动"}},
	}
}

func (f *fakeSubagentView) GroupPost(rootID, text string) (any, error) {
	f.lastPostRoot, f.lastPostText = rootID, text
	if strings.Contains(text, "@nobody") {
		return nil, fmt.Errorf("找不到子智能体「@nobody」，未发送")
	}
	return map[string]any{"ok": true, "target": "main", "message": "已发送给主智能体"}, nil
}

func (f *fakeSubagentView) GroupInterrupt(rootID, memberID string) (any, error) {
	f.interrupted = memberID
	return map[string]any{"ok": true, "interrupted": memberID}, nil
}

func TestGroupsRoutes(t *testing.T) {
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	gw := New(cfg, nil, func(Envelope) string { return "done" })
	view := &fakeSubagentView{}
	gw.SetSubagentView(view)

	// GET /groups/<root>
	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/groups/main-root", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"group_id":"main-root"`) || !strings.Contains(rec.Body.String(), "子智能体启动") {
		t.Fatalf("GET group = %d %s", rec.Code, rec.Body.String())
	}

	// POST /groups/<root>/messages（成功）
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/groups/main-root/messages", strings.NewReader(`{"text":"大家好"}`))
	gw.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("POST message = %d %s", rec.Code, rec.Body.String())
	}
	if view.lastPostRoot != "main-root" || view.lastPostText != "大家好" {
		t.Fatalf("view got root=%q text=%q", view.lastPostRoot, view.lastPostText)
	}

	// POST /groups/<root>/messages（@ 未知成员 → 400 中文提示）
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/groups/main-root/messages", strings.NewReader(`{"text":"@nobody 你好"}`))
	gw.ServeHTTP(rec, req)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "找不到子智能体") {
		t.Fatalf("POST bad mention = %d %s", rec.Code, rec.Body.String())
	}

	// POST /groups/<root>/members/<id>/interrupt
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/groups/main-root/members/sub-abc/interrupt", nil))
	if rec.Code != 200 || view.interrupted != "sub-abc" {
		t.Fatalf("POST interrupt = %d interrupted=%q body=%s", rec.Code, view.interrupted, rec.Body.String())
	}

	// 空消息 400
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/groups/main-root/messages", strings.NewReader(`{"text":"   "}`)))
	if rec.Code != 400 {
		t.Fatalf("empty message code = %d", rec.Code)
	}

	// 未注入视图时 404
	gw2 := New(cfg, nil, func(Envelope) string { return "done" })
	rec = httptest.NewRecorder()
	gw2.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/groups/x", nil))
	if rec.Code != 404 {
		t.Fatalf("no view GET group = %d, want 404", rec.Code)
	}
}

func TestPublishGroupEventAndSubmit(t *testing.T) {
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	cfg.Debounce = 5 * time.Millisecond
	gw := New(cfg, nil, func(Envelope) string { return "done" })
	ch := gw.events.subscribe()
	defer gw.events.unsubscribe(ch)

	gw.PublishGroupEvent(map[string]any{
		"group_id": "root-1", "member_id": "sub-1", "member_label": "worker", "kind": "text", "text": "hello",
	})
	select {
	case msg := <-ch:
		var m map[string]any
		if err := json.Unmarshal(msg, &m); err != nil {
			t.Fatalf("event json: %v", err)
		}
		if m["type"] != "group" || m["group_id"] != "root-1" || m["member_id"] != "sub-1" || m["member_label"] != "worker" || m["kind"] != "text" {
			t.Fatalf("group event = %v", m)
		}
	case <-time.After(time.Second):
		t.Fatal("no group event published")
	}

	// Submit 入队（等价 /wake 入队段）：空 Text 报错；正常入队后 InFlight>0。
	if _, _, err := gw.Submit(Envelope{TaskID: "t0", Text: ""}); err == nil {
		t.Fatal("Submit empty text should fail")
	}
	merged, full, err := gw.Submit(Envelope{TaskID: "grp-1", Text: "结算通知", SessionKey: "sess", GroupID: "root-1"})
	if err != nil || merged || full {
		t.Fatalf("Submit = merged=%v full=%v err=%v", merged, full, err)
	}
	if gw.InFlight() == 0 {
		t.Fatal("Submit should enqueue a pending item")
	}
}
