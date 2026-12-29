//go:build !windows

package registrysync

import (
	"os"
	"path/filepath"
	"strings"
)

// platformScanDirs 返回 Unix 上要扫的"装工具"目录。
func platformScanDirs() []string {
	dirs := []string{"/usr/local/bin", "/root/.local/bin"}
	// /opt 只扫一层 bin 目录（camoufox/ghidra 这类），不递归整个 /opt。
	if sub, err := os.ReadDir("/opt"); err == nil {
		for _, d := range sub {
			if d.IsDir() {
				dirs = append(dirs, filepath.Join("/opt", d.Name(), "bin"))
			}
		}
	}
	// pipx / npm 全局 bin（用户装的 CLI 常落在这）。
	if sub, err := os.ReadDir("/root/.local/pipx/venvs"); err == nil {
		for _, d := range sub {
			if d.IsDir() {
				dirs = append(dirs, filepath.Join("/root/.local/pipx/venvs", d.Name(), "bin"))
			}
		}
	}
	dirs = append(dirs, "/usr/local/lib/node_modules/.bin", "/root/.npm-global/bin")
	return dirs
}

// scanNameKey 是扫描去重/黑名单用的文件名键（Unix 仅小写）。
func scanNameKey(name string) string { return strings.ToLower(name) }

// scanIsExecutable 判断扫描到的文件是否可执行（Unix 看执行位）。
func scanIsExecutable(fi os.FileInfo, _ string) bool { return fi.Mode()&0o111 != 0 }
