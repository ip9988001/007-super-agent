//go:build windows

package llm

import (
	"os"
	"testing"
)

// checkPromptDumpPerm：Windows 没有 POSIX 权限位（os.WriteFile 的 0600 在
// Windows 上落盘后 Mode().Perm() 显示 0666），只断言留痕文件存在可读。
func checkPromptDumpPerm(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("stat 留痕文件: %v", err)
	}
}
