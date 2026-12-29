//go:build !windows

package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// writeReadCounterTool 写一个"读脚本 + 计数"工具（跨任务缓存测试用），
// 返回它作为 entry_point 的字符串。Unix 版保持原 sh 脚本不变。
func writeReadCounterTool(t *testing.T, dir, counter string) string {
	t.Helper()
	script := filepath.Join(dir, "readcount.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho x >> "+counter+"\ncat \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}
