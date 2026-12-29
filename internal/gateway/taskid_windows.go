//go:build windows

package gateway

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxTaskIDLen 是 Windows 上 task_id 作为单个路径组件的长度上限（字符数）。
const maxTaskIDLen = 120

// winReservedNames 是 DOS 保留设备名：不能作为文件名/目录名（含 NAME.ext 形式）。
var winReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// validateTaskID 校验 task_id 能作为 Windows 文件名/路径组件使用：
// 非空；不是 "." / ".."；不含 <>:"/\|?* 与控制字符；不以点或空格结尾；
// 不是 DOS 保留设备名（CON/PRN/AUX/NUL/COM1-9/LPT1-9，含 NAME.ext 形式）；
// 长度 ≤ 120 字符。
func validateTaskID(taskID string) error {
	if taskID == "" {
		return errors.New("invalid task_id: empty")
	}
	if taskID == "." || taskID == ".." {
		return errors.New("invalid task_id: dot path")
	}
	if utf8.RuneCountInString(taskID) > maxTaskIDLen {
		return fmt.Errorf("invalid task_id: longer than %d characters", maxTaskIDLen)
	}
	for _, r := range taskID {
		if r < 0x20 || r == 0x7f {
			return errors.New("invalid task_id: control character")
		}
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			return fmt.Errorf("invalid task_id: illegal character %q", r)
		}
	}
	if strings.HasSuffix(taskID, ".") || strings.HasSuffix(taskID, " ") {
		return errors.New("invalid task_id: trailing dot or space")
	}
	// DOS 保留设备名：取第一个 '.' 之前的部分比较（NAME.ext 形式同样保留）。
	stem := taskID
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	if winReservedNames[strings.ToUpper(strings.TrimSpace(stem))] {
		return fmt.Errorf("invalid task_id: reserved device name %q", stem)
	}
	return nil
}

// sanitizePathComponent 把任意 task_id 清成 Windows 文件系统安全的路径组件：
// 非法字符 <>:"/\|?* 与控制字符替换为 "_"，".." 替换为 "_"，去掉尾随点/空格，
// 保留名加前缀 "_"（CON → _CON），超长截到 120 字符，空串回退 "notask"。
func sanitizePathComponent(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x20 || r == 0x7f:
			b.WriteRune('_')
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.ReplaceAll(b.String(), "..", "_")
	out = strings.TrimRight(out, ". ")
	if out == "" {
		return "notask"
	}
	stem := out
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	if winReservedNames[strings.ToUpper(strings.TrimSpace(stem))] {
		out = "_" + out
	}
	if rs := []rune(out); len(rs) > maxTaskIDLen {
		out = string(rs[:maxTaskIDLen])
		out = strings.TrimRight(out, ". ")
		if out == "" {
			return "notask"
		}
	}
	return out
}
