//go:build windows

package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// writeReadCounterTool 写一个"读文件 + 计数"工具（跨任务缓存测试用），
// 返回它作为 entry_point 的字符串。Windows 上不能靠 .ps1（默认执行策略
// Restricted 会拦脚本文件），改用 .cmd 批处理：
// 每次真跑往 counter 追加一行 x，再用 type 把 %1 指向的文件原样吐到 stdout。
func writeReadCounterTool(t *testing.T, dir, counter string) string {
	t.Helper()
	script := filepath.Join(dir, "readcount.cmd")
	body := "@echo off\r\n" +
		"echo x>>\"" + counter + "\"\r\n" +
		"type \"%~1\"\r\n"
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return "cmd /c " + script
}
