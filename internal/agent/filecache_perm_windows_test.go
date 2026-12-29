//go:build windows

package agent

import (
	"os"
	"testing"
)

// checkFileCachePerm：Windows 没有 POSIX 权限位（os.WriteFile 的 0600
// 落盘后 Mode().Perm() 显示 0666），只断言缓存文件已落盘。
func checkFileCachePerm(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("缓存文件应存在：%v", err)
	}
}
