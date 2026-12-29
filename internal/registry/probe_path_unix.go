//go:build !windows

package registry

import (
	"fmt"
	"os"
)

// probePathEntry 是 Unix 上 cli 条目「路径形式入口」的探针：文件存在且可执行
// （任一位 +x）。与 L1 之前行为完全一致。
func probePathEntry(first string) error {
	info, err := os.Stat(first)
	if err != nil {
		return fmt.Errorf("registry probe: entry_point %q 不存在: %v", first, err)
	}
	// 2026-12-04：存在不等于能跑。cli 的绝对路径必须是可执行文件，
	// 否则执行器 exec 直接 permission denied——探针放过就是假 verified
	// （cap-code-ghidra 之前 entry_point 写错、路径不存在也标了 verified）。
	if info.IsDir() || !executableFile(info, first) {
		return fmt.Errorf("registry probe: entry_point %q 不可执行（mode %s）", first, info.Mode())
	}
	return nil
}

// probeInterpreter 在 Unix 上不额外检查解释器（shebang 由内核处理）。
func probeInterpreter(string) error { return nil }

// resolveServiceEntryPath 在 Unix 上原样返回（相对路径按进程 cwd 解析，
// 与 Linux 部署 systemd WorkingDirectory=仓库根 的口径一致）。
func resolveServiceEntryPath(first string) string { return first }
