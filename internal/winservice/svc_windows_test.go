//go:build windows

package winservice

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
)

// TestHandlerStopCancelsRun 用假的 ChangeRequest 通道直接驱动 handler.Execute
// （不依赖真实 SCM），验证 Stop 会被翻译成 ctx 取消、并回报 Running/StopPending。
func TestHandlerStopCancelsRun(t *testing.T) {
	started := make(chan struct{})
	cleaned := make(chan struct{})
	h := &handler{lc: Lifecycle{
		Run: func(ctx context.Context) {
			close(started)
			<-ctx.Done()
			close(cleaned)
		},
		Grace: 3 * time.Second,
	}}

	requests := make(chan svc.ChangeRequest)
	statuses := make(chan svc.Status, 16)
	type result struct {
		ssec bool
		code uint32
	}
	res := make(chan result, 1)
	go func() {
		ssec, code := h.Execute(nil, requests, statuses)
		res <- result{ssec, code}
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("daemon body did not start")
	}
	// 等 Running 状态上报。
	deadline := time.After(3 * time.Second)
	for {
		select {
		case st := <-statuses:
			if st.State == svc.Running {
				goto sendStop
			}
		case <-deadline:
			t.Fatal("service never reported Running")
		}
	}

sendStop:
	select {
	case requests <- svc.ChangeRequest{Cmd: svc.Stop}:
	case <-time.After(3 * time.Second):
		t.Fatal("stop request not consumed")
	}

	select {
	case r := <-res:
		if r.ssec || r.code != 0 {
			t.Fatalf("Execute returned (%v, %d), want (false, 0)", r.ssec, r.code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handler.Execute did not return after Stop")
	}
	select {
	case <-cleaned:
	default:
		t.Fatal("Stop did not cancel the daemon body context")
	}
}

// TestHandlerInterrogateReportsStatus 验证 Interrogate 会收到当前状态。
func TestHandlerInterrogateReportsStatus(t *testing.T) {
	h := &handler{lc: Lifecycle{
		Run: func(ctx context.Context) {
			<-ctx.Done()
		},
		Grace: time.Second,
	}}
	requests := make(chan svc.ChangeRequest)
	statuses := make(chan svc.Status, 16)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = h.Execute(nil, requests, statuses)
	}()
	// 等 Running。
	deadline := time.After(3 * time.Second)
	for {
		select {
		case st := <-statuses:
			if st.State == svc.Running {
				goto interrogate
			}
		case <-deadline:
			t.Fatal("service never reported Running")
		}
	}
interrogate:
	select {
	case requests <- svc.ChangeRequest{Cmd: svc.Interrogate, CurrentStatus: svc.Status{State: svc.Running}}:
	case <-time.After(3 * time.Second):
		t.Fatal("interrogate not consumed")
	}
	select {
	case st := <-statuses:
		if st.State != svc.Running {
			t.Fatalf("interrogate status = %v, want running", st.State)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no status response to Interrogate")
	}
	// 收尾：发 Stop 让 handler 返回。
	select {
	case requests <- svc.ChangeRequest{Cmd: svc.Stop}:
	case <-time.After(3 * time.Second):
		t.Fatal("stop not consumed")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("handler.Execute did not return")
	}
}
