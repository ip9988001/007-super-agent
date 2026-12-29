//go:build windows

package config

import "os"

// ApplyEnvFile 把 .env 文件里的键值补进进程环境（已存在的环境变量不覆盖），
// 返回补进去的键数量（只记数量，不打印键值）。对齐 Linux systemd 的
// EnvironmentFile=/etc/super-agent/.env：prompt.MustLoad 需要进程环境里的
// PROMPT_KEY，而 Windows 服务没有 EnvironmentFile 机制。
func ApplyEnvFile(path string) int {
	if path == "" {
		return 0
	}
	kv, err := parseEnvFile(path)
	if err != nil {
		return 0
	}
	n := 0
	for k, v := range kv {
		if k == "" || v == "" {
			continue
		}
		if _, exists := os.LookupEnv(k); exists {
			continue
		}
		if err := os.Setenv(k, v); err == nil {
			n++
		}
	}
	return n
}
