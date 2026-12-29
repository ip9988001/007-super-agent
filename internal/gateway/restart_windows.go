//go:build windows

package gateway

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const restartServiceName = "super-agent"

// restartService 通过 Windows 服务管理器重启 super-agent 服务：
// 发 svc.Stop → 等状态到 Stopped → Start。任何一步失败都返回明确 error。
func restartService() ([]byte, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, fmt.Errorf("连接 Windows 服务管理器失败: %w", err)
	}
	defer m.Disconnect()
	s, err := m.OpenService(restartServiceName)
	if err != nil {
		return nil, fmt.Errorf("打开服务 %s 失败: %w", restartServiceName, err)
	}
	defer s.Close()

	deadline := time.Now().Add(30 * time.Second)
	// 1) 发 Stop（服务已在停止中则只等；StartPending/过渡态重试到超时）。
	for {
		st, qerr := s.Query()
		if qerr != nil {
			return nil, fmt.Errorf("查询服务 %s 状态失败: %w", restartServiceName, qerr)
		}
		if st.State == svc.Stopped {
			break
		}
		if st.State != svc.StopPending {
			if _, cerr := s.Control(svc.Stop); cerr == nil {
				break
			} else if time.Now().After(deadline) {
				return nil, fmt.Errorf("停止服务 %s 失败: %w", restartServiceName, cerr)
			}
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("等待服务 %s 接受停止超时（当前状态 %d）", restartServiceName, st.State)
		}
		time.Sleep(400 * time.Millisecond)
	}
	// 2) 等到确实 Stopped。
	for {
		st, qerr := s.Query()
		if qerr != nil {
			return nil, fmt.Errorf("查询服务 %s 状态失败: %w", restartServiceName, qerr)
		}
		if st.State == svc.Stopped {
			break
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("等待服务 %s 停止超时（当前状态 %d）", restartServiceName, st.State)
		}
		time.Sleep(400 * time.Millisecond)
	}
	// 3) 启动。
	if err := s.Start(); err != nil {
		return nil, fmt.Errorf("启动服务 %s 失败: %w", restartServiceName, err)
	}
	return []byte("service " + restartServiceName + " restarted"), nil
}
