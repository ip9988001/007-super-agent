package main

import (
	"os"
	"testing"

	"007-super-agent/internal/config"
	"007-super-agent/internal/nativetools"
)

// 工作区默认关闭：默认配置下 setupWorkspace 不建目录、不 chdir、不启用围栏。
func TestSetupWorkspaceDisabledByDefault(t *testing.T) {
	t.Setenv("WORKSPACE_DIR", "")
	t.Setenv("WORKSPACE_STRICT", "")
	t.Setenv("WORKSPACE_ALLOW", "")
	t.Setenv("WORKSPACE_STRICT_READ", "")

	cfg := config.Defaults()
	if got := cfg.ResolveWorkspaceDir(); got != "" {
		t.Fatalf("ResolveWorkspaceDir() = %q, want empty（工作区默认关闭）", got)
	}

	wd0, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if got := setupWorkspace(cfg, t.TempDir()); got != "" {
		t.Fatalf("setupWorkspace() = %q, want empty（未启用工作区）", got)
	}
	if got := nativetools.WorkspaceRoot(); got != "" {
		t.Fatalf("nativetools.WorkspaceRoot() = %q, want empty（未装围栏）", got)
	}
	wd1, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if wd0 != wd1 {
		t.Fatalf("setupWorkspace 改了进程 cwd: %q -> %q", wd0, wd1)
	}
}
