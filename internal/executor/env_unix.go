//go:build !windows

package executor

// requiredEnvKeys 是 Unix 登录 Shell 环境必须齐全的键：HOME、PATH 缺失就
// 明确报错，不许静默跑下去重演二号 27 次失败的事故。
func requiredEnvKeys() []string { return []string{"HOME", "PATH"} }
