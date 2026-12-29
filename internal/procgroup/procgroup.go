// Package procgroup 是零业务逻辑的进程组抽象：让「一条命令 + 它的所有子孙」
// 在超时/取消时能被整组杀掉，而不只是杀掉直接子进程。
//
// 两个平台的挂接方式不同，对外语义保持一致：
//   - Unix：命令放进独立进程组（Setpgid）。Kill = 向 -pgid 发 SIGTERM，
//     等 killGrace 后再 SIGKILL（忽略 ESRCH）。
//   - Windows：命令放进独立的进程组（CREATE_NEW_PROCESS_GROUP），并挂到一个
//     Job Object 上。Kill = TerminateJobObject，整棵进程树一起结束。
//
// 语义约定（与既有实现一致，不改变）：
//   - 不设 JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE：bash 本体退出后，命令里用
//     & / nohup 起的后台服务要继续存活；Close 只关句柄、不杀作业。
//   - Start 内部完成 cmd.Start 与平台挂接；挂接失败时回收已启动的进程并返回
//     错误，调用方按「启动失败」路径记账。
package procgroup

import (
	"os/exec"
	"sync"
)

// Group 表示一个已启动的命令及其附带的进程组 / 作业对象。
type Group struct {
	cmd *exec.Cmd

	mu     sync.Mutex
	state  platformState
	closed bool
}

// SetAttr 给 cmd 挂上平台相关的进程创建属性（必须在 cmd.Start 之前调用）。
// Start 内部会再调一次，直接调用本函数是为了显式表达「先挂属性再启动」的顺序。
func SetAttr(cmd *exec.Cmd) { setAttr(cmd) }

// Start 启动命令并把它挂进进程组 / 作业对象。
func Start(cmd *exec.Cmd) (*Group, error) {
	setAttr(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	g := &Group{cmd: cmd}
	if err := g.attach(); err != nil {
		// 挂接失败：不让已启动但没被托管的进程泄漏，先杀掉并回收再报错。
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		g.closeState()
		return nil, err
	}
	return g, nil
}

// Wait 等待命令本体退出（子孙进程是否继续存活由平台语义决定）。
func (g *Group) Wait() error {
	if g == nil || g.cmd == nil {
		return nil
	}
	return g.cmd.Wait()
}

// Kill 杀掉整个进程组 / 作业对象（含所有子孙进程）。
func (g *Group) Kill() {
	if g == nil {
		return
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return
	}
	g.kill()
	g.mu.Unlock()
}

// Close 释放进程组 / 作业对象的句柄（不杀仍在运行的进程）。
func (g *Group) Close() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return
	}
	g.closed = true
	g.closeState()
}
