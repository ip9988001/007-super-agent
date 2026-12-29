//go:build !windows

package forge

import (
	"os"
	"path/filepath"
)

// writeWrapperFile 把锻造包装脚本落到 staging（Unix：只有 wrapper.sh，
// 0700 可执行——与 L1 之前行为完全一致）。返回可执行入口路径。
func writeWrapperFile(stageDir, wrapper string) (string, error) {
	wrapperPath := filepath.Join(stageDir, "wrapper.sh")
	if err := os.WriteFile(wrapperPath, []byte(wrapper), 0o700); err != nil {
		return "", err
	}
	return wrapperPath, nil
}
