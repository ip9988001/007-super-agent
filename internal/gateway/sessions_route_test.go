package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeSessions struct{}

func (fakeSessions) ListSessions() any {
	return []map[string]string{{"key": "k1", "title": "任务一"}, {"key": "k2", "title": "任务二"}}
}

func (fakeSessions) Rename(key, title string) error { return nil }

func (fakeSessions) Delete(key string) error { return nil }

func (fakeSessions) MarkRead(key string) error {
	if key != "k1" {
		return fmt.Errorf("session: 会话不存在: %s", key)
	}
	return nil
}

func (fakeSessions) SessionDetail(key string, n int) any {
	if key != "k1" {
		return nil
	}
	return map[string]any{"brief": map[string]string{"key": key}, "rounds": []any{}, "n": n}
}

func (s fakeSessions) SessionDetailPage(key string, n, before int) any {
	return s.SessionDetail(key, n)
}

// GET /sessions 返回列表；未注入时 404；不存在的 key 404。
func TestSessionsRoutes(t *testing.T) {
	g := New(nil, nil, func(Envelope) string { return "done" })

	mux := http.NewServeMux()
	mux.Handle("/", g)

	// 未注入：404
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("未注入应 404，实际 %d", rec.Code)
	}

	g.SetSessionView(fakeSessions{})

	// 列表
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("列表应 200，实际 %d", rec.Code)
	}
	var list []map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 2 {
		t.Fatalf("列表 JSON 不对：%v %s", err, rec.Body.String())
	}

	// 详情（含冒号的 key 要能解码）
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions/k1?n=3", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("详情应 200，实际 %d", rec.Code)
	}

	// 不存在
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sessions/nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在应 404，实际 %d", rec.Code)
	}

	// 标记已读：POST /sessions/k1/read → 200；不存在的会话 → 400
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sessions/k1/read", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("标记已读应 200，实际 %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/sessions/nope/read", nil))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "会话不存在") {
		t.Fatalf("不存在会话标记已读应 400，实际 %d %s", rec.Code, rec.Body.String())
	}
}
