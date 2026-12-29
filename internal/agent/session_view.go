package agent

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// SessionBrief 是会话列表的一条（gateway GET /sessions 用）。
type SessionBrief struct {
	Key       string    `json:"key"`
	SessionID string    `json:"session_id"`
	Title     string    `json:"title"`
	Turns     int       `json:"turns"`
	LastAt    time.Time `json:"last_at"`
	CumTokens int64     `json:"cum_tokens"`
	Status    string    `json:"status"`
	LastTask  string    `json:"last_task"`
	// Unread：LastAt 晚于 LastViewedAt（有未查看的新消息 → 侧栏绿点）；
	// Running：该会话当前有任务在跑（→ 侧栏蓝点）。
	Unread  bool `json:"unread"`
	Running bool `json:"running"`
	// Workspace 是会话所属工作目录（WebUI 左侧按工作区分组；旧会话空=默认工作区）。
	Workspace string `json:"workspace,omitempty"`
	// 子智能体会话元数据（主会话为空）：子会话出现在 /sessions 并带
	// parent / origin / mode / label / delegation_depth。
	ParentTaskID    string `json:"parent_task_id,omitempty"`
	RootTaskID      string `json:"root_task_id,omitempty"`
	Origin          string `json:"origin,omitempty"`
	Mode            string `json:"mode,omitempty"`
	Label           string `json:"label,omitempty"`
	DelegationDepth int    `json:"delegation_depth,omitempty"`
}

// workspaceOf 决定会话展示的工作目录：优先会话自己的 workspace；
// 子智能体会话没有 workspace 时留空（UI 归入 AGENT-协作区）；其余回落到默认工作区。
func (s *SessionStore) workspaceOf(st *SessionState) string {
	if st == nil {
		return ""
	}
	if st.Workspace != "" {
		return st.Workspace
	}
	if st.Origin == "subagent" {
		return ""
	}
	return s.DefaultWorkspace
}

// SessionRoundView 是会话详情里的一轮（展示用）。Reply 优先取落库全文；旧会话
// 落库曾被截到 2000 字，若 artifacts/<taskID>/reply.md 更长则直接读产物全文。
type SessionRoundView struct {
	TS       time.Time `json:"ts"`
	TaskID   string    `json:"task_id"`
	TaskText string    `json:"task_text"`
	// OriginalText 是用户原话（artifacts/<taskID>/original.txt，任务书改写前的原文）。
	// WebUI「对话」页用它显示干净的用户气泡；「轨迹」页仍展示任务书全文 task_text。
	OriginalText string `json:"original_text,omitempty"`
	Reply        string `json:"reply"`
	Status       string `json:"status"`
	Title        string `json:"title"`
	TokensIn     int64  `json:"tokens_in"`
	TokensOut    int64  `json:"tokens_out"`
	// CostCNYMilli 是这一轮任务的模型费用（厘），从 expense_ledger 按 task_id 汇总。
	CostCNYMilli int64 `json:"cost_cny_milli"`
}

// SessionDetailView 是单个会话的详情。
// Total / Before / HasMore 是「翻新分段 + 向前翻页」用的分页信息：
// 轮次按 prev_sessions（旧→新）+ 当前段合并后，From end 取 n 条；total=全部轮数，
// before=本页从最新起跳过的轮数，has_more=还有更早的轮次（WebUI「加载更早」）。
type SessionDetailView struct {
	Brief   SessionBrief       `json:"brief"`
	Rounds  []SessionRoundView `json:"rounds"`
	Total   int                `json:"total"`
	Before  int                `json:"before"`
	HasMore bool               `json:"has_more"`
}

// titleText 从任务原文里取一个适合当标题的短句：
//   - 普通任务：取第一行；
//   - 企微桥格式（含「【会话上下文 · 桥侧注入】」）：用户原话在最后，取最后一个非空行，
//     并剥掉列表前缀与时间戳前缀。
func titleText(s string) string {
	// 任务书格式：第一行是「【任务书】」，标题取「任务：」后面那句。
	if strings.HasPrefix(strings.TrimSpace(s), "【任务书】") {
		for _, ln := range strings.Split(s, "\n") {
			t := strings.TrimSpace(ln)
			if strings.HasPrefix(t, "任务：") {
				return strings.TrimSpace(strings.TrimPrefix(t, "任务："))
			}
		}
	}
	if !strings.Contains(s, "【会话上下文") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[:i]
		}
		return strings.TrimSpace(s)
	}
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" || t == "---" {
			continue
		}
		t = strings.TrimPrefix(t, "- ")
		if strings.HasPrefix(t, "[") {
			if j := strings.Index(t, "] "); j >= 0 {
				t = t[j+2:]
			}
		}
		return t
	}
	return ""
}

// ListSessions 返回全部会话简报，按最后活跃时间倒序（gateway GET /sessions）。
func (s *SessionStore) ListSessions() any {
	s.mu.Lock()
	briefs := make([]SessionBrief, 0, len(s.state))
	for k, st := range s.state {
		if st == nil {
			continue
		}
		unread := st.Turns > 0 && (st.LastViewedAt.IsZero() || st.LastAt.After(st.LastViewedAt))
		briefs = append(briefs, SessionBrief{
			Key: k, SessionID: st.SessionID, Title: st.Title,
			Turns: st.Turns, LastAt: st.LastAt, CumTokens: st.CumTokens,
			Unread: unread, Running: s.running[k] > 0,
			Workspace:    s.workspaceOf(st),
			ParentTaskID: st.ParentTaskID, RootTaskID: st.RootTaskID,
			Origin: st.Origin, Mode: st.SubagentMode, Label: st.Label,
			DelegationDepth: st.DelegationDepth,
		})
	}
	s.mu.Unlock()
	sort.Slice(briefs, func(i, j int) bool { return briefs[i].LastAt.After(briefs[j].LastAt) })
	// 读每个会话的最近一轮（锁外）：补 status / last_task，标题为空时用任务首行。
	for i := range briefs {
		if rounds := s.Rounds(briefs[i].SessionID, 1); len(rounds) > 0 {
			r := rounds[len(rounds)-1]
			briefs[i].Status = r.Status
			briefs[i].LastTask = truncateRunes(titleText(r.TaskText), 80)
			if briefs[i].Title == "" || briefs[i].Title == "【任务书】" {
				briefs[i].Title = truncateRunes(titleText(r.TaskText), 40)
			}
		}
	}
	return briefs
}

// originalTaskText 读任务原话（artifacts/<taskID>/original.txt，任务书改写前）。
// 不存在/不安全/非 UTF-8 都返回空串，由前端回退到任务书里解析【原话】。
func (s *SessionStore) originalTaskText(taskID string) string {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || filepath.Base(taskID) != taskID || strings.ContainsAny(taskID, `/\`) {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(s.dir, "artifacts", taskID, "original.txt"))
	if err != nil {
		return ""
	}
	t := strings.TrimSpace(string(data))
	if t == "" || !utf8.ValidString(t) {
		return ""
	}
	return truncateRunes(t, 4000)
}

// replyArtifactText 读该轮完整回复产物 artifacts/<taskID>/reply.md（阶段 23）：
// 用于旧会话展示恢复（旧版 RecordRound 把 reply 截成 2000 字，但 agent/direct
// 路径都先把完整回复写进了 reply.md）；不存在/不安全/非 UTF-8 返回空串。
func (s *SessionStore) replyArtifactText(taskID string) string {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" || filepath.Base(taskID) != taskID || strings.ContainsAny(taskID, `/\`) {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(s.dir, "artifacts", taskID, "reply.md"))
	if err != nil {
		return ""
	}
	t := strings.TrimSpace(string(data))
	if t == "" || !utf8.ValidString(t) {
		return ""
	}
	return t
}

// allRounds 按时间顺序返回该会话的全部轮次：prev_sessions（旧→新）各段 + 当前段。
// 翻新只是把模型上下文换段，WebUI 的历史展示不应因此丢掉旧段。
func (s *SessionStore) allRounds(st *SessionState) []SessionRound {
	if st == nil {
		return nil
	}
	var all []SessionRound
	for _, p := range st.PrevSessions {
		all = append(all, s.Rounds(p.SessionID, 0)...)
	}
	all = append(all, s.Rounds(st.SessionID, 0)...)
	return all
}

// SessionDetail 返回单个会话的简报 + 最近 n 轮（跨翻新段合并后的最近 n 轮）；key 不存在返回 nil。
func (s *SessionStore) SessionDetail(key string, n int) any {
	return s.SessionDetailPage(key, n, 0)
}

// SessionDetailPage 与 SessionDetail 相同，但支持按 before 向前翻页：
// before=0 取最近 n 轮；before=k 取更早的 n 轮（从最新起跳过 k 轮）。
func (s *SessionStore) SessionDetailPage(key string, n, before int) any {
	st := s.Snapshot(key)
	if st == nil {
		return nil
	}
	if n <= 0 || n > 200 {
		n = 20
	}
	if before < 0 {
		before = 0
	}
	all := s.allRounds(st)
	total := len(all)
	end := total - before
	if end < 0 {
		end = 0
	}
	start := end - n
	if start < 0 {
		start = 0
	}
	rounds := all[start:end]
	views := make([]SessionRoundView, 0, len(rounds))
	for _, r := range rounds {
		reply := r.Reply
		// 旧会话兼容：落库被截断过、但 artifacts/<taskID>/reply.md 保留全文时，
		// 展示优先用完整产物（新会话 Reply 已全文落库，通常长度相同）。
		if full := s.replyArtifactText(r.TaskID); full != "" && len([]rune(full)) > len([]rune(reply)) {
			reply = full
		}
		v := SessionRoundView{
			TS: r.TS, TaskID: r.TaskID, TaskText: r.TaskText,
			OriginalText: s.originalTaskText(r.TaskID),
			Reply:        reply,
			Status:       r.Status, Title: truncateRunes(titleText(r.TaskText), 40),
			TokensIn: r.TokensIn, TokensOut: r.TokensOut,
		}
		if s.Ledger != nil && r.TaskID != "" {
			if sum, err := s.Ledger.SummarizeExpenseByTask(r.TaskID); err == nil {
				v.CostCNYMilli = sum.CostCNYMilli
			}
		}
		views = append(views, v)
	}
	brief := SessionBrief{
		Key: key, SessionID: st.SessionID, Title: st.Title,
		Turns: st.Turns, LastAt: st.LastAt, CumTokens: st.CumTokens,
		Workspace:    s.workspaceOf(st),
		ParentTaskID: st.ParentTaskID, RootTaskID: st.RootTaskID,
		Origin: st.Origin, Mode: st.SubagentMode, Label: st.Label,
		DelegationDepth: st.DelegationDepth,
	}
	// 简报的状态/标题取「最新一轮」（不是本页最后一条——翻旧页时本页可能全是旧的）。
	if total > 0 {
		last := all[total-1]
		brief.Status = last.Status
		brief.LastTask = truncateRunes(titleText(last.TaskText), 80)
		if brief.Title == "" || brief.Title == "【任务书】" {
			brief.Title = truncateRunes(titleText(last.TaskText), 40)
		}
	}
	return SessionDetailView{Brief: brief, Rounds: views, Total: total, Before: before, HasMore: start > 0}
}

// Rename 改会话标题（只影响列表展示，不影响上下文与轮次）。
func (s *SessionStore) Rename(key, title string) error {
	if key == "" {
		return fmt.Errorf("session: 空 key")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("session: 标题不能为空")
	}
	title = truncateRunes(title, 40)
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.state[key]
	if !ok || st == nil {
		return fmt.Errorf("session: key 不存在")
	}
	st.Title = title
	return s.saveLocked()
}

// Delete 彻底删除会话：state 条目、当前段与翻新前各段的 .jsonl 历史文件，
// 并把所有 state 备份里该 key 一并抹掉（避免从备份恢复时把已删会话带回来）。
// 与运行中任务共用按 key 锁：该 key 正在跑时拒绝删除、不等待。
// 历史文件删除失败时保留 state 条目，便于重试。data/artifacts 产物与
// ledger 账本属于任务交付与审计记录，不在本方法删除范围。
func (s *SessionStore) Delete(key string) error {
	if key == "" {
		return fmt.Errorf("session: 空 key")
	}
	if !s.tryLockKey(key) {
		return fmt.Errorf("session: 会话正在运行，结束或停止后再删")
	}
	defer s.UnlockKey(key)

	s.mu.Lock()
	st, ok := s.state[key]
	if !ok || st == nil {
		s.mu.Unlock()
		return fmt.Errorf("session: key 不存在")
	}
	ids := make([]string, 0, 1+len(st.PrevSessions))
	seen := map[string]bool{}
	addID := func(id string) {
		if safeSessionID(id) && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	addID(st.SessionID)
	for _, p := range st.PrevSessions {
		addID(p.SessionID)
	}
	s.mu.Unlock()

	// 先删历史文件：失败就保留 state，用户可重试。
	for _, id := range ids {
		p := s.HistoryPath(id)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			log.Printf("session: 删除历史文件失败 %s: %v", p, err)
			return fmt.Errorf("session: 删除历史文件失败: %w", err)
		}
	}

	s.mu.Lock()
	cur, ok := s.state[key]
	if !ok || cur == nil {
		s.mu.Unlock()
		return nil
	}
	delete(s.state, key)
	err := s.saveLocked()
	if err != nil {
		s.state[key] = cur // 落盘失败：回滚内存，磁盘仍是旧表，可重试
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.scrubStateBackups(key)
	return nil
}

// tryLockKey 尝试拿按 key 锁（不等待）。拿不到说明同一会话正有一轮在跑。
func (s *SessionStore) tryLockKey(key string) bool {
	if key == "" {
		return false
	}
	s.keyMu.Lock()
	m, ok := s.keyLocks[key]
	if !ok {
		m = &sync.Mutex{}
		s.keyLocks[key] = m
	}
	s.keyMu.Unlock()
	return m.TryLock()
}

// safeSessionID 只接受纯文件名的会话号，挡住路径分隔符与 .. 之类的穿越。
func safeSessionID(id string) bool {
	if id == "" || id == "." || id == ".." {
		return false
	}
	if filepath.Base(id) != id {
		return false
	}
	return !strings.ContainsAny(id, `/\`)
}

// scrubStateBackups 把已删 key 从所有 state 备份里抹掉（不是合法 JSON 表的跳过）。
func (s *SessionStore) scrubStateBackups(key string) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	prefix := SessionStateFile + ".bak"
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		p := filepath.Join(s.dir, e.Name())
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var raw map[string]*SessionState
		if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
			continue
		}
		if _, ok := raw[key]; !ok {
			continue
		}
		delete(raw, key)
		out, err := json.Marshal(raw)
		if err != nil {
			continue
		}
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, out, 0o600); err != nil {
			log.Printf("session: 清理备份 %s 失败: %v", e.Name(), err)
			continue
		}
		if err := os.Rename(tmp, p); err != nil {
			_ = os.Remove(tmp)
			log.Printf("session: 清理备份 %s 失败: %v", e.Name(), err)
		}
	}
}
