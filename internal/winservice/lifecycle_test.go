package winservice

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestExecuteGracefulStop(t *testing.T) {
	stop := make(chan struct{})
	started := make(chan struct{})
	cleaned := make(chan struct{})
	var mu sync.Mutex
	var states []State
	notify := func(s State) {
		mu.Lock()
		states = append(states, s)
		mu.Unlock()
	}
	lc := Lifecycle{
		Run: func(ctx context.Context) {
			close(started)
			<-ctx.Done() // 模拟守护进程主体：等取消
			close(cleaned)
		},
		Grace: 2 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- lc.Execute(stop, notify) }()
	<-started
	time.Sleep(10 * time.Millisecond)
	close(stop)
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("Execute returned %v, want nil", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Execute did not return after stop")
	}
	select {
	case <-cleaned:
	default:
		t.Fatal("Run did not observe ctx cancellation")
	}
	mu.Lock()
	defer mu.Unlock()
	want := []State{StateStarting, StateRunning, StateStopPending, StateStopped}
	if len(states) != len(want) {
		t.Fatalf("states = %v, want %v", states, want)
	}
	for i := range want {
		if states[i] != want[i] {
			t.Fatalf("states[%d] = %v, want %v (all=%v)", i, states[i], want[i], states)
		}
	}
}

func TestExecuteRunExitsUnexpectedly(t *testing.T) {
	lc := Lifecycle{Run: func(ctx context.Context) {}}
	err := lc.Execute(make(chan struct{}), nil)
	if !errors.Is(err, ErrRunExited) {
		t.Fatalf("err = %v, want ErrRunExited", err)
	}
}

func TestExecuteRunPanicIsReported(t *testing.T) {
	var logged bool
	lc := Lifecycle{
		Run:  func(ctx context.Context) { panic("boom") },
		Logf: func(format string, args ...any) { logged = true },
	}
	err := lc.Execute(nil, nil)
	if !errors.Is(err, ErrRunExited) {
		t.Fatalf("err = %v, want ErrRunExited", err)
	}
	if !logged {
		t.Fatal("panic was not logged")
	}
}

func TestExecuteStopTimeout(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	stop := make(chan struct{})
	started := make(chan struct{})
	lc := Lifecycle{
		Run: func(ctx context.Context) {
			close(started)
			<-release // 故意不理会 ctx，模拟卡死的收尾
		},
		Grace: 50 * time.Millisecond,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- lc.Execute(stop, nil) }()
	<-started
	close(stop)
	select {
	case err := <-errCh:
		if !errors.Is(err, ErrStopTimeout) {
			t.Fatalf("err = %v, want ErrStopTimeout", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Execute did not return on grace timeout")
	}
}

func TestExecuteAlreadyClosedStop(t *testing.T) {
	stop := make(chan struct{})
	close(stop)
	lc := Lifecycle{
		Run:   func(ctx context.Context) { <-ctx.Done() },
		Grace: time.Second,
	}
	// stop 已经关闭：若 Run 立刻返回，两种路径都应得到 nil（正常停止）。
	if err := lc.Execute(stop, nil); err != nil && !errors.Is(err, ErrRunExited) {
		t.Fatalf("err = %v, want nil or ErrRunExited", err)
	}
}

func TestExecuteNilRun(t *testing.T) {
	lc := Lifecycle{}
	if err := lc.Execute(nil, nil); err == nil {
		t.Fatal("expected error for nil Run")
	}
}

func TestStateString(t *testing.T) {
	cases := map[State]string{
		StateStarting:    "starting",
		StateRunning:     "running",
		StateStopPending: "stop-pending",
		StateStopped:     "stopped",
		State(99):        "unknown",
	}
	for s, want := range cases {
		if got := s.String(); got != want {
			t.Fatalf("State(%d).String() = %q, want %q", s, got, want)
		}
	}
}
