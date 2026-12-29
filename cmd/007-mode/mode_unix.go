//go:build !windows

package main

import (
	"os"
	"os/exec"
)

// envPath 是 Unix 上 .env 的默认路径。
func envPath() string { return "/etc/super-agent/.env" }

// isElevated：Unix 看有效 UID 是否为 0（root）。
func isElevated() bool { return os.Geteuid() == 0 }

// restartService 通过 systemctl 重启 super-agent 服务（保持既有实现）。
func restartService() error {
	cmd := exec.Command("systemctl", "restart", "super-agent")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
