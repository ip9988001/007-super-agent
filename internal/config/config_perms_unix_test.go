//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"testing"
)

// Unix 上 .env 权限比 0600 松时要告警。
func TestLoadWarnsOnLoosePerms(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte("WORKER_MODEL=x\n"), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Setenv("SUPER_AGENT_ENV", p)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Warnings) == 0 {
		t.Fatalf("expected permission warning, got none")
	}
}
