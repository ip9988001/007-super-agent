//go:build windows

package selfevolve

// selfEvolveValidEntryPoint 返回一个探针必过的新 entry_point（Windows：
// true 不是可执行文件，用 cmd /c exit 0 等价命令）。
func selfEvolveValidEntryPoint() string { return "cmd /c exit 0" }
