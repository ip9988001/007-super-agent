//go:build !windows

package toolbox

// uninstallLocationsFor：非 Windows 没有卸载注册表，返回空。
func uninstallLocationsFor(match string) []string { return nil }
