//go:build !windows

package nativetools

import (
	"context"
	"strings"
	"testing"
	"time"
)

// 2026-12-07 P1 回归：bash 退出后若有后台子进程持有 stdout/stderr 管道，
// 旧实现（无 WaitDelay）的 cmd.Run 会一直等管道 EOF——实测一条 native:bash
// 跑了 13217 秒（cap 是 600 秒）。这里让子进程故意继承管道，断言 15 秒内返回。
func TestToolBashBackgroundChildDoesNotHang(t *testing.T) {
	if testing.Short() {
		t.Skip("要等 WaitDelay 5s")
	}
	dir := t.TempDir()
	start := time.Now()
	out, errOut, code := Dispatch(context.Background(), "bash",
		[]string{"setsid nohup sleep 30 & echo started"}, dir)
	elapsed := time.Since(start)
	if elapsed > 15*time.Second {
		t.Fatalf("bash 卡了 %v（WaitDelay 未生效）", elapsed)
	}
	if code != 0 {
		t.Fatalf("exit=%d stderr=%q", code, errOut)
	}
	if !strings.Contains(out, "started") {
		t.Fatalf("stdout=%q, want started", out)
	}
}

// 超时分支要杀整个进程组：给一个远超上限的命令不现实（600s），
// 但至少验证「正常退出 + 有后台子进程」不会被误判成超时。
func TestToolBashNormalExitCode(t *testing.T) {
	_, errOut, code := Dispatch(context.Background(), "bash", []string{"exit 3"}, t.TempDir())
	if code != 3 {
		t.Fatalf("exit=%d stderr=%q, want 3", code, errOut)
	}
}
