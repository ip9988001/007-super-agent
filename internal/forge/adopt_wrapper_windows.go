//go:build windows

package forge

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"007-super-agent/internal/winenv"
)

// writeWrapperFile 把锻造包装脚本落到 staging 并返回 Windows 上可直接执行的
// 入口路径：
//   - 内容是 PowerShell（#Requires / param( / $PSVersionTable 等）→ wrapper.ps1
//     （带 UTF-8 BOM，PowerShell 5.1 才能正确读中文）；
//   - 其余按 shell 包装处理：保留 wrapper.sh（0700 只是语义占位），另写
//     wrapper.cmd 用 Git Bash 调用它（Windows 不能直接 CreateProcess .sh）。
func writeWrapperFile(stageDir, wrapper string) (string, error) {
	if looksPowerShell(wrapper) {
		p := filepath.Join(stageDir, "wrapper.ps1")
		// UTF-8 BOM：Windows PowerShell 5.1 对无 BOM 的 UTF-8 按 ANSI 解码。
		body := append([]byte{0xEF, 0xBB, 0xBF}, []byte(wrapper)...)
		if err := os.WriteFile(p, body, 0o600); err != nil {
			return "", err
		}
		return p, nil
	}
	shPath := filepath.Join(stageDir, "wrapper.sh")
	if err := os.WriteFile(shPath, []byte(wrapper), 0o700); err != nil {
		return "", err
	}
	bash := winenv.GitBash()
	if bash == "" {
		bash = "bash"
	}
	cmdPath := filepath.Join(stageDir, "wrapper.cmd")
	cmd := fmt.Sprintf("@echo off\r\nsetlocal\r\n\"%s\" \"%%~dp0wrapper.sh\" %%*\r\nexit /b %%ERRORLEVEL%%\r\n", bash)
	if err := os.WriteFile(cmdPath, []byte(cmd), 0o600); err != nil {
		return "", err
	}
	return cmdPath, nil
}

// looksPowerShell 粗判包装脚本是否 PowerShell：看 #Requires、param( 开头、
// $PSVersionTable / Write-Output / Get- 等特征。
func looksPowerShell(s string) bool {
	t := strings.TrimSpace(strings.TrimPrefix(s, "\ufeff"))
	lower := strings.ToLower(t)
	switch {
	case strings.HasPrefix(lower, "#requires"):
		return true
	case strings.HasPrefix(lower, "param("), strings.HasPrefix(lower, "param ("):
		return true
	case strings.Contains(lower, "$psversiontable"), strings.Contains(lower, "write-output"),
		strings.Contains(lower, "get-childitem"), strings.Contains(lower, "set-strictmode"):
		return true
	}
	return false
}
