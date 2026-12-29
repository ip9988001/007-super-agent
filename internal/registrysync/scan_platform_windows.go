//go:build windows

package registrysync

import (
	"os"
	"path/filepath"
	"strings"
)

// platformScanDirs 返回 Windows 上要扫的工具目录：%LOCALAPPDATA%\Programs、
// WinGet Links、scoop shims、npm 全局、用户 .local\bin、Go bin、chocolatey、
// C:\tools（含一层子目录与其 bin）。%LOCALAPPDATA%\Microsoft\WindowsApps
// 是商店占位 stub，不扫。
func platformScanDirs() []string {
	var dirs []string
	add := func(p string) {
		if p != "" {
			dirs = append(dirs, filepath.Clean(p))
		}
	}
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		add(filepath.Join(v, "Programs"))
		add(filepath.Join(v, "Microsoft", "WinGet", "Links"))
		add(filepath.Join(v, "Programs", "Git", "cmd"))
	}
	if v := os.Getenv("USERPROFILE"); v != "" {
		add(filepath.Join(v, "scoop", "shims"))
		add(filepath.Join(v, ".local", "bin"))
		add(filepath.Join(v, "go", "bin"))
		add(filepath.Join(v, ".cargo", "bin"))
	}
	if v := os.Getenv("APPDATA"); v != "" {
		add(filepath.Join(v, "npm"))
	}
	if v := os.Getenv("ProgramFiles"); v != "" {
		add(filepath.Join(v, "Git", "cmd"))
	}
	if v := os.Getenv("ProgramData"); v != "" {
		add(filepath.Join(v, "chocolatey", "bin"))
	}
	// C:\tools：安装器默认工具目录（C:\tools\<tool>、C:\tools\<tool>\bin、
	// C:\tools\bin 以及 C:\tools\PortableGit\cmd 这类自带 cmd 的布局）。
	for _, root := range []string{`C:\tools`, filepath.Join(os.Getenv("ProgramData"), "super-agent", "tools")} {
		add(root)
		add(filepath.Join(root, "bin"))
		if sub, err := os.ReadDir(root); err == nil {
			for _, d := range sub {
				if !d.IsDir() {
					continue
				}
				dir := filepath.Join(root, d.Name())
				add(dir)
				add(filepath.Join(dir, "bin"))
				add(filepath.Join(dir, "cmd"))
			}
		}
	}
	return dirs
}

// scanNameKey 是扫描去重/黑名单用的文件名键（Windows 小写 + 去 exe/cmd/bat/com 扩展名）。
func scanNameKey(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range []string{".exe", ".cmd", ".bat", ".com"} {
		lower = strings.TrimSuffix(lower, ext)
	}
	return lower
}

// scanIsExecutable 判断扫描到的文件是否可执行（Windows 按扩展名）。
func scanIsExecutable(_ os.FileInfo, path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".com", ".bat", ".cmd":
		return true
	}
	return false
}
