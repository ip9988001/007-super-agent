//go:build windows

package backup

import "os"

// askpassTempPattern 是临时 GIT_ASKPASS 脚本的文件名模式（Windows：cmd 批处理，
// Git for Windows 通过 cmd.exe 执行 .cmd）。
func askpassTempPattern() string { return "sa007-askpass-*.cmd" }

// askpassScriptBody 是 Windows askpass 脚本内容：只 echo 环境变量，脚本本身
// 不含 Token 值。GIT_ASKPASS 会把提示串（如 "Username for ..."）当参数传入，
// 批处理忽略参数，与 Unix 版 printf 语义一致。
func askpassScriptBody() string {
	return "@echo off\r\necho %SUPER_AGENT_GIT_TOKEN%\r\n"
}

// askpassFileMode 是 Windows askpass 脚本权限：Windows 无 Unix 执行位，
// chmod 只影响只读属性，0600 为语义占位（文件仅当前用户可读写）。
func askpassFileMode() os.FileMode { return 0o600 }
