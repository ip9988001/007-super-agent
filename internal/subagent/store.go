package subagent

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store 是子智能体系统的文件持久层：
//
//	<dataDir>/subagents/tasks.json                  子任务表（descriptor + 状态）
//	<dataDir>/subagents/inbox/<child>.json          每个子智能体的 inbox（queue/steer）
//	<dataDir>/subagents/groups/<root>.jsonl         协作群聊事件（按 seq 追加）
//	<dataDir>/subagents/groups/<root>.meta.json     群元信息（session_key/title）
//	<dataDir>/subagents/pending.json                父任务离线时的待投递通知
//
// 全部写入走 tmp+rename 或 O_APPEND，锁在 Store 内串行化。
type Store struct {
	mu    sync.Mutex
	root  string // <dataDir>/subagents
	tasks map[string]*TaskRecord
	seq   map[string]int64 // groupID -> 最后一条事件的 seq
}

var safeIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)

// SafeID 把任意标识转成跨平台安全的单层文件名；不安全时用 h-<sha256 前16位>。
func SafeID(id string) string {
	id = strings.TrimSpace(id)
	if safeIDRe.MatchString(id) && id != "." && id != ".." && !strings.HasSuffix(id, ".") {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return "h-" + hex.EncodeToString(sum[:])[:16]
}

// OpenStore 打开发数据目录下的 subagents 持久层（不存在则建目录）。
func OpenStore(dataDir string) (*Store, error) {
	root := filepath.Join(dataDir, "subagents")
	for _, d := range []string{root, filepath.Join(root, "groups"), filepath.Join(root, "inbox")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("subagent store mkdir %s: %w", d, err)
		}
	}
	s := &Store{root: root, tasks: map[string]*TaskRecord{}, seq: map[string]int64{}}
	s.loadTasks()
	return s, nil
}

// Root 返回持久层根目录（测试用）。
func (s *Store) Root() string { return s.root }

func (s *Store) tasksPath() string { return filepath.Join(s.root, "tasks.json") }
func (s *Store) inboxPath(childID string) string {
	return filepath.Join(s.root, "inbox", SafeID(childID)+".json")
}
func (s *Store) groupEventsPath(groupID string) string {
	return filepath.Join(s.root, "groups", SafeID(groupID)+".jsonl")
}
func (s *Store) groupMetaPath(groupID string) string {
	return filepath.Join(s.root, "groups", SafeID(groupID)+".meta.json")
}
func (s *Store) pendingPath() string { return filepath.Join(s.root, "pending.json") }

// loadTasks 读 tasks.json；不存在当空表；损坏则改名留证后当空表跑（有日志告警）。
func (s *Store) loadTasks() {
	data, err := os.ReadFile(s.tasksPath())
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("subagent store: 读 tasks.json 失败: %v", err)
		}
		return
	}
	var raw map[string]*TaskRecord
	if err := json.Unmarshal(data, &raw); err != nil {
		log.Printf("subagent store: tasks.json 损坏，改名留证后当空表: %v", err)
		bad := s.tasksPath() + ".corrupt." + time.Now().UTC().Format("20060102T150405Z")
		if rerr := os.Rename(s.tasksPath(), bad); rerr != nil {
			log.Printf("subagent store: 坏 tasks.json 挪走失败: %v", rerr)
		}
		return
	}
	if raw != nil {
		s.tasks = raw
	}
}

// writeJSONAtomic 写临时文件再 rename（0600）。
func writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func cloneTask(r *TaskRecord) *TaskRecord {
	if r == nil {
		return nil
	}
	cp := *r
	return &cp
}

// SaveTask 写入/更新一个子任务记录（幂等 upsert）。
func (s *Store) SaveTask(rec TaskRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := rec
	if cp.UpdatedAt.IsZero() {
		cp.UpdatedAt = time.Now().UTC()
	}
	s.tasks[cp.ChildID] = &cp
	return writeJSONAtomic(s.tasksPath(), s.tasks)
}

// GetTask 读一个子任务记录（返回副本；不存在返回 nil）。
func (s *Store) GetTask(childID string) *TaskRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneTask(s.tasks[childID])
}

// ListTasks 返回全部子任务（按创建时间升序）。
func (s *Store) ListTasks() []TaskRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]TaskRecord, 0, len(s.tasks))
	for _, r := range s.tasks {
		if r != nil {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ChildID < out[j].ChildID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// Children 返回某父智能体的直接子智能体（按创建时间升序）。
func (s *Store) Children(parentID string) []TaskRecord {
	all := s.ListTasks()
	out := make([]TaskRecord, 0)
	for _, r := range all {
		if r.ParentTaskID == parentID {
			out = append(out, r)
		}
	}
	return out
}

// Descendants 返回某 root 树下的全部子智能体（按创建时间升序）。
func (s *Store) Descendants(rootID string) []TaskRecord {
	all := s.ListTasks()
	out := make([]TaskRecord, 0)
	for _, r := range all {
		if r.RootTaskID == rootID {
			out = append(out, r)
		}
	}
	return out
}

// ActiveChildren 返回某父智能体尚未结算的直属子智能体数（ownedChildren）。
func (s *Store) ActiveChildren(parentID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, r := range s.tasks {
		if r != nil && r.ParentTaskID == parentID && !r.Settled() {
			n++
		}
	}
	return n
}

// SaveInbox 覆盖写入某子智能体的 inbox（原子写）。
func (s *Store) SaveInbox(childID string, msgs []InboxMsg) error {
	if msgs == nil {
		msgs = []InboxMsg{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeJSONAtomic(s.inboxPath(childID), msgs)
}

// LoadInbox 读某子智能体的 inbox（不存在返回空）。
func (s *Store) LoadInbox(childID string) []InboxMsg {
	s.mu.Lock()
	path := s.inboxPath(childID)
	s.mu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var msgs []InboxMsg
	if err := json.Unmarshal(data, &msgs); err != nil {
		log.Printf("subagent store: inbox %s 损坏: %v", childID, err)
		return nil
	}
	return msgs
}

// AppendEvent 追加一条群聊事件（自动填 seq / ts）并返回填好的事件。
func (s *Store) AppendEvent(ev Event) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.TS.IsZero() {
		ev.TS = time.Now().UTC()
	}
	if ev.GroupID == "" {
		return ev, fmt.Errorf("subagent store: 事件缺 group_id")
	}
	path := s.groupEventsPath(ev.GroupID)
	seq, ok := s.seq[ev.GroupID]
	if !ok {
		seq = countJSONLines(path)
	}
	seq++
	ev.Seq = seq
	s.seq[ev.GroupID] = seq
	line, err := json.Marshal(ev)
	if err != nil {
		return ev, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return ev, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return ev, err
	}
	if _, werr := f.Write(append(line, '\n')); werr != nil {
		_ = f.Close()
		return ev, werr
	}
	if cerr := f.Close(); cerr != nil {
		return ev, cerr
	}
	return ev, nil
}

func countJSONLines(path string) int64 {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var n int64
	for sc.Scan() {
		if strings.TrimSpace(sc.Text()) != "" {
			n++
		}
	}
	return n
}

// Events 读某群的事件；limit<=0 返回全部，否则返回最后 limit 条。
func (s *Store) Events(groupID string, limit int) []Event {
	s.mu.Lock()
	path := s.groupEventsPath(groupID)
	s.mu.Unlock()
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		ln := strings.TrimSpace(sc.Text())
		if ln == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(ln), &ev); err != nil {
			continue
		}
		out = append(out, ev)
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

// SaveGroupMeta 写入群元信息。
func (s *Store) SaveGroupMeta(meta GroupMeta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if meta.GroupID == "" {
		return fmt.Errorf("subagent store: 群元信息缺 group_id")
	}
	if meta.RootTaskID == "" {
		meta.RootTaskID = meta.GroupID
	}
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = time.Now().UTC()
	}
	return writeJSONAtomic(s.groupMetaPath(meta.GroupID), meta)
}

// GetGroupMeta 读群元信息（不存在返回 nil）。
func (s *Store) GetGroupMeta(groupID string) *GroupMeta {
	s.mu.Lock()
	path := s.groupMetaPath(groupID)
	s.mu.Unlock()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var meta GroupMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return nil
	}
	return &meta
}

// ---- 待投递通知（父任务离线时）----

// AddPending 记一条待投递通知（父任务离线 / 唤醒失败时兜底）。
func (s *Store) AddPending(parentID, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if parentID == "" || text == "" {
		return nil
	}
	m := s.loadPendingLocked()
	m[parentID] = append(m[parentID], text)
	return writeJSONAtomic(s.pendingPath(), m)
}

// TakePending 取走某父任务的全部待投递通知（清空该键）。
func (s *Store) TakePending(parentID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.loadPendingLocked()
	out := m[parentID]
	if len(out) == 0 {
		return nil
	}
	delete(m, parentID)
	_ = writeJSONAtomic(s.pendingPath(), m)
	return out
}

// Pending 只读查看某父任务的待投递通知。
func (s *Store) Pending(parentID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.loadPendingLocked()
	return append([]string(nil), m[parentID]...)
}

func (s *Store) loadPendingLocked() map[string][]string {
	data, err := os.ReadFile(s.pendingPath())
	if err != nil {
		return map[string][]string{}
	}
	var m map[string][]string
	if err := json.Unmarshal(data, &m); err != nil || m == nil {
		return map[string][]string{}
	}
	return m
}
