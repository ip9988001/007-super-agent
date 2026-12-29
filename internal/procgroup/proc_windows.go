//go:build windows

package procgroup

import (
	"fmt"
	"log"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// platformState 保存 Windows Job Object 句柄（0 表示未挂接）。
type platformState struct {
	job windows.Handle
}

func setAttr(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
}

// attach 在 cmd.Start 之后把命令挂到一个新 Job Object 上：之后
// TerminateJobObject 可以一次结束命令本体及其所有子孙进程（无孤儿）。
//
// 刻意不设置 JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE：既有语义要求 bash 退出后
// 由它起的后台服务继续存活；Close 只关句柄、不杀作业。
func (g *Group) attach() error {
	if g.cmd == nil || g.cmd.Process == nil {
		return fmt.Errorf("procgroup: 进程尚未启动")
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("procgroup: CreateJobObject: %w", err)
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("procgroup: SetInformationJobObject: %w", err)
	}
	pid := uint32(g.cmd.Process.Pid)
	// AssignProcessToJobObject 需要 PROCESS_SET_QUOTA | PROCESS_TERMINATE 句柄。
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("procgroup: OpenProcess(%d): %w", pid, err)
	}
	assignErr := windows.AssignProcessToJobObject(job, h)
	_ = windows.CloseHandle(h)
	if assignErr != nil {
		_ = windows.CloseHandle(job)
		return fmt.Errorf("procgroup: AssignProcessToJobObject(%d): %w", pid, assignErr)
	}
	g.state.job = job
	return nil
}

func (g *Group) closeState() {
	if g.state.job != 0 {
		_ = windows.CloseHandle(g.state.job)
		g.state.job = 0
	}
}

// kill 结束整个作业对象（含所有子孙进程）。
func (g *Group) kill() {
	job := g.state.job
	if job == 0 {
		return
	}
	if err := windows.TerminateJobObject(job, 1); err != nil {
		log.Printf("procgroup: TerminateJobObject 失败: %v", err)
	}
}
