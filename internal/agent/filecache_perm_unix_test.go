//go:build !windows

package agent

import (
	"os"
	"testing"
)

// checkFileCachePerm：Unix 上缓存文件权限必须是 0600。
func checkFileCachePerm(t *testing.T, path string) {
	t.Helper()
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("缓存文件应 0600：%v %v", err, fi)
	}
}
