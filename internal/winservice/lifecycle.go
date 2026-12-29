// Package winservice 把 007 守护进程接到 Windows 服务控制管理器（SCM）上。
//
// 平台无关的生命周期核心在本文件：把「守护进程主体（阻塞直到 ctx 取消并完成收尾）」
// 与「停止请求通道」解耦，测试里注入 stop 通道即可，不依赖真实 SCM。
// Windows 胶水在 svc_windows.go（golang.org/x/sys/windows/svc）；非 Windows 在
// svc_other.go 给出明确 ErrUnsupported。
package winservice

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// DefaultServiceName 是 Windows 服务默认名（与 install/install-service.ps1 一致）。
const DefaultServiceName = "super-agent"

// DefaultGrace 是 Stop/Shutdown 后等待守护进程收尾的默认宽限时间。
const DefaultGrace = 30 * time.Second

// State 是服务的生命周期状态（与 SCM 状态一一对应）。
type State int

const (
	StateStarting State = iota
	StateRunning
	StateStopPending
	StateStopped
)

// String 返回状态名。
func (s State) String() string {
	switch s {
	case StateStarting:
		return "starting"
	case StateRunning:
		return "running"
	case StateStopPending:
		return "stop-pending"
	case StateStopped:
		return "stopped"
	}
	return "unknown"
}

// RunFunc 是守护进程主体：阻塞运行，直到 ctx 被取消（或自身退出）并完成收尾后返回。
type RunFunc func(ctx context.Context)

// Lifecycle 是一次服务运行的生命周期配置。
type Lifecycle struct {
	// Run 是守护进程主体（必填）。
	Run RunFunc
	// Grace 是停止后等待 Run 收尾的宽限时间；<=0 时用 DefaultGrace。
	Grace time.Duration
	// Logf 是可选的日志输出（nil 时丢弃）。
	Logf func(format string, args ...any)
}

var (
	// ErrRunExited 表示守护进程主体在收到停止请求之前自己退出了（崩溃 / fatal）。
	ErrRunExited = errors.New("winservice: daemon exited unexpectedly")
	// ErrStopTimeout 表示停止请求发出后在宽限时间内没有收尾完成。
	ErrStopTimeout = errors.New("winservice: graceful stop timed out")
)

// NotifyFunc 接收生命周期状态变化（SCM handler 用它向 SCM 报告状态）。
type NotifyFunc func(State)

func (l Lifecycle) logf(format string, args ...any) {
	if l.Logf != nil {
		l.Logf(format, args...)
	}
}

// Execute 启动守护进程主体并阻塞，直到 stop 被关闭（Stop/Shutdown）或主体自己退出。
//
//   - stop 收到信号：notify(StateStopPending) → 取消 ctx → 等 Run 收尾（最多 Grace）→ notify(StateStopped)
//   - Run 在 stop 之前返回：notify(StateStopped)，返回 ErrRunExited
//   - 宽限超时：返回 ErrStopTimeout（ctx 已取消）
//   - stop 为 nil 表示「永不收到停止请求」，只等 Run 自己返回
//
// 返回值 nil 表示按请求正常停止（Run 在 ctx 取消后完成了收尾）。
func (l Lifecycle) Execute(stop <-chan struct{}, notify NotifyFunc) error {
	if l.Run == nil {
		return errors.New("winservice: Lifecycle.Run is nil")
	}
	grace := l.Grace
	if grace <= 0 {
		grace = DefaultGrace
	}
	emit := func(s State) {
		if notify != nil {
			notify(s)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	emit(StateStarting)
	done := make(chan struct{})
	var (
		mu       sync.Mutex
		panicVal any
	)
	go func() {
		defer close(done)
		defer func() {
			if p := recover(); p != nil {
				mu.Lock()
				panicVal = p
				mu.Unlock()
				l.logf("winservice: panic in Run: %v", p)
			}
		}()
		l.Run(ctx)
	}()
	emit(StateRunning)

	select {
	case <-stop:
		emit(StateStopPending)
		cancel()
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-done:
			emit(StateStopped)
			return nil
		case <-timer.C:
			return ErrStopTimeout
		}
	case <-done:
		mu.Lock()
		p := panicVal
		mu.Unlock()
		if p != nil {
			emit(StateStopped)
			return fmt.Errorf("%w: panic: %v", ErrRunExited, p)
		}
		// stop 与主体退出同时发生：按正常停止处理。
		select {
		case <-stop:
			emit(StateStopped)
			return nil
		default:
		}
		emit(StateStopped)
		return ErrRunExited
	}
}
