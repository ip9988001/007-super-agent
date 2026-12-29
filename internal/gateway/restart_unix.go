//go:build !windows

package gateway

import "os/exec"

// restartService 调度 systemd 在 2 秒后重启 super-agent 服务（让 HTTP 响应先返回）。
// 保持既有实现不变。
func restartService() ([]byte, error) {
	cmd := exec.Command("systemd-run", "--on-active=2", "--unit=super-agent-restart", "systemctl", "restart", "super-agent")
	return cmd.CombinedOutput()
}
