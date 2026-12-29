//go:build windows

package registry

import (
	"os"
	"path/filepath"
	"strings"

	"007-super-agent/internal/winenv"
)

// executableFile 判断文件在 Windows 上是否可直接执行/可由解释器执行：
// Windows 没有 Unix 执行位，按扩展名判——原生 .exe/.com/.bat/.cmd/.ps1，
// 脚本 .sh（Git Bash）/ .py（python 或 python3 shim）/ .js/.cjs/.mjs（node）；
// 无扩展名的仓库脚本（claude-seo、lean-ctx、dispatch-guard 等）按 shebang 判。
// 目录、带非脚本扩展名的文件（.txt/.json…）都不算可执行。
// 解释器是否真的可用由 probeInterpreter 另查。
func executableFile(info os.FileInfo, path string) bool {
	if info == nil || info.IsDir() {
		return false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".com", ".bat", ".cmd", ".ps1":
		return true
	}
	return winenv.ScriptKind(path) != ""
}
