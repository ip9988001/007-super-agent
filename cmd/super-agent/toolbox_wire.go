package main

import (
	"context"
	"fmt"
	"log"
	"sync"

	"007-super-agent/internal/gateway"
	"007-super-agent/internal/toolbox"
)

// toolboxView 把 toolbox.Manager 适配成网关 ToolboxView：
// GET /toolbox/check 实时检测；POST /toolbox/install 后台下载部署，进度经 SSE 广播。
type toolboxView struct {
	mgr     *toolbox.Manager
	publish func(ev map[string]any)

	mu   sync.Mutex
	busy bool
}

var _ gateway.ToolboxView = (*toolboxView)(nil)

func newToolboxView(mgr *toolbox.Manager, publish func(ev map[string]any)) *toolboxView {
	return &toolboxView{mgr: mgr, publish: publish}
}

func toolboxEventMap(ev toolbox.Event) map[string]any {
	m := map[string]any{
		"id":      ev.ID,
		"name":    ev.Name,
		"stage":   ev.Stage,
		"message": ev.Message,
		"ok":      ev.OK,
	}
	if ev.Percent > 0 {
		m["percent"] = ev.Percent
	}
	return m
}

const toolboxNeedAdminMsg = "安装器类需要管理员权限：请运行 007 安装目录下的 install-all-tools.bat（只需一次 UAC 授权），或以管理员身份运行"

func (v *toolboxView) Check() any {
	rep := v.mgr.Check(context.Background())
	v.mu.Lock()
	rep.Installing = v.busy
	v.mu.Unlock()
	return rep
}

func (v *toolboxView) Install(req gateway.ToolboxInstallRequest) error {
	// 安装器类静默安装需要提升权限：未提权时提前给出明确中文提示（不影响仅下载）。
	if !req.DownloadOnly && !toolbox.IsElevated() {
		needAdmin := false
		if req.All {
			rep := v.mgr.Check(context.Background())
			for _, st := range rep.Items {
				if st.Kind == "installer" && st.Status != "ok" {
					needAdmin = true
					break
				}
			}
		} else {
			for _, id := range req.IDs {
				if it := v.mgr.Item(id); it != nil && it.Kind == "installer" {
					needAdmin = true
					break
				}
			}
		}
		if needAdmin {
			return fmt.Errorf("%s", toolboxNeedAdminMsg)
		}
	}

	v.mu.Lock()
	if v.busy {
		v.mu.Unlock()
		return fmt.Errorf("已有工具安装任务在运行，请等待完成")
	}
	v.busy = true
	v.mu.Unlock()

	go func() {
		defer func() {
			v.mu.Lock()
			v.busy = false
			v.mu.Unlock()
		}()
		res := v.mgr.Install(context.Background(), toolbox.InstallOptions{
			IDs:          req.IDs,
			AllMissing:   req.AllMissing,
			All:          req.All,
			DownloadOnly: req.DownloadOnly,
			Progress: func(ev toolbox.Event) {
				if v.publish != nil {
					v.publish(toolboxEventMap(ev))
				}
			},
		})
		log.Printf("toolbox install done: attempted=%d installed=%d failed=%d skipped=%d",
			res.Attempted, res.Installed, res.Failed, res.Skipped)
		for _, e := range res.Errors {
			log.Printf("toolbox install error: %s", e)
		}
	}()
	return nil
}
