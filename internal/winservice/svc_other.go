//go:build !windows

package winservice

import "errors"

// ErrUnsupported 表示当前平台没有 Windows 服务控制管理器（SCM）。
var ErrUnsupported = errors.New("winservice: Windows service control is only available on Windows")

// IsWindowsService 在非 Windows 上恒 false。
func IsWindowsService() bool { return false }

// Run 在非 Windows 上直接返回 ErrUnsupported（Linux 由 systemd 托管，见 install/super-agent.service）。
func Run(name string, lc Lifecycle) error { return ErrUnsupported }
