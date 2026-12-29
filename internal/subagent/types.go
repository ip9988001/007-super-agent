// Package subagent 实现 007 的子智能体系统（阶段 13）：
// 主智能体通过 subagent 工具创建后台独立干活的 continuable 子智能体，
// send_message 续聊 / interrupt_agent 打断 / list_agents 列出；
// 子任务持久化、可冷恢复；完成后向父任务发送结算通知；并提供协作群聊数据面。
//
// 本包只管生命周期与持久化（不直接调模型）：真正的模型/工具执行由上层通过
// Runner 注入（cmd/super-agent 里用 agent.Agent 实现，继承 007 全部能力）。
package subagent

import (
	"context"
	"errors"
	"time"
)

// 模式与 provider（阶段 1 只支持 continuable + spawn）。
const (
	ModeContinuable = "continuable"
	ProviderSpawn   = "spawn"
)

// 任务状态（持续运行态）。
const (
	StatusRunning  = "running"
	StatusInactive = "inactive"
)

// 结算原因（对齐 DSH stopReason）。
const (
	StopCompleted = "completed"
	StopAborted   = "aborted"
	StopMaxTokens = "max-tokens"
	StopRefusal   = "refusal"
	StopError     = "error"
)

// inbox 消息类型。
const (
	KindQueue = "queue" // nextTurn：空闲时唤醒新轮 / 初始任务
	KindSteer = "steer" // nextStep：运行中在最近步边界注入
)

// 群聊事件类型。
const (
	EventText       = "text"
	EventToolCall   = "tool_call"
	EventToolResult = "tool_result"
	EventSystem     = "system"
	EventSettle     = "settle"
	EventStatus     = "status"
)

// 错误（对齐 DSH 语义）。
var (
	ErrNotFound  = errors.New("subagent not found")
	ErrForbidden = errors.New("subagent: not your direct child or direct parent")
	ErrClosed    = errors.New("subagent manager is closed")
)

// ErrActivationLimit 是并发活跃子智能体名额满（ACTIVATION_LIMIT_REACHED）。
// 错误文本对齐 DSH，便于模型理解。
type ActivationLimitError struct {
	Capacity int
}

func (e *ActivationLimitError) Error() string {
	return "subagent limit reached (active child limit: " + itoa(e.Capacity) +
		"); wait for an existing child to finish or complete this work with the current agents (ACTIVATION_LIMIT_REACHED)"
}

func (e *ActivationLimitError) Code() string { return "ACTIVATION_LIMIT_REACHED" }

// DepthError 是超出 maxDepth（对齐 DSH 文本）。
type DepthError struct {
	Attempted int
	MaxDepth  int
}

func (e *DepthError) Error() string {
	return "subagent depth " + itoa(e.Attempted) + " exceeds maxDepth " + itoa(e.MaxDepth)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// TaskRecord 是一个子智能体任务的持久描述（对齐 DSH descriptor v3 的字段集，
// 不含 depth/预算的运行时对象；depth 作为持久元数据保存用于恢复与展示）。
type TaskRecord struct {
	ChildID         string    `json:"child_id"`
	ParentTaskID    string    `json:"parent_task_id"`
	RootTaskID      string    `json:"root_task_id"`
	SessionKey      string    `json:"session_key"`
	Mode            string    `json:"mode"`
	Provider        string    `json:"provider"`
	Label           string    `json:"label"`
	Description     string    `json:"description,omitempty"`
	Prompt          string    `json:"prompt"`
	DelegationDepth int       `json:"delegation_depth"`
	SeedBoundary    int       `json:"seed_boundary"`
	ModelRoute      string    `json:"model_route"`
	Persona         string    `json:"persona,omitempty"`
	ToolFilter      string    `json:"tool_filter,omitempty"`
	Status          string    `json:"status"`
	StopReason      string    `json:"stop_reason,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	CompletedAt     time.Time `json:"completed_at,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
	ParentSessionKey string   `json:"parent_session_key,omitempty"`
	WorkspaceRoot   string    `json:"workspace_root,omitempty"`
	WorkspaceDir    string    `json:"workspace_dir,omitempty"`
	LastOutput      string    `json:"last_output,omitempty"`
	Turns           int       `json:"turns"`
	TokensIn        int64     `json:"tokens_in"`
	TokensOut       int64     `json:"tokens_out"`
	Error           string    `json:"error,omitempty"`
}

// Settled 报告该子任务是否已经结算（结算后可被冷恢复重置）。
func (r *TaskRecord) Settled() bool { return !r.CompletedAt.IsZero() || r.StopReason != "" }

// InboxMsg 是子智能体收件箱里的一条消息（持久化到 data/subagents/inbox）。
type InboxMsg struct {
	ID        string    `json:"id"`
	ChildID   string    `json:"child_id"`
	From      string    `json:"from,omitempty"`
	FromLabel string    `json:"from_label,omitempty"`
	Kind      string    `json:"kind"` // queue | steer
	Text      string    `json:"text"`
	Raw       bool      `json:"raw,omitempty"` // true=不前缀 "Agent <id> sent a message:"
	Delivered bool      `json:"delivered"`
	CreatedAt time.Time `json:"created_at"`
}

// Event 是协作群聊里的一条事件（持久化到 data/subagents/groups/<root>.jsonl）。
type Event struct {
	Seq         int64     `json:"seq"`
	TS          time.Time `json:"ts"`
	GroupID     string    `json:"group_id"`
	MemberID    string    `json:"member_id"`
	MemberLabel string    `json:"member_label"`
	ParentID    string    `json:"parent_id,omitempty"`
	Depth       int       `json:"depth,omitempty"`
	Kind        string    `json:"kind"` // text | tool_call | tool_result | system | settle | status
	Text        string    `json:"text,omitempty"`
	ToolID      string    `json:"tool_id,omitempty"`
	Command     string    `json:"command,omitempty"`
	Status      string    `json:"status,omitempty"`
	ExitCode    int       `json:"exit_code,omitempty"`
	Output      string    `json:"output,omitempty"`
	DurationMs  int64     `json:"duration_ms,omitempty"`
	TaskID      string    `json:"task_id,omitempty"`
}

// GroupMeta 是一个协作群（= 一个主会话 root task）的元信息。
type GroupMeta struct {
	GroupID    string    `json:"group_id"`
	RootTaskID string    `json:"root_task_id"`
	SessionKey string    `json:"session_key,omitempty"`
	Title      string    `json:"title,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// GroupMember 是协作群里的一个成员（主智能体 + 全部后代子智能体）。
type GroupMember struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Display      string `json:"display"` // 重名时显示 `label · 短id`
	Kind         string `json:"kind"`    // main | subagent
	ParentID     string `json:"parent_id,omitempty"`
	Depth        int    `json:"depth"`
	Mode         string `json:"mode,omitempty"`
	Status       string `json:"status"` // running | inactive
	StopReason   string `json:"stop_reason,omitempty"`
	Model        string `json:"model,omitempty"`
	SessionKey   string `json:"session_key,omitempty"`
	Tokens       int64  `json:"tokens"`
	ElapsedMs    int64  `json:"elapsed_ms"`
	Workspace    string `json:"workspace,omitempty"`
	TaskID       string `json:"task_id,omitempty"`
	ShortID      string `json:"short_id"`
}

// GroupDetailView 是 GET /groups/<root> 的返回体。
type GroupDetailView struct {
	GroupID    string        `json:"group_id"`
	SessionKey string        `json:"session_key,omitempty"`
	Title      string        `json:"title,omitempty"`
	Members    []GroupMember `json:"members"`
	Events     []Event       `json:"events"`
}

// ParentCtx 是调用方（主任务 / 子智能体）的身份上下文，决定父子关系、
// 深度、所属 root 树与工作区根。
type ParentCtx struct {
	TaskID        string `json:"task_id"`
	LogicalID     string `json:"logical_id"` // 代理身份：主会话=rootID，子智能体=childID
	RootTaskID    string `json:"root_task_id"`
	SessionKey    string `json:"session_key,omitempty"`
	ParentSessionKey string `json:"parent_session_key,omitempty"`
	ParentID      string `json:"parent_id,omitempty"`
	Depth         int    `json:"depth"`
	Label         string `json:"label,omitempty"`
	ModelRoute    string `json:"model_route,omitempty"`
	WorkspaceRoot string `json:"workspace_root,omitempty"`
	Main          bool   `json:"main,omitempty"`
}

// TurnRequest 是 Runner 执行一轮子智能体的入参。
type TurnRequest struct {
	ChildID      string
	ParentTaskID string
	RootTaskID   string
	SessionKey   string
	Label        string
	Prompt       string
	Depth        int
	ModelRoute   string
	WorkspaceDir string
	Source       string // spawn | message | cold-resume
	SenderID     string
}

// TurnResult 是 Runner 的返回（由 agent.Run 的结果映射）。
type TurnResult struct {
	Reply    string
	Status   string // done|partial|max_iterations|refused|aborted|error
	TokensIn int64
	TokensOut int64
	Err      string
}

// Runner 执行一轮子智能体；由上层注入（继承 007 全部能力的 Agent）。
type Runner func(ctx context.Context, req TurnRequest) (TurnResult, error)

// Config 是 Manager 的注入配置。
type Config struct {
	DataDir   string
	MaxDepth  int
	MaxActive int
	ChildSem  int
	Runner    Runner
	// ParentNotify 把消息送到「主智能体」（父任务不在活跃 resident 表里时）：
	// 父任务正忙 → steer；空闲 → 唤醒同一会话的新轮。由 daemon 实现。
	ParentNotify func(parentID, rootID, sessionKey, text string) error
	// Events 是协作群聊事件的实时旁路（SSE）；nil 时只落盘。
	Events func(Event)
	// ParentAlive 判断冷恢复时父智能体是否存活；nil 时按已登记的任务上下文判断。
	ParentAlive func(parentTaskID string) bool
	// Prepare 在子任务创建 / 冷恢复时回调（daemon 用它登记账本 parent_task_id 与子会话元数据）。
	Prepare func(TaskRecord)
	// MainInfo 返回主智能体成员的信息（标签/模型/token/当前任务/是否在跑）。
	MainInfo func(rootID string) MainInfo
	Now      func() time.Time
	IDGen    func() string
}

// MainInfo 是主智能体在协作群里的展示信息。
type MainInfo struct {
	Label     string
	Model     string
	SessionKey string
	Tokens    int64
	Running   bool
	TaskID    string
}
