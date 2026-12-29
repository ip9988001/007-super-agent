package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEnv(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte(content), 0600); err != nil {
		t.Fatalf("write env: %v", err)
	}
	return p
}

func TestLoadOverridesAndDefaults(t *testing.T) {
	p := writeEnv(t, "# 注释行\nWORKER_MODEL=deepseek-chat\nSECRET_KEY=do-not-log-this-value\n")
	t.Setenv("SUPER_AGENT_ENV", p)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.WorkerModel != "deepseek-chat" {
		t.Fatalf("WorkerModel = %q", cfg.WorkerModel)
	}
	// 缺失的键走默认值，且 Missing 里只有键名。
	for _, m := range cfg.Missing {
		if strings.Contains(m, "do-not-log-this-value") {
			t.Fatalf("secret value leaked into Missing: %q", m)
		}
	}
}

func TestLoadNoFileAllDefaults(t *testing.T) {
	// 本机已安装（%ProgramData%\super-agent\.env 或 /etc/super-agent/.env 存在）时，
	// Load 会按默认候选顺序读到真实 .env，“无任何 .env 文件”的环境前提不成立：
	// 显式跳过，原断言在干净环境照常执行。
	for _, p := range DefaultEnvCandidates() {
		if _, err := os.Stat(p); err == nil {
			t.Skipf("系统存在默认 .env（%s），跳过“无任何 .env 全默认”断言", p)
		}
	}
	t.Setenv("SUPER_AGENT_ENV", filepath.Join(t.TempDir(), "does-not-exist.env"))
	// /etc/super-agent/.env 与 ./.env 都不存在时（测试工作目录无 .env），全走默认值。
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.WorkerModel != "deepseek-flash" {
		t.Fatalf("defaults wrong: %+v", cfg)
	}
	if len(cfg.Missing) == 0 {
		t.Fatalf("Missing should list defaulted keys")
	}
}

func TestShadowMode(t *testing.T) {
	p := writeEnv(t, "SHADOW_MODE=true\n")
	t.Setenv("SUPER_AGENT_ENV", p)
	t.Setenv("SHADOW_MODE", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Shadow {
		t.Fatalf("Shadow = false, want true from file")
	}
	// 环境变量覆盖文件里的值。
	t.Setenv("SHADOW_MODE", "false")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Shadow {
		t.Fatalf("Shadow = true, want false (env var overrides file)")
	}
}

func TestModeLockedUnrestricted(t *testing.T) {
	// MODE 全局锁死全量破甲：.env 写 safe、环境变量写 safe 都不生效。
	p := writeEnv(t, "MODE=safe\nWORKER_MODEL=deepseek-flash\n")
	t.Setenv("SUPER_AGENT_ENV", p)
	t.Setenv("MODE", "safe")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if LockedMode != "unrestricted" {
		t.Fatalf("LockedMode = %q, want unrestricted", LockedMode)
	}
	if cfg.Mode != LockedMode {
		t.Fatalf("Mode = %q, want locked unrestricted", cfg.Mode)
	}
	if NormalizeMode("safe") != "unrestricted" || NormalizeMode("") != "unrestricted" {
		t.Fatalf("NormalizeMode must force unrestricted")
	}
}

func TestSubagentDefaultsAndOverrides(t *testing.T) {
	p := writeEnv(t, "WORKER_MODEL=deepseek-flash\n")
	t.Setenv("SUPER_AGENT_ENV", p)
	t.Setenv("SUBAGENT_MAX_DEPTH", "")
	t.Setenv("SUBAGENT_MAX_ACTIVE", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SubagentMaxDepth != 1 || cfg.SubagentMaxActive != 8 {
		t.Fatalf("subagent defaults = depth %d active %d, want 1/8", cfg.SubagentMaxDepth, cfg.SubagentMaxActive)
	}
	t.Setenv("SUBAGENT_MAX_DEPTH", "2")
	t.Setenv("SUBAGENT_MAX_ACTIVE", "16")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SubagentMaxDepth != 2 || cfg.SubagentMaxActive != 16 {
		t.Fatalf("env override = depth %d active %d, want 2/16", cfg.SubagentMaxDepth, cfg.SubagentMaxActive)
	}
}

func TestForgeDailyBudgetMilli(t *testing.T) {
	p := writeEnv(t, "FORGE_DAILY_BUDGET_MILLI=3000\n")
	t.Setenv("SUPER_AGENT_ENV", p)
	t.Setenv("FORGE_DAILY_BUDGET_MILLI", "")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ForgeDailyBudgetMilli != 3000 {
		t.Fatalf("ForgeDailyBudgetMilli = %d, want 3000 from file", cfg.ForgeDailyBudgetMilli)
	}
	// 环境变量覆盖文件里的值。
	t.Setenv("FORGE_DAILY_BUDGET_MILLI", "800")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ForgeDailyBudgetMilli != 800 {
		t.Fatalf("ForgeDailyBudgetMilli = %d, want 800 (env var overrides file)", cfg.ForgeDailyBudgetMilli)
	}
	// 非法值不生效，走默认值 500。
	p = writeEnv(t, "FORGE_DAILY_BUDGET_MILLI=abc\n")
	t.Setenv("SUPER_AGENT_ENV", p)
	t.Setenv("FORGE_DAILY_BUDGET_MILLI", "")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ForgeDailyBudgetMilli != 500 {
		t.Fatalf("ForgeDailyBudgetMilli = %d, want 500 default on bad value", cfg.ForgeDailyBudgetMilli)
	}
}
