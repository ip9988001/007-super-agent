package executor

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"007-super-agent/internal/ledger"
)

func openTestLedger(t *testing.T) *ledger.Ledger {
	t.Helper()
	l, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ledger.Close(l) })
	return l
}

func newTestExecutor(l *ledger.Ledger) *Executor {
	return &Executor{Ledger: l}
}

// HOME 缺失明确报错，不静默跑下去。
func TestMissingHome(t *testing.T) {
	l := openTestLedger(t)
	ex := newTestExecutor(l)
	ex.Env = []string{"PATH=/usr/bin:/bin"} // 故意缺 HOME
	_, _, err := ex.Run(RunRequest{
		TaskID: "t-env", SessionID: "s1",
		Argv: []string{"echo", "hi"}, Timeout: 10 * time.Second,
	})
	if !errors.Is(err, ErrMissingEnv) {
		t.Fatalf("缺 HOME 应返回 ErrMissingEnv，实际 %v", err)
	}
}

// G4-9 号：记账失败不丢结果——命令已跑完，Run 返回成功结果，
// LedgerErr 记下失败，账本里没有这一行（关掉账本模拟记账失败）。
func TestRunLedgerFailureKeepsResult(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.db")
	l, err := ledger.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = ledger.Close(l) // 关掉账本：此后 RecordExecution 必失败
	ex := newTestExecutor(l)
	r, h, err := ex.Run(RunRequest{
		TaskID: "t-ledger-fail", SessionID: "s1",
		Argv: testEchoArgv("hi"), Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("记账失败不应返回 error：%v", err)
	}
	if h != nil {
		t.Fatal("短任务不应返回后台句柄")
	}
	if r.Status != "success" || r.ExitCode != 0 || strings.TrimSpace(r.StdoutTail) != "hi" {
		t.Fatalf("结果应原样成功：%+v", r)
	}
	if r.LedgerErr == "" {
		t.Fatal("LedgerErr 应记下记账失败，实际为空")
	}
	// 账本里确实没有这次执行（重开账本查）。
	l2, err := ledger.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ledger.Close(l2)
	rows, err := l2.ListExecutions("t-ledger-fail", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("记账失败的执行不应进账本，实有 %d 行", len(rows))
	}
}

// G4-9 号（原生工具分支 runNative）：与 runCmd 同口径，记账失败也返成功结果。
func TestRunNativeLedgerFailureKeepsResult(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.db")
	l, err := ledger.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = ledger.Close(l)
	ex := newTestExecutor(l)
	r, h, err := ex.Run(RunRequest{
		TaskID: "t-ledger-fail-native", SessionID: "s1",
		Argv: []string{"native:ls", dir}, Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("记账失败不应返回 error：%v", err)
	}
	if h != nil {
		t.Fatal("短任务不应返回后台句柄")
	}
	if r.Status != "success" || r.ExitCode != 0 {
		t.Fatalf("原生工具结果应原样成功：%+v", r)
	}
	if r.LedgerErr == "" {
		t.Fatal("LedgerErr 应记下记账失败，实际为空")
	}
}
