package subagent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// groupTaskRef 是 taskID → 协作群成员的映射（工具事件/文本事件落群用）。
type groupTaskRef struct {
	groupID  string
	memberID string
	label    string
}

// activation 是一个进程内驻留的子智能体（resident）。
type activation struct {
	m   *Manager
	mu  sync.Mutex
	rec TaskRecord
	// 运行时
	running     bool
	cancel      context.CancelFunc
	interrupted bool
	looping     bool
	closed      bool
	inbox       []InboxMsg
	lastStop    string
	lastOutput  string
	cold        bool
}

func (a *activation) id() string    { return a.rec.ChildID }
func (a *activation) label() string { return a.rec.Label }

// hasPendingLocked 报告 inbox 里是否还有未投递消息（调用方须持有 a.mu）。
func (a *activation) hasPendingLocked() bool {
	for i := range a.inbox {
		if !a.inbox[i].Delivered {
			return true
		}
	}
	return false
}

func (a *activation) hasPending() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hasPendingLocked()
}

// takePending 取走全部未投递消息（标记 Delivered 并落盘）。
func (a *activation) takePending() []InboxMsg {
	a.mu.Lock()
	var out []InboxMsg
	for i := range a.inbox {
		if !a.inbox[i].Delivered {
			a.inbox[i].Delivered = true
			out = append(out, a.inbox[i])
		}
	}
	all := append([]InboxMsg(nil), a.inbox...)
	a.mu.Unlock()
	if len(out) > 0 {
		a.pruneInbox(&all)
		_ = a.m.store.SaveInbox(a.rec.ChildID, all)
	}
	return out
}

// pruneInbox 只保留最近 200 条已投递消息 + 全部未投递消息（防文件无限增长）。
func (a *activation) pruneInbox(all *[]InboxMsg) {
	msgs := *all
	if len(msgs) <= 200 {
		return
	}
	keep := make([]InboxMsg, 0, 200)
	delivered := 0
	for _, m := range msgs {
		if m.Delivered {
			delivered++
		}
	}
	drop := delivered - 100
	if drop <= 0 {
		return
	}
	for _, m := range msgs {
		if m.Delivered && drop > 0 {
			drop--
			continue
		}
		keep = append(keep, m)
	}
	*all = keep
}

// Manager 管理全部子智能体的生命周期：spawn / send_message / interrupt /
// list / 结算 / 冷恢复 / 名额池 / 群聊事件。
type Manager struct {
	cfg   Config
	store *Store

	mu        sync.Mutex
	acts      map[string]*activation
	pools     map[string]map[string]struct{} // rootID -> 活跃 childID 集合
	taskCtx   map[string]ParentCtx           // taskID -> 调用上下文
	logical   map[string]ParentCtx           // 逻辑代理 ID -> 上下文（主 root / 子智能体）
	groupRefs map[string]groupTaskRef        // taskID -> 群成员
	closed    bool

	sem  chan struct{}
	done chan struct{}
	wg   sync.WaitGroup

	closeOnce sync.Once
	idSeq     uint64
}

// NewManager 建管理器并打开文件持久层。cfg.Runner 为空时子智能体无法执行（spawn 会报错）。
func NewManager(cfg Config) (*Manager, error) {
	if cfg.DataDir == "" {
		return nil, fmt.Errorf("subagent: DataDir 为空")
	}
	if cfg.MaxDepth < 0 {
		cfg.MaxDepth = 1
	}
	if cfg.MaxActive <= 0 {
		cfg.MaxActive = 8
	}
	if cfg.ChildSem <= 0 {
		cfg.ChildSem = cfg.MaxActive
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.IDGen == nil {
		// 12 位 hex：@<id 前 6 位> 是 24 bit，多个子智能体同名短 id 冲突概率极低。
		cfg.IDGen = func() string { return randHex(6) }
	}
	store, err := OpenStore(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	return &Manager{
		cfg: cfg, store: store,
		acts:      map[string]*activation{},
		pools:     map[string]map[string]struct{}{},
		taskCtx:   map[string]ParentCtx{},
		logical:   map[string]ParentCtx{},
		groupRefs: map[string]groupTaskRef{},
		sem:       make(chan struct{}, cfg.ChildSem),
		done:      make(chan struct{}),
	}, nil
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())[:n*2]
	}
	return hex.EncodeToString(b)
}

// Config 返回当前配置的副本（测试用）。
func (m *Manager) Config() Config { return m.cfg }

// Store 返回持久层（只读查询/测试用）。
func (m *Manager) Store() *Store { return m.store }

func (m *Manager) now() time.Time { return m.cfg.Now() }

func (m *Manager) isClosed() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.closed
}

// RegisterTask 登记一个调用任务的上下文（主任务 / 子智能体）。
func (m *Manager) RegisterTask(taskID string, pc ParentCtx) {
	if taskID == "" {
		return
	}
	if pc.TaskID == "" {
		pc.TaskID = taskID
	}
	if pc.RootTaskID == "" {
		pc.RootTaskID = pc.LogicalID
	}
	if pc.RootTaskID == "" {
		pc.RootTaskID = pc.TaskID
	}
	if pc.LogicalID == "" {
		if pc.Main {
			pc.LogicalID = pc.RootTaskID
		} else {
			pc.LogicalID = pc.TaskID
		}
	}
	if pc.Main && pc.Label == "" {
		pc.Label = "主智能体"
	}
	if pc.Depth < 0 {
		pc.Depth = 0
	}
	m.mu.Lock()
	m.taskCtx[taskID] = pc
	m.logical[pc.LogicalID] = pc
	m.mu.Unlock()
	// 群成员映射：主任务的所有轮次都算 root 主成员；子智能体算自己。
	memberID := pc.LogicalID
	label := pc.Label
	if pc.Main && label == "" {
		label = "主智能体"
	}
	m.RegisterGroupTask(taskID, pc.RootTaskID, memberID, label)
}

// UnregisterTask 注销任务上下文（主 root 的逻辑上下文保留，供冷恢复/群聊识别父存活）。
func (m *Manager) UnregisterTask(taskID string) {
	m.mu.Lock()
	if pc, ok := m.taskCtx[taskID]; ok {
		if !pc.Main {
			// 子智能体任务结束时保留 logical（结算后由 tryFinish 移除）
		}
		delete(m.taskCtx, taskID)
	}
	m.mu.Unlock()
}

// RegisterGroupTask 登记 taskID 对应的协作群成员身份（工具事件/文本事件用）。
func (m *Manager) RegisterGroupTask(taskID, groupID, memberID, label string) {
	if taskID == "" || groupID == "" {
		return
	}
	if memberID == "" {
		memberID = groupID
	}
	if label == "" {
		label = "主智能体"
	}
	m.mu.Lock()
	m.groupRefs[taskID] = groupTaskRef{groupID: groupID, memberID: memberID, label: label}
	m.mu.Unlock()
}

func (m *Manager) taskRef(taskID, fallbackLabel string) groupTaskRef {
	m.mu.Lock()
	ref, ok := m.groupRefs[taskID]
	m.mu.Unlock()
	if ok {
		return ref
	}
	// 没登记：把 taskID 当作 root 主成员（旧路径/测试）。
	if fallbackLabel == "" {
		fallbackLabel = "主智能体"
	}
	return groupTaskRef{groupID: taskID, memberID: taskID, label: fallbackLabel}
}

// HandleTool 是 agent 内置工具分发入口（subagent / send_message / interrupt_agent / list_agents）。
// 返回 (输出文本, 退出码, 是否已处理)；非内置工具返回 handled=false。
func (m *Manager) HandleTool(ctx context.Context, taskID, toolID string, inputs []string) (string, int, bool) {
	if !IsToolName(toolID) {
		return "", 0, false
	}
	_ = ctx
	out, err := m.runTool(taskID, toolID, inputs)
	if err != nil {
		return err.Error(), 1, true
	}
	return out, 0, true
}

// IsToolName 报告是否为子智能体四件套工具名（大小写不敏感）。
func IsToolName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "subagent", "send_message", "interrupt_agent", "list_agents":
		return true
	}
	return false
}

// toolParentCtx 解析调用任务的上下文；未登记时从子任务记录恢复或当作主任务。
func (m *Manager) toolParentCtx(taskID string) ParentCtx {
	m.mu.Lock()
	pc, ok := m.taskCtx[taskID]
	m.mu.Unlock()
	if ok {
		return pc
	}
	if rec := m.store.GetTask(taskID); rec != nil {
		return ParentCtx{
			TaskID: rec.ChildID, LogicalID: rec.ChildID, RootTaskID: rec.RootTaskID,
			SessionKey: rec.SessionKey, ParentID: rec.ParentTaskID,
			Depth: rec.DelegationDepth, Label: rec.Label, ModelRoute: rec.ModelRoute,
			WorkspaceRoot: rec.WorkspaceRoot,
		}
	}
	return ParentCtx{TaskID: taskID, LogicalID: taskID, RootTaskID: taskID, Depth: 0, Main: true, Label: "主智能体"}
}

// reserveSlotLocked 预占一个 root 树的活跃名额（调用方须持有 m.mu）。
func (m *Manager) reserveSlotLocked(rootID, childID string) error {
	if rootID == "" {
		rootID = childID
	}
	pool := m.pools[rootID]
	if pool == nil {
		pool = map[string]struct{}{}
		m.pools[rootID] = pool
	}
	if _, ok := pool[childID]; ok {
		return nil
	}
	if len(pool) >= m.cfg.MaxActive {
		return &ActivationLimitError{Capacity: m.cfg.MaxActive}
	}
	pool[childID] = struct{}{}
	return nil
}

// releaseSlotLocked 释放名额（调用方须持有 m.mu）。
func (m *Manager) releaseSlotLocked(rootID, childID string) {
	pool := m.pools[rootID]
	if pool == nil {
		return
	}
	delete(pool, childID)
	if len(pool) == 0 {
		delete(m.pools, rootID)
	}
}

// StartSpawn 创建一个新的 continuable 后台子智能体（fresh：不继承父对话）。
// 返回 childID；深度超限返回 *DepthError；名额满返回 *ActivationLimitError。
func (m *Manager) StartSpawn(parent ParentCtx, description, prompt string) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", fmt.Errorf("subagent: prompt 不能为空")
	}
	if m.cfg.Runner == nil {
		return "", fmt.Errorf("subagent: runner 未接线")
	}
	depth := parent.Depth + 1
	if depth > m.cfg.MaxDepth {
		return "", &DepthError{Attempted: depth, MaxDepth: m.cfg.MaxDepth}
	}
	rootID := parent.RootTaskID
	if rootID == "" {
		rootID = parent.LogicalID
	}
	if rootID == "" {
		rootID = parent.TaskID
	}
	parentID := parent.LogicalID
	if parentID == "" {
		parentID = rootID
	}
	label := strings.TrimSpace(description)
	if label == "" {
		label = "subagent"
	}
	// 生成唯一 childID
	var childID string
	for i := 0; i < 8; i++ {
		childID = m.cfg.IDGen()
		if childID != "" && m.store.GetTask(childID) == nil {
			break
		}
		childID = ""
	}
	if childID == "" {
		return "", fmt.Errorf("subagent: 生成 child id 失败")
	}
	// 名额池检查（按 root 树共享）。
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", ErrClosed
	}
	if err := m.reserveSlotLocked(rootID, childID); err != nil {
		m.mu.Unlock()
		return "", err
	}
	m.mu.Unlock()

	now := m.now()
	childWS := ""
	if parent.WorkspaceRoot != "" {
		childWS = filepath.Join(parent.WorkspaceRoot, "subagents", SafeID(parentID), SafeID(childID))
	}
	rec := TaskRecord{
		ChildID:          childID,
		ParentTaskID:     parentID,
		RootTaskID:       rootID,
		SessionKey:       "subagent:" + childID,
		Mode:             ModeContinuable,
		Provider:         ProviderSpawn,
		Label:            label,
		Description:      strings.TrimSpace(description),
		Prompt:           prompt,
		DelegationDepth:  depth,
		SeedBoundary:     0,
		ModelRoute:       parent.ModelRoute,
		Status:           StatusRunning,
		CreatedAt:        now,
		UpdatedAt:        now,
		ParentSessionKey: parent.SessionKey,
		WorkspaceRoot:    parent.WorkspaceRoot,
		WorkspaceDir:     childWS,
	}
	if err := m.store.SaveTask(rec); err != nil {
		m.mu.Lock()
		m.releaseSlotLocked(rootID, childID)
		m.mu.Unlock()
		return "", fmt.Errorf("subagent: 持久化失败: %w", err)
	}
	m.EnsureGroup(rootID, parent.SessionKey, "")
	act := &activation{m: m, rec: rec}
	act.inbox = []InboxMsg{{
		ID: "init-" + childID, ChildID: childID, From: parentID, Kind: KindQueue,
		Text: prompt, Raw: true, Delivered: false, CreatedAt: now,
	}}
	_ = m.store.SaveInbox(childID, act.inbox)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		m.releaseSlotLocked(rootID, childID)
		return "", ErrClosed
	}
	m.acts[childID] = act
	m.mu.Unlock()

	// 登记子智能体自己的调用上下文（用于它再调 subagent / send_message / list_agents）。
	m.RegisterTask(childID, ParentCtx{
		TaskID: childID, LogicalID: childID, RootTaskID: rootID,
		SessionKey: rec.SessionKey, ParentID: parentID, Depth: depth,
		Label: label, ModelRoute: rec.ModelRoute, WorkspaceRoot: parent.WorkspaceRoot,
	})
	if m.cfg.Prepare != nil {
		m.cfg.Prepare(rec)
	}
	m.emit(Event{
		GroupID: rootID, MemberID: childID, MemberLabel: label, ParentID: parentID, Depth: depth,
		Kind: EventSystem, Status: "started",
		Text: "子智能体启动：" + label + "（id=" + childID + "）",
	})
	m.startLoop(act)
	return childID, nil
}

// getAct 取 resident activation（不存在返回 nil）。
func (m *Manager) getAct(childID string) *activation {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.acts[childID]
}

// hasAct 报告是否 resident。
func (m *Manager) hasAct(childID string) bool { return m.getAct(childID) != nil }

// startLoop 启动（或复用）activation 的执行循环。
func (m *Manager) startLoop(act *activation) {
	act.mu.Lock()
	if act.looping || act.closed {
		act.mu.Unlock()
		return
	}
	act.looping = true
	act.mu.Unlock()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() {
			act.mu.Lock()
			act.looping = false
			act.mu.Unlock()
		}()
		m.runLoop(act)
	}()
}

// buildTurnRequestLocked 把待投递消息拼成本轮任务文本（调用方须持有 act.mu）。
func (m *Manager) buildTurnRequestLocked(act *activation, msgs []InboxMsg) TurnRequest {
	var b strings.Builder
	sender := ""
	for i, msg := range msgs {
		if i > 0 {
			b.WriteString("\n\n")
		}
		if msg.Raw {
			b.WriteString(msg.Text)
			continue
		}
		if msg.From != "" {
			if sender == "" {
				sender = msg.From
			}
			fmt.Fprintf(&b, "Agent %s sent a message:\n%s", msg.From, msg.Text)
		} else {
			b.WriteString(msg.Text)
		}
	}
	source := "message"
	if act.cold {
		source = "cold-resume"
		act.cold = false
	} else if act.rec.Turns == 0 {
		source = "spawn"
	}
	return TurnRequest{
		ChildID: act.rec.ChildID, ParentTaskID: act.rec.ParentTaskID, RootTaskID: act.rec.RootTaskID,
		SessionKey: act.rec.SessionKey, Label: act.rec.Label, Prompt: strings.TrimSpace(b.String()),
		Depth: act.rec.DelegationDepth, ModelRoute: act.rec.ModelRoute,
		WorkspaceDir: act.rec.WorkspaceDir, Source: source, SenderID: sender,
	}
}

// runLoop 是单个子智能体的串行回合循环：有 inbox 就开一轮，跑完再检查；
// 只有「活动结束 + inbox 空 + ownedChildren=0」才结算。
func (m *Manager) runLoop(act *activation) {
	for {
		if m.isClosed() {
			return
		}
		msgs := act.takePending()
		if len(msgs) == 0 {
			m.tryFinish(act)
			return
		}
		select {
		case m.sem <- struct{}{}:
		case <-m.done:
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		act.mu.Lock()
		act.running = true
		act.cancel = cancel
		act.interrupted = false
		req := m.buildTurnRequestLocked(act, msgs)
		act.mu.Unlock()

		// 落盘 running 状态 + 状态事件。
		act.mu.Lock()
		rec := act.rec
		rec.Status = StatusRunning
		rec.UpdatedAt = m.now()
		act.rec = rec
		act.mu.Unlock()
		_ = m.store.SaveTask(rec)
		m.emitStatus(act, StatusRunning)

		res, err := m.cfg.Runner(ctx, req)
		<-m.sem
		canceled := ctx.Err() != nil
		cancel()

		stop := normalizeStop(res, err, canceled)
		output := res.Reply
		if err != nil && strings.TrimSpace(output) == "" {
			output = err.Error()
		}
		act.mu.Lock()
		act.running = false
		act.cancel = nil
		act.lastStop = stop
		act.lastOutput = output
		interrupted := act.interrupted
		act.rec.Turns++
		act.rec.TokensIn += res.TokensIn
		act.rec.TokensOut += res.TokensOut
		act.rec.Status = StatusInactive
		act.rec.LastOutput = truncRunes(output, 4000)
		if err != nil {
			act.rec.Error = err.Error()
		} else if res.Status == "error" && res.Err != "" {
			act.rec.Error = res.Err
		} else {
			act.rec.Error = ""
		}
		act.rec.UpdatedAt = m.now()
		rec = act.rec
		act.mu.Unlock()
		_ = m.store.SaveTask(rec)

		// 文本气泡 + 状态
		if strings.TrimSpace(output) != "" {
			m.emit(Event{
				GroupID: rec.RootTaskID, MemberID: rec.ChildID, MemberLabel: rec.Label,
				ParentID: rec.ParentTaskID, Depth: rec.DelegationDepth,
				Kind: EventText, Text: truncRunes(output, 6000), Status: rec.Status, TaskID: rec.ChildID,
			})
		}
		if err != nil || stop == StopError {
			m.emit(Event{
				GroupID: rec.RootTaskID, MemberID: rec.ChildID, MemberLabel: rec.Label,
				ParentID: rec.ParentTaskID, Depth: rec.DelegationDepth,
				Kind: EventSystem, Status: StopError, Text: "子智能体 " + rec.Label + " 执行出错：" + truncRunes(output, 300),
			})
		}
		m.emitStatus(act, StatusInactive)

		if interrupted {
			// 只停当前轮、keepInbox：有未投递消息时保持 resident idle，不自动开新轮；
			// 没有待处理消息且没有未结算子智能体时走结算（aborted）。
			if act.hasPending() {
				log.Printf("subagent %s interrupted; inbox kept (%d pending)", rec.ChildID, len(act.inbox))
				return
			}
			m.tryFinish(act)
			return
		}
		if !act.hasPending() {
			m.tryFinish(act)
			return
		}
	}
}

// normalizeStop 把 Runner 结果/上下文状态映射为 DSH stopReason。
func normalizeStop(res TurnResult, err error, canceled bool) string {
	if canceled {
		return StopAborted
	}
	if err != nil {
		return StopError
	}
	switch res.Status {
	case "done", "partial", "", "success":
		return StopCompleted
	case "aborted", "interrupted":
		return StopAborted
	case "max_iterations", "max-tokens", "max_tokens":
		return StopMaxTokens
	case "refused", "refusal":
		return StopRefusal
	case "error", "failed", "agent_error":
		return StopError
	default:
		return StopCompleted
	}
}

// settlementSummary 对齐 DSH 的结算首行。
func settlementSummary(childID, stopReason string) string {
	subject := "Background subagent " + childID
	switch stopReason {
	case StopCompleted:
		return subject + " finished and will do no further work unless you send it more."
	case StopAborted:
		return subject + " was stopped before it finished."
	case StopMaxTokens:
		return subject + " ran out of room before it finished."
	case StopRefusal:
		return subject + " declined the task."
	case StopError:
		return subject + " failed before it finished."
	default:
		return subject + " ended abnormally (" + stopReason + ") before it finished."
	}
}

// settlementMessage 构造发给父智能体的结算通知全文。
func settlementMessage(childID, stopReason, output string) string {
	text := settlementSummary(childID, stopReason)
	if strings.TrimSpace(output) == "" {
		return text + "\nIt left no closing message."
	}
	return text + "\nIts closing message:\n" + output
}

// tryFinish 检查结算条件：活动结束 + inbox 空 + ownedChildren=0 → 结算并通知父。
func (m *Manager) tryFinish(act *activation) {
	act.mu.Lock()
	if act.running || act.closed || act.hasPendingLocked() {
		act.mu.Unlock()
		return
	}
	rec := act.rec
	if m.store.ActiveChildren(rec.ChildID) > 0 {
		// 还有未结算的直属子智能体：保持 resident idle，等它们结算后回调。
		act.mu.Unlock()
		return
	}
	act.closed = true
	stop := act.lastStop
	if stop == "" {
		stop = StopCompleted
	}
	output := act.lastOutput
	act.mu.Unlock()

	// 从 resident 移除、释放名额。
	m.mu.Lock()
	if cur, ok := m.acts[rec.ChildID]; ok && cur == act {
		delete(m.acts, rec.ChildID)
	}
	m.releaseSlotLocked(rec.RootTaskID, rec.ChildID)
	delete(m.logical, rec.ChildID)
	delete(m.taskCtx, rec.ChildID)
	m.mu.Unlock()

	rec.Status = StatusInactive
	rec.StopReason = stop
	rec.CompletedAt = m.now()
	rec.UpdatedAt = rec.CompletedAt
	rec.LastOutput = truncRunes(output, 4000)
	act.mu.Lock()
	act.rec = rec
	act.mu.Unlock()
	if err := m.store.SaveTask(rec); err != nil {
		log.Printf("subagent %s: 结算落盘失败: %v", rec.ChildID, err)
	}
	msg := settlementMessage(rec.ChildID, stop, output)
	m.emit(Event{
		GroupID: rec.RootTaskID, MemberID: rec.ChildID, MemberLabel: rec.Label,
		ParentID: rec.ParentTaskID, Depth: rec.DelegationDepth,
		Kind: EventSettle, Text: msg, Status: stop, TaskID: rec.ChildID,
	})
	m.notifyParent(rec, msg)
}

// notifyParent 把结算通知投给父智能体：父是 resident 子智能体 → 投 inbox；
// 父是主智能体（或离线父）→ ParentNotify（忙 steer / 闲唤醒）；失败落 pending 兜底。
func (m *Manager) notifyParent(rec TaskRecord, text string) {
	parentID := rec.ParentTaskID
	if parentID == "" {
		return
	}
	if act := m.getAct(parentID); act != nil {
		m.deliver(act, InboxMsg{ChildID: parentID, Raw: true, Text: text})
		return
	}
	if parentID == rec.RootTaskID || m.parentAlive(parentID) {
		if m.cfg.ParentNotify != nil {
			if err := m.cfg.ParentNotify(parentID, rec.RootTaskID, rec.ParentSessionKey, text); err == nil {
				return
			} else {
				log.Printf("subagent %s: 父通知失败（落 pending）: %v", rec.ChildID, err)
			}
		}
	}
	if err := m.store.AddPending(parentID, text); err != nil {
		log.Printf("subagent %s: 写 pending 失败: %v", rec.ChildID, err)
	}
}

// parentAlive 判断父智能体是否存活（冷恢复用）。
func (m *Manager) parentAlive(parentID string) bool {
	if parentID == "" {
		return false
	}
	if m.cfg.ParentAlive != nil {
		return m.cfg.ParentAlive(parentID)
	}
	m.mu.Lock()
	_, ok := m.logical[parentID]
	m.mu.Unlock()
	if ok {
		return true
	}
	if rec := m.store.GetTask(parentID); rec != nil && !rec.Settled() {
		return true
	}
	return false
}

// deliver 把消息投给一个 resident activation：忙→steer，闲→queue 并唤醒新轮。
// 返回 false 表示该 activation 正在关闭（调用方应改走冷恢复）。
func (m *Manager) deliver(act *activation, msg InboxMsg) bool {
	if msg.ID == "" {
		msg.ID = "msg-" + randHex(6)
	}
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = m.now()
	}
	msg.ChildID = act.rec.ChildID
	act.mu.Lock()
	if act.closed {
		act.mu.Unlock()
		return false
	}
	if msg.Kind == "" {
		if act.running {
			msg.Kind = KindSteer
		} else {
			msg.Kind = KindQueue
		}
	}
	act.inbox = append(act.inbox, msg)
	running := act.running
	all := append([]InboxMsg(nil), act.inbox...)
	act.mu.Unlock()
	act.pruneInbox(&all)
	_ = m.store.SaveInbox(act.rec.ChildID, all)
	if !running {
		m.startLoop(act)
	}
	return true
}

// SendMessage 投递一条模型消息（对齐 DSH：只返回投递确认，不返回回复）。
// fromID 是发送方逻辑代理 ID（主任务=rootID，子智能体=childID）。
func (m *Manager) SendMessage(fromID, targetID, message string, fromLabel string) error {
	if strings.TrimSpace(message) == "" {
		return fmt.Errorf("send_message: 消息不能为空")
	}
	if fromID == "" || targetID == "" {
		return fmt.Errorf("send_message: agent_id 不能为空")
	}
	rec := m.store.GetTask(targetID)
	if rec == nil {
		return fmt.Errorf("agent %s not found", targetID)
	}
	targetIsChild := rec.ParentTaskID == fromID
	childToParent := false
	if fromRec := m.store.GetTask(fromID); fromRec != nil && fromRec.ParentTaskID == targetID {
		childToParent = true
	}
	if !targetIsChild && !childToParent {
		return fmt.Errorf("send_message: agent %s is not your direct child or direct parent", targetID)
	}
	if targetIsChild {
		act := m.getAct(targetID)
		if act != nil {
			act.mu.Lock()
			closing := act.closed
			act.mu.Unlock()
			if closing {
				act = nil
			}
		}
		if act == nil {
			// 冷恢复前置条件：父存活、直接父子、mode=continuable、持久化可用。
			if !m.parentAlive(fromID) {
				return fmt.Errorf("cannot resume subagent %s: parent agent is not alive", targetID)
			}
			var err error
			act, err = m.getOrColdResume(*rec)
			if err != nil {
				return err
			}
		}
		if !m.deliver(act, InboxMsg{ChildID: targetID, From: fromID, FromLabel: fromLabel, Text: message}) {
			// 极小窗口内刚关闭：重新冷恢复一次。
			act, err := m.getOrColdResume(*rec)
			if err != nil {
				return err
			}
			m.deliver(act, InboxMsg{ChildID: targetID, From: fromID, FromLabel: fromLabel, Text: message})
		}
		return nil
	}
	// 子→父
	if act := m.getAct(targetID); act != nil {
		m.deliver(act, InboxMsg{ChildID: targetID, From: fromID, FromLabel: fromLabel, Text: message})
		return nil
	}
	// 父不是 resident：交给主智能体通知通道（忙 steer / 闲唤醒）。
	text := "Agent " + fromID + " sent a message:\n" + message
	if m.cfg.ParentNotify != nil {
		sessionKey := rec.ParentSessionKey
		if meta := m.store.GetGroupMeta(rec.RootTaskID); meta != nil && meta.SessionKey != "" {
			sessionKey = meta.SessionKey
		}
		if err := m.cfg.ParentNotify(targetID, rec.RootTaskID, sessionKey, text); err != nil {
			_ = m.store.AddPending(targetID, text)
			return fmt.Errorf("send_message: parent %s unavailable: %w", targetID, err)
		}
		return nil
	}
	_ = m.store.AddPending(targetID, text)
	return nil
}

// getOrColdResume 从持久化记录恢复一个 continuable 子智能体为 resident。
func (m *Manager) getOrColdResume(rec TaskRecord) (*activation, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, ErrClosed
	}
	if act, ok := m.acts[rec.ChildID]; ok {
		m.mu.Unlock()
		return act, nil
	}
	if rec.Mode != ModeContinuable {
		m.mu.Unlock()
		return nil, fmt.Errorf("subagent %s is not continuable", rec.ChildID)
	}
	if err := m.reserveSlotLocked(rec.RootTaskID, rec.ChildID); err != nil {
		m.mu.Unlock()
		return nil, err
	}
	rec.Status = StatusRunning
	rec.StopReason = ""
	rec.CompletedAt = time.Time{}
	rec.Error = ""
	rec.UpdatedAt = m.now()
	act := &activation{m: m, rec: rec, cold: true}
	act.inbox = m.store.LoadInbox(rec.ChildID)
	m.acts[rec.ChildID] = act
	m.mu.Unlock()
	if err := m.store.SaveTask(rec); err != nil {
		m.mu.Lock()
		m.releaseSlotLocked(rec.RootTaskID, rec.ChildID)
		delete(m.acts, rec.ChildID)
		m.mu.Unlock()
		return nil, fmt.Errorf("subagent: 冷恢复落盘失败: %w", err)
	}
	m.RegisterTask(rec.ChildID, ParentCtx{
		TaskID: rec.ChildID, LogicalID: rec.ChildID, RootTaskID: rec.RootTaskID,
		SessionKey: rec.SessionKey, ParentID: rec.ParentTaskID,
		Depth: rec.DelegationDepth, Label: rec.Label, ModelRoute: rec.ModelRoute,
		WorkspaceRoot: rec.WorkspaceRoot,
	})
	if m.cfg.Prepare != nil {
		m.cfg.Prepare(rec)
	}
	m.emit(Event{
		GroupID: rec.RootTaskID, MemberID: rec.ChildID, MemberLabel: rec.Label,
		ParentID: rec.ParentTaskID, Depth: rec.DelegationDepth,
		Kind: EventSystem, Status: "resumed", Text: "子智能体 " + rec.Label + " 冷恢复（" + rec.ChildID + "）",
	})
	return act, nil
}

// isAncestor 判断 sender 是否是 target 的祖先（主 root 或父/更高层）。
func (m *Manager) isAncestor(senderID string, rec TaskRecord) bool {
	if senderID == rec.RootTaskID {
		return true
	}
	cur := rec
	for i := 0; i < 32; i++ {
		if cur.ParentTaskID == "" {
			return false
		}
		if cur.ParentTaskID == senderID {
			return true
		}
		next := m.store.GetTask(cur.ParentTaskID)
		if next == nil {
			return false
		}
		cur = *next
	}
	return false
}

// Interrupt 请求子智能体停止当前轮（不等待、keepInbox、后代继续）。
// 返回 nil 表示请求已被接受。
func (m *Manager) Interrupt(senderID, targetID string) error {
	rec := m.store.GetTask(targetID)
	if rec == nil {
		return fmt.Errorf("agent %s not found", targetID)
	}
	if !m.isAncestor(senderID, *rec) {
		return fmt.Errorf("interrupt_agent: agent %s is not under your control", targetID)
	}
	act := m.getAct(targetID)
	if act == nil {
		// 已结算 / 不在 resident：没有正在跑的轮，请求视为已接受。
		return nil
	}
	act.mu.Lock()
	act.interrupted = true
	running := act.running
	cancel := act.cancel
	act.mu.Unlock()
	if running && cancel != nil {
		cancel()
		return nil
	}
	// 空闲 resident：标记 aborted；无待办时结算，有待办则保留 inbox 等下一次唤醒。
	act.mu.Lock()
	act.lastStop = StopAborted
	act.mu.Unlock()
	m.tryFinish(act)
	return nil
}

// InterruptByRoot 取消 rootID（主任务或协作群 root）整棵树下「正在跑」的全部子智能体
// 当前轮 —— WebUI「停止」主任务时一并停掉它派出去的子树。空闲的只做标记、不结算。
// 返回被取消的 childID 列表。
func (m *Manager) InterruptByRoot(rootID string) []string {
	ids := []string{}
	rootID = strings.TrimSpace(rootID)
	if rootID == "" {
		return ids
	}
	for _, rec := range m.store.Descendants(rootID) {
		act := m.getAct(rec.ChildID)
		if act == nil {
			continue
		}
		act.mu.Lock()
		running := act.running
		cancel := act.cancel
		if running && cancel != nil {
			act.interrupted = true
		}
		act.mu.Unlock()
		if running && cancel != nil {
			cancel()
			ids = append(ids, rec.ChildID)
		}
	}
	return ids
}

// TakeSteer 被 Agent 在每个步边界调用：取走发往该任务的未投递 steer 消息
// （子智能体运行中收 send_message / 主任务收结算或子消息）。
func (m *Manager) TakeSteer(taskID string) []string {
	// 主任务/子智能体统一走 taskCtx 映射到 logicalID，再找 activation：
	// 主任务没有 activation，由 daemon 另外注入 Steer 通道，这里只处理子智能体。
	act := m.getAct(taskID)
	if act == nil {
		return nil
	}
	act.mu.Lock()
	var out []string
	for i := range act.inbox {
		msg := &act.inbox[i]
		if msg.Delivered || msg.Kind != KindSteer {
			continue
		}
		msg.Delivered = true
		if msg.Raw {
			out = append(out, msg.Text)
		} else if msg.From != "" {
			out = append(out, "Agent "+msg.From+" sent a message:\n"+msg.Text)
		} else {
			out = append(out, msg.Text)
		}
	}
	all := append([]InboxMsg(nil), act.inbox...)
	act.mu.Unlock()
	if len(out) > 0 {
		act.pruneInbox(&all)
		_ = m.store.SaveInbox(act.rec.ChildID, all)
	}
	return out
}

// PushSteerToChild 给运行中的子智能体投一条 steer（供群聊/测试直接使用）。
func (m *Manager) PushSteerToChild(childID, fromID, text string) error {
	act := m.getAct(childID)
	if act == nil {
		return ErrNotFound
	}
	m.deliver(act, InboxMsg{ChildID: childID, From: fromID, Kind: KindSteer, Text: text})
	return nil
}

// AgentRow 是 list_agents 的一行（DSH 展示口径）。
type AgentRow struct {
	ID       string
	Label    string
	Status   string // running | inactive
	ParentID string
	Depth    int
}

// StatusOf 返回某子智能体当前活动状态（running | inactive）。
func (m *Manager) StatusOf(childID string) string {
	if act := m.getAct(childID); act != nil {
		act.mu.Lock()
		r := act.running
		act.mu.Unlock()
		if r {
			return StatusRunning
		}
		return StatusInactive
	}
	return StatusInactive
}

// ListChildren 返回某代理的直接子智能体（按创建时间升序）。
func (m *Manager) ListChildren(agentID string) []AgentRow {
	recs := m.store.Children(agentID)
	out := make([]AgentRow, 0, len(recs))
	for _, r := range recs {
		out = append(out, AgentRow{ID: r.ChildID, Label: r.Label, Status: m.StatusOf(r.ChildID), ParentID: r.ParentTaskID, Depth: r.DelegationDepth})
	}
	return out
}

// ListDescendants 返回某代理的整棵子树（按创建时间升序）。
func (m *Manager) ListDescendants(agentID string) []AgentRow {
	recs := m.store.Children(agentID)
	seen := map[string]bool{}
	for _, r := range recs {
		seen[r.ChildID] = true
	}
	// BFS 展开后代
	for i := 0; i < len(recs); i++ {
		for _, ch := range m.store.Children(recs[i].ChildID) {
			if seen[ch.ChildID] {
				continue
			}
			seen[ch.ChildID] = true
			recs = append(recs, ch)
		}
	}
	out := make([]AgentRow, 0, len(recs))
	for _, r := range recs {
		out = append(out, AgentRow{ID: r.ChildID, Label: r.Label, Status: m.StatusOf(r.ChildID), ParentID: r.ParentTaskID, Depth: r.DelegationDepth})
	}
	return out
}

// FormatAgentList 按 DSH 口径渲染 list_agents 输出。
func FormatAgentList(rows []AgentRow, descendants bool) string {
	if len(rows) == 0 {
		return "(no subagents)"
	}
	lines := make([]string, 0, len(rows))
	for _, r := range rows {
		at := ""
		if descendants {
			at = fmt.Sprintf(" parent=%s depth=%d", r.ParentID, r.Depth)
		}
		lines = append(lines, fmt.Sprintf("%s [%s]%s — %s", r.ID, r.Status, at, r.Label))
	}
	return strings.Join(lines, "\n")
}

// ---- 群聊 ----

// EnsureGroup 确保协作群元信息存在（主会话第一次需要时创建）。
func (m *Manager) EnsureGroup(groupID, sessionKey, title string) GroupMeta {
	if groupID == "" {
		return GroupMeta{}
	}
	meta := m.store.GetGroupMeta(groupID)
	now := m.now()
	if meta == nil {
		meta = &GroupMeta{GroupID: groupID, RootTaskID: groupID, SessionKey: sessionKey, Title: title, CreatedAt: now}
		_ = m.store.SaveGroupMeta(*meta)
		return *meta
	}
	changed := false
	if meta.SessionKey == "" && sessionKey != "" {
		meta.SessionKey = sessionKey
		changed = true
	}
	if meta.Title == "" && title != "" {
		meta.Title = title
		changed = true
	}
	if changed {
		_ = m.store.SaveGroupMeta(*meta)
	}
	return *meta
}

// emit 落盘 + 实时广播一条群事件。
func (m *Manager) emit(ev Event) {
	ev2, err := m.store.AppendEvent(ev)
	if err != nil {
		log.Printf("subagent: 写群事件失败: %v", err)
		return
	}
	if m.cfg.Events != nil {
		func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("subagent: Events 回调 panic: %v", r)
				}
			}()
			m.cfg.Events(ev2)
		}()
	}
}

func (m *Manager) emitStatus(act *activation, status string) {
	act.mu.Lock()
	rec := act.rec
	act.mu.Unlock()
	m.emit(Event{
		GroupID: rec.RootTaskID, MemberID: rec.ChildID, MemberLabel: rec.Label,
		ParentID: rec.ParentTaskID, Depth: rec.DelegationDepth,
		Kind: EventStatus, Status: status, TaskID: rec.ChildID,
	})
}

// EmitUserText 记一条用户在群里的发言（member=user）。
func (m *Manager) EmitUserText(groupID, text string) {
	if groupID == "" || strings.TrimSpace(text) == "" {
		return
	}
	m.emit(Event{GroupID: groupID, MemberID: "user", MemberLabel: "我", Kind: EventText, Text: text})
}

// EmitText 记一条成员文本气泡（主智能体回复等）。
func (m *Manager) EmitText(groupID, memberID, label, text string) {
	if groupID == "" || strings.TrimSpace(text) == "" {
		return
	}
	if label == "" {
		label = "主智能体"
	}
	m.emit(Event{GroupID: groupID, MemberID: memberID, MemberLabel: label, Kind: EventText, Text: truncRunes(text, 6000), TaskID: memberID})
}

// EmitToolEvent 把 Agent 的工具调用/结果旁路转成群聊卡片事件。
func (m *Manager) EmitToolEvent(taskID string, iter int, phase, toolID, command, status string, exitCode int, output string, durationMs int64) {
	if taskID == "" {
		return
	}
	ref := m.taskRef(taskID, "")
	kind := EventToolResult
	if phase == "tool_call" {
		kind = EventToolCall
		if status == "" {
			status = "running"
		}
	}
	m.emit(Event{
		GroupID: ref.groupID, MemberID: ref.memberID, MemberLabel: ref.label,
		Kind: kind, ToolID: toolID, Command: truncRunes(command, 300), Status: status,
		ExitCode: exitCode, Output: truncRunes(output, 1500), DurationMs: durationMs, TaskID: taskID,
	})
}

// Members 返回协作群成员：主智能体 + 全部后代子智能体（嵌套按 parent/depth 标）。
func (m *Manager) Members(rootID string) []GroupMember {
	meta := m.store.GetGroupMeta(rootID)
	mi := MainInfo{}
	if m.cfg.MainInfo != nil {
		mi = m.cfg.MainInfo(rootID)
	}
	if mi.Label == "" {
		mi.Label = "主智能体"
	}
	sessionKey := mi.SessionKey
	if sessionKey == "" && meta != nil {
		sessionKey = meta.SessionKey
	}
	mainStatus := StatusInactive
	if mi.Running {
		mainStatus = StatusRunning
	}
	main := GroupMember{
		ID: rootID, Label: mi.Label, Kind: "main", Depth: 0, Mode: "main",
		Status: mainStatus, Model: mi.Model, SessionKey: sessionKey,
		Tokens: mi.Tokens, TaskID: mi.TaskID, ShortID: shortID(rootID),
	}
	members := []GroupMember{main}
	now := m.now()
	for _, rec := range m.store.Descendants(rootID) {
		st := StatusInactive
		if act := m.getAct(rec.ChildID); act != nil {
			act.mu.Lock()
			if act.running {
				st = StatusRunning
			}
			act.mu.Unlock()
		}
		elapsed := now.Sub(rec.CreatedAt)
		if !rec.CompletedAt.IsZero() {
			elapsed = rec.CompletedAt.Sub(rec.CreatedAt)
		}
		if elapsed < 0 {
			elapsed = 0
		}
		members = append(members, GroupMember{
			ID: rec.ChildID, Label: rec.Label, Kind: "subagent",
			ParentID: rec.ParentTaskID, Depth: rec.DelegationDepth, Mode: rec.Mode,
			Status: st, StopReason: rec.StopReason, Model: rec.ModelRoute,
			SessionKey: rec.SessionKey, Tokens: rec.TokensIn + rec.TokensOut,
			ElapsedMs: elapsed.Milliseconds(), Workspace: rec.WorkspaceDir,
			TaskID: rec.ChildID, ShortID: shortID(rec.ChildID),
		})
	}
	// 重名显示 `label · 短id`（主智能体也参与重名判定）。
	counts := map[string]int{}
	for _, mb := range members {
		counts[mb.Label]++
	}
	for i := range members {
		if counts[members[i].Label] > 1 || members[i].Kind == "subagent" {
			// 子智能体统一带 display 供 @ 匹配；主智能体只在重名时带。
			if counts[members[i].Label] > 1 || members[i].Kind == "subagent" {
				members[i].Display = members[i].Label + " · " + members[i].ShortID
				continue
			}
		}
		members[i].Display = members[i].Label
	}
	return members
}

// GroupDetail 返回协作群详情：成员 + 最近 limit 条事件（默认 300）。
func (m *Manager) GroupDetail(rootID string, limit int) GroupDetailView {
	if limit <= 0 {
		limit = 300
	}
	meta := m.EnsureGroup(rootID, "", "")
	members := m.Members(rootID)
	events := m.store.Events(rootID, limit)
	if events == nil {
		events = []Event{}
	}
	return GroupDetailView{
		GroupID: rootID, SessionKey: meta.SessionKey, Title: meta.Title,
		Members: members, Events: events,
	}
}

// ResolveTarget 解析群输入框里的 @ 提及：
//   - 不带 @ → 发给主智能体（rest=原文）；
//   - @label 优先（重名时要求 `label · 短id` 或 `@<id前6位>`）；
//   - @<id前6位>（也接受更长的唯一前缀）；
//   - 找不到 → 返回中文错误，不发送。
func (m *Manager) ResolveTarget(rootID, text string) (target GroupMember, rest string, err error) {
	members := m.Members(rootID)
	if len(members) == 0 {
		return GroupMember{}, "", fmt.Errorf("协作群为空，未发送")
	}
	if !strings.Contains(text, "@") {
		return members[0], strings.TrimSpace(text), nil
	}
	// 构造候选 key（按 key 长度降序，保证最长匹配优先）。
	type cand struct {
		key    string
		member GroupMember
	}
	labelCount := map[string]int{}
	for _, mb := range members {
		labelCount[mb.Label]++
	}
	// 同一个 key 指向多个不同成员时记为歧义（例如旧格式子 id 的短前缀撞车），
	// 不能随便挑第一个，否则会 @ 错人。
	keyMember := map[string]GroupMember{}
	keyAmbig := map[string]bool{}
	for _, mb := range members {
		keys := map[string]bool{}
		if labelCount[mb.Label] == 1 {
			keys[mb.Label] = true
		}
		if mb.Display != "" {
			keys[mb.Display] = true
		}
		if mb.ShortID != "" {
			keys[mb.ShortID] = true
		}
		keys[mb.ID] = true
		for k := range keys {
			k = strings.TrimSpace(k)
			if k == "" {
				continue
			}
			if prev, ok := keyMember[k]; ok && prev.ID != mb.ID {
				keyAmbig[k] = true
				continue
			}
			keyMember[k] = mb
		}
	}
	var cands []cand
	for k, mb := range keyMember {
		if keyAmbig[k] {
			continue
		}
		cands = append(cands, cand{key: k, member: mb})
	}
	sort.SliceStable(cands, func(i, j int) bool { return len([]rune(cands[i].key)) > len([]rune(cands[j].key)) })

	low := strings.ToLower(text)
	bestIdx, bestEnd := -1, -1
	var best *cand
	for i := range cands {
		c := &cands[i]
		needle := "@" + strings.ToLower(c.key)
		idx := strings.Index(low, needle)
		if idx < 0 {
			continue
		}
		// 边界：@ 前不能是字母/数字（避免邮箱之类误判）。
		if idx > 0 {
			prev := low[idx-1]
			if (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') {
				continue
			}
		}
		// 短 id 前缀匹配时，@ 后面的 token 不能还有字母数字（避免前缀撞更长 id）。
		end := idx + len(needle)
		if c.key == c.member.ShortID || (len(c.key) < len(c.member.ID) && c.key != c.member.Label && c.key != c.member.Display) {
			if end < len(low) {
				next := low[end]
				if (next >= 'a' && next <= 'z') || (next >= '0' && next <= '9') || next == '-' || next == '_' {
					continue
				}
			}
		}
		if bestIdx == -1 || idx < bestIdx || (idx == bestIdx && end > bestEnd) {
			bestIdx, bestEnd = idx, end
			best = c
		}
	}
	if best == nil {
		// 取第一个 @ 后的 token 做错误提示。
		at := strings.Index(text, "@")
		tok := ""
		if at >= 0 {
			after := text[at+1:]
			for _, r := range after {
				if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '，' || r == ',' || r == '：' || r == ':' {
					break
				}
				tok += string(r)
			}
		}
		// 命中歧义 key（多个成员同短 id/前缀）→ 提示换用完整 id 或 label。
		lowTok := strings.ToLower(strings.TrimSpace(tok))
		for k := range keyAmbig {
			if strings.ToLower(k) == lowTok {
				return GroupMember{}, "", fmt.Errorf("匹配到多个子智能体「@%s」，请用完整 id 或 @label，未发送", tok)
			}
		}
		return GroupMember{}, "", fmt.Errorf("找不到子智能体「@%s」，未发送", tok)
	}
	start, end := bestIdx, bestEnd
	if start > len(text) {
		start = len(text)
	}
	if end > len(text) {
		end = len(text)
	}
	rest = strings.TrimSpace(text[:start] + " " + text[end:])
	return best.member, rest, nil
}

func shortID(id string) string {
	r := []rune(id)
	if len(r) <= 6 {
		return id
	}
	return string(r[:6])
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Close / Drain：取消所有在跑的子智能体轮次并等待 goroutine 退出。
func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		acts := make([]*activation, 0, len(m.acts))
		for _, a := range m.acts {
			acts = append(acts, a)
		}
		m.mu.Unlock()
		close(m.done)
		for _, a := range acts {
			a.mu.Lock()
			if a.cancel != nil {
				a.cancel()
			}
			a.mu.Unlock()
		}
		done := make(chan struct{})
		go func() {
			m.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			log.Printf("subagent: Close 等待超时，仍有子智能体 goroutine 未退出")
		}
	})
}

// Drain 是 Close 的别名（语义：排空在跑任务并关闭）。
func (m *Manager) Drain() { m.Close() }

// ActiveCount 返回某 root 树当前已占用的活跃名额数（测试用）。
func (m *Manager) ActiveCount(rootID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.pools[rootID])
}

// IsResident 报告某子智能体当前是否 resident（调试/测试用）。
func (m *Manager) IsResident(childID string) bool { return m.getAct(childID) != nil }

// TrackMainTask 供 daemon 在群聊里标记主智能体当前任务（MainInfo 回调读取）。
// 这里只是提供类型别名方便上层引用（不参与存储）。
type MainTaskRef = MainInfo
