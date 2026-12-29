//go:build windows

package toolbox

import "golang.org/x/sys/windows"

// IsElevated 返回当前进程是否以管理员（提升令牌）运行。
// Windows 服务（LocalSystem）与通过 UAC 提权的进程返回 true。
func IsElevated() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}
