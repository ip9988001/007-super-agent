package agent

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"007-super-agent/internal/executor"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/memory"
	"007-super-agent/internal/registry"

	_ "modernc.org/sqlite"
)

// miniRegistry 造一个最小总账：test-echo / test-true / test-false 三个可执行工具。
func miniRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	dst := t.TempDir()
	// entry_point 走平台 helper：Unix 用 echo/true/false；Windows 用 cmd /c 等价命令。
	entries := []struct{ id, ep, contract string }{
		{"test-echo", toolEchoEP(), "exit 0"},
		{"test-true", toolTrueEP(), "exit 0"},
		{"test-false", toolFalseEP(), "exit 1"},
		{"cap-ops-echo", toolEchoEP(), "exit 0"},
	}
	var ents strings.Builder
	ents.WriteString(`{"version":"v1.1-test","generated":"2026-11-18","total":4,"categories":[{"id":"fetch","name":"Fetch","description":"Fetch tools for tests."},{"id":"code","name":"Code","description":"Code tools for tests."},{"id":"seo","name":"SEO","description":"SEO tools for tests."},{"id":"design","name":"Design","description":"Design tools for tests."},{"id":"security","name":"Security","description":"Security tools for tests."},{"id":"runtime","name":"Runtime","description":"Runtime tools for tests."},{"id":"media","name":"Media","description":"Media tools for tests."},{"id":"ops","name":"Operations","description":"Operations tools for tests. Use this category for shell commands and test tools."},{"id":"memory","name":"Memory","description":"Memory tools for tests."}],"subcategories":[{"category":"ops","id":"shell","description":"Shell commands and test tools. Use echo and true/false here."}],"entries":[`)
	for i, e := range entries {
		if i > 0 {
			ents.WriteString(",")
		}
		fmt.Fprintf(&ents, `{"tool_id":%q,"category":"ops","subcategory":"shell","call_type":"cli","trigger_prefix":"","pre_command":"","entry_point":%q,"param_schema":{},"output_contract":%q,"status_triad":{"installed":true,"runnable":true,"verified":false},"available":true,"last_verified_at":"","source_file":"test","one_liner":%q,"verified_basis":"","note":""}`,
			e.id, e.ep, e.contract, e.id+" 占位")
	}
	ents.WriteString("]}")
	if err := os.MkdirAll(filepath.Join(dst, "registry"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "registry", "registry.json"), []byte(ents.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "index", "L2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "index", "L1.md"), []byte("fetch\ncode\nseo\ndesign\nops\nmemory\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var l2 strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&l2, "- %s: %s 占位\n", e.id, e.id)
	}
	if err := os.WriteFile(filepath.Join(dst, "index", "L2", "ops.md"), []byte(l2.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	// L3：每个条目一个同名 md（checkL3Correspondence 要求 1:1）。
	if err := os.MkdirAll(filepath.Join(dst, "index", "L3"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := os.WriteFile(filepath.Join(dst, "index", "L3", e.id+".md"), []byte("# "+e.id+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rg, err := registry.Load(dst)
	if err != nil {
		t.Fatalf("registry.Load: %v", err)
	}
	return rg
}

func openTestLedger(t *testing.T) *ledger.Ledger {
	t.Helper()
	l, err := ledger.Open(filepath.Join(t.TempDir(), "ledger.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ledger.Close(l) })
	return l
}

// stubSeq 按顺序返回多份决定（用完后重复最后一份）。
func stubSeq(replies []string) ModelCallFunc {
	i := 0
	return func(taskID, frozen, tail string) (string, int64, int64, error) {
		if i >= len(replies) {
			i = len(replies) - 1
		}
		r := replies[i]
		i++
		return r, 100, 20, nil
	}
}

func newTestAgent(t *testing.T, call ModelCallFunc) *Agent {
	t.Helper()
	rg := miniRegistry(t)
	led := openTestLedger(t)
	ex := &executor.Executor{Ledger: led}
	return &Agent{Call: call, Reg: rg, Led: led, Ex: ex, DataDir: t.TempDir(), SessionID: "test-session", MaxIter: 20}
}

// scriptedCall 是共用剧本：Call 与 CallCarryover 共用一个下标，
// 按顺序返回决定；CallCarryover 额外记下每次收到的 carryover。
type scriptedCall struct {
	replies        []string
	tokens         []int64
	i              int
	carryoverCalls int
	carryovers     []string
}

func (s *scriptedCall) call(taskID, frozen, tail string) (string, int64, int64, error) {
	if s.i >= len(s.replies) {
		s.i = len(s.replies) - 1
	}
	r := s.replies[s.i]
	tk := int64(100)
	if s.i < len(s.tokens) {
		tk = s.tokens[s.i]
	}
	s.i++
	return r, tk, 20, nil
}

func (s *scriptedCall) callCarryover(taskID, frozen, carryover, tail string) (string, int64, int64, error) {
	s.carryoverCalls++
	s.carryovers = append(s.carryovers, carryover)
	return s.call(taskID, frozen, tail)
}

// rolloverProbe 记录摘要调了几次、素材里有什么。
type rolloverProbe struct {
	summaryCalls  int
	summaryInputs []string
}

func (p *rolloverProbe) summarize(ctx context.Context, taskID, material string) (string, error) {
	p.summaryCalls++
	p.summaryInputs = append(p.summaryInputs, material)
	return "【摘要】已查 X，第 1 步完成", nil
}

func (p *rolloverProbe) summarizeFail(ctx context.Context, taskID, material string) (string, error) {
	p.summaryCalls++
	return "", fmt.Errorf("模型炸了")
}

// newRolloverAgent 造一个接好翻新的 Agent：Mem、Summarize、CallCarryover 全接线。
func newRolloverAgent(t *testing.T, sc *scriptedCall, threshold int64, summarize SummarizeFunc) (*Agent, *memory.Store, string) {
	t.Helper()
	rg := miniRegistry(t)
	led := openTestLedger(t)
	ex := &executor.Executor{Ledger: led}
	memDir := t.TempDir()
	mem, err := memory.Open(memDir)
	if err != nil {
		t.Fatal(err)
	}
	ag := &Agent{
		Call: sc.call, Reg: rg, Led: led, Ex: ex,
		DataDir: t.TempDir(), SessionID: "test-session", MaxIter: 20,
		Mem: mem, Summarize: summarize, CallCarryover: sc.callCarryover,
		RolloverThreshold: threshold,
	}
	return ag, mem, memDir
}

// newSessionAgent builds an Agent wired for session rollover: Mem, Summarize,
// CallCarryover and Sessions all connected. Sessions shares the agent DataDir
// so the store the tests inspect is the same one Run uses.
func newSessionAgent(t *testing.T, sc *scriptedCall, threshold int64, summarize SummarizeFunc) (*Agent, *SessionStore) {
	t.Helper()
	rg := miniRegistry(t)
	led := openTestLedger(t)
	ex := &executor.Executor{Ledger: led}
	memDir := t.TempDir()
	mem, err := memory.Open(memDir)
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	ag := &Agent{
		Call: sc.call, Reg: rg, Led: led, Ex: ex,
		DataDir: dataDir, SessionID: "test-session", MaxIter: 20,
		Mem: mem, Summarize: summarize, CallCarryover: sc.callCarryover,
		RolloverThreshold: threshold,
		Sessions:          NewSessionStore(dataDir),
	}
	return ag, ag.Sessions
}

func rolloverScript() *scriptedCall {
	return &scriptedCall{
		replies: []string{
			`{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`,
			`{"action":"tool","tool_id":"test-true","inputs":[]}`,
			`{"action":"answer","text":"查完了"}`,
		},
		tokens: []int64{50000, 100, 100},
	}
}

// TestRunRolloverTriggersAndReplacesHistory：水位超阈值翻新一次，
// 摘要走 A2，history 被清空，留底文件就是 A2 里那份。
func TestRunRolloverTriggersAndReplacesHistory(t *testing.T) {
	sc := rolloverScript()
	probe := &rolloverProbe{}
	ag, mem, _ := newRolloverAgent(t, sc, 10000, probe.summarize)
	res, err := ag.Run(context.Background(), "roll-task-1", "查点东西", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" || res.ReplyDraft != "查完了" {
		t.Fatalf("Status=%s Reply=%q", res.Status, res.ReplyDraft)
	}
	// 第 1 轮水位 50000 超阈值 10000，第 2 轮开头应翻新一次。
	if probe.summaryCalls != 1 {
		t.Fatalf("摘要应调 1 次，实为 %d", probe.summaryCalls)
	}
	if !strings.Contains(probe.summaryInputs[0], "test-echo") {
		t.Fatalf("摘要素材应含第 1 步 test-echo，实为 %q", probe.summaryInputs[0])
	}
	// 翻新后第 3 轮走 A2，摘要在 carryover 里。
	if sc.carryoverCalls != 1 {
		t.Fatalf("A2 调用应 1 次，实为 %d", sc.carryoverCalls)
	}
	if !strings.Contains(sc.carryovers[0], "【摘要】已查 X") {
		t.Fatalf("A2 carryover 应含摘要，实为 %q", sc.carryovers[0])
	}
	if !strings.Contains(sc.carryovers[0], "step-") {
		t.Fatalf("A2 carryover 应附原文路径，实为 %q", sc.carryovers[0])
	}
	// 留底：换页链 1 条。
	chain, err := mem.ListCarryover()
	if err != nil || len(chain) != 1 {
		t.Fatalf("换页链应 1 条，实为 %v err=%v", chain, err)
	}
}

// TestRunRolloverSummaryFailureFallback：摘要两次失败降级为最近 6 轮原文，
// 任务照样完成，不杀任务。
func TestRunRolloverSummaryFailureFallback(t *testing.T) {
	sc := rolloverScript()
	probe := &rolloverProbe{}
	ag, mem, memDir := newRolloverAgent(t, sc, 10000, probe.summarizeFail)
	res, err := ag.Run(context.Background(), "roll-task-2", "查点东西", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("Status=%s，失败绝不杀任务", res.Status)
	}
	if probe.summaryCalls != 2 {
		t.Fatalf("摘要应调 2 次（两次失败），实为 %d", probe.summaryCalls)
	}
	chain, err := mem.ListCarryover()
	if err != nil || len(chain) != 1 {
		t.Fatalf("换页链应 1 条，实为 %v err=%v", chain, err)
	}
	data, err := os.ReadFile(filepath.Join(memDir, "carryover", chain[0]))
	if err != nil {
		t.Fatalf("读留底文件: %v", err)
	}
	if !strings.Contains(string(data), "最近 6 轮原文") || !strings.Contains(string(data), "test-echo") {
		t.Fatalf("留底应是降级原文，实为 %q", string(data))
	}
}

// TestRunRolloverMaxTwice：阈值再低，每任务最多翻新 2 次。
func TestRunRolloverMaxTwice(t *testing.T) {
	sc := &scriptedCall{
		replies: []string{
			`{"action":"tool","tool_id":"test-echo","inputs":["a"]}`,
			`{"action":"tool","tool_id":"test-echo","inputs":["b"]}`,
			`{"action":"tool","tool_id":"test-echo","inputs":["c"]}`,
			`{"action":"tool","tool_id":"test-echo","inputs":["d"]}`,
			`{"action":"tool","tool_id":"test-echo","inputs":["e"]}`,
			`{"action":"tool","tool_id":"test-echo","inputs":["f"]}`,
			`{"action":"answer","text":"查完了"}`,
		},
		tokens: []int64{50000, 50000, 50000, 50000, 50000, 50000, 100},
	}
	probe := &rolloverProbe{}
	ag, mem, _ := newRolloverAgent(t, sc, 10, probe.summarize)
	res, err := ag.Run(context.Background(), "roll-task-3", "查很多东西", "", "")
	if err != nil || res.Status != "done" {
		t.Fatalf("Run: res=%+v err=%v", res, err)
	}
	chain, err := mem.ListCarryover()
	if err != nil {
		t.Fatalf("ListCarryover: %v", err)
	}
	if len(chain) != 2 {
		t.Fatalf("每任务最多翻新 2 次，换页链应 2 条，实为 %d", len(chain))
	}
	if probe.summaryCalls != 2 {
		t.Fatalf("摘要应调 2 次，实为 %d", probe.summaryCalls)
	}
}

// TestRunRolloverSkippedWithoutMem：没接 Mem 时不翻新，正常跑完、不崩。
func TestRunRolloverSkippedWithoutMem(t *testing.T) {
	sc := &scriptedCall{
		replies: []string{
			`{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`,
			`{"action":"answer","text":"查完了"}`,
		},
		tokens: []int64{50000, 100},
	}
	ag := newTestAgent(t, sc.call)
	ag.RolloverThreshold = 10 // 阈值再低，没接 Mem 也不翻
	res, err := ag.Run(context.Background(), "roll-task-4", "查点东西", "", "")
	if err != nil || res.Status != "done" {
		t.Fatalf("没接 Mem 时应正常跑完：res=%+v err=%v", res, err)
	}
}

// TestRunRolloverWithoutSummarizeFallsBack：没接摘要调用时直接走机械降级。
func TestRunRolloverWithoutSummarizeFallsBack(t *testing.T) {
	sc := rolloverScript()
	ag, mem, _ := newRolloverAgent(t, sc, 10000, nil)
	res, err := ag.Run(context.Background(), "roll-task-5", "查点东西", "", "")
	if err != nil || res.Status != "done" {
		t.Fatalf("Run: res=%+v err=%v", res, err)
	}
	if sc.carryoverCalls != 1 {
		t.Fatalf("A2 调用应 1 次，实为 %d", sc.carryoverCalls)
	}
	if !strings.Contains(sc.carryovers[0], "最近 6 轮原文") || !strings.Contains(sc.carryovers[0], "test-echo") {
		t.Fatalf("A2 carryover 应是降级原文，实为 %q", sc.carryovers[0])
	}
	chain, err := mem.ListCarryover()
	if err != nil || len(chain) != 1 {
		t.Fatalf("换页链应 1 条，实为 %v err=%v", chain, err)
	}
}

func TestParseAction(t *testing.T) {
	if a, err := parseAction(`{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`); err != nil || a.ToolID != "test-echo" {
		t.Fatalf("tool 解析失败: %v %+v", err, a)
	}
	if a, err := parseAction(`{"action":"answer","text":"好了"}`); err != nil || a.Text != "好了" {
		t.Fatalf("answer 解析失败: %v %+v", err, a)
	}
	// 模型常在 JSON 外包解释文字：取最外层对象。
	if a, err := parseAction(`先调工具：{"action":"tool","tool_id":"test-true","inputs":[]} 就这样`); err != nil || a.ToolID != "test-true" {
		t.Fatalf("包解释文字的 JSON 应能解析: %v %+v", err, a)
	}
	if _, err := parseAction(`{"action":"tool"}`); err == nil {
		t.Fatalf("缺 tool_id 应报错")
	}
	if _, err := parseAction(`不是 JSON`); err == nil {
		t.Fatalf("非法 JSON 应报错")
	}
	if _, err := parseAction(`{"action":"wait"}`); err == nil {
		t.Fatalf("未知 action 应报错")
	}
}

func TestRunToolThenAnswer(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"tool","tool_id":"test-echo","inputs":["hello"]}`,
		`{"action":"answer","text":"echo 说了 hello"}`,
	}))
	res, err := ag.Run(context.Background(), "t1", "让 echo 说 hello", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" || res.CompletedSteps != 1 {
		t.Fatalf("应 done 且 1 步成功，实为 status=%s steps=%d", res.Status, res.CompletedSteps)
	}
	if !strings.Contains(res.ReplyDraft, "hello") {
		t.Fatalf("回复应含 hello，实为 %q", res.ReplyDraft)
	}
	if b, err := os.ReadFile(filepath.Join(ag.DataDir, "artifacts", "t1", "step-1.txt")); err != nil || !strings.Contains(string(b), "hello") {
		t.Fatalf("step-1.txt 应含 hello：%v %q", err, string(b))
	}
}

func TestRunResolveErrorThenRecover(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"tool","tool_id":"test-nope","inputs":[]}`,
		`{"action":"tool","tool_id":"test-echo","inputs":["ok"]}`,
		`{"action":"answer","text":"换工具后成功"}`,
	}))
	res, err := ag.Run(context.Background(), "t2", "先调个不存在的工具再调 echo", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" || res.CompletedSteps != 1 {
		t.Fatalf("应 done 且 1 步成功（坏工具不计），实为 status=%s steps=%d", res.Status, res.CompletedSteps)
	}
}

func TestRunMaxIterations(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"tool","tool_id":"test-echo","inputs":["x"]}`,
	}))
	ag.MaxIter = 2
	res, err := ag.Run(context.Background(), "t3", "一直调工具不交活", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "max_iterations" || res.CompletedSteps != 2 {
		t.Fatalf("应 max_iterations 且 2 步，实为 status=%s steps=%d", res.Status, res.CompletedSteps)
	}
}

func TestRunNoOutputCountsAsFailure(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"tool","tool_id":"test-true","inputs":[]}`,
		`{"action":"answer","text":"true 没输出"}`,
	}))
	res, err := ag.Run(context.Background(), "t4", "调 true（exit 0 但无输出）", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" || res.CompletedSteps != 0 {
		t.Fatalf("无输出的成功不应计入完成步数，实为 status=%s steps=%d", res.Status, res.CompletedSteps)
	}
}

// 时间预算：到点就停下来，不让开放式任务无限烧下去。
func TestRunTimeBudgetStops(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"tool","tool_id":"test-echo","inputs":["hello"]}`,
		`{"action":"tool","tool_id":"test-echo","inputs":["world"]}`,
		`{"action":"tool","tool_id":"test-echo","inputs":["again"]}`,
		`{"action":"answer","text":"答完了"}`,
	}))
	ag.TimeBudget = time.Nanosecond // 几乎立刻到点
	res, err := ag.Run(context.Background(), "t8", "一个要跑很久的任务", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// 到点后停下：不应跑完所有步骤（CompletedSteps 应小于模型想做的轮数）。
	// 这里第一轮 echo 成功后第二轮就到点了，所以完成步数至多 1。
	if res.CompletedSteps > 1 {
		t.Fatalf("时间预算应让任务早停，完成步数实为 %d", res.CompletedSteps)
	}
}

// 连续 5 轮失败就卡住停下，不再硬撑；且不受 20 步旧上限影响。
func TestRunStuckAfterConsecutiveFailures(t *testing.T) {
	// 每次都调 test-false（exit 1），模型一直不交活。
	// 5 次失败后应停下，而不是跑满 MaxIter。
	replies := []string{}
	for i := 0; i < 10; i++ {
		replies = append(replies, `{"action":"tool","tool_id":"test-false","inputs":[]}`)
	}
	ag := newTestAgent(t, stubSeq(replies))
	ag.MaxIter = 200
	res, err := ag.Run(context.Background(), "t7", "一直失败的任务", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	// 5 次失败后停下，CompletedSteps 应为 0（全失败），且不应跑满 200 轮。
	if res.CompletedSteps != 0 {
		t.Fatalf("全失败任务完成步数应为 0，实为 %d", res.CompletedSteps)
	}
	// 回复应为步骤汇总（无报告可综合，因为没用过调查类工具）。
	if !strings.Contains(res.ReplyDraft, "任务未完成") {
		t.Fatalf("卡住后应回步骤汇总，实为 %q", res.ReplyDraft)
	}
}

// 两次都不是合法 JSON 时，把原话当答案收下（不丢掉已调查的成果）。
func TestRunNonJSONTreatedAsAnswer(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"tool","tool_id":"test-echo","inputs":["hello"]}`,
		`<p>这是直接输出的答案，不是 JSON</p>`,
		`<p>这是直接输出的答案，不是 JSON</p>`,
	}))
	res, err := ag.Run(context.Background(), "t6", "调 echo 然后直接给答案", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("非 JSON 答案应被收下并 done，实为 status=%s", res.Status)
	}
	if !strings.Contains(res.ReplyDraft, "直接输出的答案") {
		t.Fatalf("回复应含模型原话，实为 %q", res.ReplyDraft)
	}
}

// 熔断后缺交付报告时，要综合一份 report.md 出来，不能只回步骤汇总。
func TestRunMaxIterationsSynthesizesReport(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"tool","tool_id":"cap-ops-echo","inputs":["hello"]}`,
		`{"action":"tool","tool_id":"cap-ops-echo","inputs":["world"]}`,
		"# 综合报告\n\n这是综合出来的分析结论。",
	}))
	ag.MaxIter = 2
	res, err := ag.Run(context.Background(), "t5", "调查一个东西", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("综合出报告后应为 done，实为 status=%s", res.Status)
	}
	if !strings.Contains(res.ReplyDraft, "综合报告") {
		t.Fatalf("回复应为综合报告，实为 %q", res.ReplyDraft)
	}
	if b, err := os.ReadFile(filepath.Join(ag.DataDir, "workspace", "t5", "report.md")); err != nil || !strings.Contains(string(b), "综合报告") {
		t.Fatalf("workspace/t5/report.md 应含综合报告：%v %q", err, string(b))
	}
	if b, err := os.ReadFile(filepath.Join(ag.DataDir, "artifacts", "t5", "reply.md")); err != nil || !strings.Contains(string(b), "综合报告") {
		t.Fatalf("artifacts/t5/reply.md 应含综合报告：%v %q", err, string(b))
	}
}

// 三层懒加载：expand 导航后调工具再交活；expand 本身不算干活，
// 但记为成功步骤（导航是进展，不触发卡住判定）。
func TestRunExpandThenToolThenAnswer(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"expand","category":"ops"}`,
		`{"action":"expand","category":"ops","subcategory":"shell"}`,
		`{"action":"tool","tool_id":"test-echo","inputs":["hello"]}`,
		`{"action":"answer","text":"echo 回来了"}`,
	}))
	res, err := ag.Run(context.Background(), "t9", "跑个 echo", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" || res.CompletedSteps != 1 {
		t.Fatalf("Status=%s CompletedSteps=%d, want done/1", res.Status, res.CompletedSteps)
	}
	if res.ReplyDraft != "echo 回来了" {
		t.Fatalf("ReplyDraft=%q", res.ReplyDraft)
	}
}

// expand 未知大类记为 expand_error，模型换招后仍能继续。
func TestRunExpandUnknownCategoryRecovers(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"expand","category":"nope"}`,
		`{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`,
		`{"action":"answer","text":"好了"}`,
	}))
	res, err := ag.Run(context.Background(), "t10", "跑个 echo", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("Status=%s, want done", res.Status)
	}
}

// parseAction 接受 expand，缺 category 报错。
func TestParseActionExpand(t *testing.T) {
	if a, err := parseAction(`{"action":"expand","category":"ops"}`); err != nil || a.Category != "ops" {
		t.Fatalf("expand 解析失败: %v %+v", err, a)
	}
	if a, err := parseAction(`{"action":"expand","category":"ops","subcategory":"shell"}`); err != nil || a.Subcategory != "shell" {
		t.Fatalf("expand 子类解析失败: %v %+v", err, a)
	}
	if _, err := parseAction(`{"action":"expand"}`); err == nil {
		t.Fatal("expand 缺 category 应报错")
	}
}

// 展开列表只展示一次：展开后的下一轮能看到完整列表，再往后只留摘要。
// 否则每轮都把几千字的列表重发一遍，提示词爆炸（2026-11-18 实测：
// 同类比标题任务提示词 16,280 → 168,774 token，主因就是列表在 history 里全文累积）。
func TestExpandListingShownOnce(t *testing.T) {
	var tails []string
	call := func(taskID, frozen, tail string) (string, int64, int64, error) {
		tails = append(tails, tail)
		switch len(tails) {
		case 1:
			return `{"action":"expand","category":"ops"}`, 100, 20, nil
		case 2:
			return `{"action":"expand","category":"ops","subcategory":"shell"}`, 100, 20, nil
		case 3:
			return `{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`, 100, 20, nil
		default:
			return `{"action":"answer","text":"好了"}`, 100, 20, nil
		}
	}
	ag := newTestAgent(t, call)
	res, err := ag.Run(context.Background(), "t11", "跑个 echo", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("Status=%s, want done", res.Status)
	}
	if len(tails) < 4 {
		t.Fatalf("只收到 %d 轮尾巴，want >= 4", len(tails))
	}
	// 第 2 轮：大类说明出现一次。
	if !strings.Contains(tails[1], "Operations tools for tests") {
		t.Fatal("第 2 轮尾巴应含展开的大类说明")
	}
	// 第 3 轮：大类说明已消失，工具列表出现一次。
	if strings.Contains(tails[2], "Operations tools for tests") {
		t.Fatal("第 3 轮尾巴不应再出现大类说明")
	}
	if !strings.Contains(tails[2], "test-echo 占位") {
		t.Fatal("第 3 轮尾巴应含展开的工具列表")
	}
	// 第 4 轮：工具列表也消失，只剩带 ID 的摘要。
	if strings.Contains(tails[3], "test-echo 占位") {
		t.Fatal("第 4 轮尾巴不应再出现工具列表")
	}
	if !strings.Contains(tails[3], "展开 ops/shell") {
		t.Fatal("第 4 轮尾巴应保留展开摘要")
	}
}

// TestRunTouchesInboxRunning 是 G2-13 号的续命回归：Run 每轮刷新 RUNNING 行的
// updated_ts，拨早 3 小时的行跑一轮后不再出现在 stale 名单里。
func TestRunTouchesInboxRunning(t *testing.T) {
	dir := t.TempDir()
	l, err := ledger.Open(filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("ledger.Open: %v", err)
	}
	defer ledger.Close(l)
	id, _, err := l.EnqueueInbox(ledger.InboxRecord{SessionID: "s", TaskID: "hb1", Seq: 1, Text: "x"})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if err := l.MarkInboxRunning(id); err != nil {
		t.Fatalf("mark RUNNING: %v", err)
	}
	// updated_ts 拨早 3 小时：没续命的话 sweepStale 一定会重排它。
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ledger.db"))
	if err != nil {
		t.Fatalf("sql open: %v", err)
	}
	defer db.Close()
	old := time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)
	if _, err := db.Exec(`UPDATE inbox_queue SET updated_ts = ? WHERE id = ?`, old, id); err != nil {
		t.Fatalf("backdate: %v", err)
	}
	call := func(taskID, frozen, tail string) (string, int64, int64, error) {
		return `{"action":"answer","text":"done"}`, 10, 5, nil
	}
	ag := &Agent{Call: call, Reg: miniRegistry(t), Led: l, Ex: &executor.Executor{Ledger: l}, DataDir: dir, SessionID: "test-session", MaxIter: 20}
	res, err := ag.Run(context.Background(), "hb1", "do it", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("Run status = %q, want done", res.Status)
	}
	rows, err := l.ListInboxByStatus(ledger.InboxRunning)
	if err != nil || len(rows) != 1 {
		t.Fatalf("running rows = %+v, err = %v, want exactly one", rows, err)
	}
	ut, err := time.Parse(time.RFC3339, rows[0].UpdatedTS)
	if err != nil {
		t.Fatalf("parse updated_ts %q: %v", rows[0].UpdatedTS, err)
	}
	if time.Since(ut) > time.Minute {
		t.Fatalf("updated_ts = %s, not refreshed by Run (want within last minute)", rows[0].UpdatedTS)
	}
	// 续命后 3000 秒阈值下不再 stale。
	stale, err := l.ListStaleInbox(3000 * time.Second)
	if err != nil {
		t.Fatalf("ListStaleInbox: %v", err)
	}
	if len(stale) != 0 {
		t.Fatalf("stale rows = %+v, want none after heartbeat", stale)
	}
}

// G4-9 号（Agent 侧）：记账失败时执行成功仍计入完成步数——
// 模型看到的是成功结果 + 记账失败标注，不是 run_error，
// 同一工具连续失败的计数也不被触发。
func TestRunLedgerFailureCountsAsSuccess(t *testing.T) {
	rg := miniRegistry(t)
	led := openTestLedger(t)
	_ = ledger.Close(led) // 关掉账本：此后 RecordExecution 必失败
	ex := &executor.Executor{Ledger: led}
	ag := &Agent{Call: stubSeq([]string{
		`{"action":"tool","tool_id":"test-echo","inputs":["hello"]}`,
		`{"action":"tool","tool_id":"test-echo","inputs":["world"]}`,
		`{"action":"answer","text":"两次 echo 都成功了"}`,
	}), Reg: rg, Led: led, Ex: ex, DataDir: t.TempDir(), SessionID: "test-session", MaxIter: 20}
	res, err := ag.Run(context.Background(), "t-ledger-fail", "两次 echo", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" || res.CompletedSteps != 2 {
		t.Fatalf("记账失败不应把成功变失败，实为 status=%s steps=%d", res.Status, res.CompletedSteps)
	}
}

// 首轮派单硬指令的关：只有任务书真给了【方法】才加。
// 「直接答」的闲聊任务不能被逼着派工具（2026-12-04 破甲 P0-1）。
func TestHasToolMethod(t *testing.T) {
	cases := []struct {
		name string
		text string
		want bool
	}{
		{"有方法", "【任务书】\n任务：X\n【方法】\n直接调 cap-code-rea（不要 expand）\n【原话】\nX", true},
		{"方法写直接答", "【任务书】\n任务：你好\n【方法】\n直接答\n【原话】\n你好", false},
		{"没有方法段", "【任务书】\n任务：X\n【原话】\nX", false},
		{"方法为空", "【任务书】\n【方法】\n\n【原话】\nX", false},
	}
	for _, c := range cases {
		if got := hasToolMethod(c.text); got != c.want {
			t.Errorf("%s: hasToolMethod=%v want %v", c.name, got, c.want)
		}
	}
}
