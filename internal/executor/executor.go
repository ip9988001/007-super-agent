// Package executor 是 007 超级 Agent 的直接执行层：原生执行。
//
// 设计依据（《超级Agent-全新设计方案》v1.5，第 2、4、7 轮）：
//   - 无沙箱无限制：主 Agent 直接跑命令 / 读写文件 / 调工具，完整 Login Shell
//     环境继承（修掉二号 27 次失败的缺 HOME 事故：HOME、PATH 缺失就明确报错）。
//   - 短任务 ≤30 秒内联跑；长任务 >30 秒走后台协程（最长 1800 秒，超了杀掉），
//     30 秒派单即返回纪律：Run 超过 30 秒的任务立刻返回任务句柄，不等结果。
//   - 执行后只记账不拦截：每次执行的结果与费用进 ledger.db execution_ledger；
//     写账本失败不丢结果，只把失败记在 Result.LedgerErr 里并写日志（G4-9 号）。
//   - 长任务分片落盘：CheckpointStage / LastStage 记录与查询 Stage 进度，
//     重跑时从下一 Stage 接续；不做通用 shell 断点续跑。
//
// 不写任何密钥、Token。
package executor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"007-super-agent/internal/ledger"
	"007-super-agent/internal/nativetools"
	"007-super-agent/internal/procgroup"
	"007-super-agent/internal/sysenv"
	"007-super-agent/internal/toolenv"
	"007-super-agent/internal/winenv"
)

// InlineThreshold 是内联执行的上限：≤30 秒等结果，>30 秒转后台协程。
const InlineThreshold = 30 * time.Second

// runMode 是当前运行档位，写入账本供审计（由主程序 SetMode 注入）。
var runMode string

// SetMode 由主程序在启动时调用。
func SetMode(m string) { runMode = m }

// defaultWorkspaceDir 是主程序启动时注入的默认工作区（阶段 10）。非空时
// RunRequest.Dir 为空的命令与原生工具都在这里执行；为空保持旧行为（继承进程
// cwd）。只在启动时设置一次，测试可用 SetWorkspaceDir 注入。
var defaultWorkspaceDir string

// SetWorkspaceDir 由主程序在启动时调用，设置默认工作区目录（空=未启用）。
func SetWorkspaceDir(dir string) { defaultWorkspaceDir = strings.TrimSpace(dir) }

// effectiveDir 决定一次执行的实际工作目录：req.Dir 优先；为空时回落到
// Executor.WorkspaceDir（显式注入）→ 包级 defaultWorkspaceDir；都空则返回 ""
// （沿用旧行为：子进程继承守护进程 cwd，原生工具按自身 dir 逻辑解析）。
func (e *Executor) effectiveDir(dir string) string {
	if d := strings.TrimSpace(dir); d != "" {
		return d
	}
	if d := strings.TrimSpace(e.WorkspaceDir); d != "" {
		return d
	}
	return defaultWorkspaceDir
}

// MaxTimeout 是后台任务的最长存活时间：1800 秒，超了杀掉并记账。
// 字段化是为了测试能把它调小，不用真等 1800 秒。
var MaxTimeout = 1800 * time.Second

var (
	ErrMissingEnv     = errors.New("executor: Login Shell 环境缺失")
	ErrInvalidTimeout = errors.New("executor: 超时必须 > 0")
)

// Result 是一次执行的结果。
type Result struct {
	TaskID     string
	SessionID  string
	ToolID     string
	Command    string
	ExitCode   int
	StdoutTail string // 标准输出末尾 20 行
	ErrHead    string // 错误头 600 字（按字符截断）
	DurationMs int64
	Status     string // success / failure
	Mode       string // 运行档位（记账审计用）
	Killed     bool   // 是否被超时杀掉
	// LedgerErr 是记账失败时的错误文本（G4-9 号）：执行结果本身不受影响，
	// 只记不丢；为空表示记账成功或无需记账（Ledger 为 nil）。
	LedgerErr string
	// StdoutFull / StderrFull 是完整输出（第 21 步：多步骤计划的产物落盘用）。
	// 只读字段，不参与既有记账口径；单路硬封顶 1MB，超了截断并留标记。
	StdoutFull string
	StderrFull string
	// ParentTaskID 是子智能体任务的父任务号（空=主任务），写进 execution_ledger。
	ParentTaskID string
}

// Handle 是后台任务的句柄：Run 立刻返回它，不等结果。
type Handle struct {
	TaskID    string
	StartedAt time.Time
	done      chan struct{}
	result    *Result
	err       error
	cancel    context.CancelFunc
	mu        sync.Mutex
}

// Done 在任务结束时关闭。
func (h *Handle) Done() <-chan struct{} { return h.done }

// Wait 等后台任务结束并返回结果。
func (h *Handle) Wait() (*Result, error) {
	<-h.done
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.result, h.err
}

// Cancel 杀掉后台任务（测试与看护用）。
func (h *Handle) Cancel() { h.cancel() }

// RunRequest 是一次执行的请求。
type RunRequest struct {
	TaskID    string
	SessionID string
	ToolID    string
	Argv      []string // 要跑的命令与参数
	Dir       string   // 工作目录（空 = 继承守护进程 cwd；锻造 staging 测试用它，
	// 否则相对路径参数在守护进程 cwd 下找不到输入文件）
	Timeout time.Duration // ≤30s 内联，>30s 后台；>1800s 截到 1800s
	// ParentTaskID 是子智能体任务的父任务号（空=主任务），原样写进账本。
	ParentTaskID string
}

// Executor 是直接执行层。
type Executor struct {
	Ledger *ledger.Ledger
	Env    []string // nil 时继承 os.Environ()；测试可注入缺 HOME 的环境
	// WorkspaceDir（阶段 10）：req.Dir 为空时的默认工作目录；为空时回落到
	// 包级 SetWorkspaceDir 注入的值；都空则保持旧行为（继承进程 cwd）。
	WorkspaceDir string
	// ToolEnv（阶段 17）：便携运行时管理器；非 nil 时，外部命令缺 bash/python/node
	// 会先自动补装到 007 工具目录并重试，同时把 managed 工具目录注入子进程 PATH。
	ToolEnv *toolenv.Manager
	// OnEnvEvent 是自动补装进度旁路（main 接到网关 SSE）；可为 nil。
	OnEnvEvent func(taskID string, ev toolenv.Event)
}

// truncateRunes 按字符截断到 n 个字（第 6 轮坑 2：先转 []rune）。
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// lastLines 取文本末尾 n 行。先去掉结尾的空行，否则 "a\nb\n" 这类
// 带结尾换行的输出会被多算一行空行，丢掉真正的倒数第 n 行。
func lastLines(s string, n int) string {
	s = strings.TrimSuffix(s, "\n")
	lines := strings.Split(s, "\n")
	if len(lines) <= n {
		return s
	}
	return strings.Join(lines[len(lines)-n:], "\n")
}

// checkEnvSlice 校验运行环境齐全（大小写不敏感，平台语义正确）：
//   - PATH：必须存在且非空（调用前 childEnv 已做系统默认兜底）；
//   - 用户目录：Unix 用 HOME；Windows 接受 USERPROFILE 或 HOME。
//
// 阶段 17 修：旧实现用 "PATH=" 区分大小写匹配，Windows 服务进程里键名是 Path
// 导致所有工具启动前就被判缺 PATH（xlsx 任务 35 轮全部空转的根因）。
func checkEnvSlice(env []string, goos string) error {
	var missing []string
	if !sysenv.HasNonEmpty(env, "PATH") {
		missing = append(missing, "PATH")
	}
	if goos == "windows" {
		if !sysenv.HasNonEmpty(env, "USERPROFILE") && !sysenv.HasNonEmpty(env, "HOME") {
			missing = append(missing, "USERPROFILE")
		}
	} else if !sysenv.HasNonEmpty(env, "HOME") {
		missing = append(missing, "HOME")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: 缺 %s", ErrMissingEnv, strings.Join(missing, "、"))
	}
	return nil
}

// childEnv 构造实际传给子进程的环境：基础兜底（PATH 真缺失用默认值、
// Windows USERPROFILE 可由 HOME 兜底）+ 把 007 工具目录插到 PATH 最前。
func (e *Executor) childEnv() []string {
	base := e.Env
	if base == nil {
		base = os.Environ()
	}
	var dirs []string
	if e.ToolEnv != nil {
		dirs = e.ToolEnv.BinDirs()
	}
	return sysenv.PrepareRuntimeEnv(base, dirs, runtime.GOOS)
}

// checkEnv 对当前有效环境（已兜底 + 注入 managed 目录）做最终校验。
func (e *Executor) checkEnv() error {
	return checkEnvSlice(e.childEnv(), runtime.GOOS)
}

// record 写一行执行回执。失败返回错误，由调用方按 G4-9 号处理
// （记进 Result.LedgerErr，不丢结果）。
// G4-9 号第 4 条（可选，顺手做）：SQLite 忙/锁错误重试一次
// （等 100ms 再试一次），仍失败才返回错误。
func (e *Executor) record(r *Result) error {
	if r.Mode == "" {
		r.Mode = runMode
	}
	if e.Ledger == nil {
		return nil
	}
	rec := ledger.ExecutionRecord{
		SessionID:    r.SessionID,
		TaskID:       r.TaskID,
		ToolID:       r.ToolID,
		Command:      r.Command,
		ExitCode:     r.ExitCode,
		StdoutTail:   r.StdoutTail,
		ErrHead:      r.ErrHead,
		DurationMs:   r.DurationMs,
		Status:       r.Status,
		Mode:         r.Mode,
		ParentTaskID: r.ParentTaskID,
	}
	_, err := e.Ledger.RecordExecution(rec)
	if err != nil && isLedgerBusy(err) {
		time.Sleep(100 * time.Millisecond)
		_, err = e.Ledger.RecordExecution(rec)
	}
	return err
}

// isLedgerBusy 判断记账失败是否 SQLite 忙/锁（值得重试一次）。
func isLedgerBusy(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "locked") || strings.Contains(msg, "busy")
}

// CheckpointStage 记录长任务一个 Stage 的完成进度（Stage 边界落盘）。
// Stage 语义由调用方（工具）定义——执行层不知道任意 shell 命令的
// Stage 划分，不替工具发明。Ledger 为 nil 时直接返回 nil。
func (e *Executor) CheckpointStage(taskID, sessionID, toolID string, stageNo int, artifactPath string) error {
	if e.Ledger == nil {
		return nil
	}
	_, err := e.Ledger.RecordStage(ledger.StageRecord{
		SessionID: sessionID, TaskID: taskID, ToolID: toolID,
		StageNo: stageNo, ArtifactPath: artifactPath,
	})
	return err
}

// LastStage 查某任务某工具最后一个已完成 Stage（重跑时从下一 Stage 接续）。
// 无记录时 stageNo=0。Ledger 为 nil 时返回 0。
func (e *Executor) LastStage(taskID, toolID string) (stageNo int, artifactPath string, err error) {
	if e.Ledger == nil {
		return 0, "", nil
	}
	stageNo, artifactPath, _, err = e.Ledger.LastStage(taskID, toolID)
	return stageNo, artifactPath, err
}

// Run 执行一次命令：≤30 秒内联等结果，>30 秒立刻返回任务句柄。
// 环境自检已下移到 runCmd（原生工具不走 checkEnv）：即使外部 shell 环境异常，
// 进程内 read/ls/edit/find/grep 等原生工具仍然可用。
func (e *Executor) Run(req RunRequest) (*Result, *Handle, error) {
	return e.RunCtx(context.Background(), req)
}

// RunCtx 与 Run 相同，但把调用方 ctx 接进子进程：ctx 取消（WebUI「停止」）时
// 由 runCmd 的 ctx.Done 分支杀掉整个进程组，不留孤儿。
func (e *Executor) RunCtx(ctx context.Context, req RunRequest) (*Result, *Handle, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.Timeout <= 0 {
		return nil, nil, ErrInvalidTimeout
	}
	timeout := req.Timeout
	if timeout > MaxTimeout {
		timeout = MaxTimeout
	}
	if len(req.Argv) == 0 {
		return nil, nil, fmt.Errorf("executor: 命令为空")
	}
	cmdStr := strings.Join(req.Argv, " ")

	if timeout <= InlineThreshold {
		r, err := e.runInlineCtx(ctx, req, cmdStr, timeout)
		if err != nil {
			return nil, nil, err
		}
		return r, nil, nil
	}
	h := e.runBackgroundCtx(ctx, req, cmdStr, timeout)
	return nil, h, nil
}

// runInline 内联跑一条短命令，等结果。
func (e *Executor) runInline(req RunRequest, cmdStr string, timeout time.Duration) (*Result, error) {
	return e.runInlineCtx(context.Background(), req, cmdStr, timeout)
}

// runInlineCtx 同 runInline，带父 ctx（取消即杀组）。
func (e *Executor) runInlineCtx(parent context.Context, req RunRequest, cmdStr string, timeout time.Duration) (*Result, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	return e.runCmd(ctx, req, cmdStr, timeout, cancel)
}

// runBackground 起一条长任务，立刻返回句柄。
func (e *Executor) runBackground(req RunRequest, cmdStr string, timeout time.Duration) *Handle {
	return e.runBackgroundCtx(context.Background(), req, cmdStr, timeout)
}

// runBackgroundCtx 同 runBackground，带父 ctx（取消即杀组）。
func (e *Executor) runBackgroundCtx(parent context.Context, req RunRequest, cmdStr string, timeout time.Duration) *Handle {
	ctx, cancel := context.WithTimeout(parent, timeout)
	h := &Handle{TaskID: req.TaskID, StartedAt: time.Now(), done: make(chan struct{}), cancel: cancel}
	go func() {
		defer close(h.done)
		r, err := e.runCmd(ctx, req, cmdStr, timeout, cancel)
		h.mu.Lock()
		h.result, h.err = r, err
		h.mu.Unlock()
	}()
	return h
}

// MaxFullOutputBytes 是单路完整输出的硬封顶（第 21 步产物落盘用）：
// 工具一次吐几十 MB 不能全塞进 Result，超了截断并留标记。
const MaxFullOutputBytes = 1 << 20

// capFullOutput 把完整输出截到 1MB 以内（按字节截，超了加标记）。
func capFullOutput(s string) string {
	if len(s) <= MaxFullOutputBytes {
		return s
	}
	return s[:MaxFullOutputBytes] + "\n...[truncated, 输出超 1MB 已截断]"
}

// runCmd 真正跑命令：建进程组（超时杀整组）、抓输出、记账。
func (e *Executor) runCmd(ctx context.Context, req RunRequest, cmdStr string, timeout time.Duration, cancel context.CancelFunc) (*Result, error) {
	start := time.Now()
	// 原生工具：argv[0] 是 "native:<名>" 时直接调进程内的 Go 函数，不起子进程。
	// 必须在环境校验之前分发：原生工具不依赖 shell/PATH。
	if len(req.Argv) > 0 && strings.HasPrefix(req.Argv[0], "native:") {
		return e.runNative(ctx, req, cmdStr, timeout)
	}
	// 阶段 17：外部命令/脚本缺运行时（.sh→Git Bash、.py→Python、.js→Node）时，
	// 自动补装便携版到 007 工具目录，然后继续本次执行（等价于自动重试）。
	if e.ToolEnv != nil {
		if comp := toolenv.ComponentForArgv(req.Argv); comp != "" {
			var progress func(toolenv.Event)
			if e.OnEnvEvent != nil {
				progress = func(ev toolenv.Event) {
					ev.TaskID = req.TaskID
					e.OnEnvEvent(req.TaskID, ev)
				}
			}
			if _, _, aerr := e.ToolEnv.Ensure(ctx, comp, progress); aerr != nil {
				r := &Result{
					TaskID: req.TaskID, SessionID: req.SessionID, ToolID: req.ToolID,
					Command: cmdStr, ExitCode: -1, Status: "failure",
					DurationMs:   time.Since(start).Milliseconds(),
					ErrHead:      truncateRunes("环境缺失："+aerr.Error(), 600),
					ParentTaskID: req.ParentTaskID,
				}
				if recErr := e.record(r); recErr != nil {
					r.LedgerErr = recErr.Error()
					log.Printf("executor task=%s tool=%s 记账失败: %v", req.TaskID, req.ToolID, recErr)
				}
				return r, nil
			}
		}
	}
	// 平台入口分派（Windows）：.sh → Git Bash、.py → python、.js/.cjs → node、
	// Linux 绝对路径 → Windows 命令名（LookPath）；Unix 上恒等不变。
	// 对 llm.BuildArgv 已经改写过的 argv 幂等。
	argv := winenv.AdaptArgv(req.Argv)
	// 构造子进程环境并做最终校验（在外部进程启动前）。
	env := e.childEnv()
	if err := checkEnvSlice(env, runtime.GOOS); err != nil {
		return nil, err
	}
	// 不用 CommandContext：它超时只杀直接子进程，孙进程（chrome/playwright、
	// frpc、编译器等）会被留成孤儿，端口和内存在超时后继续被占。这里自己
	// Start + Wait，超时就杀整个进程组 / 作业对象（平台差异见 internal/procgroup）。
	cmd := exec.Command(argv[0], argv[1:]...)
	if dir := e.effectiveDir(req.Dir); dir != "" {
		cmd.Dir = dir
	}
	procgroup.SetAttr(cmd)
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	pg, serr := procgroup.Start(cmd)
	if serr != nil {
		r := &Result{
			TaskID: req.TaskID, SessionID: req.SessionID, ToolID: req.ToolID, Command: cmdStr,
			ExitCode: -1, Status: "failure", DurationMs: time.Since(start).Milliseconds(),
			ErrHead:      truncateRunes(fmt.Sprintf("executor: 启动失败: %v", serr), 600),
			ParentTaskID: req.ParentTaskID,
		}
		if recErr := e.record(r); recErr != nil {
			r.LedgerErr = recErr.Error()
			log.Printf("executor task=%s tool=%s 记账失败: %v", req.TaskID, req.ToolID, recErr)
		}
		return r, nil
	}
	defer pg.Close()
	waited := make(chan error, 1)
	// WaitDelay：进程退出后若仍有子进程持有 stdout/stderr 管道（典型：命令里
	// 用 & 起了个服务），Wait 会一直等管道 EOF。Go 1.20+ 的这个字段让 Wait
	// 在 5s 后强制返回，避免整条任务被一个后台子进程挂死。
	cmd.WaitDelay = 5 * time.Second
	go func() { waited <- pg.Wait() }()
	var runErr error
	select {
	case runErr = <-waited:
	case <-ctx.Done():
		pg.Kill()
		runErr = <-waited // 等它真退出，别留僵尸
	}
	dur := time.Since(start)
	r := &Result{
		TaskID: req.TaskID, SessionID: req.SessionID, ToolID: req.ToolID, Command: cmdStr,
		StdoutTail:   lastLines(stdout.String(), 20),
		ErrHead:      truncateRunes(stderr.String(), 600),
		DurationMs:   dur.Milliseconds(),
		StdoutFull:   capFullOutput(stdout.String()),
		StderrFull:   capFullOutput(stderr.String()),
		ParentTaskID: req.ParentTaskID,
	}
	if runErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			r.Killed = true
			r.ExitCode = -1
			r.Status = "failure"
			r.ErrHead = truncateRunes(fmt.Sprintf("executor: 超时 %s 已杀掉", timeout), 600)
		} else if ee, ok := runErr.(*exec.ExitError); ok {
			r.ExitCode = ee.ExitCode()
			r.Status = "failure"
		} else {
			r.ExitCode = -1
			r.Status = "failure"
			r.ErrHead = truncateRunes(fmt.Sprintf("executor: 启动失败: %v", runErr), 600)
		}
	} else {
		r.ExitCode = 0
		r.Status = "success"
	}
	// G4-9 号：记账失败不丢结果——命令已跑完，只把失败记在 LedgerErr 里
	// 并写一行日志（journal 可 grep“记账失败”），执行状态
	// （Status/ExitCode）原样返回，调用方按成功处理。
	if recErr := e.record(r); recErr != nil {
		r.LedgerErr = recErr.Error()
		log.Printf("executor task=%s tool=%s 记账失败: %v", req.TaskID, req.ToolID, recErr)
	}
	return r, nil
}

// runNative 在进程内跑原生工具（argv[0] 为 "native:<名>"），结果口径与
// runCmd 一致：末 20 行、错头 600 字、完整输出封顶 1MB、记账。
func (e *Executor) runNative(ctx context.Context, req RunRequest, cmdStr string, timeout time.Duration) (*Result, error) {
	start := time.Now()
	name := strings.TrimPrefix(req.Argv[0], "native:")
	stdout, stderr, exitCode := nativetools.Dispatch(ctx, name, req.Argv[1:], e.effectiveDir(req.Dir))
	dur := time.Since(start)
	r := &Result{
		TaskID: req.TaskID, SessionID: req.SessionID, ToolID: req.ToolID, Command: cmdStr,
		StdoutTail:   lastLines(stdout, 20),
		ErrHead:      truncateRunes(stderr, 600),
		DurationMs:   dur.Milliseconds(),
		StdoutFull:   capFullOutput(stdout),
		StderrFull:   capFullOutput(stderr),
		ParentTaskID: req.ParentTaskID,
	}
	if exitCode == 0 {
		r.ExitCode = 0
		r.Status = "success"
	} else {
		r.ExitCode = exitCode
		r.Status = "failure"
	}
	// G4-9 号：与 runCmd 同口径，记账失败不丢结果（见上）。
	if recErr := e.record(r); recErr != nil {
		r.LedgerErr = recErr.Error()
		log.Printf("executor task=%s tool=%s 记账失败: %v", req.TaskID, req.ToolID, recErr)
	}
	return r, nil
}
