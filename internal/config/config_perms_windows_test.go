//go:build windows

package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Windows 没有 POSIX 权限位：EnvPermTooOpen 恒 false，不产生权限告警，
// 但 .env 仍要正常读到（WorkerModel 生效）。
func TestLoadDoesNotWarnOnPermsWindows(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte("WORKER_MODEL=x\n"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Setenv("SUPER_AGENT_ENV", p)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Warnings) != 0 {
		t.Fatalf("windows 不应有权限告警，得到 %v", cfg.Warnings)
	}
	if cfg.WorkerModel != "x" {
		t.Fatalf("WorkerModel = %q, want x", cfg.WorkerModel)
	}
}
