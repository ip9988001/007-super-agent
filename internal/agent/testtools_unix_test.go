//go:build !windows

package agent

// 测试用工具 entry_point（Unix）：echo / true / false 都在 PATH 上。
func toolEchoEP() string  { return "echo" }
func toolTrueEP() string  { return "true" }
func toolFalseEP() string { return "false" }
