// Package gateway 是 007 超级 Agent 的入口网关。
//
// 设计依据：
//   - 审计实测（no2-brain.md §1.6、no3-comms-failure-swarm.md §1.2）：
//     旧 lx 回执文件名 <毫秒时间戳>-<随机3字节>.json；派单即返回铁律——
//     30 秒内估时、派完立刻返回等唤醒，不轮询、不重派；串行唤醒同 task_id
//     60 秒合并、首封 180 秒强制唤醒防饿死。
//   - 设计方案 v1.5 第 4 轮：三水位进 ledger.db queue_watermarks，
//     未确认告警 = seen>acked 且最久未确认 >1800 秒。
//   - 第 14 步 B-01：孤信只等 3 秒防抖，不再干等 60 秒合并窗口；
//     同 task_id 有追加信时仍等 60 秒合并窗口（防抖期重启的重放直接放行）。
//   - 第 14 步 B-02：收信先落盘（ledger.db inbox_queue）再回执，
//     进程崩溃也不丢任务；启动时重放 PENDING/RUNNING 行；
//     (task_id, inbound_seq) 唯一索引防重放（seq>0 时）。
//   - 第 14 步 B-08：双车道——Fast（并发 2）+ Heavy（并发 1）。
//     任务先进 Fast 车道跑；跑超 30 秒（与 executor.InlineThreshold 同值）
//     释放 Fast 槽位转 Heavy 车道记账，短任务不再被长活堵住。
//     车道只做并发记账，不暂停任务本身。
//   - 本仓库没有共享的 ContextBuilder 消息体：llm.BuildMessages 每次
//     新建消息切片、无共享可写状态；真正的共享可写状态是 memory.Store
//     （已有 mu 串行化）、ledger（已有 mu）与本包的 pending/firstSeen
//     （g.mu）——并发写锁就落在这三处，不另造锁。
package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"007-super-agent/internal/account"
	"007-super-agent/internal/agent"
	"007-super-agent/internal/config"
	"007-super-agent/internal/executor"
	"007-super-agent/internal/ledger"
)

// staleThreshold 是未确认重排的阈值（第 14 步 B-06，G2-13 号）：
// RUNNING 行超此时长未确认且 retry_count==0，自动重排 1 次。
// 算式 = DefaultTimeBudget(900 秒) + MaxTimeout(1800 秒) + 300 秒缓冲 = 3000 秒。
// 最坏时间线：一轮在预算将尽时（t=899 秒）开始调工具，单步最长 1800 秒，
// 跑到约 2700 秒；阈值 3000 秒留足余量。预算或单步上限一改，阈值跟着走。
// 注意：executor.MaxTimeout 是 var，不能进 const，所以这里是 var（包初始化时算一次）。
// 与 watchdog.CheckQueue 的 1800 秒告警口径不再同值——告警是告警，重排是重排。
var staleThreshold = agent.DefaultTimeBudget + executor.MaxTimeout + 300*time.Second

// WatchdogDeadline 是 RUNNING 行的终结期限（线 A，R 批 37 号入树）：
// 取走时写 deadline，超过仍未收到终态回执的，由网关外部看门狗置为 TIMEOUT。
// 值 1800 秒 = 2026-11-24 编译生产看门狗二进制时的 staleThreshold
// （备份 commit e008c6c：const staleThreshold = 1800 * time.Second，
// WatchdogDeadline = staleThreshold）。现行 staleThreshold 已是 var、
// G2-13 号后为 3000 秒，不能再进 const；为与生产二进制行为一致，
// 这里钉死 1800 秒，不跟着 staleThreshold 走。
const WatchdogDeadline = 1800 * time.Second

// sweepInterval 是水位扫荡周期：重排超期 RUNNING 行 + 补捞内存里没有的
// PENDING 行（崩溃重放的边角）。
const sweepInterval = 60 * time.Second

// Envelope 是入站任务信封（WakeEnvelope 的最小字段集）。
type Envelope struct {
	TaskID     string `json:"task_id"`
	Text       string `json:"text"`                  // 用户原话
	Source     string `json:"source"`                // 来源，如 muse-link
	TS         string `json:"ts"`                    // RFC3339 UTC
	Seq        int64  `json:"seq,omitempty"`         // 发信方给的入站序号；0 表示没给，不做去重
	SessionKey string `json:"session_key,omitempty"` // 跨任务会话 key（如 wecom:<door_id>）；空表示全新会话，不读写 state
	// GroupID 是协作群 root 任务号（阶段 13）：子智能体结算唤醒父任务、
	// 群聊发给主智能体的新轮都带着它，新任务仍落在同一个协作群里。
	GroupID string `json:"group_id,omitempty"`
	// ctx 是本轮任务的取消上下文（gateway 在 processLane 注入；零值 = Background）。
	// 不进 JSON：只用于进程内传递「用户点了停止」的取消信号。
	ctx context.Context
}

// Context 返回本轮任务的取消上下文（WebUI「停止」时被 cancel；未注入时返回 Background）。
func (e Envelope) Context() context.Context {
	if e.ctx != nil {
		return e.ctx
	}
	return context.Background()
}

// Receipt 是立即返回的回执（不等待执行结果）。
type Receipt struct {
	Received string `json:"received"` // RFC3339 UTC
	TaskID   string `json:"task_id"`
	TS       string `json:"ts"`
	Merged   bool   `json:"merged,omitempty"`
}

// Watermark 是队列三水位快照（seen/acked/最久未确认）。
type Watermark struct {
	Seen           int64
	Acked          int64
	OldestUnackedS int64
	UnackedAlert   bool
}

type pendingItem struct {
	env           Envelope
	firstSeen     time.Time
	merged        int                // 合并进来的同 task_id 信数（不含首封）
	appendedTexts []string           // 合并进来的追加信原文（G2-23 号；take 时拼进 env.Text）
	mergeOpen     bool               // 首封后又来了同 task_id 追加信，正在合并窗口内
	seq           int64              // 入站序号（0 表示没给）
	rowID         int64              // inbox_queue 行 id（0 表示没落盘，如 led 为 nil）
	running       bool               // 是否已把 inbox 行标过 RUNNING（放回重取时不再重复标）
	resultStatus  string             // handler 返回的 L1 状态（G1-1 号：agent_error 时 finish 标 FAILED）
	panicMsg      string             // handler panic 的值（G1-6 号：finish 写失败回执与 fail_reason 用）
	cancel        context.CancelFunc // 本轮任务的取消函数（WebUI「停止」→ CancelSession 调它）；finish 清空
}

// InspectView 是只读清单（工具 / skills / capabilities）。
type InspectView interface {
	Tools() any
	Skills() any
	Capabilities() any
}

// SettingsView 是可编辑配置（白名单；读掩码、写备份）。
type SettingsView interface {
	Get() any
	Save(patch map[string]string) (map[string]any, error)
}

// AccountView 是账户余额查询的只读接口（account.Client 实现）。
type AccountView interface {
	Get() account.Balance
}

// TaskView 是任务级只读视图（步骤、产物文件）。
type TaskView interface {
	Steps(taskID string) any
	Files(taskID string) any
	ReadFile(taskID, name string) ([]byte, bool)
	Step(taskID string, n int) ([]byte, bool)
}

// SessionView 是会话查询的只读接口（agent.SessionStore 实现）。
// 返回 any 由 gateway 直接 JSON 编码，避免 gateway 反向依赖 agent 包。
type SessionView interface {
	ListSessions() any
	SessionDetail(key string, n int) any
	// SessionDetailPage 同 SessionDetail，但按 before（从最新起跳过的轮数）向前翻页：
	// before=0 取最近 n 轮；before=k 取更早的 n 轮。返回的 detail 带 total/before/has_more。
	SessionDetailPage(key string, n, before int) any
	Rename(key, title string) error
	Delete(key string) error
	// MarkRead 标记会话已查看（POST /sessions/<key>/read）：侧栏未读绿点变白点。
	MarkRead(key string) error
}

// SubagentView 是协作群聊的数据/动作接口（阶段 13，由 daemon 适配实现）。
// 返回 any 由 gateway 直接 JSON 编码，避免 gateway 反向依赖 subagent 包。
type SubagentView interface {
	// GroupDetail 返回协作群成员 + 最近事件（GET /groups/<root>）。
	GroupDetail(rootID string) any
	// GroupPost 处理群输入框发言：不带 @ 发给主智能体；@ 子智能体走 send_message。
	// 返回 JSON 可编码的结果；error 时按 400 返回中文提示。
	GroupPost(rootID, text string) (any, error)
	// GroupInterrupt 请求停止某成员当前轮（POST /groups/<root>/members/<id>/interrupt）。
	GroupInterrupt(rootID, memberID string) (any, error)
}

// ToolboxView 是「工具配置箱」视图（阶段 21，main 启动时接 toolbox 适配器）：
// 检测 Release 备份的 36 个推荐工具是否已部署/可调用，并按需下载补装。
// ToolboxInstallRequest 是 POST /toolbox/install 的请求体。
type ToolboxInstallRequest struct {
	IDs          []string `json:"ids"`
	AllMissing   bool     `json:"all_missing"`
	All          bool     `json:"all"`
	DownloadOnly bool     `json:"download_only"`
}

type ToolboxView interface {
	// Check 返回 36 项检测报告（GET /toolbox/check）。
	Check() any
	// Install 启动后台安装：ids 指定工具；allMissing 补齐缺失的便携/库类工具；
	// all 一键安装全部（含安装器类静默安装）；downloadOnly 只下载安装包。
	Install(req ToolboxInstallRequest) error
}

// EnvView 是环境自检 / 自动修复视图（阶段 17，main 启动时接 toolenv 适配器）。
type EnvView interface {
	// Doctor 返回当前环境自检报告（不下载；GET /env/doctor）。
	Doctor() any
	// Repair 在后台启动缺失组件的自动补装（POST /env/repair）；已在修复中不重复启动。
	Repair() error
}

// Gateway 是双车道入口网关：HTTP 收信 → 落盘/合并/排队 → 双车道处理。
type Gateway struct {
	cfg     *config.Config
	led     *ledger.Ledger
	handler func(Envelope) string

	mu      sync.Mutex
	pending map[string]*pendingItem
	running map[string]*pendingItem // 已取走、正在跑的项（G2-14 号 b：取走后同 task_id 再投直接拒，不并发；finish 时注销，网关重启即空）
	order   []string                // 待处理 task_id 的 FIFO 顺序
	seen    int64
	acked   int64

	fastSem  chan struct{} // Fast 车道信号量，容量 2
	heavySem chan struct{} // Heavy 车道信号量，容量 1
	inflight sync.WaitGroup

	// laneMigration 是 Fast→Heavy 的迁移阈值（默认 executor.InlineThreshold
	// 30 秒）。SetLaneMigration 只供测试调小阈值，生产不动它。
	laneMigration time.Duration

	sessionID string
	sessions  SessionView  // 只读会话查询；nil 时 /sessions 返回 404
	account   AccountView  // 只读余额；nil 时 /account 返回 404
	tasks     TaskView     // 任务步骤/产物；nil 时 /tasks 返回 404
	uploadDir string       // 附件落盘目录；空时 /upload 返回 503
	inspect   InspectView  // 工具/skills/capabilities 只读清单
	settings  SettingsView // 白名单配置读写
	subagents SubagentView // 协作群聊（阶段 13）；nil 时 /groups 返回 404
	env       EnvView      // 环境自检/自动修复（阶段 17）；nil 时 /env/* 返回 404
	toolbox   ToolboxView  // 工具配置箱（阶段 21）；nil 时 /toolbox/* 返回 404
	events    *eventBus    // 任务开始/结束事件（SSE）

	stop chan struct{}
	done chan struct{}
}

// SetSessionView 注入只读会话查询（main 启动时接 agent.SessionStore）。
func (g *Gateway) SetSessionView(v SessionView) { g.sessions = v }

// SetAccountView 注入账户余额查询（main 启动时接 account.Client）。
func (g *Gateway) SetAccountView(v AccountView) { g.account = v }

// SetTaskView 注入任务级只读视图（main 启动时接 taskView）。
func (g *Gateway) SetTaskView(v TaskView) { g.tasks = v }

// SetInspectView 注入只读清单。
func (g *Gateway) SetInspectView(v InspectView) { g.inspect = v }

// SetSettingsView 注入配置读写。
func (g *Gateway) SetSettingsView(v SettingsView) { g.settings = v }

// SetSubagentView 注入协作群聊视图（main 启动时接 daemon 适配器）。
func (g *Gateway) SetSubagentView(v SubagentView) { g.subagents = v }

// SetEnvView 注入环境自检/修复视图（main 启动时接 toolenv 适配器）。
func (g *Gateway) SetEnvView(v EnvView) { g.env = v }

// SetToolboxView 注入工具配置箱视图（main 启动时接 toolbox 适配器）。
func (g *Gateway) SetToolboxView(v ToolboxView) { g.toolbox = v }

// Submit 把一条任务信封直接推进网关队列（等价于 POST /wake 的入队段）：
// 子智能体结算唤醒父任务、群聊发给主智能体都用它，复用同一套防抖/车道/持久化。
func (g *Gateway) Submit(env Envelope) (merged, full bool, err error) {
	if env.TaskID == "" || strings.TrimSpace(env.Text) == "" {
		return false, false, fmt.Errorf("gateway: task_id 与 text 必填")
	}
	if err := validateTaskID(env.TaskID); err != nil {
		return false, false, err
	}
	if env.TS == "" {
		env.TS = time.Now().UTC().Format(time.RFC3339)
	}
	return g.enqueue(env)
}

// InFlight 返回正在跑 + 排队中的任务数（重启前检查）。
func (g *Gateway) InFlight() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.running) + len(g.pending)
}

// CancelSession 请求停止某会话正在跑的任务（WebUI「停止」按钮，
// POST /sessions/<key>/stop）：取消它的 task ctx —— 在途模型请求、
// 正在跑的工具子进程（executor 按 ctx 杀进程组）、以及该任务的子智能体一起停。
// 返回被取消的 task_id 列表（没有可取消的任务时为空切片）。
func (g *Gateway) CancelSession(sessionKey string) []string {
	ids := []string{}
	if strings.TrimSpace(sessionKey) == "" {
		return ids
	}
	var cancels []context.CancelFunc
	g.mu.Lock()
	for id, it := range g.running {
		if it == nil || it.cancel == nil {
			continue
		}
		if it.env.SessionKey == sessionKey {
			ids = append(ids, id)
			cancels = append(cancels, it.cancel)
		}
	}
	g.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	return ids
}

// New 建网关。handler 由双车道 worker 并发调用，返回 L1 状态串（供 finish 标 DONE/FAILED），调用方须保证 handler
// 自身并发安全（memory.Store、ledger、executor 均已串行化）。
func New(cfg *config.Config, led *ledger.Ledger, handler func(Envelope) string) *Gateway {
	return &Gateway{
		cfg: cfg, led: led, handler: handler,
		pending:  map[string]*pendingItem{},
		running:  map[string]*pendingItem{},
		events:   newEventBus(),
		fastSem:  make(chan struct{}, 2),
		heavySem: make(chan struct{}, 1),
		stop:     make(chan struct{}),
		done:     make(chan struct{}),
	}
}

// SetSession 给 inbox_queue 的记账行打上会话标识（main.go 在 Start 前调）。
func (g *Gateway) SetSession(sessionID string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sessionID = sessionID
}

// debounce 返回首封防抖时长（配置缺失时默认 3 秒）。
func (g *Gateway) debounce() time.Duration {
	if g.cfg.Debounce > 0 {
		return g.cfg.Debounce
	}
	return 3 * time.Second
}

// SetLaneMigration 调 Fast→Heavy 的迁移阈值（只供测试用，生产不动它）。
func (g *Gateway) SetLaneMigration(d time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.laneMigration = d
}

// laneMigrationOrDefault 返回迁移阈值（未设置时用 executor.InlineThreshold）。
func (g *Gateway) laneMigrationOrDefault() time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.laneMigration > 0 {
		return g.laneMigration
	}
	return executor.InlineThreshold
}

// Start 启动 worker 循环。
func (g *Gateway) Start() { go g.loop() }

// Stop 停 worker，等当前处理完（含在途的双车道任务）。
func (g *Gateway) Stop() {
	close(g.stop)
	<-g.done
	g.inflight.Wait()
}

// ServeHTTP 只接 POST /wake，其余 404/405。
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// 只读会话查询：GET /sessions（列表）、GET /sessions/<key>（详情）。
	// 不碰 /wake 的入队与车道；未注入时按 404 处理，行为与改造前一致。
	if (r.Method == http.MethodPatch || r.Method == http.MethodDelete) && strings.HasPrefix(r.URL.Path, "/sessions/") {
		g.serveSessionMutate(w, r)
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/sessions/") && strings.HasSuffix(r.URL.Path, "/stop") {
		g.serveSessionStop(w, r)
		return
	}
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/sessions/") && strings.HasSuffix(r.URL.Path, "/read") {
		g.serveSessionRead(w, r)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/sessions") {
		g.serveSessions(w, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/account" {
		if g.account == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(g.account.Get())
		return
	}
	if r.Method == http.MethodGet && (r.URL.Path == "/tools" || r.URL.Path == "/skills" || r.URL.Path == "/capabilities") {
		g.serveInspect(w, r)
		return
	}
	if (r.Method == http.MethodGet || r.Method == http.MethodPost) && r.URL.Path == "/settings" {
		g.serveSettings(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/admin/restart" {
		g.serveRestart(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/upload" {
		g.serveUpload(w, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/events" {
		g.serveEvents(w, r)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/groups/") || r.URL.Path == "/groups" {
		g.serveGroups(w, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/env/doctor" {
		g.serveEnvDoctor(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/env/repair" {
		g.serveEnvRepair(w, r)
		return
	}
	if r.Method == http.MethodGet && r.URL.Path == "/toolbox/check" {
		g.serveToolboxCheck(w, r)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/toolbox/install" {
		g.serveToolboxInstall(w, r)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/assets/") {
		g.serveAsset(w, r)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/uploads/") {
		g.serveUploadGet(w, r)
		return
	}
	if r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/ui") {
		g.serveUI(w, r)
		return
	}
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/tasks/") {
		if strings.HasSuffix(r.URL.Path, "/file") {
			g.serveTaskFile(w, r)
			return
		}
		g.serveTask(w, r)
		return
	}
	if r.URL.Path != "/wake" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "body too large", http.StatusRequestEntityTooLarge)
		return
	}
	var env Envelope
	if err := json.Unmarshal(body, &env); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if env.TaskID == "" || strings.TrimSpace(env.Text) == "" {
		http.Error(w, "task_id and text are required", http.StatusBadRequest)
		return
	}
	// Windows 上 task_id 会作为文件名/目录名使用：拒绝空、./..、非法字符、
	// 控制字符、尾随点/空格、DOS 保留设备名与超长（>120）。Unix 保持既有口径。
	if err := validateTaskID(env.TaskID); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// 050 号：task_id 超长（>200 字符）直接 400。artifacts 目录按 task_id 建，
	// 单个路径组件上限 255 字节，282 字符的 task_id 会建目录失败；超长 id
	// 不进账本、不建目录。200 字符整通过。
	if len([]rune(env.TaskID)) > 200 {
		http.Error(w, "task_id too long", http.StatusBadRequest)
		return
	}
	if env.TS == "" {
		env.TS = time.Now().UTC().Format(time.RFC3339)
	}
	merged, full, err := g.enqueue(env)
	if err != nil {
		// 落盘失败：不发回执，调用方重试（回执先于落盘是 B-02 的原罪）。
		log.Printf("gateway enqueue task=%s: 落盘失败: %v", env.TaskID, err)
		http.Error(w, "queue persist failed", http.StatusInternalServerError)
		return
	}
	if full {
		g.recordWatermark(true)
		http.Error(w, "queue full", http.StatusServiceUnavailable)
		return
	}
	rec := Receipt{Received: time.Now().UTC().Format(time.RFC3339), TaskID: env.TaskID, TS: env.TS, Merged: merged}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(rec)
}

// enqueue 入队：先看内存合并，再落盘，最后进内存队列。
// 合并的追加信不单独落盘（随首封行重放；崩溃会丢追加信的文本，
// 与旧合并语义一致——合并本来就只留首封原话）。
// 返回 merged、队列是否已满、落盘错误。
func (g *Gateway) enqueue(env Envelope) (merged, full bool, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seen++
	// 1. 内存合并：同 task_id 在合并窗口内则合并，不再落盘。
	if it, ok := g.pending[env.TaskID]; ok && time.Since(it.firstSeen) < g.cfg.MergeWindow {
		it.merged++
		it.mergeOpen = true
		// G2-23 号：合并时把追加信文本留下来（appendedTexts），不丢；
		// take 时再拼进 env.Text 交给 handler。只记日志，不写账本行
		// （合并的本意就是不建新行）。
		it.appendedTexts = append(it.appendedTexts, env.Text)
		log.Printf("gateway merge task=%s merged=%d appended_chars=%d", env.TaskID, it.merged, len([]rune(env.Text)))
		return true, false, nil
	}
	// 1b. 取走后同 task_id 再投（G2-14 号 b，选项 i：拒绝/合并回执）：
	// 该任务正在跑，不建新行、不并发，回 merged:true（调用方当作已合并），记日志。
	if _, ok := g.running[env.TaskID]; ok {
		log.Printf("gateway enqueue task=%s already running, rejected as merged", env.TaskID)
		return true, false, nil
	}
	// 2. 容量检查放落盘之前：满了直接 503，不写脏行。
	if len(g.order) >= g.cfg.MaxPending {
		return false, true, nil
	}
	// 3. 先落盘再回执（B-02）：seq>0 的重复投递返回 merged，不建新行。
	var rowID int64
	if g.led != nil {
		id, inserted, derr := g.led.EnqueueInbox(ledger.InboxRecord{
			SessionID: g.sessionID, TaskID: env.TaskID, Seq: env.Seq,
			Source: env.Source, Text: env.Text, SessionKey: env.SessionKey,
		})
		if derr != nil {
			return false, false, derr
		}
		if !inserted {
			return true, false, nil
		}
		rowID = id
	}
	// 4. 进内存队列。
	newIt := &pendingItem{env: env, firstSeen: time.Now(), seq: env.Seq, rowID: rowID}
	if old, ok := g.pending[env.TaskID]; ok && old.running {
		// G2-14 号 a（网关收尾）：被取走后又放回自旋的旧项（running==true，
		// 合并窗口已过期才走到这一步）。旧项不能就这么被覆盖丢掉：旧文本
		// 按 putBack 合并分支的既有逻辑并进新项（appendedTexts + merged
		// 计数 + 日志），旧行标 FAILED + fail_reason，并注销旧条的
		// running 登记（putBack 自旋时已注销，这里是兜底）。
		// 只处理自旋旧项：从未取走的新项（running==false）仍走旧行为。
		newIt.appendedTexts = append(newIt.appendedTexts, old.env.Text)
		newIt.merged += old.merged
		log.Printf("gateway putBack task=%s dropped old text len=%d, merged into new item row=%d", env.TaskID, len([]rune(old.env.Text)), rowID)
		if g.running[env.TaskID] == old {
			delete(g.running, env.TaskID)
		}
		if g.led != nil && old.rowID > 0 {
			reason := "putBack merged into pending item"
			if rowID > 0 {
				reason = fmt.Sprintf("putBack merged into %d", rowID)
			}
			_ = g.led.MarkInboxFailedReason(old.rowID, reason)
		}
		// 旧项在 order 里留下的占位 id 已无对应内存项：清掉再追加，
		// 免得 order 里同一 task_id 出现两次。
		for i, oid := range g.order {
			if oid == env.TaskID {
				g.order = append(g.order[:i], g.order[i+1:]...)
				break
			}
		}
	}
	g.pending[env.TaskID] = newIt
	g.order = append(g.order, env.TaskID)
	return false, false, nil
}

// loop 是 worker 循环：每 50ms 扫一次取一条派给车道；
// 每 60 秒扫荡一次水位（重排超期 RUNNING 行 + 补捞漏网的 PENDING 行）。
func (g *Gateway) loop() {
	defer close(g.done)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	sweep := time.NewTicker(sweepInterval)
	defer sweep.Stop()
	for {
		select {
		case <-g.stop:
			return
		case <-tick.C:
			if it := g.pick(); it != nil {
				g.tryDispatch(it)
			}
		case <-sweep.C:
			g.sweepStale()
		}
	}
}

// pick 取一条待处理（调用方须持有锁的场景外，本函数自己加锁）。
// 优先级：等超 ForcedWake 的最老一条（防饿死插队）→
// 正在合并且等超 MergeWindow 的最老一条 →
// 无合并追加、等超防抖（默认 3 秒）的最老一条；都不满足返回 nil。
func (g *Gateway) pick() *pendingItem {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for _, id := range g.order {
		if it := g.pending[id]; it != nil && now.Sub(it.firstSeen) >= g.cfg.ForcedWake {
			return g.take(id)
		}
	}
	for _, id := range g.order {
		if it := g.pending[id]; it != nil && it.mergeOpen && now.Sub(it.firstSeen) >= g.cfg.MergeWindow {
			return g.take(id)
		}
	}
	debounce := g.debounce()
	for _, id := range g.order {
		if it := g.pending[id]; it != nil && !it.mergeOpen && now.Sub(it.firstSeen) >= debounce {
			return g.take(id)
		}
	}
	return nil
}

// take 把一条从待处理里摘出来（调用方须持有锁），并把它的 inbox 行标 RUNNING。
// 同时登记进 running 表（G2-14 号 b），并把合并窗口内追加的信拼进 env.Text
// （G2-23 号）；拼完清掉 appendedTexts，放回重取时不再重复拼。
func (g *Gateway) take(id string) *pendingItem {
	it := g.pending[id]
	delete(g.pending, id)
	for i, oid := range g.order {
		if oid == id {
			g.order = append(g.order[:i], g.order[i+1:]...)
			break
		}
	}
	if it == nil {
		return nil
	}
	if len(it.appendedTexts) > 0 {
		var b strings.Builder
		b.WriteString(it.env.Text)
		b.WriteString("\n\n[60 秒内追加的消息]\n")
		for i, t := range it.appendedTexts {
			if i > 0 {
				b.WriteString("\n---\n")
			}
			b.WriteString(truncateAppended(t))
		}
		it.env.Text = b.String()
		it.appendedTexts = nil
	}
	g.running[id] = it
	if g.led != nil && it.rowID > 0 && !it.running {
		if err := g.led.MarkInboxRunning(it.rowID); err != nil {
			log.Printf("gateway take task=%s: 标 RUNNING 失败: %v", it.env.TaskID, err)
		}
		it.running = true
	}
	return it
}

// truncateAppended 截断单封追加信到约 2000 字，超了注明截断（G2-23 号）。
func truncateAppended(s string) string {
	const limit = 2000
	if r := []rune(s); len(r) > limit {
		return string(r[:limit]) + "\n[以上追加消息已截断，只保留前 2000 字]"
	}
	return s
}

// safeTaskID 把 task_id 清成文件名安全串（G2-23 号回执文件名用）：
// 清洗口径走平台函数 sanitizePathComponent（Unix："/"、"\"、".." → "_"；
// Windows 另外处理 <>:"|?*、控制字符、尾随点/空格、保留设备名与长度）；
// 空串时用 "notask"。
func safeTaskID(taskID string) string {
	safe := sanitizePathComponent(taskID)
	if safe == "" {
		safe = "notask"
	}
	return safe
}

// putBack 把一条放回队首（Fast 车道满了派不出去时用，下轮再试）。
func (g *Gateway) putBack(it *pendingItem) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if newIt, ok := g.pending[it.env.TaskID]; ok {
		// 已有同 task 项（取走后又有新信入队）：丢弃旧条。
		// 旧条的 inbox 行已被 take() 标过 RUNNING（不是 PENDING），
		// 不处理会幽灵 RUNNING 30 分钟直到水位扫荡才重排；这里直接
		// 标 FAILED（任务内容由新的同 task 信继续承载），不留幽灵行。
		// G2-14 号 a：丢旧条之前先保旧文本——旧信原文（take 时已把
		// 它自己的追加信拼进 env.Text）追加进新项的 appendedTexts，
		// merged 计数并进新项，并记一行日志；旧行仍标 FAILED，
		// fail_reason 写清并入的新行 id（复用 G1-6 号的 fail_reason 列）。
		newIt.appendedTexts = append(newIt.appendedTexts, it.env.Text)
		newIt.merged += it.merged
		log.Printf("gateway putBack task=%s dropped old text len=%d, merged into new item row=%d", it.env.TaskID, len([]rune(it.env.Text)), newIt.rowID)
		// 旧条已取走、已在 running 表里登记：丢弃时一并注销，免得
		// 新项跑完之前同 task_id 的新信一直被 running 表挡住。
		if g.running[it.env.TaskID] == it {
			delete(g.running, it.env.TaskID)
		}
		if g.led != nil && it.rowID > 0 {
			reason := "putBack merged into pending item"
			if newIt.rowID > 0 {
				reason = fmt.Sprintf("putBack merged into %d", newIt.rowID)
			}
			_ = g.led.MarkInboxFailedReason(it.rowID, reason)
		}
		return
	}
	// G2-14 号 a（网关收尾）：放回自旋的项并未真正开跑，running 表不得
	// 再报“在跑”；否则自旋期间同 task_id 的新信在 enqueue 的 running
	// 检查处被当成 merged 丢掉，新信永远建不了新行。注销后新信可落盘
	// 建新行，旧文本由 enqueue 的接管分支并进新项。
	if g.running[it.env.TaskID] == it {
		delete(g.running, it.env.TaskID)
	}
	g.pending[it.env.TaskID] = it
	g.order = append([]string{it.env.TaskID}, g.order...)
}

// tryDispatch 派一条给 Fast 车道：有空位立刻起协程跑，
// 没空位放回队首等下轮（不阻塞 worker 循环）。
func (g *Gateway) tryDispatch(it *pendingItem) {
	select {
	case g.fastSem <- struct{}{}:
		g.inflight.Add(1)
		go g.processLane(it)
	default:
		g.putBack(it)
	}
}

// processLane 在车道里跑一条：先在 Fast 车道跑 handler；
// 超过 executor.InlineThreshold（30 秒）仍未结束时，释放 Fast 槽位、
// 转 Heavy 车道记账——短任务不再被长活堵住。车道只做并发记账，
// 不暂停任务本身；handler 崩溃只记，不杀 worker。
func (g *Gateway) processLane(it *pendingItem) {
	defer g.inflight.Done()
	// 本轮任务的可取消 ctx：WebUI「停止」(POST /sessions/<key>/stop) → CancelSession
	// 调 cancel → agent.Run / 模型 HTTP 请求 / 工具子进程 / 子智能体一起停。
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g.mu.Lock()
	it.cancel = cancel
	g.mu.Unlock()
	g.publishEvent("started", it.env.TaskID, "")
	done := make(chan struct{})
	var panicked bool
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				panicked = true
				it.panicMsg = fmt.Sprint(r)
				log.Printf("gateway handler panic task=%s: %v", it.env.TaskID, r)
			}
		}()
		envc := it.env
		envc.ctx = ctx
		it.resultStatus = g.handler(envc)
	}()
	timer := time.NewTimer(g.laneMigrationOrDefault())
	defer timer.Stop()
	select {
	case <-done:
		// Fast 路径完成：释放 Fast 槽位。漏放是致命 bug：两条任务各占
		// 一个槽位后永不释放，从第三条起 tryDispatch 永远走 putBack，
		// 循环里反复取回又放回，队列彻底堵死（2026-11-17 实测）。
		<-g.fastSem
		g.finish(it, panicked)
		return
	case <-timer.C:
		// 长任务：释放 Fast 槽位，转 Heavy 车道记账。
		<-g.fastSem
		select {
		case g.heavySem <- struct{}{}:
			<-done
			<-g.heavySem
		case <-done:
		}
		g.finish(it, panicked)
		return
	}
}

// finish 收尾：写回执文件 → 记 acked 与水位 → inbox 行标 DONE/FAILED →
// panic 写失败回执（6 号）→ 写 plan_state 终态信号（7 号）。
func (g *Gateway) finish(it *pendingItem, panicked bool) {
	// SSE：任务收口通知（成功/失败/panic 都走这里）。
	status := it.resultStatus
	if panicked {
		status = "panic"
	}
	g.publishEvent("finished", it.env.TaskID, status)
	// G2-14 号 b：注销 running 登记。finish 是 processLane 全部路径的收口
	// （Fast 完成与转 Heavy 后都调 finish，handler panic 也一样），
	// 所以放这里能覆盖 panic 路径。只注销登记的正是本项时——水位重排的
	// 副本若已取走，running 里是副本，不动它。
	g.mu.Lock()
	if g.running[it.env.TaskID] == it {
		delete(g.running, it.env.TaskID)
	}
	it.cancel = nil
	g.mu.Unlock()
	now := time.Now().UTC()
	rec := map[string]any{
		"received": now.Format(time.RFC3339),
		"task_id":  it.env.TaskID,
		"ts":       it.env.TS,
		"merged":   it.merged,
	}
	dir := filepath.Join(g.cfg.ResolveDataDir(), "receipts")
	_ = os.MkdirAll(dir, 0700)
	var rb [3]byte
	_, _ = rand.Read(rb[:])
	// G2-23 号：回执文件名带 task_id（毫秒-task_id-随机），按任务可查。
	name := fmt.Sprintf("%d-%s-%s.json", now.UnixMilli(), safeTaskID(it.env.TaskID), hex.EncodeToString(rb[:]))
	if b, err := json.Marshal(rec); err == nil {
		_ = os.WriteFile(filepath.Join(dir, name), b, 0600)
	}
	g.mu.Lock()
	g.acked++
	g.mu.Unlock()
	g.recordWatermark(false)
	failed := panicked || it.resultStatus == "agent_error"
	if g.led != nil && it.rowID > 0 {
		var err error
		if panicked {
			reason := it.panicMsg
			if len([]rune(reason)) > 500 {
				reason = string([]rune(reason)[:500])
			}
			err = g.led.MarkInboxFailedReason(it.rowID, reason)
		} else if it.resultStatus == "agent_error" {
			err = g.led.MarkInboxFailed(it.rowID)
		} else {
			err = g.led.MarkInboxDone(it.rowID)
		}
		if err != nil {
			// “不是 RUNNING 行”是预期竞态：水位重排的副本已先确认，
			// 原始执行晚到一步，不记为错误。
			if strings.Contains(err.Error(), "不是 RUNNING 行") {
				log.Printf("gateway finish task=%s: inbox 行已由重排副本确认，忽略", it.env.TaskID)
			} else {
				log.Printf("gateway finish task=%s: 标 DONE/FAILED 失败: %v", it.env.TaskID, err)
			}
		}
	}
	// 6 号：panic 的任务写一份失败回执（与 1 号共用 agent.WriteFailureReply），不重试。
	if panicked {
		artDir := filepath.Join(g.cfg.ResolveDataDir(), "artifacts", it.env.TaskID)
		agent.WriteFailureReply(it.env.TaskID, artDir, fmt.Errorf("任务处理时内部出错：%s，请重发一次", it.panicMsg))
	}
	// 7 号：终态信号写 plan_state.json。reply.md 在 handler 里已落盘，
	// 这里写终态时回执已在，桥读到终态不会先于回执。
	planStatus := "DONE"
	if failed {
		planStatus = "FAILED"
	}
	writePlanState(g.cfg.ResolveDataDir(), it.env.TaskID, planStatus)
}

// writePlanState 写终态信号 data/sessions/<task_id>/plan_state.json（7 号）：
// 只写在 finish 一处；status 只取 DONE / FAILED 两个值；tmp+rename 原子写，0600；
// 目录不存在时 MkdirAll；写失败只记日志，不阻塞 finish。task_id 进路径前先清掉
// 分隔符，防目录穿越；文件里的 task_id 仍写原值。
func writePlanState(dataDir, taskID, status string) {
	safe := sanitizePathComponent(taskID)
	dir := filepath.Join(dataDir, "sessions", safe)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("gateway plan_state task=%s: 建目录失败: %v", taskID, err)
		return
	}
	payload, err := json.Marshal(map[string]string{
		"task_id":    taskID,
		"status":     status,
		"updated_ts": time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		log.Printf("gateway plan_state task=%s: 编码失败: %v", taskID, err)
		return
	}
	tmp, err := os.CreateTemp(dir, ".plan_state-*.tmp")
	if err != nil {
		log.Printf("gateway plan_state task=%s: 建临时文件失败: %v", taskID, err)
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		log.Printf("gateway plan_state task=%s: 写临时文件失败: %v", taskID, err)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		log.Printf("gateway plan_state task=%s: 关临时文件失败: %v", taskID, err)
		return
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		_ = os.Remove(tmpName)
		log.Printf("gateway plan_state task=%s: 改权限失败: %v", taskID, err)
		return
	}
	if err := os.Rename(tmpName, filepath.Join(dir, "plan_state.json")); err != nil {
		_ = os.Remove(tmpName)
		log.Printf("gateway plan_state task=%s: 改名失败: %v", taskID, err)
		return
	}
}

// enqueueReplay 把一行 inbox 行重新推进内存队列（启动重放 / 水位重排用）。
// firstSeen 设到防抖之前，跳过剩余防抖时间直接放行（B-01×B-02）。
// 同 task 已有内存项时只记 merged，不重复建项（那行留在 PENDING，
// 60 秒扫荡会补捞）。
func (g *Gateway) enqueueReplay(r ledger.InboxRow) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if it, ok := g.pending[r.TaskID]; ok {
		it.merged++
		return
	}
	env := Envelope{TaskID: r.TaskID, Text: r.Text, Source: r.Source, TS: r.TS, Seq: r.Seq, SessionKey: r.SessionKey}
	g.pending[r.TaskID] = &pendingItem{
		env: env, firstSeen: time.Now().Add(-g.debounce()),
		seq: r.Seq, rowID: r.ID,
	}
	g.order = append(g.order, r.TaskID)
	g.seen++
}

// ReplayInbox 启动重放：把 ledger.db 里的 PENDING 行与 RUNNING 行
// （崩溃前取走未确认的）重新推进内存队列。RUNNING 行先重排回 PENDING
// （retry_count+1）。须在 Start 之前调。返回重放的条数。
func (g *Gateway) ReplayInbox() (int, error) {
	if g.led == nil {
		return 0, nil
	}
	pending, err := g.led.ListInboxByStatus(ledger.InboxPending)
	if err != nil {
		return 0, fmt.Errorf("gateway replay list PENDING: %w", err)
	}
	running, err := g.led.ListInboxByStatus(ledger.InboxRunning)
	if err != nil {
		return 0, fmt.Errorf("gateway replay list RUNNING: %w", err)
	}
	n := 0
	for _, r := range running {
		if err := g.led.RequeueInbox(r.ID); err != nil {
			log.Printf("gateway replay task=%s: 重排 RUNNING 行失败: %v", r.TaskID, err)
			continue
		}
		r.Status = ledger.InboxPending
		r.RetryCount++
		g.enqueueReplay(r)
		n++
	}
	for _, r := range pending {
		g.enqueueReplay(r)
		n++
	}
	return n, nil
}

// sweepStale 每 60 秒扫荡水位（第 14 步 B-06）：
// (a) 超 staleThreshold（G2-13 号：3000 秒）未确认且 retry_count==0 的 RUNNING 行自动重排 1 次并记账；
// (b) 补捞内存里没有的 PENDING 行（崩溃重放的边角、合并丢行后的自愈）。
func (g *Gateway) sweepStale() {
	if g.led == nil {
		return
	}
	stale, err := g.led.ListStaleInbox(staleThreshold)
	if err != nil {
		log.Printf("gateway sweep stale: %v", err)
	} else {
		for _, r := range stale {
			if err := g.led.RequeueInbox(r.ID); err != nil {
				log.Printf("gateway sweep task=%s: 重排失败: %v", r.TaskID, err)
				continue
			}
			r.Status = ledger.InboxPending
			r.RetryCount++
			g.enqueueReplay(r)
			g.recordRequeue(r)
		}
	}
	pending, err := g.led.ListInboxByStatus(ledger.InboxPending)
	if err != nil {
		log.Printf("gateway sweep pending: %v", err)
		return
	}
	for _, r := range pending {
		g.mu.Lock()
		_, inPending := g.pending[r.TaskID]
		_, inRunning := g.running[r.TaskID]
		g.mu.Unlock()
		// 内存里已有（待处理）或已被 take() 取走正在跑（running 表）都算在册：
		// take() 会把行从 pending 摘走、再标 RUNNING；若这里只看 pending，
		// 在「已 take、ledger 还没标 RUNNING」的窗口里会把同一行再 enqueue 一次，
		// 造成同一任务被派发两遍（CI 上 TestSweepStale 出现过 calls=3）。
		if inPending || inRunning {
			continue
		}
		g.enqueueReplay(r)
	}
}

// recordRequeue 把一次水位自动重排写进 execution_ledger。
func (g *Gateway) recordRequeue(r ledger.InboxRow) {
	if g.led == nil {
		return
	}
	_, err := g.led.RecordExecution(ledger.ExecutionRecord{
		SessionID: g.sessionID,
		TaskID:    r.TaskID,
		ToolID:    "watchdog-requeue",
		Command:   "requeue stale inbox",
		ExitCode:  0,
		Status:    "success",
		ErrHead: fmt.Sprintf("task=%s seq=%d %d 秒未确认，自动重排 1 次（retry_count 0→1）",
			r.TaskID, r.Seq, int64(staleThreshold/time.Second)),
	})
	if err != nil {
		log.Printf("gateway requeue record task=%s: %v", r.TaskID, err)
	}
}

// Watermark 返回当前三水位（seen/acked/最久未确认秒数/是否告警）。
func (g *Gateway) Watermark() Watermark {
	g.mu.Lock()
	defer g.mu.Unlock()
	w := Watermark{Seen: g.seen, Acked: g.acked}
	var oldest time.Duration
	for _, it := range g.pending {
		if age := time.Since(it.firstSeen); age > oldest {
			oldest = age
		}
	}
	w.OldestUnackedS = int64(oldest / time.Second)
	// 第 4 轮口径：seen>acked 且最久未确认 >1800 秒才告警。
	w.UnackedAlert = w.Seen > w.Acked && w.OldestUnackedS > 1800
	return w
}

// recordWatermark 把当前水位写进 ledger.db queue_watermarks（失败只记，不阻拦干活）。
func (g *Gateway) recordWatermark(forceAlert bool) {
	if g.led == nil {
		return
	}
	w := g.Watermark()
	if forceAlert {
		w.UnackedAlert = true
	}
	_, _ = g.led.RecordWatermark(ledger.WatermarkRecord{
		Box: "gateway", SeenSeq: w.Seen, AckedSeq: w.Acked,
		OldestUnackedAgeS: w.OldestUnackedS, UnackedAlert: w.UnackedAlert,
	})
}

// serveSessions 处理 GET /sessions 与 GET /sessions/<key>。
// 只读：不写账本、不建任务、不改会话状态。
func (g *Gateway) serveSessions(w http.ResponseWriter, r *http.Request) {
	if g.sessions == nil {
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/sessions")
	key = strings.TrimPrefix(key, "/")
	w.Header().Set("Content-Type", "application/json")
	if key == "" {
		_ = json.NewEncoder(w).Encode(g.sessions.ListSessions())
		return
	}
	if unescaped, err := url.PathUnescape(key); err == nil {
		key = unescaped
	}
	n := 20
	if q := r.URL.Query().Get("n"); q != "" {
		if v, err := strconv.Atoi(q); err == nil && v > 0 && v <= 200 {
			n = v
		}
	}
	// before=k：向前翻页（取更早的 n 轮，跳过最新 k 轮）——WebUI「加载更早」按钮。
	before := 0
	if q := r.URL.Query().Get("before"); q != "" {
		if v, err := strconv.Atoi(q); err == nil && v > 0 {
			before = v
		}
	}
	detail := g.sessions.SessionDetailPage(key, n, before)
	if detail == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	_ = json.NewEncoder(w).Encode(detail)
}

// serveTask 处理 GET /tasks/<id>/steps 与 /tasks/<id>/files（只读）。
func (g *Gateway) serveTask(w http.ResponseWriter, r *http.Request) {
	if g.tasks == nil {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/tasks/")
	// /tasks/<id>/step/<n>：先拆这一段，避免被通用拆分吃掉。
	if i := strings.LastIndex(rest, "/step/"); i > 0 {
		taskID, ns := rest[:i], rest[i+len("/step/"):]
		n, err := strconv.Atoi(ns)
		if err != nil || n <= 0 || n > 1000 {
			http.Error(w, "bad step", http.StatusBadRequest)
			return
		}
		data, ok := g.tasks.Step(taskID, n)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(data)
		return
	}
	i := strings.LastIndex(rest, "/")
	if i <= 0 {
		http.NotFound(w, r)
		return
	}
	taskID, kind := rest[:i], rest[i+1:]
	var out any
	switch kind {
	case "steps":
		out = g.tasks.Steps(taskID)
	case "files":
		out = g.tasks.Files(taskID)
	default:
		http.NotFound(w, r)
		return
	}
	if out == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// serveInspect 返回工具 / skills / capabilities 只读清单。
func (g *Gateway) serveInspect(w http.ResponseWriter, r *http.Request) {
	if g.inspect == nil {
		http.NotFound(w, r)
		return
	}
	var out any
	switch r.URL.Path {
	case "/tools":
		out = g.inspect.Tools()
	case "/skills":
		out = g.inspect.Skills()
	case "/capabilities":
		out = g.inspect.Capabilities()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// serveSettings 读写白名单配置（GET 掩码 / POST 保存）。
func (g *Gateway) serveSettings(w http.ResponseWriter, r *http.Request) {
	if g.settings == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(g.settings.Get())
		return
	}
	var patch map[string]string
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&patch); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	res, err := g.settings.Save(patch)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(res)
}

// serveRestart 在无任务时延迟 2 秒重启服务（让响应先返回）。
func (g *Gateway) serveRestart(w http.ResponseWriter, r *http.Request) {
	if n := g.InFlight(); n > 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": false, "in_flight": n,
			"error": "还有任务在跑，等它跑完再重启",
		})
		return
	}
	// 平台重启：Unix 保持 systemd-run 调度；Windows 经服务管理器 Stop → Start。
	out, err := restartService()
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error(), "out": string(out)})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "restart_in": "2s"})
}

// serveGroups 处理协作群聊接口：
//
//	GET  /groups/<root>                            群详情（成员 + 事件流）
//	POST /groups/<root>/messages {text}            群发言（默认→主；@→子智能体 send_message）
//	POST /groups/<root>/members/<member>/interrupt 请求停止某子智能体当前轮
func (g *Gateway) serveGroups(w http.ResponseWriter, r *http.Request) {
	if g.subagents == nil {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/groups")
	rest = strings.TrimPrefix(rest, "/")
	if rest == "" {
		http.NotFound(w, r)
		return
	}
	// /groups/<root>/members/<member>/interrupt
	if r.Method == http.MethodPost && strings.Contains(rest, "/members/") && strings.HasSuffix(rest, "/interrupt") {
		mid := strings.TrimPrefix(rest, "")
		i := strings.Index(mid, "/members/")
		root := mid[:i]
		tail := strings.TrimPrefix(mid[i+len("/members/"):], "")
		tail = strings.TrimSuffix(tail, "/interrupt")
		if unescaped, err := url.PathUnescape(tail); err == nil {
			tail = unescaped
		}
		if root == "" || tail == "" {
			http.Error(w, "bad group member", http.StatusBadRequest)
			return
		}
		res, err := g.subagents.GroupInterrupt(root, tail)
		g.writeGroupResult(w, res, err)
		return
	}
	i := strings.Index(rest, "/")
	if i < 0 {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		root := rest
		if unescaped, err := url.PathUnescape(root); err == nil {
			root = unescaped
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(g.subagents.GroupDetail(root))
		return
	}
	root, action := rest[:i], rest[i+1:]
	if unescaped, err := url.PathUnescape(root); err == nil {
		root = unescaped
	}
	if action != "messages" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.Text) == "" {
		g.writeGroupResult(w, nil, fmt.Errorf("消息不能为空，未发送"))
		return
	}
	res, err := g.subagents.GroupPost(root, body.Text)
	g.writeGroupResult(w, res, err)
}

// writeGroupResult 把群聊接口结果写成 JSON；error 用 400 + 中文提示。
func (g *Gateway) writeGroupResult(w http.ResponseWriter, res any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if res == nil {
		res = map[string]any{"ok": true}
	}
	_ = json.NewEncoder(w).Encode(res)
}

// PublishGroupEvent 广播一条协作群聊事件（SSE type=group）。
// 事件体约定带 group_id / member_id / member_label / kind（text/tool_call/
// tool_result/system/settle/status）。
func (g *Gateway) PublishGroupEvent(ev map[string]any) {
	if g.events == nil || ev == nil {
		return
	}
	cp := make(map[string]any, len(ev)+1)
	for k, v := range ev {
		cp[k] = v
	}
	cp["type"] = "group"
	msg, err := json.Marshal(cp)
	if err != nil {
		return
	}
	g.events.publish(msg)
}

// PublishEnvEvent 广播一条环境自检/自动补装进度事件（SSE type=env）。
func (g *Gateway) PublishEnvEvent(ev map[string]any) {
	if g.events == nil || ev == nil {
		return
	}
	cp := make(map[string]any, len(ev)+1)
	for k, v := range ev {
		cp[k] = v
	}
	cp["type"] = "env"
	msg, err := json.Marshal(cp)
	if err != nil {
		return
	}
	g.events.publish(msg)
}

// serveEnvDoctor 返回环境自检报告（GET /env/doctor）。
func (g *Gateway) serveEnvDoctor(w http.ResponseWriter, r *http.Request) {
	if g.env == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(g.env.Doctor())
}

// serveEnvRepair 触发缺失组件自动补装（POST /env/repair，后台执行）。
func (g *Gateway) serveEnvRepair(w http.ResponseWriter, r *http.Request) {
	if g.env == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := g.env.Repair(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "started": true})
}

// PublishToolboxEvent 广播一条工具配置箱进度事件（SSE type=toolbox）。
func (g *Gateway) PublishToolboxEvent(ev map[string]any) {
	if g.events == nil || ev == nil {
		return
	}
	cp := make(map[string]any, len(ev)+1)
	for k, v := range ev {
		cp[k] = v
	}
	cp["type"] = "toolbox"
	msg, err := json.Marshal(cp)
	if err != nil {
		return
	}
	g.events.publish(msg)
}

// serveToolboxCheck 返回 36 项推荐工具的检测报告（GET /toolbox/check）。
func (g *Gateway) serveToolboxCheck(w http.ResponseWriter, r *http.Request) {
	if g.toolbox == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(g.toolbox.Check())
}

// serveToolboxInstall 启动下载/部署任务（POST /toolbox/install）：
// body {"ids":["re-ghidra"],"all_missing":false,"all":false,"download_only":false}。
func (g *Gateway) serveToolboxInstall(w http.ResponseWriter, r *http.Request) {
	if g.toolbox == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	var body ToolboxInstallRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请求 JSON 无效"})
		return
	}
	if len(body.IDs) == 0 && !body.AllMissing && !body.All {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请选择要安装的工具，或使用一键补齐 / 一键安装全部"})
		return
	}
	if err := g.toolbox.Install(body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "started": true})
}

// PublishThinking 广播一条"思考"（模型思维链摘要）。
func (g *Gateway) PublishThinking(taskID, text string) {
	if g.events == nil || text == "" {
		return
	}
	msg, _ := json.Marshal(map[string]any{"type": "thinking", "task_id": taskID, "text": text})
	g.events.publish(msg)
}

// PublishStep 广播一条执行步骤事件（由 agent.OnStep 调用）。
func (g *Gateway) PublishStep(taskID string, iter int, toolID, command, status string, exitCode int, output string, durationMs int64) {
	if g.events == nil {
		return
	}
	msg, _ := json.Marshal(map[string]any{
		"type": "step", "task_id": taskID, "iter": iter, "tool_id": toolID, "command": command,
		"status": status, "exit_code": exitCode, "output": output, "duration_ms": durationMs,
	})
	g.events.publish(msg)
}

// publishEvent 广播一条 SSE 事件。
func (g *Gateway) publishEvent(kind, taskID, status string) {
	if g.events == nil {
		return
	}
	msg, _ := json.Marshal(map[string]string{"type": kind, "task_id": taskID, "status": status})
	g.events.publish(msg)
}

// serveEvents 是 SSE 推送：任务开始/结束事件。
func (g *Gateway) serveEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch := g.events.subscribe()
	defer g.events.unsubscribe(ch)
	_, _ = w.Write([]byte(": connected\n\n"))
	fl.Flush()
	// 15 秒心跳，防代理断开。
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			_, _ = w.Write([]byte("data: " + string(msg) + "\n\n"))
			fl.Flush()
		case <-tick.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			fl.Flush()
		}
	}
}

// serveSessionRead 处理 POST /sessions/<key>/read：标记会话已查看（未读绿点 → 白点）。
func (g *Gateway) serveSessionRead(w http.ResponseWriter, r *http.Request) {
	if g.sessions == nil {
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/sessions/")
	key = strings.TrimSuffix(key, "/read")
	key = strings.TrimSuffix(key, "/")
	if key == "" {
		http.NotFound(w, r)
		return
	}
	if unescaped, err := url.PathUnescape(key); err == nil {
		key = unescaped
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := g.sessions.MarkRead(key); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "read": key})
}

// serveSessionStop 处理 POST /sessions/<key>/stop：WebUI 的红色「停止」按钮。
// 取消该会话正在跑的任务（task ctx cancel）；没有在跑的任务也返回 200 + 空列表，
// 前端按 cancelled 是否非空自行决定提示文案。
func (g *Gateway) serveSessionStop(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.URL.Path, "/sessions/")
	key = strings.TrimSuffix(key, "/stop")
	key = strings.TrimSuffix(key, "/")
	if unescaped, err := url.PathUnescape(key); err == nil {
		key = unescaped
	}
	key = strings.TrimSpace(key)
	if key == "" {
		http.Error(w, "session key required", http.StatusBadRequest)
		return
	}
	ids := g.CancelSession(key)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "session": key, "cancelled": ids})
}

// serveSessionMutate 处理 PATCH（重命名）与 DELETE（删除）会话。
func (g *Gateway) serveSessionMutate(w http.ResponseWriter, r *http.Request) {
	if g.sessions == nil {
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, "/sessions/")
	if key == "" {
		http.NotFound(w, r)
		return
	}
	if unescaped, err := url.PathUnescape(key); err == nil {
		key = unescaped
	}
	if r.Method == http.MethodDelete {
		if err := g.sessions.Delete(key); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "deleted": key})
		return
	}
	var body struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if err := g.sessions.Rename(key, body.Title); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "key": key, "title": body.Title})
}
