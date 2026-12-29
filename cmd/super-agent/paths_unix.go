//go:build !windows

package main

// defaultEnvFile 是 Unix 上可编辑 .env 的默认路径（与 config 的候选一致）。
func defaultEnvFile() string { return "/etc/super-agent/.env" }

// setupLogging：Unix 沿用既有行为（日志走 stderr / systemd journal），不做额外落盘。
// 返回 no-op close（与 Windows 的签名一致）。
func setupLogging(dataDir string) func() { return func() {} }
