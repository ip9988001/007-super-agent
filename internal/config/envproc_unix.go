//go:build !windows

package config

// ApplyEnvFile：Unix 由 systemd 的 EnvironmentFile=/etc/super-agent/.env 把 .env
// 注入进程环境（prompt.MustLoad 需要进程环境里的 PROMPT_KEY），这里保持既有
// 行为、不做重复注入。
func ApplyEnvFile(path string) int { return 0 }
