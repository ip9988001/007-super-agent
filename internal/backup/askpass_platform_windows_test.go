//go:build windows

package backup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// checkAskpassPlatform 是 Windows 平台断言：askpass 必须是 .cmd 批处理，
// 且能被真实调用（git 会把提示串作为参数传入），原样输出环境变量里的 Token。
func checkAskpassPlatform(t *testing.T, path string, _ []byte) {
	t.Helper()
	if st, err := os.Stat(path); err != nil {
		t.Fatalf("stat askpass: %v", err)
	} else if st.IsDir() {
		t.Fatalf("askpass 路径是目录：%s", path)
	}
	if !strings.EqualFold(filepath.Ext(path), ".cmd") {
		t.Fatalf("Windows askpass 必须是 .cmd 批处理，得 %q", path)
	}
	// 真实调用：cmd /c <askpass> "<提示串>"，stdout 必须只有环境变量里的 Token 值
	// （脚本本身不固化 Token，Token 只从 SUPER_AGENT_GIT_TOKEN 读取）。
	cmd := exec.Command("cmd", "/c", path, "Username for 'https://github.com': ")
	cmd.Env = append(os.Environ(), "SUPER_AGENT_GIT_TOKEN=SECRET-TOKEN-123")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("调用 askpass 失败: %v（输出 %q）", err, string(out))
	}
	if got := strings.TrimSpace(string(out)); got != "SECRET-TOKEN-123" {
		t.Fatalf("askpass 应输出环境变量 SUPER_AGENT_GIT_TOKEN 的值，得 %q", got)
	}
}
