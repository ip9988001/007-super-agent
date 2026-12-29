package llm

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// CallTaskCtx 被取消时，在途 HTTP 请求应立刻返回（不会等模型回包）——
// WebUI「停止」按钮依赖这条把正在等响应的模型调用打断。
func TestCallTaskCtxCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // 先把请求体读完，服务端才能及时感知客户端断开
		<-r.Context().Done()        // 一直不回包，直到客户端取消
	}))
	defer srv.Close()

	c := New("deepseek-flash", "test-key")
	c.BaseURL = srv.URL
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, _, _, err := c.CallTaskCtx(ctx, "t-cancel", "frozen", "tail")
		done <- err
	}()
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("want error after cancel, got nil")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("CallTaskCtx did not return after cancel")
	}
}
