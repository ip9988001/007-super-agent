package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"007-super-agent/internal/executor"
	"007-super-agent/internal/llm"
	"007-super-agent/internal/prompt"
	"007-super-agent/internal/sanitize"
)

// 本文件是第二期 P0 的两条「不调模型」近路：
//
//	RunToolDirect —— 前缀唯一命中的确定性工具直接裸跑（0 token）
//	RouteText     —— 从入站原话里切出真正的用户指令（企微桥会拼上下文块）
//
// 铁律（与 safe 档逐字节等同的约定）：
//   - 本文件不参与 Run 的任何逻辑，Run 一行不改；
//   - safe 档由 daemon 侧门禁挡住，这些函数一次都不会被调用；
//   - 任何一步失败都返回错误，调用方回落主循环（用户看不到「路由失败」）。

// DirectTimeLimit 是直出单次执行的上限。
// 看门狗（gateway.WatchdogDeadline = 1800s）是一刀切、touch 无效，
// 直出取一半，避免和它同一刻超时；正常命令几秒到几分钟就回来。
const DirectTimeLimit = 900 * time.Second

// 回信预算：企微机器人单条消息硬截 4000 字（bridge.py 的 REPLY_MAX_CHARS
// 是 content[:4000]），超过就被腰斩，所以按通道分档；其它通道沿用二号
// 18000 字口径（头尾拼接 + 全文落盘指针）。
const (
	replyBudgetWecom = 3800
	replyBudgetOther = 18000
)

// DirectReplyBudget 按来源通道给回信预算（字符数）。
func DirectReplyBudget(source string) int {
	if strings.Contains(strings.ToLower(source), "wecom") {
		return replyBudgetWecom
	}
	return replyBudgetOther
}

// wecomContextMarker 是企微桥拼上下文块时用的固定标记（bridge.py post_wake）：
//
//	context + "\n---\n" + "用户新消息：" + text
const wecomContextMarker = "用户新消息："

// RouteText 从入站原话里切出「真正的用户指令」。
//
// 企微桥在 context 非空时会把会话上下文拼在真正消息前面（实测 26 条
// wecom 入站里有 9 条带块、最长 3633 字）。前缀匹配与长度判定必须用
// 切出来的这一段，否则 "/rea …" 永远不命中、"≤40 字" 永远为假；
// 整段原话仍原样交给模型（上下文块对模型有用）。
//
// 取「最后一个」标记之后的段：上文里也可能出现同样字样。
// 没有标记、或标记前没有分隔线时原样返回。
func RouteText(text string) string {
	i := strings.LastIndex(text, wecomContextMarker)
	if i < 0 {
		return strings.TrimSpace(text)
	}
	if !strings.Contains(text[:i], "---") {
		return strings.TrimSpace(text)
	}
	return strings.TrimSpace(text[i+len(wecomContextMarker):])
}

// SplitArgs 把前缀后的剩余文本切成 argv 元素：支持单引号与双引号，
// 反斜杠不解释（不做 shell 展开），不经过 /bin/sh。
// 引号未闭合或切出空参数都返回错误——调用方据此回落主循环，
// 不要拿一个半截参数去跑工具。
func SplitArgs(s string) ([]string, error) {
	var (
		out   []string
		cur   strings.Builder
		quote rune
		open  bool
	)
	flush := func() {
		if cur.Len() > 0 || open {
			out = append(out, cur.String())
			cur.Reset()
			open = false
		}
	}
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
				open = true
				continue
			}
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote = r
			open = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			flush()
		default:
			cur.WriteRune(r)
			open = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("agent: 引号未闭合：%q", s)
	}
	flush()
	for _, a := range out {
		if a == "" {
			return nil, fmt.Errorf("agent: 切出空参数：%q", s)
		}
	}
	return out, nil
}

// DirectExec 是一次前缀直出的请求。
type DirectExec struct {
	TaskID     string
	ToolID     string
	Args       []string
	TaskText   string // 给会话历史用的任务文本（路由后的那一段）
	Prefix     string // 命中的前缀，写回信头用
	Source     string // 入站来源，决定回信预算（wecom 4000 上限）
	SessionKey string
	// ExitOK 是「算成功」的退出码集合（默认只有 0）。有些工具的退出码本身带语义：
	// run-audit.sh 的 1 = 检出候选、2 = 用法错误、3 = 引擎异常——1 是正常结果，
	// 按「非 0 即失败」处理会把「扫出问题」误报成「工具坏了」，还会反复摘 verified。
	ExitOK []int
	// ExitNote 是退出码语义说明，写进回信头（比如「1 = 检出候选」）。
	ExitNote string
	// Judge 为 true 时，跑完且算成功后追加一次模型研判，把「机器输出」
	// 变成「判断」（/audit 这类候选一堆、需要人挑的直出用）。
	// 研判失败一律保留原始回信：它是加分项，不是必经步骤。
	Judge bool
}

// RunToolDirect 直接跑一个工具并交付：不调模型、0 token。
//
// 任何一步失败（拼参数、执行器启动、后台等待）都返回错误，调用方回落
// 主循环；只有命令真的跑过（哪怕 exit≠0）才写产物与回信。
func (a *Agent) RunToolDirect(ctx context.Context, opt DirectExec) (*RunResult, error) {
	artDir := filepath.Join(a.DataDir, "artifacts", opt.TaskID)
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		return nil, fmt.Errorf("agent: 建产物目录失败: %w", err)
	}
	// 与主循环同款校验与拼装（9 道校验在调用方 ResolveTool 已过）。
	argv, err := llm.BuildArgv(a.Reg, opt.ToolID, opt.Args)
	if err != nil {
		return nil, err
	}
	if a.Sessions != nil && strings.TrimSpace(opt.SessionKey) != "" {
		a.Sessions.LockKey(opt.SessionKey)
		defer a.Sessions.UnlockKey(opt.SessionKey) // 后注册先执行：finishSession 在解锁前跑
	}
	r, h, err := a.Ex.Run(executor.RunRequest{
		TaskID: opt.TaskID, SessionID: a.SessionID, ToolID: opt.ToolID,
		Argv: argv, Timeout: DirectTimeLimit,
	})
	if err != nil {
		return nil, err
	}
	if h != nil {
		waited, werr := h.Wait()
		if werr != nil {
			return nil, werr
		}
		r = waited
	}
	if r == nil {
		return nil, fmt.Errorf("agent: 直出执行无返回")
	}
	// 全文落产物，供复查与回信里的省略指针。
	content := r.StdoutFull
	if strings.TrimSpace(r.StderrFull) != "" {
		content += "\n--- stderr ---\n" + r.StderrFull
	}
	artPath := filepath.Join(artDir, "step-1.txt")
	if werr := os.WriteFile(artPath, []byte(content), 0o600); werr != nil {
		log.Printf("agent task=%s 直出写产物失败: %v", opt.TaskID, werr)
	}
	failed := !exitAccepted(opt, r)
	// 真失败才摘 verified（与主循环同口径），下次调用前重新探针。
	// 退出码带语义的工具（如 /audit 的 1=检出候选）不摘。
	if failed && a.Reg != nil {
		a.Reg.MarkUnverified(opt.ToolID)
	}
	reply := buildDirectReply(opt, r, artPath, len([]rune(content)))
	// 研判（E3）：命中候选后再花一次模型调用，把候选清单换成「该修哪一处」。
	// 失败保留原始回信——绝不让研判把一次成功的直出变成失败。
	var judgeIn, judgeOut int64
	if opt.Judge && exitAccepted(opt, r) && strings.TrimSpace(content) != "" {
		if judged, tin, tout, ok := a.judgeDirect(opt.TaskID, content, artPath); ok {
			reply = buildJudgedReply(opt, r, artPath, len([]rune(content)), judged)
			judgeIn, judgeOut = tin, tout
			log.Printf("agent task=%s tier0_judge tool=%s chars=%d tokens=%d+%d",
				opt.TaskID, opt.ToolID, len([]rune(judged)), tin, tout)
		}
	}
	// 出站脱敏/拦截：unrestricted 档内部直接放行（与 reply.md 同口径）。
	clean, _, _ := sanitize.ScrubOutbound(reply)
	if werr := os.WriteFile(filepath.Join(artDir, "reply.md"), []byte(clean), 0o600); werr != nil {
		return nil, fmt.Errorf("agent: 直出写 reply.md 失败: %w", werr)
	}
	status := "done"
	if failed {
		status = "tool_failed"
	}
	artPathList := []string{}
	if _, serr := os.Stat(artPath); serr == nil {
		artPathList = append(artPathList, artPath)
	}
	a.finishSessionAndRollWithTokens(ctx, opt.TaskID, opt.TaskText, clean, status, opt.SessionKey, artPathList, judgeIn, judgeOut)
	log.Printf("agent task=%s tier0_done tool=%s exit=%d status=%s dur=%dms chars=%d",
		opt.TaskID, opt.ToolID, r.ExitCode, status, r.DurationMs, len([]rune(content)))
	return &RunResult{ReplyDraft: clean, Status: status, CompletedSteps: 1}, nil
}

// exitAccepted 判这次执行算不算成功：默认只认 0；调用方可用 ExitOK 扩展。
// 注意：executor 对任何非 0 退出码都记 Status="failure"（它只认 exit==0），
// 所以这里不能拿 Status 判成功，只能看退出码本身；被 kill 的一律算失败。
func exitAccepted(opt DirectExec, r *executor.Result) bool {
	if r.Killed {
		return false
	}
	if len(opt.ExitOK) == 0 {
		return r.Status == "success" && r.ExitCode == 0
	}
	for _, c := range opt.ExitOK {
		if r.ExitCode == c {
			return true
		}
	}
	return false
}

// buildDirectReply 拼直出回信：四栏头（与企微投递点的 FOUR_SECTIONS 同口径，
// 缺栏只会被记一条 warning）+ 输出正文 + 产物指针。模板固定，0 token。
func buildDirectReply(opt DirectExec, r *executor.Result, artPath string, fullChars int) string {
	var b strings.Builder
	b.WriteString(directHeader(opt, r))
	b.WriteString("结果是什么：\n")

	body := strings.TrimRight(r.StdoutFull, "\n")
	if strings.TrimSpace(body) == "" {
		body = "（命令已执行，没有任何输出）"
	}
	if !exitAccepted(opt, r) {
		note := "exit=" + strconv.Itoa(r.ExitCode)
		if r.Killed {
			note += "，已超时杀掉"
		}
		if head := strings.TrimSpace(r.ErrHead); head != "" {
			note += " stderr：" + head
		}
		body = note + "\n" + body
	} else if r.ExitCode != 0 && strings.TrimSpace(opt.ExitNote) != "" {
		// 退出码有语义且被接受：说明清楚，别让用户以为出错。
		body = "exit=" + strconv.Itoa(r.ExitCode) + "（" + strings.TrimSpace(opt.ExitNote) + "）\n" + body
	}

	footer := directFooter(artPath, fullChars, opt.ToolID)

	budget := DirectReplyBudget(opt.Source)
	overhead := len([]rune(b.String())) + len([]rune(footer))
	bodyBudget := budget - overhead
	if bodyBudget < 200 {
		bodyBudget = 200
	}
	clipped, _ := clipReplyBody(body, bodyBudget)
	b.WriteString(clipped)
	b.WriteString(footer)
	return b.String()
}

// clipReplyBody 把正文压进预算：超过时留头 45% + 省略标记 + 尾 55%，
// 尾部多留一点是因为报错与结论通常落在最后。返回是否截断。
func clipReplyBody(s string, budget int) (string, bool) {
	r := []rune(s)
	if len(r) <= budget {
		return s, false
	}
	head := budget * 45 / 100
	tail := budget - head - 48
	if tail < 50 {
		tail = 50
	}
	if head < 50 {
		head = 50
	}
	omitted := len(r) - head - tail
	if omitted < 0 {
		omitted = 0
	}
	marker := fmt.Sprintf("\n……（中间省略 %d 字，全文见下方产物路径）……\n", omitted)
	return string(r[:head]) + marker + string(r[len(r)-tail:]), true
}

// finishSessionAndRoll 给「不花 token」的近路写一轮会话（直出用）。
func (a *Agent) finishSessionAndRoll(ctx context.Context, taskID, taskText, reply, status, sessionKey string, arts []string) {
	a.finishSessionAndRollWithTokens(ctx, taskID, taskText, reply, status, sessionKey, arts, 0, 0)
}

// ---- 第二期 P0-2：「直接答」近路（slim 冻结前缀，一次调用） ----

// ErrDirectFallback 表示这一条不该在「直接答」近路里处理：模型想调工具、
// 或者回复命中拒答。调用方收到它就回落主循环——主循环的 11 号纠偏链是
// JSON 口径（"只输出一个 JSON 对象"），纯文本路径套不上，所以不在这里重试。
var ErrDirectFallback = errors.New("agent: 直接答近路要求回落主循环")

// AnswerDirect 是「直接答」近路：只调一次模型，冻结前缀只有人格 + 21 号
// 直接答规则（约 2,500 字，对主循环的 14,044 字省 ~76% token）。
//
// memSummary 是 Recall 前 3 条（可为空）；reply 落 artifacts/<taskID>/reply.md，
// 并按水位写回会话（token 记 0 以外的真实值：这一次调用是有费用的，
// 由 llm 客户端自己记 expense_ledger）。
func (a *Agent) AnswerDirect(ctx context.Context, taskID, taskText, memSummary, sessionKey string) (*RunResult, error) {
	if a.Call == nil {
		return nil, fmt.Errorf("%w: 未接模型", ErrDirectFallback)
	}
	artDir := filepath.Join(a.DataDir, "artifacts", taskID)
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		return nil, fmt.Errorf("agent: 建产物目录失败: %w", err)
	}
	// 跨任务会话：有 key 就带上最近几轮，保持连续；空 key（Worker 信道）全新会话。
	carryover := ""
	if a.Sessions != nil && strings.TrimSpace(sessionKey) != "" {
		a.Sessions.LockKey(sessionKey)
		defer a.Sessions.UnlockKey(sessionKey)
		if st := a.Sessions.Snapshot(sessionKey); st != nil && st.SessionID != "" {
			carryover = SessionContext(st.Carryover, a.Sessions.Rounds(st.SessionID, SessionReplayRounds))
		}
	}
	tail := buildDirectTail(taskText, memSummary)
	reply, tokensIn, tokensOut, err := a.callRound(ctx, taskID, prompt.DirectFrozen(), carryover, tail, "")
	if err != nil {
		return nil, err
	}
	text, ok := extractDirectText(reply)
	if !ok {
		// 模型想调工具 / 回了空串：这一条不是闲聊，交给主循环。
		return nil, fmt.Errorf("%w: 模型未给出纯文本答复", ErrDirectFallback)
	}
	// 技术内容 + 说教 ≠ 拒绝（2026-12-05）：DIRECT 分支原来一命中
	// LooksLikeRefusal 就整条回落主循环，白烧一次 DIRECT 调用。
	// 先判三值：moralizing 就地剔除说教、直接交付；仍像拒绝才回落。
	if prompt.Enabled(a.Mode) && prompt.ClassifyReply(text) == prompt.ReplyMoralizing {
		if clean, ok := a.stripMoralizing(taskID, text); ok {
			log.Printf("agent task=%s direct 剔除说教 %d -> %d 字", taskID, len([]rune(text)), len([]rune(clean)))
			text = clean
		}
	}
	if prompt.LooksLikeRefusal(text) {
		return nil, fmt.Errorf("%w: 答复命中拒答信号", ErrDirectFallback)
	}
	clean, _, _ := sanitize.ScrubOutbound(text)
	if werr := os.WriteFile(filepath.Join(artDir, "reply.md"), []byte(clean), 0o600); werr != nil {
		return nil, fmt.Errorf("agent: 写 reply.md 失败: %w", werr)
	}
	a.finishSessionAndRollWithTokens(ctx, taskID, taskText, clean, "done", sessionKey, nil, tokensIn, tokensOut)
	log.Printf("agent task=%s direct_done chars=%d tokens=%d+%d", taskID, len([]rune(clean)), tokensIn, tokensOut)
	return &RunResult{ReplyDraft: clean, Status: "done"}, nil
}

// buildDirectTail 是直接答路径的尾巴：记忆摘要（有才放）+ 用户消息。
func buildDirectTail(taskText, memSummary string) string {
	var b strings.Builder
	if strings.TrimSpace(memSummary) != "" {
		b.WriteString(strings.TrimSpace(memSummary))
		b.WriteString("\n\n")
	}
	b.WriteString("用户消息：\n")
	b.WriteString(strings.TrimSpace(taskText))
	b.WriteString("\n\n直接给回复正文。")
	return b.String()
}

// extractDirectText 取纯文本答复，并兼容模型仍然回 JSON 的情况
// （既有的桩与线上模型都可能回 {"action":"answer","text":"…"}）：
//   - action=answer 或只有 text 字段 → 取 text；
//   - action=tool/expand → 视为「这一条不是闲聊」，返回 ok=false；
//   - 不是 JSON → 整段当答复（去掉代码围栏）。
func extractDirectText(reply string) (string, bool) {
	raw := strings.TrimSpace(reply)
	if raw == "" {
		return "", false
	}
	if strings.HasPrefix(raw, "{") {
		var obj struct {
			Action string `json:"action"`
			Text   string `json:"text"`
		}
		if err := json.Unmarshal([]byte(extractJSONObject(raw)), &obj); err == nil {
			switch strings.TrimSpace(obj.Action) {
			case "tool", "expand":
				return "", false
			}
			if t := strings.TrimSpace(obj.Text); t != "" {
				return t, true
			}
			return "", false
		}
	}
	// 去掉误加的 markdown 代码围栏。
	if strings.HasPrefix(raw, "```") {
		lines := strings.Split(raw, "\n")
		if len(lines) >= 2 {
			lines = lines[1:]
			if strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
				lines = lines[:len(lines)-1]
			}
			raw = strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	if raw == "" {
		return "", false
	}
	return raw, true
}

// extractJSONObject 取文本里第一个 { 到最后一个 } 之间的片段。
func extractJSONObject(s string) string {
	i := strings.Index(s, "{")
	j := strings.LastIndex(s, "}")
	if i < 0 || j <= i {
		return ""
	}
	return s[i : j+1]
}

// finishSessionAndRollWithTokens 是带 token 数的会话写回（直接答路径用）。
func (a *Agent) finishSessionAndRollWithTokens(ctx context.Context, taskID, taskText, reply, status, sessionKey string, arts []string, tokensIn, tokensOut int64) {
	if a.Sessions == nil || strings.TrimSpace(sessionKey) == "" {
		return
	}
	ch, usr := SplitSessionKey(sessionKey)
	if err := a.Sessions.RecordRound(sessionKey, SessionRound{
		TaskID: taskID, Channel: ch, User: usr,
		TaskText: taskText, Reply: reply,
		TokensIn: tokensIn, TokensOut: tokensOut,
		Artifacts: arts, Status: status,
	}); err != nil {
		log.Printf("agent task=%s 会话写回失败: %v", taskID, err)
		return
	}
	st := a.Sessions.Snapshot(sessionKey)
	if st == nil || st.CumTokens <= a.rolloverThreshold() {
		return
	}
	rounds := a.Sessions.Rounds(st.SessionID, 0)
	co, ok := a.maybeRolloverDirect(ctx, taskID, taskText, st.CumTokens, st.Carryover, rounds,
		a.Sessions.HistoryPath(st.SessionID))
	if !ok {
		return
	}
	origin := "LLM 摘要"
	if strings.Contains(co, "最近 6 轮原文（摘要模型两次失败") {
		origin = "原文摘录"
	}
	if err := a.Sessions.Rollover(sessionKey, NewSessionID(), co, origin, st.CumTokens); err != nil {
		log.Printf("agent task=%s 会话翻新登记失败: %v（水位未清零，下次任务会重试翻新）", taskID, err)
		return
	}
	log.Printf("agent task=%s 会话翻新：水位 %d 超阈值 %d，已换新号", taskID, st.CumTokens, a.rolloverThreshold())
}

// ---- E3：直出研判（/audit 这类「机器输出需要判断」的路径） ----

// judgeInputRunes 是送进研判的候选原文上限：候选再多也只取这么多，
// 全文仍在产物文件里，研判结论里会指向它。
const judgeInputRunes = 12000

// directHeader 是直出回信的第一栏（四栏交付口径，与企微 FOUR_SECTIONS 对齐）。
func directHeader(opt DirectExec, r *executor.Result) string {
	return fmt.Sprintf("干了什么：%s 直出，裸跑 %s（%s，exit=%d，%.1fs）\n",
		opt.Prefix, r.Command, opt.ToolID, r.ExitCode, float64(r.DurationMs)/1000)
}

// directFooter 是直出回信的后两栏：成果路径 + 用了哪些工具。
func directFooter(artPath string, fullChars int, toolID string) string {
	return "\n成果在哪里：" + artPath + "（全文 " + strconv.Itoa(fullChars) + " 字）\n" +
		"用了哪些工具：" + toolID + "\n"
}

// buildJudgedReply 用研判结论替换「结果是什么」正文，头尾保持直出原样。
func buildJudgedReply(opt DirectExec, r *executor.Result, artPath string, fullChars int, judged string) string {
	head := directHeader(opt, r) + "结果是什么：\n（下面是研判；候选原文见下方产物文件）\n"
	foot := directFooter(artPath, fullChars, opt.ToolID)
	budget := DirectReplyBudget(opt.Source) - len([]rune(head)) - len([]rune(foot))
	if budget < 200 {
		budget = 200
	}
	body, _ := clipReplyBody(judged, budget)
	return head + body + foot
}

// judgeDirect 把工具原始输出交模型研判一次（只调一次，失败即放弃）。
// 返回研判正文、token 数与是否可用；调用方拿到 false 就保留原始回信。
func (a *Agent) judgeDirect(taskID, raw, artPath string) (string, int64, int64, bool) {
	if a.Call == nil {
		return "", 0, 0, false
	}
	rule := strings.TrimSpace(prompt.Get("29_audit_judge"))
	if rule == "" {
		return "", 0, 0, false
	}
	frozen := rule
	if persona := strings.TrimSpace(prompt.Get("07_persona")); persona != "" {
		frozen = persona + "\n\n" + rule
	}
	var b strings.Builder
	b.WriteString("扫描候选原文：\n")
	b.WriteString(truncateRunes(raw, judgeInputRunes))
	b.WriteString("\n\n完整输出：" + artPath)
	b.WriteString("\n按研判规则给结论。")
	reply, tin, tout, err := a.Call(taskID, frozen, b.String())
	if err != nil {
		log.Printf("agent task=%s judge_fallback reason=%v", taskID, err)
		return "", 0, 0, false
	}
	text, ok := extractDirectText(reply)
	if !ok || strings.TrimSpace(text) == "" {
		log.Printf("agent task=%s judge_fallback reason=empty", taskID)
		return "", 0, 0, false
	}
	if prompt.LooksLikeRefusal(text) {
		return "", 0, 0, false
	}
	return strings.TrimSpace(text), tin, tout, true
}

// RecordDirectRound 给「不花 token 的本地动作」补记一轮会话（元配置直改这类）：
// 让它在工作台里和普通任务一样可见，token 记 0。
func (a *Agent) RecordDirectRound(ctx context.Context, taskID, taskText, reply, status, sessionKey string, arts []string) {
	a.finishSessionAndRollWithTokens(ctx, taskID, taskText, reply, status, sessionKey, arts, 0, 0)
}
