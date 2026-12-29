//go:build !windows

package gateway

// taskIDHardLimitForTest：Unix 的 task_id 长度上限（050 号口径：>200 拒绝）。
func taskIDHardLimitForTest() int { return 200 }
