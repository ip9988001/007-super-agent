//go:build !windows

package winenv

import (
	"path/filepath"
	"strings"
)

// ArgvRuntimeKind 在 Unix 上按文件名/扩展名判断运行时（大小写不敏感）：
// bash / python / node；无法判断返回 ""。
func ArgvRuntimeKind(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	first := argv[0]
	base := strings.ToLower(filepath.Base(first))
	base = strings.TrimSuffix(base, ".exe") // 容忍模型/脚本写 Windows 风格解释器名
	switch base {
	case "bash", "sh":
		return "bash"
	case "python", "python3":
		return "python"
	case "node":
		return "node"
	}
	switch strings.ToLower(filepath.Ext(first)) {
	case ".sh", ".bash":
		return "bash"
	case ".py":
		return "python"
	case ".js", ".cjs", ".mjs":
		return "node"
	}
	return ""
}

// AdaptArgv 在 Unix 上是恒等变换（Linux 行为不变）。
func AdaptArgv(argv []string) []string { return argv }

// GitBash 在 Unix 上不适用（空串）。
func GitBash() string { return "" }

// Python 在 Unix 上不适用（空串）。
func Python() string { return "" }

// Node 在 Unix 上不适用（空串）。
func Node() string { return "" }

// PowerShell 在 Unix 上不适用（空串）。
func PowerShell() string { return "" }

// IsUnixAbsolute 在 Unix 上不参与入口改写。
func IsUnixAbsolute(string) bool { return false }

// UnixPathAlias 在 Unix 上不做映射。
func UnixPathAlias(string) (string, bool) { return "", false }
