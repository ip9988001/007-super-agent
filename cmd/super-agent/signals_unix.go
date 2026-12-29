//go:build !windows

package main

import (
	"context"
	"os"
	"syscall"

	"007-super-agent/internal/registry"
)

// platformSignals 是 Unix 上守护进程监听的信号：SIGINT/SIGTERM 退出，SIGHUP 重载注册表。
func platformSignals() []os.Signal {
	return []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}
}

// isReloadSignal：SIGHUP 触发注册表重载（不重启进程）。
func isReloadSignal(sig os.Signal) bool { return sig == syscall.SIGHUP }

// startRegistryWatcher：Unix 用 SIGHUP 重载注册表，不需要轮询（空操作）。
func startRegistryWatcher(ctx context.Context, reg *registry.Registry, dataDir string) {}
