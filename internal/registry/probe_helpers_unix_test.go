//go:build !windows

package registry

import "os/exec"

// probeEchoEntryPoint 是探针测试里「一定在 PATH 上的命令」（带参数形式）。
func probeEchoEntryPoint() string { return "echo hi" }

// probeEchoCmd 是探针测试里「一定在 PATH 上的命令」（裸命令形式）。
func probeEchoCmd() string { return "echo" }

// probeExecFileName / probeNonExecFileName 返回平台上可执行 / 不可执行的脚本文件名。
// Unix 看执行位，所以两者同名，靠写入权限 0755 / 0644 区分。
func probeExecFileName(base string) string    { return base + ".sh" }
func probeNonExecFileName(base string) string { return base + ".sh" }

// python3ProbeCommand 返回可用于 "python3 -c" 探针的 python3；实际跑一次
// import json 确认可用（没有或不可用时返回空）。
func python3ProbeCommand() string {
	if err := exec.Command("python3", "-c", "import json").Run(); err != nil {
		return ""
	}
	return "python3"
}
