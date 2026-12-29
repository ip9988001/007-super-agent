//go:build windows

package executor

// requiredEnvKeys 是 Windows 登录环境必须齐全的键：USERPROFILE、PATH 缺失
// 就明确报错（Windows 没有 HOME，用户目录用 USERPROFILE）。
func requiredEnvKeys() []string { return []string{"USERPROFILE", "PATH"} }
