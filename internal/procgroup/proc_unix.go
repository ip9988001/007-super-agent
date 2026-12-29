//go:build !windows

package procgroup

import (
	"log"
	"os/exec"
	"syscall"
	"time"
)

// killGrace 是 SIGTERM 与 SIGKILL 之间的等待：给子进程一点体面退出的时间。
const killGrace = time.Second

type platformState struct{}

func setAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// attach：Unix 的进程组在 Start 时（Setpgid）就已建好，无需额外挂接。
func (g *Group) attach() error { return nil }

func (g *Group) closeState() {}

// kill 杀整个进程组（负 pgid）：先 SIGTERM 给一次体面退出，killGrace 后
// SIGKILL。pgid 已退出时 kill 返回 ESRCH，正常，忽略。
func (g *Group) kill() {
	if g.cmd == nil || g.cmd.Process == nil {
		return
	}
	pgid := g.cmd.Process.Pid
	if pgid <= 0 {
		return
	}
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	time.Sleep(killGrace)
	if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		log.Printf("procgroup: 杀进程组 %d 失败: %v", pgid, err)
	}
}
