//go:build windows

package winservice

import (
	"sync"

	"golang.org/x/sys/windows/svc"
)

// IsWindowsService 报告当前进程是否由 SCM 启动（而不是交互式控制台）。
func IsWindowsService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

// Run 连接到 SCM 并运行服务处理器；name 必须与注册的服务名一致（`svc --name`）。
// 只应在 SCM 启动的服务进程里调用；交互式运行会返回
// ERROR_FAILED_SERVICE_CONTROLLER_CONNECT。
func Run(name string, lc Lifecycle) error {
	if name == "" {
		name = DefaultServiceName
	}
	return svc.Run(name, &handler{lc: lc})
}

type handler struct {
	lc Lifecycle
}

// Execute 实现 svc.Handler：把 SCM 的 Stop/Shutdown 转成 lifecycle 的 stop 通道，
// 并把生命周期状态回报给 SCM（Running / StopPending）。守护进程主体退出后
// 由 x/sys/windows/svc 负责向 SCM 报告 Stopped。
func (h *handler) Execute(_ []string, r <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepts = svc.AcceptStop | svc.AcceptShutdown
	status <- svc.Status{State: svc.StartPending}

	stop := make(chan struct{})
	finished := make(chan struct{})
	var once sync.Once
	requestStop := func() { once.Do(func() { close(stop) }) }

	go func() {
		for {
			select {
			case <-finished:
				return
			case c, ok := <-r:
				if !ok {
					return
				}
				switch c.Cmd {
				case svc.Interrogate:
					status <- c.CurrentStatus
				case svc.Stop, svc.Shutdown:
					requestStop()
				}
			}
		}
	}()

	err := h.lc.Execute(stop, func(st State) {
		switch st {
		case StateRunning:
			status <- svc.Status{State: svc.Running, Accepts: accepts}
		case StateStopPending:
			status <- svc.Status{State: svc.StopPending, CheckPoint: 1, WaitHint: 30000}
		}
	})
	close(finished)
	if err != nil {
		h.lc.logf("winservice: %v", err)
		return false, 1
	}
	return false, 0
}
