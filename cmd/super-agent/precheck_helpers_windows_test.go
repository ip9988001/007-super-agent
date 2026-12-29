//go:build windows

package main

// missingAbsPathForTest 返回一个短的不存在绝对路径（测试用）。
func missingAbsPathForTest() string { return `C:\no-such-007-dir\no\such\file.txt` }
