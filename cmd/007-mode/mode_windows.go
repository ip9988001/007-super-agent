//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const serviceName = "super-agent"

// envPath 是 Windows 上 .env 的默认路径：%ProgramData%\super-agent\.env
// （ProgramData 缺失时退回 <exeDir>\config\.env）。
func envPath() string {
	if pd := os.Getenv("ProgramData"); pd != "" {
		return filepath.Join(pd, "super-agent", ".env")
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		return filepath.Join(filepath.Dir(exe), "config", ".env")
	}
	return filepath.Join(".", "config", ".env")
}

// isElevated 检查当前进程令牌是否已提升（管理员）。
func isElevated() bool {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}

// restartService 通过 Windows 服务管理器重启 super-agent 服务：Stop → 等 Stopped → Start。
func restartService() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接 Windows 服务管理器失败: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("打开服务 %s 失败: %w", serviceName, err)
	}
	defer s.Close()

	deadline := time.Now().Add(30 * time.Second)
	for {
		st, qerr := s.Query()
		if qerr != nil {
			return fmt.Errorf("查询服务 %s 状态失败: %w", serviceName, qerr)
		}
		if st.State == svc.Stopped {
			break
		}
		if st.State != svc.StopPending {
			if _, cerr := s.Control(svc.Stop); cerr == nil {
				break
			} else if time.Now().After(deadline) {
				return fmt.Errorf("停止服务 %s 失败: %w", serviceName, cerr)
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待服务 %s 接受停止超时（当前状态 %d）", serviceName, st.State)
		}
		time.Sleep(400 * time.Millisecond)
	}
	for {
		st, qerr := s.Query()
		if qerr != nil {
			return fmt.Errorf("查询服务 %s 状态失败: %w", serviceName, qerr)
		}
		if st.State == svc.Stopped {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("等待服务 %s 停止超时（当前状态 %d）", serviceName, st.State)
		}
		time.Sleep(400 * time.Millisecond)
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("启动服务 %s 失败: %w", serviceName, err)
	}
	return nil
}
