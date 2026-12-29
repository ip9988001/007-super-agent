//go:build windows

package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"007-super-agent/internal/registry"
)

// platformSignals：Windows 没有 SIGTERM/SIGHUP，守护进程只监听 os.Interrupt（Ctrl+C）。
func platformSignals() []os.Signal { return []os.Signal{os.Interrupt} }

// isReloadSignal：Windows 没有 SIGHUP，注册表重载改由 startRegistryWatcher 轮询触发。
func isReloadSignal(sig os.Signal) bool { return false }

// startRegistryWatcher：Windows 上每 5 秒轮询 <dataDir>/registry/registry.json 的
// mtime/size 变化，变了就调 reg.Reload()（复用既有「校验失败保留旧表」语义）。
func startRegistryWatcher(ctx context.Context, reg *registry.Registry, dataDir string) {
	if reg == nil || dataDir == "" {
		return
	}
	path := filepath.Join(dataDir, "registry", "registry.json")
	var lastMod time.Time
	var lastSize int64 = -1
	if st, err := os.Stat(path); err == nil {
		lastMod, lastSize = st.ModTime(), st.Size()
	}
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			st, err := os.Stat(path)
			if err != nil {
				continue
			}
			if st.ModTime().Equal(lastMod) && st.Size() == lastSize {
				continue
			}
			lastMod, lastSize = st.ModTime(), st.Size()
			log.Printf("registry watcher: %s 变化，重载注册表...", path)
			if err := reg.Reload(); err != nil {
				log.Printf("registry watcher reload failed: %v", err)
			}
		}
	}()
}
