package agent

import (
	"context"
	"testing"
)

// TestSessionStore_CumTokensAccumulates：同一 key 两轮 RecordRound，
// CumTokens 是两轮之和；LastTokens 仍是最后一轮的值（覆盖写没被破坏）。
// 落盘重读后累计数也在（cum_tokens 字段进了 state JSON）。
func TestSessionStore_CumTokensAccumulates(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test-cum"
	s.Ensure(key)
	if err := s.RecordRound(key, SessionRound{TaskID: "cum-1", TaskText: "第一轮", TokensIn: 100, TokensOut: 50, Status: "done"}); err != nil {
		t.Fatalf("RecordRound 1: %v", err)
	}
	st := s.Snapshot(key)
	if st.CumTokens != 150 || st.LastTokens != 150 || st.Turns != 1 {
		t.Fatalf("第 1 轮后 state 不对: %+v", st)
	}
	if err := s.RecordRound(key, SessionRound{TaskID: "cum-2", TaskText: "第二轮", TokensIn: 200, TokensOut: 70, Status: "done"}); err != nil {
		t.Fatalf("RecordRound 2: %v", err)
	}
	st = s.Snapshot(key)
	if st.CumTokens != 420 {
		t.Fatalf("两轮后 CumTokens 应为 150+270=420，得到 %d", st.CumTokens)
	}
	if st.LastTokens != 270 {
		t.Fatalf("LastTokens 应是最后一轮的 270（覆盖写），得到 %d", st.LastTokens)
	}
	if st.Turns != 2 {
		t.Fatalf("Turns 应为 2，得到 %d", st.Turns)
	}
	// 新 store 从同一目录读盘，累计数应接上。
	s2 := NewSessionStore(dir)
	st2 := s2.Snapshot(key)
	if st2 == nil || st2.CumTokens != 420 || st2.LastTokens != 270 {
		t.Fatalf("重读后累计数丢了: %+v", st2)
	}
}

// TestSessionStore_RolloverResetsCumTokens：翻新后 CumTokens 与 LastTokens 都归零。
func TestSessionStore_RolloverResetsCumTokens(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test-cumroll"
	s.Ensure(key)
	if err := s.RecordRound(key, SessionRound{TaskID: "cum-r1", TokensIn: 300, TokensOut: 120, Status: "done"}); err != nil {
		t.Fatalf("RecordRound: %v", err)
	}
	if got := s.Snapshot(key).CumTokens; got != 420 {
		t.Fatalf("翻新前 CumTokens 应为 420，得到 %d", got)
	}
	if err := s.Rollover(key, NewSessionID(), "摘要", "LLM 摘要", 420); err != nil {
		t.Fatalf("Rollover: %v", err)
	}
	st := s.Snapshot(key)
	if st.CumTokens != 0 {
		t.Fatalf("翻新后 CumTokens 应归 0，得到 %d", st.CumTokens)
	}
	if st.LastTokens != 0 {
		t.Fatalf("翻新后 LastTokens 应归 0，得到 %d", st.LastTokens)
	}
	if st.Rollovers != 1 {
		t.Fatalf("翻新次数应为 1，得到 %d", st.Rollovers)
	}
}

// TestRunSessionTaskTokensAccumulateAcrossCalls：G3-18 号——一次任务内两次模型调用
// （2000+20 与 3000+20），RecordRound 写回的应是累计 5040，不是最后一调的 3020。
func TestRunSessionTaskTokensAccumulateAcrossCalls(t *testing.T) {
	key := "wecom:door-test-multicall"
	sc := &scriptedCall{
		replies: []string{
			`{"action":"tool","tool_id":"test-echo","inputs":["hi"]}`,
			`{"action":"answer","text":"查完了"}`,
		},
		tokens: []int64{2000, 3000},
	}
	ag, store := newSessionAgent(t, sc, 100000, nil)
	if _, err := ag.Run(context.Background(), "multi-1", "查点东西", "", key); err != nil {
		t.Fatalf("Run: %v", err)
	}
	st := store.Snapshot(key)
	if st.CumTokens != 5040 {
		t.Fatalf("两次调用累计应为 (2000+20)+(3000+20)=5040，得到 %d", st.CumTokens)
	}
	if st.LastTokens != 5040 {
		t.Fatalf("LastTokens 应为本任务累计 5040，得到 %d", st.LastTokens)
	}
	rounds := store.Rounds(st.SessionID, 0)
	if len(rounds) != 1 {
		t.Fatalf("历史应有 1 轮，实为 %d", len(rounds))
	}
	if rounds[0].TokensIn+rounds[0].TokensOut != 5040 {
		t.Fatalf(".jsonl 里本轮 token 和应为 5040，得到 %d", rounds[0].TokensIn+rounds[0].TokensOut)
	}
}
