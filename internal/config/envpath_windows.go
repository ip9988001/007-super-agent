//go:build windows

package config

import (
	"os"
	"path/filepath"
	"strings"
)

// DefaultEnvCandidates 是 Windows 上 .env 的默认查找顺序：
// %ProgramData%\super-agent\.env → <exeDir>\config\.env → .\.env（去重）。
// 调用方先把 SUPER_AGENT_ENV 放在最前面。
func DefaultEnvCandidates() []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		p = filepath.Clean(p)
		key := strings.ToLower(p)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}
	if pd := os.Getenv("ProgramData"); pd != "" {
		add(filepath.Join(pd, "super-agent", ".env"))
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		add(filepath.Join(filepath.Dir(exe), "config", ".env"))
	}
	add("./.env")
	return out
}

// DefaultDataDir 是 Windows 上的默认数据目录：%ProgramData%\super-agent\data；
// ProgramData 为空时退回 <exeDir>\data。
func DefaultDataDir() string {
	if pd := os.Getenv("ProgramData"); pd != "" {
		return filepath.Join(pd, "super-agent", "data")
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return filepath.Join(filepath.Dir(exe), "data")
	}
	return "./data"
}

// DefaultWorkspaceDir 默认空 = 不启用工作区（旧行为：不切 cwd、不做路径围栏，整机可用）。
// 需要时仍可用 .env 的 WORKSPACE_DIR 显式开启（安装参数 -WorkspaceDir 同理）。
func DefaultWorkspaceDir() string { return "" }

// EnvPermTooOpen：Windows 的权限模型不是 POSIX mode bits，恒 false。
func EnvPermTooOpen(fi os.FileInfo) bool { return false }
