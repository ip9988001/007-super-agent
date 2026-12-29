package ledger

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

// TestParentTaskIDColumns：子智能体任务行在 execution_ledger / expense_ledger
// 都带 parent_task_id；老库（无该列）Open 时自动迁移。
func TestParentTaskIDColumns(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "ledger.db")
	l, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer Close(l)

	// 登记 parent 后，仅带 taskID 的费用行也能落到 parent_task_id。
	l.RegisterTaskParent("sub-abc", "main-root")
	if _, err := l.RecordExecution(ExecutionRecord{
		SessionID: "s", TaskID: "sub-abc", ToolID: "cap-ops-bash", Command: "echo hi", ExitCode: 0, Status: "success",
	}); err != nil {
		t.Fatalf("RecordExecution: %v", err)
	}
	if _, err := l.RecordExpense(ExpenseRecord{
		SessionID: "s", TaskID: "sub-abc", Model: "deepseek-flash", PromptTokens: 10, CompletionTokens: 5, CostCNYMilli: 1,
	}); err != nil {
		t.Fatalf("RecordExpense: %v", err)
	}
	execs, err := l.ListExecutions("sub-abc", 5)
	if err != nil || len(execs) != 1 {
		t.Fatalf("ListExecutions: %v len=%d", err, len(execs))
	}
	if execs[0].ParentTaskID != "main-root" {
		t.Fatalf("execution parent_task_id = %q, want main-root", execs[0].ParentTaskID)
	}
	exp, err := l.ListExpenseByTask("sub-abc", 5)
	if err != nil || len(exp) != 1 {
		t.Fatalf("ListExpenseByTask: %v len=%d", err, len(exp))
	}
	if exp[0].ParentTaskID != "main-root" {
		t.Fatalf("expense parent_task_id = %q, want main-root", exp[0].ParentTaskID)
	}
	if got := l.TaskParent("sub-abc"); got != "main-root" {
		t.Fatalf("TaskParent = %q", got)
	}
	// 主任务行 parent_task_id 为空。
	if _, err := l.RecordExecution(ExecutionRecord{SessionID: "s", TaskID: "main-1", ToolID: "t", Command: "c", ExitCode: 0}); err != nil {
		t.Fatalf("RecordExecution main: %v", err)
	}
	mainExecs, _ := l.ListExecutions("main-1", 5)
	if len(mainExecs) != 1 || mainExecs[0].ParentTaskID != "" {
		t.Fatalf("main execution parent should be empty: %+v", mainExecs)
	}
}

// TestParentTaskIDMigration：老库（execution_ledger / expense_ledger 无 parent_task_id 列）
// Open 后自动补列，旧行默认空串。
func TestParentTaskIDMigration(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "old.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	_, err = db.Exec(`
CREATE TABLE execution_ledger (id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT NOT NULL, session_id TEXT NOT NULL, task_id TEXT NOT NULL, tool_id TEXT NOT NULL DEFAULT '', command TEXT NOT NULL, exit_code INTEGER NOT NULL, stdout_tail TEXT NOT NULL DEFAULT '', err_head TEXT NOT NULL DEFAULT '', duration_ms INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL);
CREATE TABLE expense_ledger (id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT NOT NULL, session_id TEXT NOT NULL, task_id TEXT NOT NULL, model TEXT NOT NULL, prompt_tokens INTEGER NOT NULL DEFAULT 0, cache_hit_tokens INTEGER NOT NULL DEFAULT 0, cache_miss_tokens INTEGER NOT NULL DEFAULT 0, completion_tokens INTEGER NOT NULL DEFAULT 0, cost_cny_milli INTEGER NOT NULL DEFAULT 0);
CREATE TABLE inbox_queue (id INTEGER PRIMARY KEY AUTOINCREMENT, ts TEXT NOT NULL, session_id TEXT NOT NULL, task_id TEXT NOT NULL, inbound_seq INTEGER NOT NULL DEFAULT 0, source TEXT NOT NULL DEFAULT '', text TEXT NOT NULL, status TEXT NOT NULL, retry_count INTEGER NOT NULL DEFAULT 0, created_ts TEXT NOT NULL, updated_ts TEXT NOT NULL, fail_reason TEXT NOT NULL DEFAULT '');
`)
	if err != nil {
		t.Fatalf("create old schema: %v", err)
	}
	_ = db.Close()

	l, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open old db migrate: %v", err)
	}
	defer Close(l)
	l.RegisterTaskParent("sub-old", "main-old")
	if _, err := l.RecordExecution(ExecutionRecord{SessionID: "s", TaskID: "sub-old", ToolID: "t", Command: "c", ExitCode: 0}); err != nil {
		t.Fatalf("RecordExecution after migrate: %v", err)
	}
	execs, err := l.ListExecutions("sub-old", 1)
	if err != nil || len(execs) != 1 || execs[0].ParentTaskID != "main-old" {
		t.Fatalf("after migrate: %v %+v", err, execs)
	}
	if _, err := l.RecordExpense(ExpenseRecord{SessionID: "s", TaskID: "sub-old", Model: "m", PromptTokens: 1, CompletionTokens: 1}); err != nil {
		t.Fatalf("RecordExpense after migrate: %v", err)
	}
	exp, err := l.ListExpenseByTask("sub-old", 1)
	if err != nil || len(exp) != 1 || exp[0].ParentTaskID != "main-old" {
		t.Fatalf("expense after migrate: %v %+v", err, exp)
	}
}
