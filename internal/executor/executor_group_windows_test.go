//go:build windows

package executor

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// 超时只杀主进程的话，孙进程会继续跑。这条用例盯的是「整棵树杀掉」：
// 父进程（PowerShell）起一个孙进程（PowerShell，睡 300 秒）并写下它的 pid，
// 主进程超时被 TerminateJobObject 后，孙进程也必须死。

// processAliveWindows 判断 pid 是否仍存活（未退出）。
func processAliveWindows(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, err := windows.WaitForSingleObject(h, 0)
	if err != nil {
		return false
	}
	return ev == uint32(windows.WAIT_TIMEOUT)
}

func TestTimeoutKillsGrandchildren(t *testing.T) {
	l := openTestLedger(t)
	ex := newTestExecutor(l)

	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	// 用 .NET ProcessStartInfo(UseShellExecute=false) 起孙进程：不依赖 ShellExecute / 桌面会话
	// （CI runner 上 Start-Process 走 ShellExecute 时曾出现脚本没跑出 pid 文件）。
	script := fmt.Sprintf(
		`$psi = New-Object System.Diagnostics.ProcessStartInfo; `+
			`$psi.FileName = 'powershell.exe'; `+
			`$psi.Arguments = '-NoProfile -Command Start-Sleep -Seconds 300'; `+
			`$psi.UseShellExecute = $false; $psi.CreateNoWindow = $true; `+
			`$p = [System.Diagnostics.Process]::Start($psi); `+
			`[System.IO.File]::WriteAllText('%s', [string]$p.Id); Start-Sleep -Seconds 300`, pidFile)

	old := MaxTimeout
	// 29 秒：CI runner 满载时 powershell.exe 冷启动 + 拉孙进程 + 写 pid 可能超过 20 秒
	// （2026-12-27 windows-latest CI 实测 20 秒档仍出现 pid 文件未写出就被超时杀掉的抖动）；
	// 29 秒仍 <= InlineThreshold(30s) 走内联路径。
	MaxTimeout = 29 * time.Second
	defer func() { MaxTimeout = old }()

	r, h, err := ex.Run(RunRequest{
		TaskID: "t-group-win", SessionID: "s1",
		Argv:    []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script},
		Timeout: 120 * time.Second,
	})
	if err != nil {
		t.Fatalf("执行返回错误：%v", err)
	}
	if h != nil {
		t.Fatal("截到 20 秒应走内联")
	}
	if !r.Killed || r.Status != "failure" {
		t.Fatalf("应判超时杀掉，得到 killed=%v status=%s", r.Killed, r.Status)
	}

	raw, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatalf("没拿到孙进程 pid（%v）——脚本可能没跑起来；killed=%v status=%s exit=%d\nstdout=%q\nstderr=%q",
			rerr, r.Killed, r.Status, r.ExitCode, r.StdoutTail, r.ErrHead)
	}
	pid, cerr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if cerr != nil || pid <= 0 {
		t.Fatalf("pid 解析失败：%q", raw)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !processAliveWindows(pid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	// 兜底清理：别给下一次测试留一个睡 300 秒的进程。
	if hh, oerr := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); oerr == nil {
		_ = windows.TerminateProcess(hh, 1)
		_ = windows.CloseHandle(hh)
	}
	t.Fatalf("孙进程 %d 还活着——超时只杀了主进程，没杀掉整棵进程树", pid)
}
