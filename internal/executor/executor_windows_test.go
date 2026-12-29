//go:build windows

package executor

import (
	"strings"
	"testing"
	"time"
)

// testEchoArgv 返回 Windows 下的 echo 命令（跨平台用例共用）。
func testEchoArgv(s string) []string { return []string{"cmd", "/c", "echo", s} }

// 短任务内联出结果，stdout 正确，账本记了一行。（Unix TestRunInline 的 Windows 等价用例）
func TestRunInline(t *testing.T) {
	l := openTestLedger(t)
	ex := newTestExecutor(l)
	r, h, err := ex.Run(RunRequest{
		TaskID: "t-inline", SessionID: "s1",
		Argv: testEchoArgv("hi"), Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if h != nil {
		t.Fatal("短任务不应返回后台句柄")
	}
	if r.ExitCode != 0 || r.Status != "success" || strings.TrimSpace(r.StdoutTail) != "hi" {
		t.Fatalf("结果不对：%+v", r)
	}
	rows, err := l.ListExecutions("t-inline", 1)
	if err != nil || len(rows) != 1 || rows[0].ExitCode != 0 {
		t.Fatalf("账本未记执行回执：rows=%v err=%v", rows, err)
	}
}

// 长任务后台返回句柄且 30 秒内不等完；Cancel 后 Wait 到失败结果并记账。
func TestRunBackgroundReturnsQuickly(t *testing.T) {
	l := openTestLedger(t)
	ex := newTestExecutor(l)
	start := time.Now()
	_, h, err := ex.Run(RunRequest{
		TaskID: "t-bg", SessionID: "s1",
		Argv: []string{"ping", "-n", "40", "127.0.0.1"}, Timeout: 60 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if h == nil {
		t.Fatal("长任务应返回后台句柄")
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("派单即返回被违反：等了 %s", time.Since(start))
	}
	h.Cancel()
	r, err := h.Wait()
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "failure" {
		t.Fatalf("取消后应为 failure：%+v", r)
	}
	rows, err := l.ListExecutions("t-bg", 1)
	if err != nil || len(rows) != 1 {
		t.Fatalf("后台任务未记账：rows=%v err=%v", rows, err)
	}
}

// 超时 1800 秒被杀并记账：把 MaxTimeout 调小，不用真等 1800 秒。
func TestTimeoutKill(t *testing.T) {
	old := MaxTimeout
	MaxTimeout = 2 * time.Second
	defer func() { MaxTimeout = old }()
	l := openTestLedger(t)
	ex := newTestExecutor(l)
	start := time.Now()
	r, h, err := ex.Run(RunRequest{
		TaskID: "t-timeout", SessionID: "s1",
		Argv: []string{"ping", "-n", "30", "127.0.0.1"}, Timeout: 60 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if h != nil {
		t.Fatal("截到 2 秒后应走内联")
	}
	if !r.Killed || r.Status != "failure" || time.Since(start) > 10*time.Second {
		t.Fatalf("超时杀掉未生效：killed=%v status=%s 耗时=%s", r.Killed, r.Status, time.Since(start))
	}
	rows, err := l.ListExecutions("t-timeout", 1)
	if err != nil || len(rows) != 1 || rows[0].Status != "failure" {
		t.Fatalf("超时任务未记账：rows=%v err=%v", rows, err)
	}
}

// stdout 只留末尾 20 行，stderr 开头截 600 字（Unix 用例的 PowerShell 等价版）。
func TestStdoutTailAndErrHead(t *testing.T) {
	l := openTestLedger(t)
	ex := newTestExecutor(l)
	script := `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; ` +
		`for ($i=1; $i -le 30; $i++) { Write-Output "line$i" }; ` +
		`[Console]::Error.Write('错' * 800)`
	r, _, err := ex.Run(RunRequest{
		TaskID: "t-tail", SessionID: "s1",
		Argv:   []string{"powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script},
		Timeout: 20 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.ExitCode != 0 {
		t.Fatalf("powershell exit=%d err=%q", r.ExitCode, r.ErrHead)
	}
	raw := strings.ReplaceAll(strings.TrimRight(r.StdoutTail, "\r\n"), "\r\n", "\n")
	lines := strings.Split(raw, "\n")
	if len(lines) != 20 || lines[0] != "line11" || lines[len(lines)-1] != "line30" {
		t.Fatalf("stdout 末尾 20 行不对：%d 行，首=%q 尾=%q", len(lines), lines[0], lines[len(lines)-1])
	}
	if len([]rune(r.ErrHead)) != 600 {
		t.Fatalf("stderr 应截到 600 字，实际 %d 字", len([]rune(r.ErrHead)))
	}
}
