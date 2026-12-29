package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewSessionID_UniqueAndFormat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		id := NewSessionID()
		if len(id) != 36 {
			t.Fatalf("session id 长度应为 36，得到 %q", id)
		}
		if id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
			t.Fatalf("session id 不是 UUID 形状: %q", id)
		}
		if id[14] != '4' {
			t.Fatalf("session id 第 15 位应为版本 4，得到 %q", id)
		}
		if seen[id] {
			t.Fatalf("session id 撞名: %q", id)
		}
		seen[id] = true
	}
}

func TestSplitSessionKey(t *testing.T) {
	ch, u := SplitSessionKey("wecom:door-abc123")
	if ch != "wecom" || u != "door-abc123" {
		t.Fatalf("拆 key 错误: %q/%q", ch, u)
	}
	ch, u = SplitSessionKey("")
	if ch != "" || u != "" {
		t.Fatalf("空 key 应拆成空: %q/%q", ch, u)
	}
	ch, u = SplitSessionKey("nocolon")
	if ch != "nocolon" || u != "" {
		t.Fatalf("无冒号 key 应拆成 (key, 空): %q/%q", ch, u)
	}
}

func TestSessionStore_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test1"
	id := s.Ensure(key)
	if id == "" {
		t.Fatal("Ensure 应返回新会话号")
	}
	if err := s.RecordRound(key, SessionRound{
		TaskID: "task-1", TaskText: "查点东西", Reply: "查到了",
		TokensIn: 100, TokensOut: 50, Status: "done",
	}); err != nil {
		t.Fatalf("RecordRound: %v", err)
	}
	// 新 store 从同一目录读盘，应接上同一条会话。
	s2 := NewSessionStore(dir)
	st := s2.Snapshot(key)
	if st == nil {
		t.Fatal("重读后会话丢了")
	}
	if st.SessionID != id || st.Turns != 1 || st.LastTokens != 150 {
		t.Fatalf("重读状态不对: %+v", st)
	}
	rounds := s2.Rounds(id, 6)
	if len(rounds) != 1 || rounds[0].TaskID != "task-1" || rounds[0].Reply != "查到了" {
		t.Fatalf("重读历史不对: %+v", rounds)
	}
}

func TestSessionStore_RoundsLastSixAndBadLine(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test2"
	id := s.Ensure(key)
	for i := 1; i <= 8; i++ {
		if err := s.RecordRound(key, SessionRound{
			TaskID:   "task-" + string(rune('0'+i)),
			TaskText: "第几轮",
			TokensIn: int64(i), Status: "done",
		}); err != nil {
			t.Fatalf("RecordRound %d: %v", i, err)
		}
	}
	// 手动往历史文件里塞一行坏数据，应被跳过。
	f, err := os.OpenFile(s.HistoryPath(id), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("这行不是 JSON\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	rounds := s.Rounds(id, 6)
	if len(rounds) != 6 {
		t.Fatalf("取最近 6 轮应得 6 行，得到 %d", len(rounds))
	}
	if rounds[0].TokensIn != 3 || rounds[5].TokensIn != 8 {
		t.Fatalf("最近 6 轮应是第 3–8 轮，得到首 %d 末 %d", rounds[0].TokensIn, rounds[5].TokensIn)
	}
}

func TestSessionStore_BackupsKeepThree(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test3"
	s.Ensure(key)
	for i := 0; i < 5; i++ {
		if err := s.RecordRound(key, SessionRound{TaskID: "t", Status: "done"}); err != nil {
			t.Fatalf("RecordRound %d: %v", i, err)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	baks := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), SessionStateFile+".bak.") {
			baks++
		}
	}
	if baks != SessionStateBackups {
		t.Fatalf("备份应只留 %d 份，得到 %d 份", SessionStateBackups, baks)
	}
	// state 文件本身须是合法 JSON。
	data, err := os.ReadFile(filepath.Join(dir, SessionStateFile))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]*SessionState
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("state 文件不是合法 JSON: %v", err)
	}
}

func TestSessionStore_CorruptStateAlertsAndRecovers(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, SessionStateFile), []byte("{坏掉的 json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewSessionStore(dir)
	if s.Len() != 0 {
		t.Fatalf("损坏的 state 应读成空表，得到 %d 条", s.Len())
	}
	// 坏文件应被挪到一边留证，原路径不再是坏文件。
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), SessionStateFile+".corrupt.") {
			corrupt++
		}
	}
	if corrupt != 1 {
		t.Fatalf("坏 state 文件应挪走 1 份留证，得到 %d 份", corrupt)
	}
	// 之后照常写回，新 state 文件须是合法 JSON。
	if err := s.RecordRound("wecom:door-test4", SessionRound{TaskID: "t", Status: "done"}); err != nil {
		t.Fatalf("损坏后写回失败: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, SessionStateFile))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]*SessionState
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("写回后 state 文件不是合法 JSON: %v", err)
	}
}

func TestSessionStore_RolloverKeepsMaxPrev(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test5"
	s.Ensure(key)
	for i := 0; i < SessionMaxPrev+2; i++ {
		newID := NewSessionID()
		if err := s.Rollover(key, newID, "摘要", "LLM 摘要", 300001); err != nil {
			t.Fatalf("Rollover %d: %v", i, err)
		}
		if got := s.Snapshot(key).SessionID; got != newID {
			t.Fatalf("第 %d 次翻新后会话号应对上新号，得到 %s", i, got)
		}
	}
	st := s.Snapshot(key)
	if len(st.PrevSessions) != SessionMaxPrev {
		t.Fatalf("prev_sessions 应只留 %d 段，得到 %d 段", SessionMaxPrev, len(st.PrevSessions))
	}
	if st.Rollovers != SessionMaxPrev+2 {
		t.Fatalf("翻新次数应为 %d，得到 %d", SessionMaxPrev+2, st.Rollovers)
	}
	if st.LastTokens != 0 {
		t.Fatalf("翻新后 last_tokens 应清零，得到 %d", st.LastTokens)
	}
	if st.Carryover != "摘要" {
		t.Fatalf("翻新后 carryover 应对上摘要，得到 %q", st.Carryover)
	}
	// 旧 .jsonl 不删：第一段 prev 的 path 应还在（文件本身由 RecordRound 建，
	// 这里只验登记里的 path 拼得对、且 Rollover 不删文件）。
	if st.PrevSessions[0].Path == "" || !strings.HasSuffix(st.PrevSessions[0].Path, ".jsonl") {
		t.Fatalf("prev 登记的 path 不对: %q", st.PrevSessions[0].Path)
	}
}

func TestSessionStore_SnapshotIsCopy(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test6"
	s.Ensure(key)
	if err := s.Rollover(key, NewSessionID(), "摘要", "LLM 摘要", 1); err != nil {
		t.Fatal(err)
	}
	cp := s.Snapshot(key)
	cp.Carryover = "改掉了"
	cp.PrevSessions[0].Origin = "改掉了"
	again := s.Snapshot(key)
	if again.Carryover != "摘要" || again.PrevSessions[0].Origin != "LLM 摘要" {
		t.Fatal("Snapshot 应是深拷贝，改拷贝不应影响内存表")
	}
}

// TestSessionRound_FullReplyAndContextTruncation（阶段 23）：
// Reply 全文落库/展示；task_text 落库上限 8000；喂给模型的上下文仍截到 2000 字
// 并注明后续见产物（展示与上下文解耦）。
func TestSessionRound_FullReplyAndContextTruncation(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test7"
	id := s.Ensure(key)
	longTask := strings.Repeat("甲", 9000)
	longReply := strings.Repeat("答", 3000)
	if err := s.RecordRound(key, SessionRound{TaskID: "t", TaskText: longTask, Reply: longReply, Status: "done"}); err != nil {
		t.Fatal(err)
	}
	rounds := s.Rounds(id, 6)
	if len(rounds) != 1 {
		t.Fatalf("应读回 1 轮，得到 %d", len(rounds))
	}
	if n := len([]rune(rounds[0].TaskText)); n != SessionRoundTaskTextStoreRunes {
		t.Fatalf("task_text 落库应截到 %d 字，得到 %d 字", SessionRoundTaskTextStoreRunes, n)
	}
	if n := len([]rune(rounds[0].Reply)); n != 3000 {
		t.Fatalf("reply 应全文落库 3000 字，得到 %d 字", n)
	}
	ctx := FormatRounds(rounds)
	if n := strings.Count(ctx, "答"); n != SessionRoundTextRunes {
		t.Fatalf("模型上下文 reply 应截到 %d 字，实际 %d 字", SessionRoundTextRunes, n)
	}
	if n := strings.Count(ctx, "甲"); n != SessionRoundTextRunes {
		t.Fatalf("模型上下文 task 应截到 %d 字，实际 %d 字", SessionRoundTextRunes, n)
	}
	if !strings.Contains(ctx, "上下文仅保留前 2000 字") {
		t.Fatal("上下文截断时应注明后续内容见产物")
	}
	d, ok := s.SessionDetail(key, 5).(SessionDetailView)
	if !ok || len(d.Rounds) != 1 {
		t.Fatalf("SessionDetail 类型/条数不对：%T %v", s.SessionDetail(key, 5), d)
	}
	if n := len([]rune(d.Rounds[0].Reply)); n != 3000 {
		t.Fatalf("SessionDetail 应展示全文 reply 3000 字，得到 %d 字", n)
	}
}

func TestSessionContext(t *testing.T) {
	if got := SessionContext("", nil); got != "" {
		t.Fatalf("空摘要 + 空历史应返回空串，得到 %q", got)
	}
	rounds := []SessionRound{{
		TS:     time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC),
		TaskID: "task-1", TaskText: "查点东西", Reply: "查到了",
		TokensIn: 100, TokensOut: 50,
	}}
	got := SessionContext("接续摘要正文", rounds)
	if !strings.Contains(got, "接续摘要正文") || !strings.Contains(got, "查点东西") || !strings.Contains(got, "查到了") {
		t.Fatalf("会话上下文应含摘要与最近一轮，得到 %q", got)
	}
	if got := FormatRounds(nil); got != "" {
		t.Fatalf("空历史 FormatRounds 应返回空串，得到 %q", got)
	}
}

// writeBigHistory 直写 n 行、每行约 12KB 的历史文件（G3-30 号验收用），返回文件字节数。
func writeBigHistory(t *testing.T, s *SessionStore, id string, n int) int64 {
	t.Helper()
	var b strings.Builder
	for i := 0; i < n; i++ {
		rec := SessionRound{
			TS:        time.Now().UTC(),
			TaskID:    fmt.Sprintf("big-%d", i),
			TaskText:  "任务" + strings.Repeat("任", 2000),
			Reply:     "回复" + strings.Repeat("回", 2000),
			TokensIn:  1200,
			TokensOut: 20,
			Status:    "done",
		}
		line, err := json.Marshal(rec)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(filepath.Join(s.Dir(), SessionHistoryDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.HistoryPath(id), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.HistoryPath(id))
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

// TestSessionStore_LockKeySerializesSameKey：G3-3 号——同 key 的第二个 LockKey
// 在第一个释放前拿不到；不同 key 互不阻塞。
func TestSessionStore_LockKeySerializesSameKey(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test-lock2"
	s.LockKey(key)
	acquired := make(chan struct{})
	go func() {
		s.LockKey(key)
		close(acquired)
		s.UnlockKey(key)
	}()
	select {
	case <-acquired:
		t.Fatal("同 key 的第二个 LockKey 不应立刻拿到（第一个还持有）")
	case <-time.After(200 * time.Millisecond):
	}
	s.UnlockKey(key)
	select {
	case <-acquired:
	case <-time.After(5 * time.Second):
		t.Fatal("释放后同 key 的 LockKey 应拿到")
	}
	// 不同 key 互不阻塞。
	s.LockKey(key)
	other := make(chan struct{})
	go func() {
		s.LockKey("wecom:door-other-key")
		close(other)
		s.UnlockKey("wecom:door-other-key")
	}()
	select {
	case <-other:
	case <-time.After(5 * time.Second):
		t.Fatal("不同 key 不应互相阻塞")
	}
	s.UnlockKey(key)
}

// TestSessionStore_LockKeyReleasesOnPanic：G3-3 号——持锁的任务 panic 后，
// defer 的 UnlockKey 必须释放，下一单同 key 任务不能永久排队。
func TestSessionStore_LockKeyReleasesOnPanic(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test-lock"
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Error("应 panic")
			}
		}()
		s.LockKey(key)
		defer s.UnlockKey(key)
		panic("模拟任务崩溃")
	}()
	done := make(chan struct{})
	go func() {
		s.LockKey(key)
		s.UnlockKey(key)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("panic 后按 key 的锁仍未释放")
	}
}

// TestSessionStore_RolloverSaveFailsKeepsMemory：G3-25 号——落盘失败时 Rollover
// 返回 error，且内存里的会话号、水位、翻新次数、prev 段数原样不动。
func TestSessionStore_RolloverSaveFailsKeepsMemory(t *testing.T) {
	// data 目录在一份文件之下：任何落盘都会失败（root 也绕不过只读目录的限制，
	// 用文件当目录才稳）。
	base := t.TempDir()
	blocker := filepath.Join(base, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(blocker, "data")
	s := NewSessionStore(dir)
	key := "wecom:door-test-rollfail"
	oldID := s.Ensure(key)
	before := s.Snapshot(key)
	if before == nil {
		t.Fatal("Ensure 后应有快照")
	}
	if err := s.Rollover(key, NewSessionID(), "摘要", "LLM 摘要", 999); err == nil {
		t.Fatal("落盘必失败的 store，Rollover 应返回 error")
	}
	after := s.Snapshot(key)
	if after.SessionID != oldID {
		t.Fatalf("落盘失败后会话号不应变：%s → %s", before.SessionID, after.SessionID)
	}
	if after.CumTokens != before.CumTokens || after.Rollovers != before.Rollovers {
		t.Fatalf("落盘失败后水位/翻新次数不应变：%+v → %+v", before, after)
	}
	if len(after.PrevSessions) != len(before.PrevSessions) {
		t.Fatalf("落盘失败后 prev 段数不应变：%d → %d", len(before.PrevSessions), len(after.PrevSessions))
	}
}

// TestSessionStore_CorruptStateRestoresFromBak：G3-5 号——state 损坏后重启，
// 应从最新一份 .bak 自动恢复（turns/cum 与备份一致），坏文件留证在 .corrupt。
func TestSessionStore_CorruptStateRestoresFromBak(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test-restore"
	s.Ensure(key)
	if err := s.RecordRound(key, SessionRound{TaskID: "t1", TaskText: "第1轮", TokensIn: 100, TokensOut: 50, Status: "done"}); err != nil {
		t.Fatalf("RecordRound 1: %v", err)
	}
	if err := s.RecordRound(key, SessionRound{TaskID: "t2", TaskText: "第2轮", TokensIn: 200, TokensOut: 70, Status: "done"}); err != nil {
		t.Fatalf("RecordRound 2: %v", err)
	}
	// 第二次写回前备了第一轮的 state（turns=1、cum=150）；把当前 state 改坏。
	if err := os.WriteFile(filepath.Join(dir, SessionStateFile), []byte("{坏掉的 json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s2 := NewSessionStore(dir)
	st := s2.Snapshot(key)
	if st == nil {
		t.Fatal("从备份恢复后应读到会话")
	}
	if st.Turns != 1 || st.CumTokens != 150 {
		t.Fatalf("恢复后 turns/cum 应与备份一致（1/150），得到 %+v", st)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), SessionStateFile+".corrupt.") {
			corrupt++
		}
	}
	if corrupt != 1 {
		t.Fatalf("坏 state 文件应挪走 1 份留证，得到 %d 份", corrupt)
	}
	// 恢复后的 state 文件本身是合法 JSON。
	data, err := os.ReadFile(filepath.Join(dir, SessionStateFile))
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]*SessionState
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("恢复后 state 文件不是合法 JSON: %v", err)
	}
}

// TestSessionStore_CorruptStateAllBackupsBadFallsBackToEmpty：G3-5 号——
// state 与 .bak 全坏时走老路：当空表跑，坏文件仍留证。
func TestSessionStore_CorruptStateAllBackupsBadFallsBackToEmpty(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, SessionStateFile), []byte("{坏掉的 json"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		SessionStateFile + ".bak.20261201T000000Z-aaaa",
		SessionStateFile + ".bak.20261201T010000Z-bbbb",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{也坏了"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := NewSessionStore(dir)
	if s.Len() != 0 {
		t.Fatalf("备份全坏时应读成空表，得到 %d 条", s.Len())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	corrupt := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), SessionStateFile+".corrupt.") {
			corrupt++
		}
	}
	if corrupt != 1 {
		t.Fatalf("坏 state 文件应挪走 1 份留证，得到 %d 份", corrupt)
	}
}

// TestSessionStore_RoundsLargeFileContent：G3-30 号——2MB 历史文件下 Rounds
// 返回的轮次与逐行写入的内容一致（锁外解析不断内容）。
func TestSessionStore_RoundsLargeFileContent(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test-big"
	id := s.Ensure(key)
	size := writeBigHistory(t, s, id, 190)
	if size < 2*1024*1024 {
		t.Fatalf("历史文件应垫到 2MB 以上，实为 %d 字节", size)
	}
	rounds := s.Rounds(id, 0)
	if len(rounds) != 190 {
		t.Fatalf("全量读应回 190 轮，实为 %d", len(rounds))
	}
	if rounds[0].TaskID != "big-0" || rounds[189].TaskID != "big-189" {
		t.Fatalf("首尾轮次不对：%q/%q", rounds[0].TaskID, rounds[189].TaskID)
	}
	last6 := s.Rounds(id, 6)
	if len(last6) != 6 || last6[0].TaskID != "big-184" {
		t.Fatalf("最近 6 轮截断不对：len=%d first=%q", len(last6), last6[0].TaskID)
	}
}

// TestSessionStore_RoundsConcurrentNoDeadlock：G3-30 号——大文件解析期间，
// 别的 goroutine 调 Snapshot/RecordRound 不应被挡死（锁外解析）。
func TestSessionStore_RoundsConcurrentNoDeadlock(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "wecom:door-test-big2"
	id := s.Ensure(key)
	if size := writeBigHistory(t, s, id, 100); size < 1024*1024 {
		t.Fatalf("历史文件应垫到 1MB 以上，实为 %d 字节", size)
	}
	done := make(chan struct{})
	go func() {
		for i := 0; i < 20; i++ {
			s.Rounds(id, 0)
		}
		close(done)
	}()
	for i := 0; i < 20; i++ {
		if st := s.Snapshot(key); st == nil {
			t.Fatalf("并发 Snapshot 不应读空")
		}
		if err := s.RecordRound("wecom:door-test-big2-other", SessionRound{TaskID: fmt.Sprintf("o%d", i), Status: "done"}); err != nil {
			t.Fatalf("并发 RecordRound: %v", err)
		}
	}
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("Rounds 并发 30 秒未完成，可能死锁")
	}
}

// TestSessionStore_DeleteRemovesStateAndHistory：Delete 必须把 state 条目、
// 当前段与翻新前各段历史文件都删掉，其他会话不受影响，且重启后不复活。
func TestSessionStore_DeleteRemovesStateAndHistory(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "ui-del-test"
	oldID := s.Ensure(key)
	if err := s.RecordRound(key, SessionRound{TaskID: "t1", TaskText: "第一轮", Reply: "好", Status: "done"}); err != nil {
		t.Fatalf("RecordRound: %v", err)
	}
	newID := NewSessionID()
	if err := s.Rollover(key, newID, "摘要", "LLM 摘要", 100); err != nil {
		t.Fatalf("Rollover: %v", err)
	}
	if err := s.RecordRound(key, SessionRound{TaskID: "t2", TaskText: "第二轮", Reply: "好", Status: "done"}); err != nil {
		t.Fatalf("RecordRound: %v", err)
	}
	otherKey := "ui-keep-test"
	otherID := s.Ensure(otherKey)
	if err := s.RecordRound(otherKey, SessionRound{TaskID: "o1", TaskText: "别的", Reply: "在", Status: "done"}); err != nil {
		t.Fatalf("RecordRound other: %v", err)
	}
	backup := filepath.Join(dir, SessionStateFile+".bak.20260101T000000Z-test")
	raw := map[string]*SessionState{key: s.Snapshot(key), otherKey: s.Snapshot(otherKey)}
	if b, err := json.Marshal(raw); err == nil {
		if err := os.WriteFile(backup, b, 0o600); err != nil {
			t.Fatalf("写备份: %v", err)
		}
	}

	if err := s.Delete(key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if s.Snapshot(key) != nil {
		t.Fatalf("内存里仍残留已删会话")
	}
	for _, id := range []string{oldID, newID} {
		if _, err := os.Stat(s.HistoryPath(id)); !os.IsNotExist(err) {
			t.Fatalf("历史文件没删: %s", s.HistoryPath(id))
		}
	}
	if s.Snapshot(otherKey) == nil {
		t.Fatalf("别的会话被误删")
	}
	if _, err := os.Stat(s.HistoryPath(otherID)); err != nil {
		t.Fatalf("别的会话历史文件被误删: %v", err)
	}
	s2 := NewSessionStore(dir)
	if s2.Snapshot(key) != nil {
		t.Fatalf("重新加载后已删会话复活")
	}
	if b, err := os.ReadFile(backup); err == nil {
		var m map[string]*SessionState
		if json.Unmarshal(b, &m) == nil {
			if _, ok := m[key]; ok {
				t.Fatalf("备份里仍残留已删 key")
			}
		}
	}
	if err := s.Delete(key); err == nil {
		t.Fatalf("重复删除应报错")
	}
}

// TestSessionStore_DeleteRefusesRunningKey：同一 key 正被任务锁住时拒绝删除。
func TestSessionStore_DeleteRefusesRunningKey(t *testing.T) {
	dir := t.TempDir()
	s := NewSessionStore(dir)
	key := "ui-running-test"
	s.Ensure(key)
	if err := s.RecordRound(key, SessionRound{TaskID: "t", TaskText: "跑", Status: "done"}); err != nil {
		t.Fatalf("RecordRound: %v", err)
	}
	s.LockKey(key)
	defer s.UnlockKey(key)
	if err := s.Delete(key); err == nil {
		t.Fatalf("会话被锁住时 Delete 应拒绝")
	}
	if s.Snapshot(key) == nil {
		t.Fatalf("拒绝删除后 state 应保留")
	}
}
