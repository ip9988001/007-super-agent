//go:build !windows

package registry

import "os"

// executableFile 判断文件是否可执行：Unix 看执行位（任一位为 1 即可）。
func executableFile(info os.FileInfo, path string) bool {
	if info == nil {
		return false
	}
	return info.Mode()&0111 != 0
}
