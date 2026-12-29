package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"007-super-agent/internal/config"
)

// 会话停止：CancelSession 取消该会话正在跑任务的 ctx（task 的 Context() 被 cancel），
// 返回被取消的 task_id；别的会话不受影响；无在跑任务时返回空列表。
func TestCancelSessionCancelsRunningTask(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir(), MergeWindow: time.Second, ForcedWake: time.Second, Debounce: 10 * time.Millisecond}
	started := make(chan struct{})
	gotCanceled := make(chan bool, 1)
	gw := New(cfg, nil, func(env Envelope) string {
		close(started)
		<-env.Context().Done()
		gotCanceled <- true
		return "stopped"
	})
	done := make(chan struct{})
	it := &pendingItem{env: Envelope{TaskID: "task-stop-1", Text: "x", SessionKey: "sess-stop-1"}}
	// 与 take() 一致：先把项登记进 running 表，再由 processLane 注入 cancel。
	gw.mu.Lock()
	gw.running[it.env.TaskID] = it
	gw.mu.Unlock()
	gw.fastSem <- struct{}{} // 与 tryDispatch 一致：占一个 Fast 车道槽位（processLane 末尾会释放）
	gw.inflight.Add(1)       // 与 tryDispatch 一致（processLane 开头 defer Done）
	go func() {
		defer close(done)
		gw.processLane(it)
	}()
	<-started

	if ids := gw.CancelSession("sess-other"); len(ids) != 0 {
		t.Fatalf("CancelSession(other) = %v, want empty", ids)
	}
	ids := gw.CancelSession("sess-stop-1")
	if len(ids) != 1 || ids[0] != "task-stop-1" {
		t.Fatalf("CancelSession = %v, want [task-stop-1]", ids)
	}
	select {
	case <-gotCanceled:
	case <-time.After(3 * time.Second):
		t.Fatalf("handler ctx was not cancelled")
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("processLane did not return after cancel")
	}
}

// POST /sessions/<key>/stop 路由：没有在跑任务时也回 200 + 空 cancelled 列表。
func TestServeSessionStopRoute(t *testing.T) {
	cfg := &config.Config{DataDir: t.TempDir(), MergeWindow: time.Second, ForcedWake: time.Second, Debounce: 10 * time.Millisecond}
	gw := New(cfg, nil, func(env Envelope) string { return "done" })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/sessions/sess-a/stop", nil)
	gw.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("POST /sessions/sess-a/stop = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"cancelled":[]`) {
		t.Fatalf("body = %s, want cancelled:[]", body)
	}
}
