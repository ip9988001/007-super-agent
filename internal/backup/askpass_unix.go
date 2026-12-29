//go:build !windows

package backup

import "os"

// askpassTempPattern 是临时 GIT_ASKPASS 脚本的文件名模式（Unix：sh 脚本）。
func askpassTempPattern() string { return "sa007-askpass-*.sh" }

// askpassScriptBody 是 Unix askpass 脚本内容：只从环境变量取 Token，
// 脚本本身不含 Token 值。
func askpassScriptBody() string {
	return "#!/bin/sh\nprintf '%s\\n' \"$SUPER_AGENT_GIT_TOKEN\"\n"
}

// askpassFileMode 是 Unix askpass 脚本权限（仅属主可读写执行）。
func askpassFileMode() os.FileMode { return 0o700 }
