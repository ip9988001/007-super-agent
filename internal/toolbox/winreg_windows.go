//go:build windows

package toolbox

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// uninstallLocationsFor 在卸载注册表里查找 DisplayName 包含 match 的软件，
// 返回其安装目录/可执行文件所在目录候选（用于 Cheat Engine 7.7 等默认装到
// "C:\Program Files\Cheat Engine" 而非版本号目录的安装器）。
func uninstallLocationsFor(match string) []string {
	match = strings.ToLower(strings.TrimSpace(match))
	if match == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	addDir := func(p string) {
		p = strings.Trim(strings.TrimSpace(p), `"`)
		if p == "" {
			return
		}
		if idx := strings.LastIndex(p, ","); idx > 0 {
			p = strings.TrimSpace(p[:idx])
			p = strings.Trim(p, `"`)
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			p = filepath.Dir(p)
		}
		key := strings.ToLower(filepath.Clean(p))
		if key == "" || seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}
	roots := []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER}
	paths := []string{
		`Software\Microsoft\Windows\CurrentVersion\Uninstall`,
		`Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`,
	}
	for _, root := range roots {
		for _, base := range paths {
			k, err := registry.OpenKey(root, base, registry.READ)
			if err != nil {
				continue
			}
			names, err := k.ReadSubKeyNames(-1)
			if err != nil {
				k.Close()
				continue
			}
			for _, name := range names {
				sub, err := registry.OpenKey(root, base+`\`+name, registry.READ)
				if err != nil {
					continue
				}
				dn, _, _ := sub.GetStringValue("DisplayName")
				if strings.Contains(strings.ToLower(dn), match) {
					if loc, _, err := sub.GetStringValue("InstallLocation"); err == nil {
						addDir(loc)
					}
					if icon, _, err := sub.GetStringValue("DisplayIcon"); err == nil {
						addDir(icon)
					}
					if un, _, err := sub.GetStringValue("UninstallString"); err == nil {
						addDir(un)
					}
				}
				sub.Close()
			}
			k.Close()
		}
	}
	return out
}
