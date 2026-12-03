// 第三步单测：分诊已拆，所有 inbox 消息直接进 runAgent。
// 只测新行为：不再产生 triage_metrics、META 如实回话、空文本仍守卫、
// 定时循环豁免。不断言 route 取值（第三步后 route 字符串由实施定）。
package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/memory"

	_ "modernc.org/sqlite"
)

// testNoTriageDaemon 在 testDaemon 基础上关掉影子模式、接好主循环桩，
// 不接分诊桩：第三步后 handleInner 不再调分诊，分诊桩已无意义。
func testNoTriageDaemon(t *testing.T, call agent.ModelCallFunc) (*daemon, string) {
	t.Helper()
	d, _, dir := testDaemon(t)
	d.shadow = false // 影子模式下 runAgent 只记账不跑，须关掉
	d.ag = agent.New(call, d.reg, d.led, d.ex, dir, d.session)
	return d, dir
}

// countTriageRows 直查总账：某 task_id 在 triage_metrics 里有几行。
// Ledger 没有公开的按任务计数接口，这里另开一个只读连接查；
// 总账是 WAL 模式，读不阻塞写。
func countTriageRows(t *testing.T, dir, taskID string) int {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("打开总账查分诊行：%v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		t.Fatalf("总账 busy_timeout：%v", err)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM triage_metrics WHERE task_id = ?`, taskID).Scan(&n); err != nil {
		t.Fatalf("查 triage_metrics：%v", err)
	}
	return n
}

// readReply 读某任务的 reply.md。
func readReply(t *testing.T, dir, taskID string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "artifacts", taskID, "reply.md"))
	if err != nil {
		t.Fatalf("reply.md 应存在（任务进 Run 后有答案）：%v", err)
	}
	return string(b)
}

// TestHandleInnerNoTriageMetrics：新任务直接进 Run，不再产生分诊账，
// 任务正常 done、有 reply.md。
func TestHandleInnerNoTriageMetrics(t *testing.T) {
	fc := &fakeAgentCall{}
	d, dir := testNoTriageDaemon(t, fc.call)
	_, _, status := d.handleInner(gateway.Envelope{TaskID: "notriage-t1", Text: "今天天气怎么样"})
	if status != "done" {
		t.Fatalf("status=%q，want done（新任务应直接进 Run 交活）", status)
	}
	if fc.calls != 1 {
		t.Fatalf("主循环应恰好调 1 次，实为 %d", fc.calls)
	}
	if n := countTriageRows(t, dir, "notriage-t1"); n != 0 {
		t.Fatalf("triage_metrics 里该任务应为 0 行，实为 %d（分诊已拆，不应再记账）", n)
	}
	if reply := readReply(t, dir, "notriage-t1"); reply != "你好，我是 007" {
		t.Fatalf("reply.md = %q，want 第一轮的直接答案", reply)
	}
}

// fakeMetaHonestCall 是 META 类任务的桩模型：直接如实回话，
// 承认改不了配置、要手动改 .env 并重启。
type fakeMetaHonestCall struct {
	calls int
}

func (f *fakeMetaHonestCall) call(taskID, frozen, tail string) (string, int64, int64, error) {
	f.calls++
	return `{"action":"answer","text":"这个我改不了配置，超时这类配置要你手动改 .env 并重启守护进程才能生效"}`, 100, 20, nil
}

// TestHandleInnerMetaHonestAnswer：META 类消息进 Run 后如实回话，
// 不假装改了配置。不断言分诊路由（分诊已拆，没有路由可言），
// 不断言模型原话逐字，只断言如实口径。
func TestHandleInnerMetaHonestAnswer(t *testing.T) {
	fc := &fakeMetaHonestCall{}
	d, dir := testNoTriageDaemon(t, fc.call)
	_, _, status := d.handleInner(gateway.Envelope{TaskID: "notriage-meta-t1", Text: "把超时改成 100 秒"})
	if status != "done" {
		t.Fatalf("status=%q，want done（META 类消息应进 Run 回话，不再是 no_tool）", status)
	}
	if fc.calls != 1 {
		t.Fatalf("主循环应恰好调 1 次，实为 %d", fc.calls)
	}
	reply := readReply(t, dir, "notriage-meta-t1")
	if !strings.Contains(reply, "改不了") {
		t.Fatalf("reply.md 应如实说改不了配置，实为 %q", reply)
	}
	if !strings.Contains(reply, ".env") {
		t.Fatalf("reply.md 应说清要手动改 .env，实为 %q", reply)
	}
}

// TestHandleInnerEmptyTextStillGuarded：空文本仍回 empty_text、不进 Run，
// 也不产生分诊账、不写 reply.md。
func TestHandleInnerEmptyTextStillGuarded(t *testing.T) {
	fc := &fakeAgentCall{}
	d, dir := testNoTriageDaemon(t, fc.call)
	for _, text := range []string{"", "   "} {
		_, _, status := d.handleInner(gateway.Envelope{TaskID: "notriage-empty-t1", Text: text})
		if status != "empty_text" {
			t.Fatalf("text=%q 时 status=%q，want empty_text（空文本仍守卫，不进 Run）", text, status)
		}
	}
	if fc.calls != 0 {
		t.Fatalf("空文本不应进 Run，主循环调用次数应为 0，实为 %d", fc.calls)
	}
	if n := countTriageRows(t, dir, "notriage-empty-t1"); n != 0 {
		t.Fatalf("空文本不应产生分诊账，triage_metrics 行数应为 0，实为 %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "artifacts", "notriage-empty-t1", "reply.md")); !os.IsNotExist(err) {
		t.Fatalf("空文本不应有 reply.md，Stat err=%v", err)
	}
}

// TestTimerLoopExempt：定时循环豁免——每日精炼入口 RefineDaily
// （定时循环 04:00 调的就是它）直接调 refine 回调，不走 handleInner、
// 不调分诊、不进主循环。第三步只拆 inbox 路径，定时循环不动。
func TestTimerLoopExempt(t *testing.T) {
	d, mem, dir := testDaemon(t)
	// 主循环桩：定时循环若误走 handleInner，这里会记下调用。
	fc := &fakeAgentCall{}
	d.shadow = false
	d.ag = agent.New(fc.call, d.reg, d.led, d.ex, dir, d.session)
	// 给精炼准备一天的 L1 日志（RefineDaily 只读指定日期的文件）。
	date := "2026-12-01"
	if err := os.MkdirAll(filepath.Join(dir, "memory", "l1"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "memory", "l1", date+".log"),
		[]byte("2026-12-01T00:00:00Z\ttask seed refine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refineCalls := 0
	res, err := d.wd.RefineDaily(context.Background(), mem, date,
		func(ctx context.Context, taskID, l1Text string) ([]memory.WikiEntry, error) {
			refineCalls++
			return []memory.WikiEntry{{Kind: memory.KindConcepts, Title: "精炼测试词条", Summary: "测试", Body: "测试内容"}}, nil
		})
	if err != nil {
		t.Fatalf("RefineDaily: %v", err)
	}
	if refineCalls != 1 {
		t.Fatalf("精炼回调应恰好调 1 次，实为 %d", refineCalls)
	}
	if res.Written != 1 {
		t.Fatalf("精炼应写 1 条 Wiki，Written=%d", res.Written)
	}
	if fc.calls != 0 {
		t.Fatalf("定时循环不应进主循环，调用次数应为 0，实为 %d", fc.calls)
	}
	if n := countTriageRows(t, dir, "refine-"+date); n != 0 {
		t.Fatalf("定时循环不应产生分诊账，triage_metrics 行数应为 0，实为 %d", n)
	}
	execs, err := d.led.ListExecutions("refine-"+date, 10)
	if err != nil {
		t.Fatalf("查精炼回执：%v", err)
	}
	if len(execs) == 0 || execs[0].ToolID != "refine-daily" {
		t.Fatalf("精炼应在 execution_ledger 留 refine-daily 回执，实为 %+v", execs)
	}
}
