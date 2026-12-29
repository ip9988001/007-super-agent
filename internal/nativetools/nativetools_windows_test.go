//go:build windows

package nativetools

import (
	"context"
	"strings"
	"testing"
	"time"
)

// shellIsBash 表示当前实际选中的 shell 是 bash（Git Bash / SUPER_AGENT_SHELL）。
func shellIsBash() bool { return resolveShell().kind == shellBash }

// TestBashWindowsEcho：用本机实际选中的 shell 跑 echo / 循环等价用例。
func TestBashWindowsEcho(t *testing.T) {
	dir := t.TempDir()
	out, errOut, code := Dispatch(context.Background(), "bash", []string{"echo hi; echo bye"}, dir)
	if code != 0 {
		t.Fatalf("bash code=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "hi") || !strings.Contains(out, "bye") {
		t.Fatalf("bash output wrong: %s", out)
	}
	if shellIsBash() {
		out, _, code = Dispatch(context.Background(), "bash", []string{"for i in 1 2 3; do echo n$i; done"}, dir)
		if code != 0 || !strings.Contains(out, "n3") {
			t.Fatalf("bash loop failed: code=%d out=%s", code, out)
		}
	} else {
		out, errOut, code = Dispatch(context.Background(), "bash", []string{`1..3 | ForEach-Object { "n$_" }`}, dir)
		if code != 0 || !strings.Contains(out, "n3") {
			t.Fatalf("powershell loop failed: code=%d out=%s err=%s", code, out, errOut)
		}
	}
}

// TestBashWindowsUTF8：shell 输出中文要能原样读到（PowerShell 需设 UTF-8 控制台编码）。
func TestBashWindowsUTF8(t *testing.T) {
	out, errOut, code := Dispatch(context.Background(), "bash", []string{"echo 中文OK"}, t.TempDir())
	if code != 0 {
		t.Fatalf("bash code=%d stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "中文OK") {
		t.Fatalf("UTF-8 output wrong: %q", out)
	}
}

// TestToolBashNormalExitCodeWindows：退出码透传。
func TestToolBashNormalExitCodeWindows(t *testing.T) {
	_, errOut, code := Dispatch(context.Background(), "bash", []string{"exit 3"}, t.TempDir())
	if code != 3 {
		t.Fatalf("exit=%d stderr=%q, want 3", code, errOut)
	}
}

// TestToolBashBackgroundChildDoesNotHangWindows：shell 退出后若有后台子进程
// 仍持有 stdout/stderr 管道，Wait 不能无限等管道 EOF——WaitDelay 5 秒后返回，
// 且按 shell 本体退出码算成功（后台进程按设计保留）。
func TestToolBashBackgroundChildDoesNotHangWindows(t *testing.T) {
	if testing.Short() {
		t.Skip("要等 WaitDelay 5s")
	}
	dir := t.TempDir()
	var script string
	if shellIsBash() {
		// bash：后台 sleep 继承 stdout/stderr 管道。
		script = "sleep 8 & echo started"
	} else {
		// PowerShell：-NoNewWindow 的 ping 子进程继承 stdout 管道。
		script = `Start-Process -FilePath ping.exe -ArgumentList '-n','8','127.0.0.1' -NoNewWindow; Write-Output started`
	}
	start := time.Now()
	out, errOut, code := Dispatch(context.Background(), "bash", []string{script}, dir)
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
