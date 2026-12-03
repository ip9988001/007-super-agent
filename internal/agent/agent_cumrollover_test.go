package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRunSessionRolloverByCumulativeTokens：累计超阈值翻新一次。
// 阈值 2000，每轮两次调用 (100+20)+(1200+20)=1340：单轮水位不到阈值，
// 两轮累计 2680 才到；断言恰好翻新 1 次、翻新后 CumTokens 归 0；
// 再跑一轮确认不会连翻。
func TestRunSessionRolloverByCumulativeTokens(t *testing.T) {
	probe := &rolloverProbe{}
	key := "wecom:door-test-cumroll"
	// 每轮剧本：调一次 echo 再交活；最后一轮调用 tokensIn=1200。
	round := func() *scriptedCall {
		return &scriptedCall{
			replies: []string{
				`{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`,
				`{"action":"answer","text":"查完了"}`,
			},
			tokens: []int64{100, 1200},
		}
	}
	sc1 := round()
	ag, store := newSessionAgent(t, sc1, 2000, probe.summarize)
	oldID := store.Ensure(key)
	// 第 1 轮：累计 1220 < 2000，不翻新。
	if _, err := ag.Run(context.Background(), "cum-r1", "查点东西", "", key); err != nil {
		t.Fatalf("第 1 轮 Run: %v", err)
	}
	st := store.Snapshot(key)
	if st.Rollovers != 0 {
		t.Fatalf("第 1 轮后不应翻新，rollovers=%d", st.Rollovers)
	}
	if st.CumTokens != 1340 {
		t.Fatalf("第 1 轮后 CumTokens 应为 1340，得到 %d", st.CumTokens)
	}
	if st.SessionID != oldID {
		t.Fatalf("第 1 轮后会话号不应变")
	}
	// 第 2 轮：累计 2440 > 2000，恰好翻新 1 次。
	sc2 := round()
	ag.Call = sc2.call
	ag.CallCarryover = sc2.callCarryover
	if _, err := ag.Run(context.Background(), "cum-r2", "再查点东西", "", key); err != nil {
		t.Fatalf("第 2 轮 Run: %v", err)
	}
	st = store.Snapshot(key)
	if st.Rollovers != 1 {
		t.Fatalf("第 2 轮后翻新次数应为 1，实为 %d", st.Rollovers)
	}
	if st.SessionID == oldID {
		t.Fatal("翻新后会话号应换新")
	}
	if len(st.PrevSessions) != 1 {
		t.Fatalf("prev_sessions 应有 1 条，实为 %d", len(st.PrevSessions))
	}
	if st.CumTokens != 0 {
		t.Fatalf("翻新后 CumTokens 应归 0，得到 %d", st.CumTokens)
	}
	if probe.summaryCalls != 1 {
		t.Fatalf("摘要应只调 1 次（只翻新一次），实为 %d", probe.summaryCalls)
	}
	// 换页链 1 条：翻新只发生在 Run 结束的会话级，任务内峰值没翻新。
	chain, err := ag.Mem.ListCarryover()
	if err != nil || len(chain) != 1 {
		t.Fatalf("换页链应 1 条，实为 %v err=%v", chain, err)
	}
	newID := st.SessionID
	// 第 3 轮：累计从 0 起再加 1220，不到阈值，不连翻。
	sc3 := round()
	ag.Call = sc3.call
	ag.CallCarryover = sc3.callCarryover
	if _, err := ag.Run(context.Background(), "cum-r3", "继续查", "", key); err != nil {
		t.Fatalf("第 3 轮 Run: %v", err)
	}
	st = store.Snapshot(key)
	if st.Rollovers != 1 {
		t.Fatalf("第 3 轮后翻新次数仍应为 1，实为 %d", st.Rollovers)
	}
	if st.SessionID != newID {
		t.Fatalf("第 3 轮后会话号不应再变")
	}
	if st.CumTokens != 1340 {
		t.Fatalf("第 3 轮后 CumTokens 应为 1340，得到 %d", st.CumTokens)
	}
	if probe.summaryCalls != 1 {
		t.Fatalf("第 3 轮后摘要仍应只调过 1 次，实为 %d", probe.summaryCalls)
	}
}

// TestRunSessionKeyEmptySkipsNoHistoryFiles：空 key 时任务正常 done，
// 且不建 state 文件、也不产生任何历史文件。
// （已有 TestRunSessionKeyEmptySkips 只验 state 文件；这里补历史文件与 done 状态。）
func TestRunSessionKeyEmptySkipsNoHistoryFiles(t *testing.T) {
	ag := newTestAgent(t, stubSeq([]string{
		`{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`,
		`{"action":"answer","text":"好了"}`,
	}))
	ag.Sessions = NewSessionStore(ag.DataDir)
	res, err := ag.Run(context.Background(), "sess-n2", "跑个 echo", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("空 key 任务本身应正常 done，实为 status=%s", res.Status)
	}
	if _, err := os.Stat(filepath.Join(ag.DataDir, SessionStateFile)); !os.IsNotExist(err) {
		t.Fatalf("空 key 不应建 state 文件，stat err=%v", err)
	}
	entries, err := os.ReadDir(filepath.Join(ag.DataDir, SessionHistoryDir))
	if err == nil && len(entries) != 0 {
		t.Fatalf("空 key 不应产生历史文件，sessions/ 下有 %d 个文件", len(entries))
	}
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("读 sessions 目录失败: %v", err)
	}
}

// ---- DIRECT 轮翻新（S1 fix）----

// directPrefix 是 main.go:99 给 DIRECT 任务拼的前缀；单测里直接带上，
// 验 buildDirectSummaryMaterial / tailDigestRoundsFallback 会去前缀。
const directPrefix = "直接回答，不用调工具、不写报告。\n"

// directScript 是一轮 DIRECT 剧本：首轮模型直接 answer，只一行决定。
func directScript(reply string, tokensIn int64) *scriptedCall {
	return &scriptedCall{
		replies: []string{`{"action":"answer","text":"` + reply + `"}`},
		tokens:  []int64{tokensIn},
	}
}

// countHistoryLines 读某会话 .jsonl 的非空行数。
func countHistoryLines(t *testing.T, store *SessionStore, sessionID string) int {
	t.Helper()
	data, err := os.ReadFile(store.HistoryPath(sessionID))
	if err != nil {
		t.Fatalf("读历史文件失败: %v", err)
	}
	n := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

// TestRunSessionDirectRolloverByCumulativeTokens：DIRECT 两轮累计超阈值翻新。
// 阈值 2000，每轮 DIRECT 调用 1200+20=1220：单轮不到阈值，两轮累计 2440 才到。
func TestRunSessionDirectRolloverByCumulativeTokens(t *testing.T) {
	probe := &rolloverProbe{}
	key := "wecom:door-test-direct-cumroll"
	ag, store := newSessionAgent(t, directScript("第一轮答完了", 1200), 2000, probe.summarize)
	oldID := store.Ensure(key)
	// 第 1 轮：累计 1220 < 2000，不翻新。
	if _, err := ag.Run(context.Background(), "direct-r1", directPrefix+"第一轮任务", "", key); err != nil {
		t.Fatalf("第 1 轮 Run: %v", err)
	}
	st := store.Snapshot(key)
	if st.Rollovers != 0 {
		t.Fatalf("第 1 轮后不应翻新，rollovers=%d", st.Rollovers)
	}
	if st.CumTokens != 1220 {
		t.Fatalf("第 1 轮后 CumTokens 应为 1220，得到 %d", st.CumTokens)
	}
	if st.SessionID != oldID {
		t.Fatalf("第 1 轮后会话号不应变")
	}
	// 第 2 轮：累计 2440 > 2000，恰好翻新 1 次。
	sc2 := directScript("第二轮答完了", 1200)
	ag.Call = sc2.call
	ag.CallCarryover = sc2.callCarryover
	if _, err := ag.Run(context.Background(), "direct-r2", directPrefix+"第二轮任务", "", key); err != nil {
		t.Fatalf("第 2 轮 Run: %v", err)
	}
	st = store.Snapshot(key)
	if st.Rollovers != 1 {
		t.Fatalf("第 2 轮后翻新次数应为 1，实为 %d", st.Rollovers)
	}
	if st.SessionID == oldID {
		t.Fatal("翻新后会话号应换新")
	}
	if len(st.PrevSessions) != 1 {
		t.Fatalf("prev_sessions 应有 1 条，实为 %d", len(st.PrevSessions))
	}
	if st.CumTokens != 0 {
		t.Fatalf("翻新后 CumTokens 应归 0，得到 %d", st.CumTokens)
	}
	if probe.summaryCalls != 1 {
		t.Fatalf("摘要应只调 1 次（只翻新一次），实为 %d", probe.summaryCalls)
	}
	if st.PrevSessions[0].Origin != "LLM 摘要" {
		t.Fatalf("翻新 origin 应为 LLM 摘要，实为 %q", st.PrevSessions[0].Origin)
	}
	// 换页链 1 条。
	chain, err := ag.Mem.ListCarryover()
	if err != nil || len(chain) != 1 {
		t.Fatalf("换页链应 1 条，实为 %v err=%v", chain, err)
	}
	// 摘要素材：含第 2 轮任务与回复、含当前目标，不含工具步骤行、不含 DIRECT 前缀。
	mat := probe.summaryInputs[0]
	if !strings.Contains(mat, "第二轮任务") || !strings.Contains(mat, "第二轮答完了") {
		t.Fatalf("摘要素材应含第 2 轮任务与回复，实为 %q", mat)
	}
	if !strings.Contains(mat, "当前目标") {
		t.Fatalf("摘要素材应含“当前目标”，实为 %q", mat)
	}
	if strings.Contains(mat, " 步（") {
		t.Fatalf("DIRECT 摘要素材不应含工具步骤行，实为 %q", mat)
	}
	if strings.Contains(mat, "不用调工具") {
		t.Fatalf("摘要素材里的 DIRECT 前缀应已去掉，实为 %q", mat)
	}
	// 旧段历史仍有 2 行（没被删），新号历史为空。
	if n := countHistoryLines(t, store, oldID); n != 2 {
		t.Fatalf("旧 .jsonl 应仍有 2 行，实为 %d", n)
	}
	if rounds := store.Rounds(st.SessionID, 6); len(rounds) != 0 {
		t.Fatalf("新号历史应为空，实为 %d 轮", len(rounds))
	}
}

// TestRunSessionDirectRolloverSummaryFailFallback：摘要两次失败走降级原文摘录。
func TestRunSessionDirectRolloverSummaryFailFallback(t *testing.T) {
	probe := &rolloverProbe{}
	key := "wecom:door-test-direct-fail"
	ag, store := newSessionAgent(t, directScript("第一轮答完了", 1200), 2000, probe.summarizeFail)
	oldID := store.Ensure(key)
	if _, err := ag.Run(context.Background(), "direct-f1", directPrefix+"第一轮任务", "", key); err != nil {
		t.Fatalf("第 1 轮 Run: %v", err)
	}
	sc2 := directScript("第二轮答完了", 1200)
	ag.Call = sc2.call
	ag.CallCarryover = sc2.callCarryover
	if _, err := ag.Run(context.Background(), "direct-f2", directPrefix+"第二轮任务", "", key); err != nil {
		t.Fatalf("第 2 轮 Run: %v", err)
	}
	st := store.Snapshot(key)
	if st.Rollovers != 1 {
		t.Fatalf("翻新次数应为 1，实为 %d", st.Rollovers)
	}
	if st.SessionID == oldID {
		t.Fatal("翻新后会话号应换新")
	}
	if probe.summaryCalls != 2 {
		t.Fatalf("摘要失败应恰好重试 2 次，实为 %d", probe.summaryCalls)
	}
	if len(st.PrevSessions) != 1 || st.PrevSessions[0].Origin != "原文摘录" {
		t.Fatalf("翻新 origin 应为原文摘录，实为 %+v", st.PrevSessions)
	}
	if !strings.Contains(st.Carryover, "最近 6 轮原文（摘要模型两次失败") {
		t.Fatalf("新 Carryover 应含降级标记，实为 %q", st.Carryover)
	}
}

// TestRunSessionDirectRolloverSingleRound：只有一轮就超阈值，首轮即翻新。
func TestRunSessionDirectRolloverSingleRound(t *testing.T) {
	probe := &rolloverProbe{}
	key := "wecom:door-test-direct-single"
	ag, store := newSessionAgent(t, directScript("一轮答完了", 1200), 1000, probe.summarize)
	oldID := store.Ensure(key)
	if _, err := ag.Run(context.Background(), "direct-s1", directPrefix+"一轮任务", "", key); err != nil {
		t.Fatalf("Run: %v", err)
	}
	st := store.Snapshot(key)
	if st.Rollovers != 1 {
		t.Fatalf("翻新次数应为 1，实为 %d", st.Rollovers)
	}
	if st.SessionID == oldID {
		t.Fatal("翻新后会话号应换新")
	}
	if len(st.PrevSessions) != 1 {
		t.Fatalf("prev_sessions 应有 1 条，实为 %d", len(st.PrevSessions))
	}
	if st.CumTokens != 0 {
		t.Fatalf("翻新后 CumTokens 应归 0，得到 %d", st.CumTokens)
	}
	if probe.summaryCalls != 1 {
		t.Fatalf("摘要应只调 1 次，实为 %d", probe.summaryCalls)
	}
}

// TestRunSessionDirectKeyEmptySkipsNoHistoryFiles：DIRECT + 空 key 时任务正常
// done，且不建 state 文件、也不产生任何历史文件。
func TestRunSessionDirectKeyEmptySkipsNoHistoryFiles(t *testing.T) {
	probe := &rolloverProbe{}
	ag, _ := newSessionAgent(t, directScript("答完了", 1200), 2000, probe.summarize)
	res, err := ag.Run(context.Background(), "direct-n1", directPrefix+"跑个直接答", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("空 key 任务本身应正常 done，实为 status=%s", res.Status)
	}
	if _, err := os.Stat(filepath.Join(ag.DataDir, SessionStateFile)); !os.IsNotExist(err) {
		t.Fatalf("空 key 不应建 state 文件，stat err=%v", err)
	}
	entries, err := os.ReadDir(filepath.Join(ag.DataDir, SessionHistoryDir))
	if err == nil && len(entries) != 0 {
		t.Fatalf("空 key 不应产生历史文件，sessions/ 下有 %d 个文件", len(entries))
	}
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("读 sessions 目录失败: %v", err)
	}
}

// TestRunSessionDirectRolloverNilSummarizeFallback：Summarize 为 nil 时直接走降级。
func TestRunSessionDirectRolloverNilSummarizeFallback(t *testing.T) {
	key := "wecom:door-test-direct-nilsum"
	ag, store := newSessionAgent(t, directScript("第一轮答完了", 1200), 2000, nil)
	oldID := store.Ensure(key)
	if _, err := ag.Run(context.Background(), "direct-n1", directPrefix+"第一轮任务", "", key); err != nil {
		t.Fatalf("第 1 轮 Run: %v", err)
	}
	sc2 := directScript("第二轮答完了", 1200)
	ag.Call = sc2.call
	ag.CallCarryover = sc2.callCarryover
	if _, err := ag.Run(context.Background(), "direct-n2", directPrefix+"第二轮任务", "", key); err != nil {
		t.Fatalf("第 2 轮 Run: %v", err)
	}
	st := store.Snapshot(key)
	if st.Rollovers != 1 {
		t.Fatalf("翻新次数应为 1，实为 %d", st.Rollovers)
	}
	if st.SessionID == oldID {
		t.Fatal("翻新后会话号应换新")
	}
	if len(st.PrevSessions) != 1 || st.PrevSessions[0].Origin != "原文摘录" {
		t.Fatalf("Summarize 为 nil 时翻新 origin 应为原文摘录，实为 %+v", st.PrevSessions)
	}
	if !strings.Contains(st.Carryover, "最近 6 轮原文（摘要模型两次失败") {
		t.Fatalf("新 Carryover 应含降级标记，实为 %q", st.Carryover)
	}
}

// TestRunSessionDirectRolloverThenAgentReadsNewCarryover：DIRECT 翻新后，下一轮
// AGENT 的 A2 里须含新摘要，证明新号 + 新 carryover 能被下一轮读到。
func TestRunSessionDirectRolloverThenAgentReadsNewCarryover(t *testing.T) {
	probe := &rolloverProbe{}
	key := "wecom:door-test-direct-agent"
	ag, store := newSessionAgent(t, directScript("第一轮答完了", 1200), 2000, probe.summarize)
	oldID := store.Ensure(key)
	if _, err := ag.Run(context.Background(), "direct-a1", directPrefix+"第一轮任务", "", key); err != nil {
		t.Fatalf("第 1 轮 Run: %v", err)
	}
	sc2 := directScript("第二轮答完了", 1200)
	ag.Call = sc2.call
	ag.CallCarryover = sc2.callCarryover
	if _, err := ag.Run(context.Background(), "direct-a2", directPrefix+"第二轮任务", "", key); err != nil {
		t.Fatalf("第 2 轮 Run: %v", err)
	}
	st := store.Snapshot(key)
	if st.Rollovers != 1 || st.SessionID == oldID {
		t.Fatalf("前两轮 DIRECT 应已翻新一次，rollovers=%d 换号=%v", st.Rollovers, st.SessionID != oldID)
	}
	// 第 3 轮改走 AGENT：调一次 echo 再交活。
	sc3 := &scriptedCall{
		replies: []string{
			`{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`,
			`{"action":"answer","text":"查完了"}`,
		},
		tokens: []int64{100, 100},
	}
	ag.Call = sc3.call
	ag.CallCarryover = sc3.callCarryover
	if _, err := ag.Run(context.Background(), "direct-a3", "再查点东西", "", key); err != nil {
		t.Fatalf("第 3 轮 Run: %v", err)
	}
	if sc3.carryoverCalls < 1 {
		t.Fatalf("第 3 轮 AGENT 应至少走 1 次 A2 调用，实为 %d", sc3.carryoverCalls)
	}
	if !strings.Contains(sc3.carryovers[0], "已查 X，第 1 步完成") {
		t.Fatalf("第 3 轮 A2 应含 DIRECT 翻新的新摘要，实为 %q", sc3.carryovers[0])
	}
	st = store.Snapshot(key)
	if st.Rollovers != 1 {
		t.Fatalf("第 3 轮后翻新次数仍应为 1，实为 %d", st.Rollovers)
	}
}

// TestBuildDirectSummaryMaterial：直接测素材 builder，不走 Run。
func TestBuildDirectSummaryMaterial(t *testing.T) {
	ag := &Agent{}
	now := time.Date(2026, 12, 1, 22, 20, 0, 0, time.UTC)
	rounds := make([]SessionRound, 0, 6)
	for i := 0; i < 6; i++ {
		rounds = append(rounds, SessionRound{
			TS:        now.Add(time.Duration(i) * time.Minute),
			TaskID:    fmt.Sprintf("t%d", i+1),
			TaskText:  directPrefix + fmt.Sprintf("第%d轮任务内容", i+1),
			Reply:     fmt.Sprintf("第%d轮回复内容", i+1),
			TokensIn:  1200,
			TokensOut: 20,
		})
	}
	mat := ag.buildDirectSummaryMaterial(directPrefix+"本轮目标", "旧摘要", rounds)
	if strings.Contains(mat, "不用调工具") {
		t.Fatalf("素材里的 DIRECT 前缀应已去掉，实为 %q", mat)
	}
	if !strings.Contains(mat, "当前目标") || !strings.Contains(mat, "本轮目标") {
		t.Fatalf("素材应含当前目标，实为 %q", mat)
	}
	if !strings.Contains(mat, "上一段接续摘要") || !strings.Contains(mat, "旧摘要") {
		t.Fatalf("素材应含上一段接续摘要，实为 %q", mat)
	}
	for i := 0; i < 6; i++ {
		if !strings.Contains(mat, fmt.Sprintf("第%d轮任务内容", i+1)) {
			t.Fatalf("素材应含第 %d 轮任务，实为 %q", i+1, mat)
		}
		if !strings.Contains(mat, fmt.Sprintf("第%d轮回复内容", i+1)) {
			t.Fatalf("素材应含第 %d 轮回复，实为 %q", i+1, mat)
		}
	}
	// 每轮 2000 字文本：总长仍 ≤20000，且目标行与上一段摘要不断链。
	long := make([]SessionRound, 0, 6)
	for i := 0; i < 6; i++ {
		long = append(long, SessionRound{
			TS:        now.Add(time.Duration(i) * time.Minute),
			TaskID:    fmt.Sprintf("t%d", i+1),
			TaskText:  directPrefix + strings.Repeat("任", 2000),
			Reply:     strings.Repeat("回", 2000),
			TokensIn:  1200,
			TokensOut: 20,
		})
	}
	matLong := ag.buildDirectSummaryMaterial(directPrefix+"本轮目标", "旧摘要", long)
	if n := len([]rune(matLong)); n > 20000 {
		t.Fatalf("长素材总长应 ≤20000 字，实为 %d", n)
	}
	if !strings.Contains(matLong, "当前目标") || !strings.Contains(matLong, "上一段接续摘要") {
		t.Fatalf("长素材不断链：目标行与上一段摘要都应保留，实为 %q", matLong)
	}
	// prevCarryover 为空时不拼上一段摘要。
	matEmpty := ag.buildDirectSummaryMaterial(directPrefix+"本轮目标", "", rounds)
	if strings.Contains(matEmpty, "上一段接续摘要") {
		t.Fatalf("prevCarryover 为空时素材不应含上一段接续摘要，实为 %q", matEmpty)
	}
}

// TestTailDigestRoundsFallback：直接测降级 builder，不走 Run。
func TestTailDigestRoundsFallback(t *testing.T) {
	ag := &Agent{}
	// 空 rounds 返回“（会话无内容）”。
	if got := ag.tailDigestRoundsFallback(nil); got != "（会话无内容）" {
		t.Fatalf("空 rounds 应返回（会话无内容），实为 %q", got)
	}
	if got := ag.tailDigestRoundsFallback([]SessionRound{}); got != "（会话无内容）" {
		t.Fatalf("空 rounds 应返回（会话无内容），实为 %q", got)
	}
	now := time.Date(2026, 12, 1, 22, 20, 0, 0, time.UTC)
	rounds := []SessionRound{{
		TS:        now,
		TaskID:    "t1",
		TaskText:  directPrefix + "任务一",
		Reply:     "回复一",
		TokensIn:  1200,
		TokensOut: 20,
	}}
	got := ag.tailDigestRoundsFallback(rounds)
	// 首行与旧版标记逐字相同。
	wantHead := "最近 6 轮原文（摘要模型两次失败，降级顶上）：\n"
	if !strings.HasPrefix(got, wantHead) {
		t.Fatalf("降级首行应为 %q，实为 %q", wantHead, got)
	}
	old := ag.tailDigestFallback([]stepRecord{{
		ToolID: "test-echo", Inputs: []string{"hi"}, ExitCode: 0, Status: "done", Output: "ok",
	}})
	if strings.SplitN(old, "\n", 2)[0] != strings.SplitN(got, "\n", 2)[0] {
		t.Fatalf("新旧降级首行应逐字相同，旧版 %q，新版 %q", old, got)
	}
	if !strings.Contains(got, "任务一") || !strings.Contains(got, "回复一") {
		t.Fatalf("降级应含本轮任务与回复，实为 %q", got)
	}
	if strings.Contains(got, "不用调工具") {
		t.Fatalf("降级里的 DIRECT 前缀应已去掉，实为 %q", got)
	}
	// 6 轮长文本：总长仍 ≤6000。
	long := make([]SessionRound, 0, 6)
	for i := 0; i < 6; i++ {
		long = append(long, SessionRound{
			TS:        now.Add(time.Duration(i) * time.Minute),
			TaskID:    fmt.Sprintf("t%d", i+1),
			TaskText:  directPrefix + strings.Repeat("任", 2000),
			Reply:     strings.Repeat("回", 2000),
			TokensIn:  1200,
			TokensOut: 20,
		})
	}
	if n := len([]rune(ag.tailDigestRoundsFallback(long))); n > 6000 {
		t.Fatalf("长降级总长应 ≤6000 字，实为 %d", n)
	}
}

// TestBuildSummaryMaterialIncludesFullSegmentRounds：G3-4 号——10 轮假 rounds 里
// 第 2 轮的标记文本（早于最近 6 轮）必须进翻新素材；buildDirectSummaryMaterial 同理。
func TestBuildSummaryMaterialIncludesFullSegmentRounds(t *testing.T) {
	ag := &Agent{}
	now := time.Date(2026, 12, 1, 22, 20, 0, 0, time.UTC)
	rounds := make([]SessionRound, 0, 10)
	for i := 0; i < 10; i++ {
		rounds = append(rounds, SessionRound{
			TS:        now.Add(time.Duration(i) * time.Minute),
			TaskID:    fmt.Sprintf("t%d", i+1),
			TaskText:  directPrefix + fmt.Sprintf("第%d轮任务内容", i+1),
			Reply:     fmt.Sprintf("第%d轮回复内容", i+1),
			TokensIn:  1200,
			TokensOut: 20,
		})
	}
	rounds[1].TaskText = directPrefix + "第2轮的数是417"
	history := []stepRecord{
		{ToolID: "test-echo", Inputs: []string{"hi"}, ExitCode: 0, Status: "success", Output: "本轮查到了"},
	}
	mat := ag.buildSummaryMaterial("本轮目标", "旧摘要", history, rounds)
	if !strings.Contains(mat, "第2轮的数是417") {
		t.Fatalf("翻新素材应含第 2 轮的标记文本（全段素材），实为 %q", mat)
	}
	if !strings.Contains(mat, "第10轮任务内容") {
		t.Fatalf("翻新素材应含最新一轮，实为 %q", mat)
	}
	if !strings.Contains(mat, "本轮查到了") {
		t.Fatalf("翻新素材应含本任务步骤，实为 %q", mat)
	}
	matDirect := ag.buildDirectSummaryMaterial(directPrefix+"本轮目标", "旧摘要", rounds)
	if !strings.Contains(matDirect, "第2轮的数是417") {
		t.Fatalf("DIRECT 翻新素材应含第 2 轮的标记文本，实为 %q", matDirect)
	}
}
