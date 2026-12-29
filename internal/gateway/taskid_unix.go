//go:build !windows

package gateway

import "strings"

// validateTaskID：Unix 沿用既有口径（空值与 >200 长度在 /wake 入口单独校验）。
func validateTaskID(taskID string) error { return nil }

// sanitizePathComponent 把 task_id 清成路径组件安全的串（G2-23 号回执文件名用）：
// "/"、"\"、".." 都换成 "_"，防目录穿越。
func sanitizePathComponent(s string) string {
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	s = strings.ReplaceAll(s, "..", "_")
	return s
}
