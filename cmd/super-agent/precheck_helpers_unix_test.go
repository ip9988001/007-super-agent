//go:build !windows

package main

// missingAbsPathForTest 返回一个短的不存在绝对路径（测试用）。
func missingAbsPathForTest() string { return "/no/such/file.txt" }
