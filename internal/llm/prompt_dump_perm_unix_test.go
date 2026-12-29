//go:build !windows

package llm

import (
	"os"
	"testing"
)

// checkPromptDumpPerm：Unix 上留痕文件权限必须是 0600。
func checkPromptDumpPerm(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("文件权限 = %o, want 600", perm)
	}
}
