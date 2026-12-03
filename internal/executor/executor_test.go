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

// 短任务内联出结果，stdout 正确，账本记了一行。
func TestRunInline(t *testing.T) {
	l := openTestLedger(t)
	ex := newTestExecutor(l)
	r, h, err := ex.Run(RunRequest{
		TaskID: "t-inline", SessionID: "s1",
		Argv: []string{"echo", "hi"}, Timeout: 10 * time.Second,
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
		Argv: []string{"sleep", "40"}, Timeout: 60 * time.Second,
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
		Argv: []string{"sleep", "30"}, Timeout: 60 * time.Second,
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

// stdout 只留末尾 20 行，stderr 开头截 600 字。
func TestStdoutTailAndErrHead(t *testing.T) {
	l := openTestLedger(t)
	ex := newTestExecutor(l)
	script := `for i in $(seq 1 30); do echo "line$i"; done; ` +
		`i=0; while [ $i -lt 800 ]; do printf '错' >&2; i=$((i+1)); done`
	r, _, err := ex.Run(RunRequest{
		TaskID: "t-tail", SessionID: "s1",
		Argv: []string{"sh", "-c", script}, Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(r.StdoutTail, "\n"), "\n")
	if len(lines) != 20 || lines[0] != "line11" || lines[19] != "line30" {
		t.Fatalf("stdout 末尾 20 行不对：%d 行，首=%q 尾=%q", len(lines), lines[0], lines[len(lines)-1])
	}
	if len([]rune(r.ErrHead)) != 600 {
		t.Fatalf("stderr 应截到 600 字，实际 %d 字", len([]rune(r.ErrHead)))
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
		Argv: []string{"echo", "hi"}, Timeout: 10 * time.Second,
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
