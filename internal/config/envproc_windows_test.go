//go:build windows

package config

import (
	"os"
	"path/filepath"
	"testing"
)

// ApplyEnvFile：.env 里的键补进进程环境；进程里已存在的键不覆盖。
func TestApplyEnvFileWindows(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	if err := os.WriteFile(p, []byte("SA_TEST_APPLY_KEY=hello\nPATH=should-not-override\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SA_TEST_APPLY_KEY", "")
	_ = os.Unsetenv("SA_TEST_APPLY_KEY") // 让 LookupEnv 认为它不存在；cleanup 会恢复原值
	origPath := os.Getenv("PATH")
	if n := ApplyEnvFile(p); n != 1 {
		t.Fatalf("ApplyEnvFile = %d, want 1", n)
	}
	if got := os.Getenv("SA_TEST_APPLY_KEY"); got != "hello" {
		t.Fatalf("SA_TEST_APPLY_KEY = %q, want hello", got)
	}
	if got := os.Getenv("PATH"); got != origPath {
		t.Fatalf("已存在的 PATH 不应被覆盖")
	}
	if n := ApplyEnvFile(""); n != 0 {
		t.Fatalf("空路径 ApplyEnvFile = %d, want 0", n)
	}
}
