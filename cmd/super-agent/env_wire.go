package main

import (
	"context"
	"log"
	"sync"
	"time"

	"007-super-agent/internal/gateway"
	"007-super-agent/internal/toolenv"
)

// envView 把 toolenv.Manager 适配成网关的 EnvView（GET /env/doctor、
// POST /env/repair），并负责把补装进度通过 SSE 广播出去。
type envView struct {
	mgr     *toolenv.Manager
	workDir string
	publish func(ev map[string]any)

	mu        sync.Mutex
	repairing bool
	last      toolenv.Report
	lastAt    time.Time
}

var _ gateway.EnvView = (*envView)(nil)

func newEnvView(mgr *toolenv.Manager, workDir string, publish func(ev map[string]any)) *envView {
	return &envView{mgr: mgr, workDir: workDir, publish: publish}
}

// envEventMap 把 toolenv.Event 转成 SSE JSON 字段。
func envEventMap(ev toolenv.Event) map[string]any {
	m := map[string]any{
		"component": ev.Component,
		"stage":     ev.Stage,
		"message":   ev.Message,
	}
	if ev.TaskID != "" {
		m["task_id"] = ev.TaskID
	}
	if ev.Percent > 0 {
		m["percent"] = ev.Percent
	}
	return m
}

// Doctor 对当前环境做实时自检（不下载），并附带 repairing 标记供 UI 轮询。
func (v *envView) Doctor() any {
	rep := v.mgr.Doctor(context.Background(), toolenv.DoctorOptions{WorkDir: v.workDir})
	v.mu.Lock()
	v.last = rep
	v.lastAt = time.Now()
	repairing := v.repairing
	v.mu.Unlock()
	rep.Repairing = repairing
	return rep
}

// Repair 在后台自动补装缺失且可安装的核心组件（已在修复中则直接返回）。
func (v *envView) Repair() error {
	v.mu.Lock()
	if v.repairing {
		v.mu.Unlock()
		return nil
	}
	v.repairing = true
	v.mu.Unlock()

	go func() {
		defer func() {
			v.mu.Lock()
			v.repairing = false
			v.mu.Unlock()
		}()
		rep := v.mgr.Doctor(context.Background(), toolenv.DoctorOptions{
			WorkDir: v.workDir,
			Fix:     true,
			Progress: func(ev toolenv.Event) {
				if v.publish != nil {
					v.publish(envEventMap(ev))
				}
			},
		})
		v.mu.Lock()
		v.last = rep
		v.lastAt = time.Now()
		v.mu.Unlock()
		log.Printf("env repair done: %s (ok=%v)", rep.Summary, rep.OK)
		if v.publish != nil {
			v.publish(map[string]any{
				"component": "*", "stage": "complete", "message": rep.Summary, "ok": rep.OK,
			})
		}
	}()
	return nil
}
