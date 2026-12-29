// Package winenv 收敛 Windows 原生适配的入口解析：Linux 绝对路径 → Windows
// 命令名映射、.sh/.py/.js 脚本解释器分流、Git Bash 定位。
//
// 平台隔离：winenv_unix.go 里所有函数都是恒等/空实现，Linux 行为零变化；
// 真正的适配逻辑只在 winenv_windows.go（//go:build windows）。
package winenv

// unixPathAliases 是 registry 里 Linux 绝对入口路径到 Windows 命令名的精确映射。
// 仅覆盖「Linux 路径写法与 Windows 安装后的命令不同名/需要改名」的条目；
// 其余 /usr/local/bin/<x> 这类按 basename 兜底（见 UnixPathAlias）。
var unixPathAliases = map[string]string{
	"/root/super-agent-007/tools/scripts/ghidra-headless.sh": "ghidra",
	"/root/super-agent-007/tools/scripts/lean-ctx-wrapper.sh": "lean-ctx",
	"/root/super-agent-007/tools/dispatch-guard":              "dispatch-guard",
}
