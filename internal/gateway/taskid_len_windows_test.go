//go:build windows

package gateway

// taskIDHardLimitForTest：Windows 的 task_id 长度上限（validateTaskID：>120 拒绝）。
func taskIDHardLimitForTest() int { return maxTaskIDLen }
