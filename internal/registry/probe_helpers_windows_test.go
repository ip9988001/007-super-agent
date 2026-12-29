//go:build windows

package registry

import "os/exec"

// probeEchoEntryPoint 是探针测试里「一定在 PATH 上的命令」（带参数形式）。
// Windows 的 echo 是 cmd 内建命令，不是独立可执行文件，所以用 cmd /c echo。
func probeEchoEntryPoint() string { return "cmd /c echo hi" }

// probeEchoCmd 是探针测试里「一定在 PATH 上的命令」（裸命令形式）。
func probeEchoCmd() string { return "cmd" }

// probeExecFileName / probeNonExecFileName 返回平台上可执行 / 不可执行的脚本文件名。
// Windows 按扩展名判可执行：.cmd 可执行，.txt 不可执行。
func probeExecFileName(base string) string    { return base + ".cmd" }
func probeNonExecFileName(base string) string { return base + ".txt" }

// python3ProbeCommand：Windows 上 PATH 里的 python3.exe 可能是 Microsoft Store
// 的占位 stub（运行返回 9009），这里实跑一次 import json 确认真可用；不可用返回空。
func python3ProbeCommand() string {
	p, err := exec.LookPath("python3")
	if err != nil {
		return ""
	}
	if err := exec.Command(p, "-c", "import json").Run(); err != nil {
		return ""
	}
	return "python3"
}
