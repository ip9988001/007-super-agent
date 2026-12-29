// SessionStore 是 007 的跨任务会话管理（B2，对齐二号）：会话归 daemon
// 自己管——daemon 常驻、看得见每轮用量；state 文件
// data/session-state.json（一张表，key → 会话状态）；历史文件
// data/sessions/<session_id>.jsonl（每行一轮，永久保留）。
//
// 二号的坑不学：写 state 用 tmp+rename 原子写，写前 copy 一份
// .bak.<时间戳> 留最近 3 份；读失败/损坏记日志告警，不静默重建。
// 状态常驻内存（map + 锁），每次改动立即原子落盘；
// 007 派单是 3 车道并发，同一 key 的两轮可能同时读写，加一把锁兜底。
package agent

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"007-super-agent/internal/ledger"
)

const (
	// SessionStateFile 是会话状态表文件名（放 data 根，不与
	// data/sessions/ 下的 per-task 目录混）。
	SessionStateFile = "session-state.json"
	// SessionHistoryDir 是会话历史目录（data/sessions/ 下，每会话一个 .jsonl）。
	SessionHistoryDir = "sessions"
	// SessionMaxPrev 是 prev_sessions 最多留几段（原 5，放宽到 20：WebUI 跨段显示 +
	// 「加载更早」能翻到更早的段；每段只是一条小记录，state 文件增长可忽略）。
	SessionMaxPrev = 20
	// SessionStateBackups 是 state 写前备份最多留几份。
	SessionStateBackups = 3
	// SessionRoundTextRunes 是【模型上下文重放】里 task_text / reply 单项截断（2000 字）。
	// 展示与落库不再使用它：Reply 全文落库；WebUI 会话详情在产物文件更长时优先读
	// artifacts/<taskID>/reply.md 全文（兼容旧会话，老数据也能恢复完整展示）。
	SessionRoundTextRunes = 2000
	// SessionRoundTaskTextStoreRunes 是落库时 task_text 的上限（8000 字）；Reply 不截断。
	SessionRoundTaskTextStoreRunes = 8000
	// SessionReplayRounds 是 Run 开始重放最近几轮（与 B1 tailDigestFallback 的 6 轮对齐）。
	SessionReplayRounds = 6
)

// SessionPrev 是一段旧会话的登记（翻新后留底，供回溯）。
type SessionPrev struct {
	SessionID string    `json:"session_id"`
	Path      string    `json:"path"`
	Tokens    int64     `json:"tokens"`
	At        time.Time `json:"at"`
	Origin    string    `json:"origin"` // "LLM 摘要" 或 "原文摘录"
}

// SessionState 是一条会话的状态（state 文件里 key → 这一条）。
type SessionState struct {
	SessionID string `json:"session_id"`
	// Title 是会话标题：首轮任务原话前 40 字（旧 state 文件缺这个字段=空）。
	Title      string    `json:"title,omitempty"`
	LastTokens int64     `json:"last_tokens"`
	CumTokens  int64     `json:"cum_tokens"`
	Carryover  string    `json:"carryover"`
	Turns      int       `json:"turns"`
	LastAt     time.Time `json:"last_at"`
	// LastViewedAt 是 WebUI 最近一次查看该会话的时间（阶段 19）：LastAt 晚于它
	// 就是「有新消息未查看」（侧栏绿点）；查看后变白点。
	LastViewedAt time.Time     `json:"last_viewed_at,omitempty"`
	PrevSessions []SessionPrev `json:"prev_sessions"`
	Rollovers    int           `json:"rollovers"`
	// Workspace 是该会话所属的工作目录（阶段 14）：WebUI 左侧按工作区分组展示；
	// 旧会话为空时用 SessionStore.DefaultWorkspace 兜底。
	Workspace string `json:"workspace,omitempty"`
	// —— 子智能体会话元数据（阶段 13；主会话为空）——
	ParentTaskID    string `json:"parent_task_id,omitempty"`
	RootTaskID      string `json:"root_task_id,omitempty"`
	Origin          string `json:"origin,omitempty"` // "subagent" 表示子智能体会话
	SubagentMode    string `json:"mode,omitempty"`   // continuable
	Label           string `json:"label,omitempty"`
	DelegationDepth int    `json:"delegation_depth,omitempty"`
}

// SessionMeta 是子智能体会话的元数据（写入 SessionState，供 /sessions 展示）。
type SessionMeta struct {
	ParentTaskID    string
	RootTaskID      string
	Origin          string
	Mode            string
	Label           string
	DelegationDepth int
	Workspace       string
}

// SetSessionWorkspace 记录一条会话所属的工作目录（同一工作区多次任务只写一次）。
// 用于 WebUI 左侧按工作区分组；空 key/空 workspace 直接返回 nil。
func (s *SessionStore) SetSessionWorkspace(key, workspace string) error {
	key = strings.TrimSpace(key)
	workspace = strings.TrimSpace(workspace)
	if key == "" || workspace == "" {
		return nil
	}
	if err := s.backupStateFile(); err != nil {
		log.Printf("session: state 备份失败（继续写工作区）: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.state[key]
	if !ok || st == nil {
		st = &SessionState{SessionID: NewSessionID(), LastAt: time.Now().UTC()}
		s.state[key] = st
	}
	if st.Workspace == workspace {
		return nil
	}
	st.Workspace = workspace
	return s.saveLocked()
}

// MarkRunning 增减会话的活跃任务计数（+1 任务开始，-1 任务结束）；计数归零自动清理。
// 这是运行态标记，不写盘；服务重启后未结束的任务不会留蓝点。
func (s *SessionStore) MarkRunning(key string, delta int) {
	key = strings.TrimSpace(key)
	if key == "" || delta == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == nil {
		s.running = map[string]int{}
	}
	n := s.running[key] + delta
	if n <= 0 {
		delete(s.running, key)
		return
	}
	s.running[key] = n
}

// MarkRead 把会话标记为已查看（WebUI 打开/查看会话时 POST /sessions/<key>/read 调用）：
// 记录 LastViewedAt ≥ LastAt，侧栏绿点变白点。会话不存在返回错误。
func (s *SessionStore) MarkRead(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("session: 空 key")
	}
	if err := s.backupStateFile(); err != nil {
		log.Printf("session: state 备份失败（继续写已读）: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.state[key]
	if !ok || st == nil {
		return fmt.Errorf("session: 会话不存在: %s", key)
	}
	now := time.Now().UTC()
	if st.LastAt.After(now) {
		now = st.LastAt
	}
	if !st.LastViewedAt.Equal(now) {
		st.LastViewedAt = now
		if err := s.saveLocked(); err != nil {
			return err
		}
	}
	return nil
}

// SetSessionMeta 写入/更新一条会话的元数据（不存在则自动建一条 state）。
// 用于子智能体创建时把 parent/origin/mode/label 挂到它的会话上，
// 后续该会话的 RecordRound 只更新计数，不会清掉这些字段。
func (s *SessionStore) SetSessionMeta(key string, meta SessionMeta) error {
	if key == "" {
		return fmt.Errorf("session: 空 key，拒绝写元数据")
	}
	if err := s.backupStateFile(); err != nil {
		log.Printf("session: state 备份失败（继续写元数据）: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.state[key]
	if !ok || st == nil {
		st = &SessionState{SessionID: NewSessionID(), LastAt: time.Now().UTC()}
		s.state[key] = st
	}
	st.ParentTaskID = meta.ParentTaskID
	st.RootTaskID = meta.RootTaskID
	st.Origin = meta.Origin
	st.SubagentMode = meta.Mode
	st.Label = meta.Label
	st.DelegationDepth = meta.DelegationDepth
	if strings.TrimSpace(meta.Workspace) != "" {
		st.Workspace = strings.TrimSpace(meta.Workspace)
	}
	return s.saveLocked()
}

// SessionRound 是历史文件里的一行（一轮任务）。
type SessionRound struct {
	TS        time.Time `json:"ts"`
	TaskID    string    `json:"task_id"`
	Channel   string    `json:"channel"`
	User      string    `json:"user"`
	TaskText  string    `json:"task_text"`
	Reply     string    `json:"reply"`
	TokensIn  int64     `json:"tokens_in"`
	TokensOut int64     `json:"tokens_out"`
	Artifacts []string  `json:"artifacts"`
	Status    string    `json:"status"`
}

// NewSessionID 生成一个会话号：crypto/rand 16 字节，按 UUID v4 格式排。
// 标准库，不引新依赖；与 memory.carryoverFileName 的随机后缀同路子。
func NewSessionID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// 随机源极少失败；失败就用纳秒时间戳拼一个，仍保证唯一。
		return fmt.Sprintf("sess-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // variant 10
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// SplitSessionKey 把会话 key 拆成渠道与用户：
// "wecom:door-xxxx" → ("wecom", "door-xxxx")；没有冒号返回 (key, "")。
func SplitSessionKey(key string) (channel, user string) {
	if i := strings.Index(key, ":"); i >= 0 {
		return key[:i], key[i+1:]
	}
	return key, ""
}

// SessionStore 是会话状态表 + 历史文件的磁盘存取。
type SessionStore struct {
	mu    sync.Mutex
	dir   string // data 根目录
	state map[string]*SessionState
	// keyMu/keyLocks 是 G3-3 号的按 key 锁：与短操作锁 mu 分开，绝不复用 mu。
	keyMu    sync.Mutex
	keyLocks map[string]*sync.Mutex
	// Ledger 可选：注入后 SessionDetail 会给每轮补上模型费用（厘）。
	Ledger *ledger.Ledger
	// DefaultWorkspace 是旧会话（state 里没有 workspace 字段）的兜底工作目录；
	// 由 main 启动时从 WORKSPACE_DIR 注入。只影响展示分组，不影响执行。
	DefaultWorkspace string
	// running 是内存里的活跃任务计数（sessionKey → 正在跑的任务数）：>0 时
	// /sessions 给会话标 running（WebUI 蓝点）。不持久化，进程重启即清零。
	running map[string]int
}

// NewSessionStore 建一个会话存取：启动时读盘。
// state 文件不存在是正常（第一次跑），当空表；
// 读失败/损坏记日志告警，并把坏文件挪到一边留证，不静默重建。
func NewSessionStore(dataDir string) *SessionStore {
	s := &SessionStore{dir: dataDir, state: map[string]*SessionState{}, keyLocks: map[string]*sync.Mutex{}, running: map[string]int{}}
	if err := s.load(); err != nil {
		log.Printf("session: state 文件读失败，当空表跑: %v", err)
	}
	return s
}

// Dir 返回 data 根目录（测试用）。
func (s *SessionStore) Dir() string {
	return s.dir
}

// LockKey 按会话 key 加锁（G3-3 号，选项 B）：同一 key 的任务串行跑，
// 锁住“读 state → 跑任务 → 写回翻新”整段；不同 key 用不同的锁、互不阻塞。
// 与短操作锁 mu 分开，绝不复用 mu。空 key 不加锁。
// 调用方必须用 defer 调 UnlockKey，保证 panic 后也释放。
func (s *SessionStore) LockKey(key string) {
	if key == "" {
		return
	}
	s.keyMu.Lock()
	m, ok := s.keyLocks[key]
	if !ok {
		m = &sync.Mutex{}
		s.keyLocks[key] = m
	}
	s.keyMu.Unlock()
	m.Lock()
}

// UnlockKey 释放 LockKey 拿到的按 key 锁。未加锁的 key 直接返回。
func (s *SessionStore) UnlockKey(key string) {
	if key == "" {
		return
	}
	s.keyMu.Lock()
	m, ok := s.keyLocks[key]
	s.keyMu.Unlock()
	if !ok {
		return
	}
	m.Unlock()
}

// StatePath 返回 state 文件路径。
func (s *SessionStore) StatePath() string {
	return filepath.Join(s.dir, SessionStateFile)
}

// HistoryPath 返回某会话的历史文件路径。
func (s *SessionStore) HistoryPath(sessionID string) string {
	return filepath.Join(s.dir, SessionHistoryDir, sessionID+".jsonl")
}

// Len 返回当前会话 key 数（测试用）。
func (s *SessionStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.state)
}

// load 读 state 文件进内存。文件不存在 → 空表，不报错；
// 损坏 → 记日志告警 + 坏文件改名留证 + 返回错误（调用方当空表跑）。
func (s *SessionStore) load() error {
	data, err := os.ReadFile(s.StatePath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		log.Printf("session: 读 state 文件失败: %v", err)
		return err
	}
	var raw map[string]*SessionState
	if err := json.Unmarshal(data, &raw); err != nil {
		log.Printf("session: state 文件损坏（告警，非静默重建）: %v", err)
		bad := s.StatePath() + ".corrupt." + time.Now().UTC().Format("20060102T150405Z")
		if rerr := os.Rename(s.StatePath(), bad); rerr != nil {
			log.Printf("session: 坏 state 文件挪走失败: %v", rerr)
		} else {
			log.Printf("session: 坏 state 文件已挪到 %s 留证", bad)
		}
		// G3-5 号：坏文件挪走后，按时间倒序试 .bak 备份（只留最近 3 份），
		// 最新一份校验通过就拷回原位再正常读盘；三份全坏或没有才走老路当空表跑。
		if restored, n, name := s.restoreFromBackup(); restored {
			log.Printf("session: state 文件损坏，已从备份 %s 自动恢复（第 %d 份）", name, n)
			data, err = os.ReadFile(s.StatePath())
			if err != nil {
				return fmt.Errorf("session: 恢复后读 state 文件失败: %w", err)
			}
			if err := json.Unmarshal(data, &raw); err != nil {
				return fmt.Errorf("session: 恢复的备份仍损坏: %w", err)
			}
		} else {
			return fmt.Errorf("session: state 文件损坏: %w", err)
		}
	}
	if raw == nil {
		raw = map[string]*SessionState{}
	}
	for k, v := range raw {
		if v == nil {
			delete(raw, k)
			continue
		}
		if v.SessionID == "" {
			v.SessionID = NewSessionID()
		}
		if len(v.PrevSessions) > SessionMaxPrev {
			v.PrevSessions = v.PrevSessions[len(v.PrevSessions)-SessionMaxPrev:]
		}
	}
	s.state = raw
	return nil
}

// restoreFromBackup 按时间倒序试 .bak 备份：最新一份 json.Unmarshal 校验通过
// 就拷回 state 原位，返回 (true, 第几份, 文件名)；三份全坏或没有返回 false。
// 只读 + 校验，不动 .corrupt 留证文件。
func (s *SessionStore) restoreFromBackup() (bool, int, string) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return false, 0, ""
	}
	prefix := SessionStateFile + ".bak."
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for i := len(names) - 1; i >= 0; i-- {
		name := names[i]
		data, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			continue
		}
		var raw map[string]*SessionState
		if err := json.Unmarshal(data, &raw); err != nil {
			continue
		}
		if err := os.WriteFile(s.StatePath(), data, 0o600); err != nil {
			log.Printf("session: 备份 %s 拷回原位失败: %v", name, err)
			return false, 0, ""
		}
		return true, len(names) - i, name
	}
	return false, 0, ""
}

// Ensure 取 key 对应的会话号：没有就建一条（新号、0 轮），只改内存，
// 落盘由随后的 RecordRound/Rollover 做。空 key 返回 ""。
func (s *SessionStore) Ensure(key string) string {
	if key == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.state[key]; ok && st.SessionID != "" {
		return st.SessionID
	}
	st := &SessionState{SessionID: NewSessionID(), LastAt: time.Now().UTC()}
	s.state[key] = st
	return st.SessionID
}

// Snapshot 取一条会话状态的深拷贝（不存在返回 nil），供 Run 开始读。
// 拷贝后调用方随便改，不影响内存表。
func (s *SessionStore) Snapshot(key string) *SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.state[key]
	if !ok || st == nil {
		return nil
	}
	cp := *st
	if st.PrevSessions != nil {
		cp.PrevSessions = append([]SessionPrev(nil), st.PrevSessions...)
	}
	return &cp
}

// Rounds 读某会话的历史文件，取最近 n 轮（n<=0 取全部）；
// 坏行跳过并记日志，不让一两行坏数据毁掉整段历史。文件不存在返回空。
func (s *SessionStore) Rounds(sessionID string, n int) []SessionRound {
	// G3-30 号：锁内只取路径 + 读文件，逐行解析放锁外——2MB 文件的解析
	// 不再挡住别的任务；读到的是锁内一次 ReadFile 的快照。
	s.mu.Lock()
	path := s.HistoryPath(sessionID)
	data, err := os.ReadFile(path)
	s.mu.Unlock()
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("session: 读历史文件失败: %v", err)
		}
		return nil
	}
	var rounds []SessionRound
	for _, ln := range strings.Split(string(data), "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		var r SessionRound
		if err := json.Unmarshal([]byte(ln), &r); err != nil {
			log.Printf("session: 历史文件坏行跳过: %v", err)
			continue
		}
		rounds = append(rounds, r)
	}
	if n > 0 && len(rounds) > n {
		rounds = rounds[len(rounds)-n:]
	}
	return rounds
}

// RecordRound 追加一轮记录到历史文件，并更新 state
// （last_tokens=本轮 tokensIn+tokensOut、turns+1、last_at），然后落盘。
// 先追加、再改状态、再落盘：追加失败直接返回，状态不动。
// 空 key 返回错误；任何一步失败只返回错误，不拦任务（调用方记日志）。
func (s *SessionStore) RecordRound(key string, r SessionRound) error {
	if key == "" {
		return fmt.Errorf("session: 空 key，拒绝写回")
	}
	if r.TaskText != "" {
		r.TaskText = truncateRunes(r.TaskText, SessionRoundTaskTextStoreRunes)
	}
	// 阶段 23：Reply 全文落库，不再按 2000 字截断（WebUI 展示完整；
	// 喂给模型的上下文由 FormatRounds 单独按 SessionRoundTextRunes 截断）。
	if r.TS.IsZero() {
		r.TS = time.Now().UTC()
	}
	if r.Artifacts == nil {
		r.Artifacts = []string{}
	}
	// G3-30 号：备份移出锁——持锁前先备一份旧 state（失败只记日志，继续写回）。
	if err := s.backupStateFile(); err != nil {
		log.Printf("session: state 备份失败（继续写回）: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.state[key]
	if !ok || st == nil {
		st = &SessionState{SessionID: NewSessionID(), LastAt: time.Now().UTC()}
		s.state[key] = st
	}
	line, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("session: 序列化一轮记录失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(s.dir, SessionHistoryDir), 0o755); err != nil {
		return fmt.Errorf("session: 建历史目录失败: %w", err)
	}
	f, err := os.OpenFile(s.HistoryPath(st.SessionID), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("session: 打开历史文件失败: %w", err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("session: 写历史文件失败: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("session: 关历史文件失败: %w", err)
	}
	st.LastTokens = r.TokensIn + r.TokensOut
	st.CumTokens += r.TokensIn + r.TokensOut
	st.Turns++
	st.LastAt = r.TS
	if st.Title == "" && strings.TrimSpace(r.TaskText) != "" {
		st.Title = truncateRunes(titleText(r.TaskText), 40)
	}
	return s.saveLocked()
}

// Rollover 会话级翻新登记：旧段追加进 prev_sessions（只留 5），
// 换新号、接摘要进 carryover、last_tokens 清零、rollovers+1，然后落盘。
// G3-25 号：先落盘、后改内存——先在副本上改好，落盘成功再逐字段赋回内存；
// 落盘失败直接返回，内存原样不动，下次任务水位仍超阈值、会重试翻新。
// 旧 .jsonl 保留不动。key 不存在返回错误。
func (s *SessionStore) Rollover(key, newID, carryover, origin string, tokens int64) error {
	if key == "" {
		return fmt.Errorf("session: 空 key，拒绝翻新")
	}
	// G3-30 号：备份移出锁（.bak 文件名带时间戳 + 随机后缀，不会互相覆盖）；
	// 删旧备份仍在锁内做（见 saveStateLocked）。
	if err := s.backupStateFile(); err != nil {
		log.Printf("session: state 备份失败（继续翻新）: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.state[key]
	if !ok || st == nil {
		return fmt.Errorf("session: key %q 无会话，无法翻新", key)
	}
	newState := *st
	newState.PrevSessions = append([]SessionPrev(nil), st.PrevSessions...)
	newState.PrevSessions = append(newState.PrevSessions, SessionPrev{
		SessionID: st.SessionID,
		Path:      s.HistoryPath(st.SessionID),
		Tokens:    tokens,
		At:        time.Now().UTC(),
		Origin:    origin,
	})
	if len(newState.PrevSessions) > SessionMaxPrev {
		newState.PrevSessions = newState.PrevSessions[len(newState.PrevSessions)-SessionMaxPrev:]
	}
	newState.SessionID = newID
	newState.Carryover = carryover
	newState.LastTokens = 0
	newState.CumTokens = 0
	newState.Rollovers++
	toSave := make(map[string]*SessionState, len(s.state))
	for k, v := range s.state {
		toSave[k] = v
	}
	toSave[key] = &newState
	if err := s.saveStateLocked(toSave); err != nil {
		return err
	}
	st.PrevSessions = newState.PrevSessions
	st.SessionID = newState.SessionID
	st.Carryover = newState.Carryover
	st.LastTokens = 0
	st.CumTokens = 0
	st.Rollovers = newState.Rollovers
	return nil
}

// Save 原子落盘 state 文件：备份在持锁前做（见 backupStateFile），
// 锁内只做 tmp+rename + 清旧备份。
func (s *SessionStore) Save() error {
	if err := s.backupStateFile(); err != nil {
		log.Printf("session: state 备份失败（继续写新文件）: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

// saveLocked 是 Save 的持锁版；调用方必须已持有 s.mu。
// 只做序列化 + tmp+rename + 锁内清旧备份；备份本身在持锁前做。
func (s *SessionStore) saveLocked() error {
	return s.saveStateLocked(s.state)
}

// saveStateLocked 把给定的整张 state 表原子落盘（持锁版）：序列化、tmp+rename、
// 锁内清旧备份。Rollover 传改好的副本、saveLocked 传 s.state，两处共用同一套写盘逻辑。
func (s *SessionStore) saveStateLocked(state map[string]*SessionState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("session: 序列化 state 失败: %w", err)
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("session: 建 data 目录失败: %w", err)
	}
	tmp := s.StatePath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("session: 写 state 临时文件失败: %w", err)
	}
	if err := os.Rename(tmp, s.StatePath()); err != nil {
		return fmt.Errorf("session: state 落盘失败: %w", err)
	}
	_ = os.Chmod(s.StatePath(), 0o600)
	if err := s.pruneStateBackupsLocked(); err != nil {
		log.Printf("session: 清旧 state 备份失败: %v", err)
	}
	return nil
}

// backupStateFile 写前 copy 一份 .bak.<时间戳>-<4位随机>（G3-30 号：不持锁，
// 由 RecordRound / Rollover / Save 在持锁前调；文件名带时间戳 + 随机后缀，
// 并发写也不会互相覆盖）。state 文件还不存在（第一次写）就不备份。
func (s *SessionStore) backupStateFile() error {
	if _, err := os.Stat(s.StatePath()); err != nil {
		return nil // 第一次写，无旧文件可备
	}
	data, err := os.ReadFile(s.StatePath())
	if err != nil {
		return fmt.Errorf("session: 读旧 state 备份失败: %w", err)
	}
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Errorf("session: 备份随机后缀失败: %w", err)
	}
	name := fmt.Sprintf("%s.bak.%s-%s", SessionStateFile,
		time.Now().UTC().Format("20060102T150405Z"), hex.EncodeToString(b[:]))
	if err := os.WriteFile(filepath.Join(s.dir, name), data, 0o600); err != nil {
		return fmt.Errorf("session: 写 state 备份失败: %w", err)
	}
	return nil
}

// pruneStateBackupsLocked 删旧备份、只留最近 3 份（G3-30 号：仍放锁内做，
// 避免两个任务同时删）。调用方必须已持有 s.mu。
func (s *SessionStore) pruneStateBackupsLocked() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("session: 列备份目录失败: %w", err)
	}
	prefix := SessionStateFile + ".bak."
	names := []string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), prefix) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > SessionStateBackups {
		old := names[0]
		names = names[1:]
		if err := os.Remove(filepath.Join(s.dir, old)); err != nil {
			log.Printf("session: 删旧 state 备份失败: %v", err)
		}
	}
	return nil
}

// FormatRounds 把最近几轮拼成接续上下文（供 Run 拼进 A2 区或 history）。
// contextTextForModel 把单轮文本截到模型上下文预算；被截断时注明“完整内容见产物”，
// 避免模型误以为后续内容没有生成（阶段 23 与展示/落库解耦）。
func contextTextForModel(s string, limit int) string {
	if limit <= 0 || len([]rune(s)) <= limit {
		return s
	}
	return truncateRunes(s, limit) + fmt.Sprintf("\n…（上下文仅保留前 %d 字，完整内容见该轮产物）", limit)
}

func FormatRounds(rounds []SessionRound) string {
	if len(rounds) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("【本会话最近几轮】\n")
	for i, r := range rounds {
		fmt.Fprintf(&b, "第 %d 轮 %s（%s，%d+%d token）：任务：%s\n回复：%s\n",
			i+1, r.TS.Format("2006-01-02 15:04"), r.TaskID, r.TokensIn, r.TokensOut,
			contextTextForModel(r.TaskText, SessionRoundTextRunes),
			contextTextForModel(r.Reply, SessionRoundTextRunes))
	}
	return b.String()
}

// SessionContext 拼 Run 开始要带上的会话上下文：carryover 摘要 + 最近几轮。
// 两段都有才都拼；都没有返回 ""。
func SessionContext(carryover string, rounds []SessionRound) string {
	var b strings.Builder
	if carryover != "" {
		b.WriteString(carryover)
		b.WriteString("\n")
	}
	if s := FormatRounds(rounds); s != "" {
		b.WriteString(s)
	}
	return b.String()
}
