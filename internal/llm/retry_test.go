package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// 上游 5xx 是瞬时错误：chat 自动重试（最多 3 次），第 3 次成功即返回正文。
func TestChatRetriesTransientThenSucceeds(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n < 3 {
			http.Error(w, "upstream boom", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(chatOKBody("recovered", 0, 0, 1)))
	}))
	defer srv.Close()
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	reply, _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if reply != "recovered" {
		t.Fatalf("reply = %q, want recovered", reply)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("calls = %d, want 3", got)
	}
}

// 4xx 永久错误（鉴权/参数）不重试：只打 1 次。
func TestChatNoRetryOnPermanent(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		http.Error(w, "bad key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	if _, _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}}); err == nil {
		t.Fatalf("want error on 401")
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("401 should not retry, calls = %d", got)
	}
}

// 等待重试期间 ctx 被取消（WebUI 停止）→ 立即返回，不把 3 次重试等完。
func TestChatRetryWaitHonorsContextCancel(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		http.Error(w, "upstream boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	if _, _, err := c.Chat(ctx, []Message{{Role: "user", Content: "hi"}}); err == nil {
		t.Fatalf("want error when ctx canceled during retry wait")
	}
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Fatalf("cancel should end retry wait promptly, took %s", d)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("calls after cancel = %d, want 1", got)
	}
}

// TIMEOUT_SEC 生效：进程环境变量 / .env 的值进入 Client.Timeout；非法值不采用。
// 注意：非法值会继续去读 .env（本机可能有 %ProgramData%\super-agent\.env 的 TIMEOUT_SEC），
// 所以这里只断言“非法值不会采用”、不硬断言等于 DefaultTimeout。
func TestTimeoutFromEnv(t *testing.T) {
	t.Setenv("TIMEOUT_SEC", "7")
	if got := New("deepseek-flash", "test-key").Timeout; got != 7*time.Second {
		t.Fatalf("Timeout = %s, want 7s", got)
	}
	t.Setenv("TIMEOUT_SEC", "abc")
	if got := New("deepseek-flash", "test-key").Timeout; got == 7*time.Second || got <= 0 {
		t.Fatalf("invalid TIMEOUT_SEC should not be used: Timeout = %s", got)
	}
	t.Setenv("TIMEOUT_SEC", "0")
	if got := New("deepseek-flash", "test-key").Timeout; got == 0 || got == 7*time.Second {
		t.Fatalf("zero TIMEOUT_SEC should not be used: Timeout = %s", got)
	}
}

// 无 choices 属瞬时错误：可重试（3 次都空才报错）。
func TestChatRetriesEmptyChoices(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[]}`))
	}))
	defer srv.Close()
	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	_, _, err := c.Chat(context.Background(), []Message{{Role: "user", Content: "hi"}})
	if err == nil || !strings.Contains(err.Error(), "无 choices") {
		t.Fatalf("err = %v, want 无 choices", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("empty choices should be retried 3 times, calls = %d", got)
	}
}
