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
	"strings"
	"sync"
	"syscall"
	"time"

	"007-super-agent/internal/ledger"
	"007-super-agent/internal/nativetools"
)

// InlineThreshold 是内联执行的上限：≤30 秒等结果，>30 秒转后台协程。
const InlineThreshold = 30 * time.Second

// killGrace 是 SIGTERM 到 SIGKILL 之间的等待：够子进程收尾，又不拖慢超时返回。
const killGrace = 200 * time.Millisecond

// runMode 是当前运行档位，写入账本供审计（由主程序 SetMode 注入）。
var runMode string

// SetMode 由主程序在启动时调用。
func SetMode(m string) { runMode = m }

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
}

// Executor 是直接执行层。
type Executor struct {
	Ledger *ledger.Ledger
	Env    []string // nil 时继承 os.Environ()；测试可注入缺 HOME 的环境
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

// checkEnv 校验 Login Shell 环境齐全：HOME、PATH 缺失就明确报错，
// 不许静默跑下去重演二号 27 次失败的事故。
func (e *Executor) checkEnv() error {
	env := e.Env
	if env == nil {
		env = os.Environ()
	}
	var missing []string
	for _, k := range []string{"HOME", "PATH"} {
		found := false
		for _, kv := range env {
			if strings.HasPrefix(kv, k+"=") && len(kv) > len(k)+1 {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: 缺 %s", ErrMissingEnv, strings.Join(missing, "、"))
	}
	return nil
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
		SessionID:  r.SessionID,
		TaskID:     r.TaskID,
		ToolID:     r.ToolID,
		Command:    r.Command,
		ExitCode:   r.ExitCode,
		StdoutTail: r.StdoutTail,
		ErrHead:    r.ErrHead,
		DurationMs: r.DurationMs,
		Status:     r.Status,
		Mode:       r.Mode,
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
func (e *Executor) Run(req RunRequest) (*Result, *Handle, error) {
	if err := e.checkEnv(); err != nil {
		return nil, nil, err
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
		r, err := e.runInline(req, cmdStr, timeout)
		if err != nil {
			return nil, nil, err
		}
		return r, nil, nil
	}
	h := e.runBackground(req, cmdStr, timeout)
	return nil, h, nil
}

// runInline 内联跑一条短命令，等结果。
func (e *Executor) runInline(req RunRequest, cmdStr string, timeout time.Duration) (*Result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return e.runCmd(ctx, req, cmdStr, timeout, cancel)
}

// runBackground 起一条长任务，立刻返回句柄。
func (e *Executor) runBackground(req RunRequest, cmdStr string, timeout time.Duration) *Handle {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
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
	if len(req.Argv) > 0 && strings.HasPrefix(req.Argv[0], "native:") {
		return e.runNative(ctx, req, cmdStr, timeout)
	}
	// 不用 CommandContext：它超时只杀直接子进程，孙进程（chrome/playwright、
	// frpc、编译器等）会被留成孤儿，端口和内存在超时后继续被占。这里自己
	// Start + Wait，超时就杀整个进程组（Setpgid 让子进程自成一组）。
	cmd := exec.Command(req.Argv[0], req.Argv[1:]...)
	if req.Dir != "" {
		cmd.Dir = req.Dir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if e.Env != nil {
		cmd.Env = e.Env
	} else {
		cmd.Env = os.Environ()
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if serr := cmd.Start(); serr != nil {
		r := &Result{
			TaskID: req.TaskID, SessionID: req.SessionID, ToolID: req.ToolID, Command: cmdStr,
			ExitCode: -1, Status: "failure", DurationMs: time.Since(start).Milliseconds(),
			ErrHead: truncateRunes(fmt.Sprintf("executor: 启动失败: %v", serr), 600),
		}
		if recErr := e.record(r); recErr != nil {
			r.LedgerErr = recErr.Error()
			log.Printf("executor task=%s tool=%s 记账失败: %v", req.TaskID, req.ToolID, recErr)
		}
		return r, nil
	}
	waited := make(chan error, 1)
	// WaitDelay：进程退出后若仍有子进程持有 stdout/stderr 管道（典型：命令里
	// 用 & 起了个服务），Wait 会一直等管道 EOF。Go 1.20+ 的这个字段让 Wait
	// 在 5s 后强制返回，避免整条任务被一个后台子进程挂死。
	cmd.WaitDelay = 5 * time.Second
	go func() { waited <- cmd.Wait() }()
	var runErr error
	select {
	case runErr = <-waited:
	case <-ctx.Done():
		killProcessGroup(cmd.Process.Pid)
		runErr = <-waited // 等它真退出，别留僵尸
	}
	dur := time.Since(start)
	r := &Result{
		TaskID: req.TaskID, SessionID: req.SessionID, ToolID: req.ToolID, Command: cmdStr,
		StdoutTail: lastLines(stdout.String(), 20),
		ErrHead:    truncateRunes(stderr.String(), 600),
		DurationMs: dur.Milliseconds(),
		StdoutFull: capFullOutput(stdout.String()),
		StderrFull: capFullOutput(stderr.String()),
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
	stdout, stderr, exitCode := nativetools.Dispatch(ctx, name, req.Argv[1:], req.Dir)
	dur := time.Since(start)
	r := &Result{
		TaskID: req.TaskID, SessionID: req.SessionID, ToolID: req.ToolID, Command: cmdStr,
		StdoutTail: lastLines(stdout, 20),
		ErrHead:    truncateRunes(stderr, 600),
		DurationMs: dur.Milliseconds(),
		StdoutFull: capFullOutput(stdout),
		StderrFull: capFullOutput(stderr),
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

// killProcessGroup 杀整个进程组（负 pgid）：先 SIGTERM 给一次体面退出的机会，
// 短暂等后再 SIGKILL。主进程已经退出时 kill 返回 ESRCH，属正常，忽略。
func killProcessGroup(pgid int) {
	if pgid <= 0 {
		return
	}
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	time.Sleep(killGrace)
	if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		log.Printf("executor: 杀进程组 %d 失败: %v", pgid, err)
	}
}
