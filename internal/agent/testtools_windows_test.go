//go:build windows

package agent

// 测试用工具 entry_point（Windows）：echo/true/false 是 shell 内建命令，
// 不是可执行文件，这里用 cmd /c 的等价命令（探针与执行器都能跑）。
func toolEchoEP() string  { return "cmd /c echo" }
func toolTrueEP() string  { return "cmd /c exit 0" }
func toolFalseEP() string { return "cmd /c exit 1" }
