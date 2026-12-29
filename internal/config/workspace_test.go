package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// clearWorkspaceEnv 清掉进程环境里的 WORKSPACE_*，让用例只看 .env / 默认值。
func clearWorkspaceEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"WORKSPACE_DIR", "WORKSPACE_STRICT", "WORKSPACE_ALLOW", "WORKSPACE_STRICT_READ"} {
		t.Setenv(k, "")
	}
}

func TestWorkspaceDefaults(t *testing.T) {
	clearWorkspaceEnv(t)
	cfg := Defaults()
	if !cfg.WorkspaceStrict {
		t.Fatalf("WorkspaceStrict default = false, want true")
	}
	if cfg.WorkspaceStrictRead {
		t.Fatalf("WorkspaceStrictRead default = true, want false（读默认放开）")
	}
	// 默认不启用工作区（Windows / 非 Windows 一致）：空 = 旧行为（不切 cwd、不做路径围栏）。
	if cfg.WorkspaceDir != "" {
		t.Fatalf("default WorkspaceDir = %q, want empty（工作区默认关闭）", cfg.WorkspaceDir)
	}
	_ = runtime.GOOS
}

func TestWorkspaceLoadFromEnvFile(t *testing.T) {
	clearWorkspaceEnv(t)
	p := writeEnv(t, strings.Join([]string{
		"WORKSPACE_DIR=D:\\007-WS",
		"WORKSPACE_STRICT=off",
		"WORKSPACE_ALLOW=C:\\proj-a; D:\\proj-b ;",
		"WORKSPACE_STRICT_READ=1",
		"",
	}, "\n"))
	t.Setenv("SUPER_AGENT_ENV", p)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.WorkspaceDir != `D:\007-WS` {
		t.Fatalf("WorkspaceDir = %q", cfg.WorkspaceDir)
	}
	if cfg.WorkspaceStrict {
		t.Fatalf("WorkspaceStrict = true, want false from WORKSPACE_STRICT=off")
	}
	wantAllow := []string{`C:\proj-a`, `D:\proj-b`}
	if !reflect.DeepEqual(cfg.WorkspaceAllow, wantAllow) {
		t.Fatalf("WorkspaceAllow = %#v, want %#v", cfg.WorkspaceAllow, wantAllow)
	}
	if !cfg.WorkspaceStrictRead {
		t.Fatalf("WorkspaceStrictRead = false, want true from WORKSPACE_STRICT_READ=1")
	}
}

func TestWorkspaceBoolForms(t *testing.T) {
	clearWorkspaceEnv(t)
	for _, form := range []string{"1", "true", "on"} {
		p := writeEnv(t, "WORKSPACE_STRICT="+form+"\n")
		t.Setenv("SUPER_AGENT_ENV", p)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if !cfg.WorkspaceStrict {
			t.Fatalf("WORKSPACE_STRICT=%s => false, want true", form)
		}
	}
	for _, form := range []string{"0", "false", "off"} {
		p := writeEnv(t, "WORKSPACE_STRICT="+form+"\n")
		t.Setenv("SUPER_AGENT_ENV", p)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.WorkspaceStrict {
			t.Fatalf("WORKSPACE_STRICT=%s => true, want false", form)
		}
	}
}

func TestWorkspaceEnvOverridesFile(t *testing.T) {
	clearWorkspaceEnv(t)
	p := writeEnv(t, "WORKSPACE_DIR=E:\\from-file\nWORKSPACE_STRICT=1\nWORKSPACE_ALLOW=E:\\allow-file\n")
	t.Setenv("SUPER_AGENT_ENV", p)
	t.Setenv("WORKSPACE_DIR", `F:\from-env`)
	t.Setenv("WORKSPACE_STRICT", "0")
	t.Setenv("WORKSPACE_ALLOW", `F:\a;F:\b`)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.WorkspaceDir != `F:\from-env` {
		t.Fatalf("WorkspaceDir = %q, want env override", cfg.WorkspaceDir)
	}
	if cfg.WorkspaceStrict {
		t.Fatalf("WorkspaceStrict = true, want env override 0")
	}
	if !reflect.DeepEqual(cfg.WorkspaceAllow, []string{`F:\a`, `F:\b`}) {
		t.Fatalf("WorkspaceAllow = %#v", cfg.WorkspaceAllow)
	}
}

func TestWorkspaceEnvWithoutEnvFile(t *testing.T) {
	clearWorkspaceEnv(t)
	t.Setenv("SUPER_AGENT_ENV", filepath.Join(t.TempDir(), "missing.env"))
	for _, p := range DefaultEnvCandidates() {
		if _, err := os.Stat(p); err == nil {
			t.Skipf("系统存在默认 .env（%s），跳过无 .env 场景", p)
		}
	}
	t.Setenv("WORKSPACE_DIR", `G:\ws-env`)
	t.Setenv("WORKSPACE_STRICT", "false")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.WorkspaceDir != `G:\ws-env` {
		t.Fatalf("WorkspaceDir = %q, want env override even without .env", cfg.WorkspaceDir)
	}
	if cfg.WorkspaceStrict {
		t.Fatalf("WorkspaceStrict = true, want false")
	}
}

func TestSplitWorkspaceAllow(t *testing.T) {
	got := SplitWorkspaceAllow(` "C:\a" ; ; D:\b;;'E:\c' `)
	want := []string{`C:\a`, `D:\b`, `E:\c`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitWorkspaceAllow = %#v, want %#v", got, want)
	}
	if got := SplitWorkspaceAllow("   "); len(got) != 0 {
		t.Fatalf("blank => %#v, want empty", got)
	}
}

func TestResolveWorkspaceDir(t *testing.T) {
	if got := (&Config{}).ResolveWorkspaceDir(); got != "" {
		t.Fatalf("empty workspace => %q, want empty", got)
	}
	if runtime.GOOS == "windows" {
		c := &Config{WorkspaceDir: `C:\007-Workspace`}
		if got := c.ResolveWorkspaceDir(); got != `C:\007-Workspace` {
			t.Fatalf("ResolveWorkspaceDir = %q", got)
		}
		c = &Config{WorkspaceDir: `relative\ws`}
		if got := c.ResolveWorkspaceDir(); !filepath.IsAbs(got) || !strings.HasSuffix(got, `relative\ws`) {
			t.Fatalf("ResolveWorkspaceDir(relative) = %q", got)
		}
	} else {
		c := &Config{WorkspaceDir: "/tmp/007-ws"}
		if got := c.ResolveWorkspaceDir(); got != "/tmp/007-ws" {
			t.Fatalf("ResolveWorkspaceDir = %q", got)
		}
	}
}
