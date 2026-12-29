// subagent_wire.go 把 internal/subagent 接到 007 守护进程上：
//   - Runner：为子智能体创建独立 Agent（继承 007 全部能力：破甲提示词 / 全工具 /
//     L1-L3 懒加载 / wiki 记忆 / 账本），使用独立任务号、独立会话与独立子工作区；
//   - 主任务 / 子智能体消息通道：主任务运行中收结算通知 → steer；空闲 → 唤醒同会话新轮；
//   - 协作群聊视图（gateway.SubagentView）：成员、事件流、@ 发言、打断。
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/config"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/prompt"
	"007-super-agent/internal/subagent"
)

// activeMain 是一个正在跑的主任务（收结算通知 / 子消息 steer 用）。
type activeMain struct {
	mu         sync.Mutex
	taskID     string
	rootID     string
	sessionKey string
	steer      []string
	closed     bool // endTask 关闭后不再收 steer，push 返回 false 让调用方改走唤醒
}

// push 投递一条 steer；主任务已关闭时返回 false（调用方必须改走唤醒新轮，避免丢消息）。
func (a *activeMain) push(text string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return false
	}
	a.steer = append(a.steer, text)
	return true
}

// take 取走待投递 steer（运行中步边界用）。
func (a *activeMain) take() []string {
	a.mu.Lock()
	out := a.steer
	a.steer = nil
	a.mu.Unlock()
	return out
}

// closeAndTake 关闭投递并取走剩余 steer（与 push 互斥，消除「取走之后又塞进来」的竞态）。
func (a *activeMain) closeAndTake() []string {
	a.mu.Lock()
	a.closed = true
	out := a.steer
	a.steer = nil
	a.mu.Unlock()
	return out
}

// subRuntime 是 daemon 里的子智能体运行时接线。
type subRuntime struct {
	d       *daemon
	gw      *gateway.Gateway
	mgr     *subagent.Manager
	cfg     *config.Config
	dataDir string
	wsRoot  string
	model   string

	mu          sync.Mutex
	active      map[string]*activeMain // taskID -> 在跑主任务
	groupActive map[string]string      // rootID -> 当前在跑主任务的 taskID
}

// newSubRuntime 创建子智能体管理器并接线（必须在 gateway 启动前调用）。
func newSubRuntime(d *daemon, gw *gateway.Gateway, cfg *config.Config, dataDir string) (*subRuntime, error) {
	rt := &subRuntime{
		d: d, gw: gw, cfg: cfg, dataDir: dataDir,
		wsRoot:      cfg.ResolveWorkspaceDir(),
		model:       cfg.WorkerModel,
		active:      map[string]*activeMain{},
		groupActive: map[string]string{},
	}
	if rt.wsRoot == "" {
		// 非 Windows 默认的工作区为空：子工作区仍建在 data/workspace/subagents 下。
		rt.wsRoot = filepath.Join(dataDir, "workspace")
	}
	mgr, err := subagent.NewManager(subagent.Config{
		DataDir:      dataDir,
		MaxDepth:     cfg.SubagentMaxDepth,
		MaxActive:    cfg.SubagentMaxActive,
		ChildSem:     cfg.SubagentMaxActive,
		Runner:       rt.runChildTurn,
		ParentNotify: rt.parentNotify,
		Events:       rt.publishEvent,
		ParentAlive:  rt.parentAlive,
		Prepare:      rt.prepareChild,
		MainInfo:     rt.mainInfo,
	})
	if err != nil {
		return nil, err
	}
	rt.mgr = mgr
	return rt, nil
}

// beginTask 在任务进入 handler 前登记主任务上下文（群成员身份 / steer 通道）。
func (rt *subRuntime) beginTask(env gateway.Envelope) {
	if rt == nil || rt.mgr == nil {
		return
	}
	rootID := strings.TrimSpace(env.GroupID)
	if rootID == "" {
		rootID = env.TaskID
	}
	am := &activeMain{taskID: env.TaskID, rootID: rootID, sessionKey: env.SessionKey}
	rt.mu.Lock()
	rt.active[env.TaskID] = am
	rt.groupActive[rootID] = env.TaskID
	rt.mu.Unlock()
	// 会话所属工作目录：WebUI 左侧按工作区分组（同一会话多轮/群聊唤醒都写同一值）。
	if rt.d != nil && rt.d.ag != nil && rt.d.ag.Sessions != nil && env.SessionKey != "" {
		if err := rt.d.ag.Sessions.SetSessionWorkspace(env.SessionKey, rt.wsRoot); err != nil {
			log.Printf("session workspace task=%s: %v", env.TaskID, err)
		}
		// 侧栏运行态：任务开始 → 该会话蓝点（计数，避免并发任务提前清掉）。
		rt.d.ag.Sessions.MarkRunning(env.SessionKey, 1)
	}
	rt.mgr.EnsureGroup(rootID, env.SessionKey, "")
	rt.mgr.RegisterTask(env.TaskID, subagent.ParentCtx{
		TaskID: env.TaskID, LogicalID: rootID, RootTaskID: rootID,
		SessionKey: env.SessionKey, Depth: 0, Label: "主智能体",
		ModelRoute: rt.model, WorkspaceRoot: rt.wsRoot, Main: true,
	})
}

// endTask 注销主任务；若还有没被取走的 steer 消息（父忙期间投递、任务恰好结束），
// 把它当作新轮唤醒，避免结算通知丢失。
func (rt *subRuntime) endTask(taskID string) {
	if rt == nil || rt.mgr == nil || taskID == "" {
		return
	}
	rt.mu.Lock()
	am := rt.active[taskID]
	delete(rt.active, taskID)
	if am != nil {
		if cur, ok := rt.groupActive[am.rootID]; ok && cur == taskID {
			delete(rt.groupActive, am.rootID)
		}
	}
	rt.mu.Unlock()
	rt.mgr.UnregisterTask(taskID)
	if am != nil && am.sessionKey != "" && rt.d != nil && rt.d.ag != nil && rt.d.ag.Sessions != nil {
		rt.d.ag.Sessions.MarkRunning(am.sessionKey, -1)
	}
	if am == nil {
		return
	}
	if left := am.closeAndTake(); len(left) > 0 {
		text := strings.Join(left, "\n\n")
		if _, err := rt.wakeGroupMain(am.rootID, text, "subagent-settled"); err != nil {
			log.Printf("subagent: 主任务 %s 收尾遗留 steer 唤醒失败: %v", taskID, err)
		}
	}
}

// TakeSteer 是 Agent.TakeSteer 的实现：主任务取自己的 steer；子智能体走 manager。
func (rt *subRuntime) TakeSteer(taskID string) []string {
	if rt == nil {
		return nil
	}
	rt.mu.Lock()
	am := rt.active[taskID]
	rt.mu.Unlock()
	if am != nil {
		return am.take()
	}
	return rt.mgr.TakeSteer(taskID)
}

// parentAlive 判断冷恢复时父智能体是否存活：主 root 看群元信息/会话是否存在；
// 子智能体看是否仍在 resident 或未结算记录。
func (rt *subRuntime) parentAlive(parentID string) bool {
	if rt == nil || rt.mgr == nil {
		return false
	}
	if rt.mgr.IsResident(parentID) {
		return true
	}
	if rec := rt.mgr.Store().GetTask(parentID); rec != nil {
		return !rec.Settled()
	}
	// 主智能体 root：群元信息存在（本进程/持久化登记过）即算存活。
	if meta := rt.mgr.Store().GetGroupMeta(parentID); meta != nil {
		return true
	}
	rt.mu.Lock()
	_, ok := rt.groupActive[parentID]
	rt.mu.Unlock()
	return ok
}

// prepareChild 在子任务创建 / 冷恢复时登记账本 parent_task_id 与子会话元数据。
func (rt *subRuntime) prepareChild(rec subagent.TaskRecord) {
	if rt.d == nil {
		return
	}
	if rt.d.led != nil {
		rt.d.led.RegisterTaskParent(rec.ChildID, rec.ParentTaskID)
	}
	if rt.d.ag != nil && rt.d.ag.Sessions != nil {
		if err := rt.d.ag.Sessions.SetSessionMeta(rec.SessionKey, agent.SessionMeta{
			ParentTaskID: rec.ParentTaskID, RootTaskID: rec.RootTaskID,
			Origin: "subagent", Mode: rec.Mode, Label: rec.Label,
			DelegationDepth: rec.DelegationDepth, Workspace: rec.WorkspaceRoot,
		}); err != nil {
			log.Printf("subagent %s: 子会话元数据写入失败: %v", rec.ChildID, err)
		}
	}
}

// publishEvent 把群事件转成 SSE（type=group）。
func (rt *subRuntime) publishEvent(ev subagent.Event) {
	if rt == nil || rt.gw == nil {
		return
	}
	rt.gw.PublishGroupEvent(map[string]any{
		"seq": ev.Seq, "ts": ev.TS.Format(time.RFC3339Nano),
		"group_id": ev.GroupID, "member_id": ev.MemberID, "member_label": ev.MemberLabel,
		"parent_id": ev.ParentID, "depth": ev.Depth, "kind": ev.Kind,
		"text": ev.Text, "tool_id": ev.ToolID, "command": ev.Command,
		"status": ev.Status, "exit_code": ev.ExitCode, "output": ev.Output,
		"duration_ms": ev.DurationMs, "task_id": ev.TaskID,
	})
}

// EmitMainReply 把主智能体的最终回复作为群聊文本气泡广播。
func (rt *subRuntime) EmitMainReply(rootID, text string) {
	if rt == nil || rt.mgr == nil || strings.TrimSpace(text) == "" {
		return
	}
	rootID = strings.TrimSpace(rootID)
	if rootID == "" {
		return
	}
	rt.mgr.EmitText(rootID, rootID, "主智能体", text)
}

// mainInfo 给协作群成员列表提供主智能体信息（模型/token/状态/当前任务）。
func (rt *subRuntime) mainInfo(rootID string) subagent.MainInfo {
	mi := subagent.MainInfo{Label: "主智能体", Model: rt.model}
	if meta := rt.mgr.Store().GetGroupMeta(rootID); meta != nil {
		mi.SessionKey = meta.SessionKey
	}
	rt.mu.Lock()
	if tid, ok := rt.groupActive[rootID]; ok && tid != "" {
		mi.Running = true
		mi.TaskID = tid
		if am := rt.active[tid]; am != nil && am.sessionKey != "" {
			mi.SessionKey = am.sessionKey
		}
	}
	rt.mu.Unlock()
	if rt.d != nil && rt.d.ag != nil && rt.d.ag.Sessions != nil && mi.SessionKey != "" {
		if st := rt.d.ag.Sessions.Snapshot(mi.SessionKey); st != nil {
			mi.Tokens = st.CumTokens
			if mi.TaskID == "" {
				mi.TaskID = rootID
			}
		}
	}
	if mi.TaskID == "" {
		mi.TaskID = rootID
	}
	return mi
}

// parentNotify 把消息送到主智能体：正忙 → steer；空闲 → 唤醒同一会话的新轮。
func (rt *subRuntime) parentNotify(parentID, rootID, sessionKey, text string) error {
	if rt == nil || rt.mgr == nil {
		return fmt.Errorf("subagent runtime 未接线")
	}
	rt.mu.Lock()
	tid, active := rt.groupActive[rootID]
	var am *activeMain
	if active {
		am = rt.active[tid]
	}
	rt.mu.Unlock()
	if am != nil && am.push(text) {
		return nil
	}
	// am 为空，或主任务刚好在收尾关闭（push 返回 false）：唤醒同一会话的新轮，消息不丢。
	if sessionKey == "" {
		if meta := rt.mgr.Store().GetGroupMeta(rootID); meta != nil {
			sessionKey = meta.SessionKey
		}
	}
	_, err := rt.wakeGroupMainWith(rootID, sessionKey, text, "subagent-settled")
	return err
}

// wakeGroupMain 在群聊里唤醒主智能体的新轮（沿用同一会话 key）。
func (rt *subRuntime) wakeGroupMain(rootID, text, source string) (string, error) {
	sessionKey := ""
	if meta := rt.mgr.Store().GetGroupMeta(rootID); meta != nil {
		sessionKey = meta.SessionKey
	}
	if sessionKey == "" {
		rt.mu.Lock()
		if tid, ok := rt.groupActive[rootID]; ok {
			if am := rt.active[tid]; am != nil {
				sessionKey = am.sessionKey
			}
		}
		rt.mu.Unlock()
	}
	return rt.wakeGroupMainWith(rootID, sessionKey, text, source)
}

func (rt *subRuntime) wakeGroupMainWith(rootID, sessionKey, text, source string) (string, error) {
	if rt.gw == nil {
		return "", fmt.Errorf("gateway 未接线")
	}
	if source == "" {
		source = "group"
	}
	taskID := "grp-" + fmt.Sprintf("%d", time.Now().UnixMilli()) + "-" + randHex4()
	merged, full, err := rt.gw.Submit(gateway.Envelope{
		TaskID: taskID, Text: text, Source: source,
		SessionKey: sessionKey, GroupID: rootID,
	})
	if err != nil {
		return "", err
	}
	if full {
		return "", fmt.Errorf("任务队列已满，稍后重试")
	}
	_ = merged
	return taskID, nil
}

func randHex4() string {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%04x", time.Now().UnixNano()&0xffff)
	}
	return hex.EncodeToString(b[:])
}

// expenseSum 读某任务累计费用/token（子任务 token 统计用）。
func (rt *subRuntime) expenseSum(taskID string) (in, out int64) {
	if rt.d == nil || rt.d.led == nil || taskID == "" {
		return 0, 0
	}
	sum, err := rt.d.led.SummarizeExpenseByTask(taskID)
	if err != nil {
		return 0, 0
	}
	return sum.PromptTokens, sum.CompletionTokens
}

// runChildTurn 是 subagent.Runner：为子智能体创建独立 Agent 并跑一轮。
// 继承 007 本体的全部能力：同一套加密提示词（全量破甲）、同一套工具/注册表/
// 记忆/账本；只换独立 task/session/上下文/子工作区，并追加 subagent:delegation 上下文。
func (rt *subRuntime) runChildTurn(ctx context.Context, req subagent.TurnRequest) (subagent.TurnResult, error) {
	if rt == nil || rt.d == nil || rt.d.ag == nil {
		return subagent.TurnResult{Status: "error", Err: "agent 未接线"}, fmt.Errorf("subagent: agent 未接线")
	}
	// 独立子工作区：%WORKSPACE_DIR%\subagents\<parent_task_id>\<child_id>\
	if req.WorkspaceDir != "" {
		if err := os.MkdirAll(req.WorkspaceDir, 0o755); err != nil {
			log.Printf("subagent %s: 建子工作区失败: %v", req.ChildID, err)
		}
	}
	base := rt.d.ag
	child := *base // 浅拷贝：共享 LLM/注册表/执行器/记忆/会话存储，只覆盖任务级字段
	child.ParentTaskID = req.ParentTaskID
	child.WorkDirOverride = req.WorkspaceDir
	child.ExecDir = req.WorkspaceDir
	child.ExtraPrompt = prompt.SubagentDelegationContext(req.ChildID, req.ParentTaskID, req.Label, req.Depth, rt.cfg.SubagentMaxDepth)
	child.ToolDocs = subagent.ToolDocs
	child.DelegationHint = true
	child.IsBuiltinTool = subagent.IsToolName
	child.ToolHandler = func(ctx context.Context, taskID, toolID string, inputs []string) (string, int, bool) {
		return rt.mgr.HandleTool(ctx, taskID, toolID, inputs)
	}
	child.TakeSteer = func(taskID string) []string { return rt.mgr.TakeSteer(taskID) }
	child.OnToolEvent = func(e agent.AgentToolEvent) {
		rt.mgr.EmitToolEvent(e.TaskID, e.Iter, e.Kind, e.ToolID, e.Command, e.Status, e.ExitCode, e.Output, e.DurationMs)
	}
	// 子智能体独立会话：不复用父的读缓存（避免跨工作区缓存污染）。
	child.FileCache = nil

	memSum := rt.d.memorySummary(req.Prompt)
	in0, out0 := rt.expenseSum(req.ChildID)
	// 子会话运行态（侧栏 AGENT-协作区 蓝点）。
	if rt.d.ag.Sessions != nil && strings.TrimSpace(req.SessionKey) != "" {
		rt.d.ag.Sessions.MarkRunning(req.SessionKey, 1)
		defer rt.d.ag.Sessions.MarkRunning(req.SessionKey, -1)
	}
	res, err := child.Run(ctx, req.ChildID, req.Prompt, memSum, req.SessionKey)
	in1, out1 := rt.expenseSum(req.ChildID)
	tr := subagent.TurnResult{TokensIn: in1 - in0, TokensOut: out1 - out0}
	if err != nil {
		tr.Status = "error"
		tr.Err = err.Error()
		return tr, err
	}
	if res != nil {
		tr.Reply = res.ReplyDraft
		tr.Status = res.Status
	}
	if ctx.Err() != nil {
		tr.Status = "aborted"
	}
	return tr, nil
}

// ---- gateway.SubagentView 实现 ----

// GroupDetail 返回协作群详情（成员 + 事件流）。
func (rt *subRuntime) GroupDetail(rootID string) any {
	return rt.mgr.GroupDetail(rootID, 300)
}

// GroupPost 处理群输入框发言：不带 @ 发给主智能体；@ 子智能体走 send_message。
func (rt *subRuntime) GroupPost(rootID, text string) (any, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("消息不能为空，未发送")
	}
	if meta := rt.mgr.Store().GetGroupMeta(rootID); meta == nil {
		rt.mgr.EnsureGroup(rootID, "", "")
	}
	target, rest, err := rt.mgr.ResolveTarget(rootID, text)
	if err != nil {
		return nil, err
	}
	if rest == "" {
		return nil, fmt.Errorf("消息内容不能为空，未发送")
	}
	rt.mgr.EmitUserText(rootID, text)
	if target.Kind == "main" {
		taskID, werr := rt.wakeGroupMain(rootID, rest, "group")
		if werr != nil {
			return nil, werr
		}
		return map[string]any{"ok": true, "target": "main", "task_id": taskID, "message": "已发送给主智能体"}, nil
	}
	if err := rt.mgr.SendMessage(rootID, target.ID, rest, "主智能体"); err != nil {
		return nil, err
	}
	return map[string]any{
		"ok": true, "target": target.ID, "target_label": target.Label,
		"message": "已投递给 " + target.Display,
	}, nil
}

// InterruptByRoot 停 root 名下正在跑的子智能体（主任务被用户「停止」时调用，整棵子树一起停）。
func (rt *subRuntime) InterruptByRoot(rootID string) []string {
	if rt == nil || rt.mgr == nil {
		return nil
	}
	return rt.mgr.InterruptByRoot(rootID)
}

// GroupInterrupt 请求停止群成员（子智能体）当前轮。
func (rt *subRuntime) GroupInterrupt(rootID, memberID string) (any, error) {
	if memberID == rootID || memberID == "main" {
		return nil, fmt.Errorf("主智能体当前轮请用会话停止，不能用子智能体打断")
	}
	if err := rt.mgr.Interrupt(rootID, memberID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "interrupted": memberID}, nil
}
