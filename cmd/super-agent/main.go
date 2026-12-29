// Command super-agent 是 007 超级 Agent 的主程序：按顺序接线
// config → ledger → registry → memory → executor → watchdog → gateway。
// 启动失败（配置读不到、总账读不到、建库失败）明确报错退出，不带病跑。
//
// --shadow（或 SHADOW_MODE=true）为影子模式：网关收信、直接进主循环，
// 执行只记“影子会跑什么”进 execution_ledger（状态 shadow），不真跑命令。
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"007-super-agent/internal/account"
	"007-super-agent/internal/agent"
	"007-super-agent/internal/backup"
	"007-super-agent/internal/config"
	"007-super-agent/internal/executor"
	"007-super-agent/internal/forge"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/llm"
	"007-super-agent/internal/memory"
	"007-super-agent/internal/nativetools"
	"007-super-agent/internal/prompt"
	"007-super-agent/internal/registry"
	"007-super-agent/internal/registrysync"
	"007-super-agent/internal/retrieval"
	"007-super-agent/internal/sanitize"
	"007-super-agent/internal/selfevolve"
	"007-super-agent/internal/subagent"
	"007-super-agent/internal/sysenv"
	"007-super-agent/internal/toolbox"
	"007-super-agent/internal/toolenv"
	"007-super-agent/internal/triage"
	"007-super-agent/internal/watchdog"
)

const Version = "v0.1.0"

// daemon 是接线后的整机：网关的 handler 就是它的方法。
type daemon struct {
	cfg          *config.Config
	settings     *settingsView // 元配置直改用（与设置面板同一套校验/备份/回滚）
	led          *ledger.Ledger
	reg          *registry.Registry
	mem          *memory.Store
	ex           *executor.Executor
	wd           *watchdog.Watchdog
	llm          *llm.Client
	rewrite      string
	rewriteModel bool
	// 第二期 P0 的两条近路开关（都在 MODE=unrestricted 下才可能生效）：
	// mode 是当前档位，tier0 是前缀直出、direct 是「直接答」近路。
	// 零值（测试里的 daemon）表示两条近路全关——既有单测因此一行都不用改。
	mode       string
	tier0      bool
	tier0Audit bool
	direct     bool
	route      bool
	plan       bool                 // 方案讨论近路（PLAN_TALK=off 可关）
	ag         *agent.Agent         // 主循环（对齐二号 Step 1+Step 4）；nil 表示未接线（无模型调用）
	modelCall  triage.ModelCallFunc // 保留：分诊已从守护进程路径拆走，生产不再调 Triage；本字段仅测试桩用（main_direct_test.go）
	session    string
	shadow     bool
	sub        *subRuntime // 子智能体运行时接线（阶段 13）；nil=未接线
}

func newSessionID() string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("sa-%s-%s", time.Now().UTC().Format("20060102T150405Z"), hex.EncodeToString(b[:]))
}

// handle 是网关 worker 串行调的唯一入口：所有消息直接进主循环，影子记账或真执行。
// 处理完由框架写一行 L1 日志（task_id、route、tool_id、结果状态、耗时），
// 不经模型选择——模型漏记也不丢。L1 写失败只记日志，不阻塞回执。
func (d *daemon) handle(env gateway.Envelope) string {
	start := time.Now()
	if d.sub != nil {
		d.sub.beginTask(env)
		defer d.sub.endTask(env.TaskID)
	}
	route, toolID, status := d.handleInner(env)
	line := fmt.Sprintf("task %s route=%s tool=%s status=%s duration_ms=%d",
		env.TaskID, route, toolID, status, time.Since(start).Milliseconds())
	if err := d.mem.AppendL1(line); err != nil {
		log.Printf("memory l1 task=%s: %v", env.TaskID, err)
	}
	// G1-1 号：把 L1 状态串返回给网关，finish 按它标 inbox 行（agent_error → FAILED）。
	return status
}

// handleInner 做真正的执行：空文本直接回 empty_text，其余全部直接进主循环，
// 分诊已拆（第三步），不再走分诊；返回（route、tool_id、结果状态）供 handle 记 L1。
// DIRECT 的“直接回答，不用调工具、不写报告。”前缀已去掉：拆分诊后分不清
// 哪条是闲聊、哪条要动手，前缀会把该调工具的任务也劝住，改由 Run 里的模型自己决定。
func (d *daemon) handleInner(env gateway.Envelope) (route, toolID, status string) {
	// 空文本不进 Run，记一行日志返回 empty_text。
	if strings.TrimSpace(env.Text) == "" {
		log.Printf("task=%s empty text", env.TaskID)
		return "AGENT", "", "empty_text"
	}
	// ① 真原话存档：必须在任何改写/包任务书之前存，否则存下来的是改写后的文本。
	// 只落 artifacts，不进 prompt——可追溯，又不会把敏感表述重新送回模型。
	if dir := d.dataDirOrEmpty(); dir != "" {
		saveTaskText(dir, env.TaskID, "original.txt", env.Text)
	}
	// ①.5 切出真正的指令段：企微桥在 context 非空时会把会话上下文拼在
	// 原话前面（context + "\n---\n" + "用户新消息：" + text），前缀匹配与
	// 长度判定必须用切出来的这一段；整段原话仍然原样交给模型。
	cmdText := agent.RouteText(env.Text)
	// 全功能路径门禁：运行时 MODE 已全局锁定 unrestricted，但影子模式仍只记不跑。
	full := prompt.Enabled(d.mode) && !d.shadow
	// ①.6 本地优先路由：把「用 rea …/审计一下 …/seo 体检 …」这类说法
	// 归一成显式前缀，后面各关（直出五道闸门、指名能力）就都能认出来。
	if d.route && full {
		if norm, hit := normalizeRoute(cmdText); hit {
			log.Printf("task=%s route_alias %q -> %q", env.TaskID, cmdText, norm)
			cmdText = norm
		}
	}
	// ② 确定性前缀直出：唯一命中就在本地裸跑，0 token。
	// 必须早于 maybeRewrite——机械改写会把词替换进参数（"逆向"→"逆向
	// 工程分析"），走到工具那边就是错参数。
	if tid, st, ok := d.tryTier0(env, cmdText); ok {
		return "TOOL", tid, st
	}
	// ②.5 元配置直改（F3）：改自己的 model/timeout/key 不该进主循环绕一圈，
	// 也不值得花 token——本地改完直接交付，提醒重启生效。
	if tid, st, ok := d.tryMetaConfig(env, cmdText); ok {
		return "TOOL", tid, st
	}
	// ②.6 方案讨论近路（P1）：用户要"先讨论/给方案"时不写任务书、不调工具，
	// 一次调用直接出讨论稿——主循环的任务书环节正是这类内容的拒答点。
	if d.plan && full && planTalk(cmdText) {
		if st, ok := d.answerPlan(env, cmdText); ok {
			return "DIRECT", "plan", st
		}
	}
	// ③ 直接答近路：规则判为闲聊/短问就走瘦身前缀，只调一次模型。
	// 放在 maybeRewrite 之前——闲聊不需要入口改写，省掉那次调用。
	// 模型想调工具、或答复命中拒答，一律回落主循环（那里有完整纠偏链）。
	if st, ok := d.tryDirect(env, cmdText); ok {
		return "DIRECT", "", st
	}
	// ④ 指名能力派单：/seo /ui /design 不直出（可执行候选不唯一、需要判断），
	// 但把「按哪几份能力文件做 + 踩过的坑」直接写进任务文本，省掉模型
	// 自己 expand 两轮（每轮重发约 8,066 token）。
	hinted := false
	if d.route && full {
		if h, ok := capabilityHint(cmdText, d.capabilityRoot()); ok {
			env.Text = h
			hinted = true
			log.Printf("task=%s route_hint prefix_matched len=%d", env.TaskID, len([]rune(h)))
		}
	}
	// 指名能力的任务文本里带着硬约束，不能被入口改写动（改写了约束就跑了）。
	if !hinted {
		env = d.maybeRewrite(env)
	}
	// ⑤ 任务书：把原话包成「任务/目标/产物/验收/边界/前置已核」交给执行环节。
	// 只在全功能模式生成（safe 档保持改造前的裸原话，golden 基线靠这条不变）。
	// 关键收益：执行环节第一次知道自己的 taskID，能写对 data/workspace/<taskID>/report.md。
	var memPtr *string
	if full {
		// 真原话存档：改写会把敏感表述换掉，原话只留档不进 prompt（可追溯，
		// 又不会把敏感词重新送回模型）。
		facts := []string{}
		if _, hit := normalizeRoute(cmdText); hit {
			facts = append(facts, "入口已按别名归一成显式前缀")
		}
		method := ""
		taskText := env.Text
		if hinted {
			facts = append(facts, "已指定能力文件与硬约束，见【方法】")
			method, taskText = env.Text, cmdText
		}
		// 前置核查（F2）：把原话里能当场验的引用在本地查一遍（stat/计数/
		// TCP/HEAD，0 token），结果写进【已核】——执行不用从零重扫。
		facts = append(facts, d.precheck(cmdText)...)
		// 任务级召回：前置先查一次记忆，交给任务书去提炼。查询词用原话
		// （cmdText）而不是任务书——任务书里塞满工具名/路径，会把检索带偏。
		// 召回是本地动作（wiki 遍历 + 本地 embedding），不花模型 token。
		memSum := d.memorySummary(cmdText)
		memPtr = &memSum
		env.Text = d.authorBrief(env.TaskID, taskText, method, facts, memSum)
		// F3：产物路径权威化——相对路径由系统改写成绝对路径，避免模型自己加/删前导斜杠。
		env.Text = absolutizeBrief(env.Text, d.absDataDir(), env.TaskID)
		if dir := d.dataDirOrEmpty(); dir != "" {
			saveTaskText(dir, env.TaskID, "brief.txt", env.Text)
		}
		log.Printf("task=%s brief len=%d", env.TaskID, len([]rune(env.Text)))
	}
	return "AGENT", "", d.runAgent(env, memPtr)
}

// tryDirect 试一次「直接答」近路：规则判不是闲聊、开关关着、档位不是
// 全功能、或模型没给出纯文本答复，都返回 ok=false 让调用方回落主循环。
//
// 门禁与 tryTier0 同构：开关打开 且 MODE=unrestricted 且主循环已接线。
func (d *daemon) tryDirect(env gateway.Envelope, cmdText string) (status string, ok bool) {
	if !d.direct || d.shadow || !prompt.Enabled(d.mode) || d.ag == nil {
		return "", false
	}
	if !chatOnly(cmdText) {
		return "", false
	}
	// 不注入记忆摘要：闲聊用不上（约省 500 token/条），且记忆库里有三号
	// 时期的历史页，注进瘦身前缀容易把身份带偏。需要记忆的话（"上次…"）
	// chatOnly 那一关就会把它送回主循环。
	res, err := d.ag.AnswerDirect(env.Context(), env.TaskID, cmdText, "", env.SessionKey)
	if err != nil {
		log.Printf("task=%s direct_fallback reason=%v", env.TaskID, err)
		return "", false
	}
	log.Printf("task=%s direct_hit status=%s chars=%d", env.TaskID, res.Status, len([]rune(res.ReplyDraft)))
	// 分诊账：tier=0、token 0/0（这一次调用花的 token 由 expense_ledger 记）。
	triage.RecordDecision(d.led,
		triage.Input{Text: cmdText, TaskID: env.TaskID, SessionID: d.session},
		triage.Decision{Route: triage.RouteDirect, Tier: 0, Reason: "规则判直接答"})
	return res.Status, true
}

// tryTier0 试一次前缀直出：不命中或任何一步失败都返回 ok=false，
// 由调用方回落主循环——用户永远看不到「路由失败」，最差回到今天的行为。
//
// 门禁三重：开关打开 且 MODE=unrestricted 且主循环已接线（d.ag 非 nil）。
// safe 档在这里就返回，一行业务逻辑都不跑。
func (d *daemon) tryTier0(env gateway.Envelope, cmdText string) (toolID, status string, ok bool) {
	if !d.tier0 || d.shadow || !prompt.Enabled(d.mode) || d.ag == nil || d.reg == nil {
		return "", "", false
	}
	prefix, tid, rest, hit := triage.Tier0Direct(d.reg, cmdText)
	if !hit {
		return "", "", false
	}
	// /audit 单独一把闸：本机是降级跑（回落外网 semgrep registry 规则），
	// 断网就失败。默认开（省 26 万 token），TIER0_AUDIT=off 可单独关。
	if prefix == "/audit" && !d.tier0Audit {
		return "", "", false
	}
	args, aerr := agent.SplitArgs(rest)
	if aerr != nil {
		log.Printf("task=%s tier0_fallback prefix=%s reason=args:%v", env.TaskID, prefix, aerr)
		return "", "", false
	}
	// 与主循环同一套定位校验（探针 + L1/L2/L3），过不了就回落。
	if _, _, rerr := triage.ResolveTool(d.reg, tid); rerr != nil {
		log.Printf("task=%s tier0_fallback prefix=%s reason=resolve:%v", env.TaskID, prefix, rerr)
		return "", "", false
	}
	// 退出码语义：run-audit.sh 的 1 = 检出候选（正常结果），2/3 才是真问题。
	// 不区分会把「扫出问题」误报成「工具坏了」，还会连带摘 verified。
	exitOK, exitNote := []int{0}, ""
	if prefix == "/audit" {
		exitOK = []int{0, 1}
		exitNote = "脚本语义：1 = 检出候选，属正常结果；2 = 用法错误；3 = 引擎异常"
	}
	res, err := d.ag.RunToolDirect(env.Context(), agent.DirectExec{
		TaskID: env.TaskID, ToolID: tid, Args: args,
		TaskText: cmdText, Prefix: prefix,
		Source: env.Source, SessionKey: env.SessionKey,
		ExitOK: exitOK, ExitNote: exitNote,
		// 只有 /audit 需要研判：它交的是候选清单，用户要的是判断。
		Judge: prefix == "/audit",
	})
	if err != nil {
		log.Printf("task=%s tier0_fallback prefix=%s reason=exec:%v", env.TaskID, prefix, err)
		return "", "", false
	}
	log.Printf("task=%s tier0_hit prefix=%s tool=%s status=%s", env.TaskID, prefix, tid, res.Status)
	// 分诊账：tier=0、token 0/0——直出就是省下来的那笔钱。
	triage.RecordDecision(d.led,
		triage.Input{Text: cmdText, TaskID: env.TaskID, SessionID: d.session},
		triage.Decision{Route: triage.RouteTool, ToolID: tid, Tier: 0, Reason: "前缀直出 " + prefix})
	return tid, res.Status, true
}

// shadowRecord 只记“影子会跑什么”：写一行 execution_ledger，状态标 shadow。
// 不跑任何命令。
// 第二步后 TOOL 不再走这里（handleInner 的 TOOL 分支改调 runAgent，影子走
// 其内的通用分支）；本函数暂留，若以后影子仍要按具体工具记账可再接回。
func (d *daemon) shadowRecord(env gateway.Envelope, e *registry.Entry) {
	_, err := d.led.RecordExecution(ledger.ExecutionRecord{
		SessionID: d.session, TaskID: env.TaskID, ToolID: e.ToolID,
		Command: "shadow: " + e.EntryPoint, ExitCode: 0, Status: "shadow",
	})
	if err != nil {
		log.Printf("shadow record task=%s: %v", env.TaskID, err)
		return
	}
	log.Printf("task=%s SHADOW would run %s (tool=%s)", env.TaskID, e.EntryPoint, e.ToolID)
}

// memorySummary 给规划器用的相关记忆摘要：Recall 前 3 条（每条 ≤240 字），
// 无关或查不到时返回空串，规划器不靠它编造。失败只记日志，不阻塞任务。
func (d *daemon) memorySummary(text string) string {
	if d.mem == nil {
		return ""
	}
	// G4-10 号 A：Recall 前后各读一次降级标记——本次调用内语义失败过，
	// 摘要头部加一行降级提示（标记是进程内共享状态，当前任务串行进
	// Run，串的风险可接受；见 memory.Store.lastSemanticErr 注释）。
	before := d.mem.LastSemanticErr()
	rs, err := d.mem.Recall(text)
	if err != nil || len(rs) == 0 {
		return ""
	}
	var b strings.Builder
	if after := d.mem.LastSemanticErr(); !after.IsZero() && after.After(before) {
		b.WriteString("（记忆检索降级：语义不可用，以下仅为词法结果）\n")
	}
	b.WriteString("相关记忆摘要（供规划参考，不在其中不要编造）：\n")
	for _, r := range rs {
		fmt.Fprintf(&b, "- 【%s】%s\n", r.Source, r.Text)
	}
	return b.String()
}

// runAgent 是 AGENT 去向的真执行：主循环逐轮调工具、看到结果再决定下一步，
// 跑完直接交活；影子模式只做一次决定、记一行 shadow 回执，不执行。
// 返回执行结果状态（供 handle 记 L1）。
func (d *daemon) runAgent(env gateway.Envelope, memSummary *string) string {
	if d.ag == nil {
		log.Printf("task=%s AGENT but agent not wired (no llm client)", env.TaskID)
		return "agent_unavailable"
	}
	// 前置已经召回过就直接复用（同一任务两次召回没必要，且口径要对齐）；
	// safe 档/不走前置时 memSummary 为 nil，沿用改造前的口径按任务文本召回。
	if memSummary == nil {
		s := d.memorySummary(env.Text)
		memSummary = &s
	}
	if d.shadow {
		if _, rerr := d.led.RecordExecution(ledger.ExecutionRecord{
			SessionID: d.session, TaskID: env.TaskID, ToolID: "agent",
			Command:  "shadow agent loop (no execution)",
			ExitCode: 0, Status: "shadow",
		}); rerr != nil {
			log.Printf("shadow agent record task=%s: %v", env.TaskID, rerr)
		}
		return "shadow_agent"
	}
	res, err := d.ag.Run(env.Context(), env.TaskID, env.Text, *memSummary, env.SessionKey) // 第 3 步：SessionKey 由网关原样传入（wecom 带 key，Worker 信道为空走全新会话）；ctx 由网关注入，WebUI「停止」可取消
	if err != nil {
		log.Printf("task=%s agent run: %v", env.TaskID, err)
		return "agent_error"
	}
	log.Printf("task=%s agent status=%s steps=%d", env.TaskID, res.Status, res.CompletedSteps)
	// 用户点了「停止」（ctx 被取消，agent 返回 stopped）：把本次任务的子智能体一并停掉。
	if res.Status == "stopped" && d.sub != nil {
		root := env.GroupID
		if root == "" {
			root = env.TaskID
		}
		stopped := d.sub.InterruptByRoot(root)
		if len(stopped) > 0 {
			log.Printf("task=%s user stop: interrupted %d subagent(s): %v", env.TaskID, len(stopped), stopped)
		}
	}
	// 协作群聊：主智能体最终回复作为文本气泡广播（群 root = GroupID 或本次任务号）。
	if d.sub != nil && res.ReplyDraft != "" {
		root := env.GroupID
		if root == "" {
			root = env.TaskID
		}
		d.sub.EmitMainReply(root, res.ReplyDraft)
	}
	return res.Status
}

// rolloverThresholdFromEnv 读 SESSION_ROLLOVER_TOKENS（测试与调参用）：
// 正整数即生效；未设、非法或 ≤0 时用 memory.RolloverThreshold（300000）。
// timeBudgetFromEnv 读单任务时间预算：默认 900 秒（资源护栏，不是能力上限），
// AGENT_TIME_BUDGET_SEC 可在 30–7200 秒之间覆盖。非法值只告警、用默认，
// 绝不因为一个环境变量把服务起不来。
func timeBudgetFromEnv() time.Duration {
	v := strings.TrimSpace(os.Getenv("AGENT_TIME_BUDGET_SEC"))
	if v == "" {
		return agent.DefaultTimeBudget
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 30 || n > 7200 {
		log.Printf("agent time budget: AGENT_TIME_BUDGET_SEC=%q 非法（30–7200），用默认 %s", v, agent.DefaultTimeBudget)
		return agent.DefaultTimeBudget
	}
	return time.Duration(n) * time.Second
}

func rolloverThresholdFromEnv() int64 {
	if v := strings.TrimSpace(os.Getenv("SESSION_ROLLOVER_TOKENS")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
		log.Printf("agent rollover: SESSION_ROLLOVER_TOKENS=%q 非法，用默认 300000", v)
	}
	return memory.RolloverThreshold
}

// resolveAppendDir 解析外部追加目录：env → dataDir 同级 → cwd。
// 目录不存在时返回空串，追加功能静默关闭。
func resolveAppendDir(dataDir string) string {
	if p := strings.TrimSpace(os.Getenv("PROMPT_APPEND_DIR")); p != "" {
		return p
	}
	for _, p := range []string{
		filepath.Join(dataDir, "..", "step1", "src", "prompts-append"),
		filepath.Join("step1", "src", "prompts-append"),
	} {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p
		}
	}
	return ""
}

func main() {
	shadowFlag := flag.Bool("shadow", false, "影子模式：只记不跑")
	dataDirFlag := flag.String("data-dir", "", "数据目录（覆盖配置）")
	listenFlag := flag.String("listen", "", "监听地址（覆盖配置）")
	flag.Parse()

	// 子命令：index-memory —— 重建语义向量索引后退出，不启动守护进程。
	// 用法：super-agent index-memory [--data-dir DIR]
	if flag.NArg() > 0 && flag.Arg(0) == "index-memory" {
		runIndexMemory(*dataDirFlag)
		return
	}

	// 子命令：registry-sync —— 工具注册表自动同步（扫描 + LLM 分类 + 落库）。
	// 用法：super-agent registry-sync [--only CAT] [--missing] [--scan] [--auto] [--dry]
	if flag.NArg() > 0 && flag.Arg(0) == "registry-sync" {
		runRegistrySyncCmd(flag.Args()[1:], *dataDirFlag)
		return
	}

	// 子命令：forge-run —— 手动跑一次锻造（验收用），跑完退出，不启动守护进程。
	// 用法：super-agent forge-run [--data-dir DIR] [--gap GAPID] [--check-trials] [--confirm-pending GAPID]
	// 默认：处理缺口队列 + 检查试用期；--gap 只处理指定缺口；--check-trials 只检查试用期；
	// --confirm-pending GAPID 人工确认一个 high 风险挂起工具并注册。
	if flag.NArg() > 0 && flag.Arg(0) == "forge-run" {
		runForgeCmd(flag.Args()[1:], *dataDirFlag)
		return
	}

	// 子命令：backup-run —— 手动跑一次记忆自动备份（第 15 步），跑完退出，不启动守护进程。
	// 用法：super-agent backup-run [--data-dir DIR] [--date YYYY-MM-DD]
	// 默认日期为昨天（与 04:00 精炼后备份的口径一致）。备份开关关闭时直接报错退出。
	if flag.NArg() > 0 && flag.Arg(0) == "backup-run" {
		runBackupOnce(flag.Args()[1:], *dataDirFlag)
		return
	}

	// 子命令：svc —— 以 Windows 服务方式运行（由 SCM 启动；install/install-service.ps1
	// 写入 binPath 的 "svc --name <服务名>"；--name 必须与 SCM 注册名一致）。
	if flag.NArg() > 0 && flag.Arg(0) == "svc" {
		runServiceCmd(flag.Args()[1:], *dataDirFlag, *listenFlag, *shadowFlag)
		return
	}

	// L3 一次性子命令（计划任务 / 健康门 / 任务计划生成）：见 oneshot.go / taskplan.go。
	if flag.NArg() > 0 && dispatchOneShot(flag.Arg(0), flag.Args()[1:], *dataDirFlag) {
		return
	}

	// 交互式守护进程：行为与改造前一致（信号在 runDaemon 内监听）。
	runDaemon(context.Background(), *shadowFlag, *dataDirFlag, *listenFlag)
}

// setupWorkspace 应用阶段 10 的工作区配置：建目录、切进程 cwd、把工作区/白名单
// 注入 nativetools 路径围栏与 executor 默认工作目录。WorkspaceDir 为空（非 Windows
// 默认）时保持旧行为，返回 ""。建目录或 chdir 失败只记日志不 fatal：围栏与默认
// 目录仍按配置生效（后续写工作区会得到清晰的建目录失败错误），服务不因此起不来。
func setupWorkspace(cfg *config.Config, dataDir string) string {
	wsDir := cfg.ResolveWorkspaceDir()
	if wsDir == "" {
		return ""
	}
	nativetools.SetWorkspace(wsDir, cfg.WorkspaceStrict, cfg.WorkspaceAllow)
	nativetools.SetWorkspaceDataDir(dataDir)
	nativetools.SetWorkspaceReadStrict(cfg.WorkspaceStrictRead)
	executor.SetWorkspaceDir(wsDir)
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		log.Printf("workspace: mkdir %s failed: %v (工具仍按该目录解析相对路径，围栏照常生效)", wsDir, err)
		return wsDir
	}
	if err := os.Chdir(wsDir); err != nil {
		log.Printf("workspace: chdir %s failed: %v", wsDir, err)
		return wsDir
	}
	log.Printf("workspace ready: dir=%s strict=%v strict_read=%v allow=%v data_dir=%s (bash 围栏 best-effort，非 OS 级沙箱)",
		wsDir, cfg.WorkspaceStrict, cfg.WorkspaceStrictRead, cfg.WorkspaceAllow, dataDir)
	return wsDir
}

// runDaemon 是守护进程主体：接线完成后阻塞运行，直到 ctx 被取消（Windows 服务
// Stop/Shutdown）或收到平台信号，然后统一做优雅关停（取消后台循环、HTTP Shutdown、
// gw.Stop、账本与日志文件随 defer 收尾）后返回。交互式与服务化共用这一段代码。
func runDaemon(ctx context.Context, shadowFlag bool, dataDirFlag, listenFlag string) {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if dataDirFlag != "" {
		cfg.DataDir = dataDirFlag
	}
	if listenFlag != "" {
		cfg.ListenAddr = listenFlag
	}
	// Windows：.env 里的键（如 PROMPT_KEY）需注入进程环境，对齐 Linux systemd 的
	// EnvironmentFile=/etc/super-agent/.env（prompt.MustLoad 读进程环境）。Unix 为 no-op。
	if n := config.ApplyEnvFile(cfg.EnvFile); n > 0 {
		log.Printf("config: %d keys from %s applied to process env", n, cfg.EnvFile)
	}
	// L3：外部计划任务接管每日定时（SUPER_AGENT_EXTERNAL_SCHEDULER=1）时，
	// 进程内 registry-sync / refine / selfevolve / backup 循环全部不启动，避免双跑竞态。
	externalSched := externalSchedulerEnabled()
	if err := prompt.MustLoad(); err != nil {
		log.Fatalf("prompt assets: %v", err)
	}
	shadow := cfg.Shadow || shadowFlag

	dataDir := cfg.ResolveDataDir()
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		log.Fatalf("mkdir data dir %s: %v", dataDir, err)
	}
	// 平台日志落盘：Unix 保持原样；Windows 追加写 <dataDir>\logs\super-agent.log。
	// 返回的 closeLog 在 runDaemon 返回（defer）时恢复 writer 并关闭日志文件。
	closeLog := setupLogging(dataDir)
	defer closeLog()
	// 阶段 10：工作区（Windows 默认 C:\007-Workspace）。建目录 + 切进程 cwd +
	// 注入原生工具路径围栏 / 执行器默认目录；失败只记日志不 fatal（见 setupWorkspace）。
	setupWorkspace(cfg, dataDir)
	// 外部追加层：与 AGENTS.md 同目录（step1/src/prompts-append），默认全空。
	prompt.SetAppendEnabled(prompt.Enabled(cfg.Mode))
	prompt.SetAppendDir(resolveAppendDir(dataDir))
	log.Printf("config ready: data_dir=%s listen=%s shadow=%v env_file=%s", dataDir, cfg.ListenAddr, shadow, cfg.EnvFile)
	if externalSched {
		log.Printf("scheduler: external Task Scheduler mode (SUPER_AGENT_EXTERNAL_SCHEDULER=1); in-process daily loops disabled")
	}
	if len(cfg.Missing) > 0 {
		log.Printf("config missing keys (defaults used): %v", cfg.Missing)
	}
	for _, w := range cfg.Warnings {
		log.Printf("config warning: %s", w)
	}

	dbPath := filepath.Join(dataDir, "ledger.db")
	led, err := ledger.Open(dbPath)
	if err != nil {
		log.Fatalf("ledger open %s: %v", dbPath, err)
	}
	defer ledger.Close(led)
	log.Printf("ledger ready: %s", dbPath)

	reg, err := registry.Load(dataDir)
	if err != nil {
		log.Fatalf("registry load: %v", err)
	}
	log.Printf("registry ready: %d entries", reg.Count())

	mem, err := memory.Open(filepath.Join(dataDir, "memory"))
	if err != nil {
		log.Fatalf("memory open: %v", err)
	}
	if n, err := mem.PruneL1(); err != nil {
		log.Printf("memory prune L1: %v", err)
	} else {
		log.Printf("memory ready: pruned %d expired L1 files", n)
	}
	// 语义检索：本地 Ollama embedding（qwen3-embedding:0.6b），向量库在
	// data/memory/vectors.db。Ollama 或向量库不可用时只记日志、继续跑，
	// Recall 降级只用词法。第 22 步：索引自动增量重建——每天 04:00
	// 精炼成功后后台重建（只嵌新增/改动过的文档）；启动时索引为空
	// 也后台补建一次，不再需要手动跑 index-memory。
	var sem *memory.Service
	if s, err := memory.OpenSemantic(
		filepath.Join(dataDir, "memory", "vectors.db"),
		memory.SemanticDefaultURL, memory.SemanticDefaultModel); err != nil {
		log.Printf("semantic disabled: %v", err)
	} else {
		sem = s
		mem.WithSemantic(sem.Search)
		// 破甲：拒答的语义判定复用同一条 embedding 通道（换说法的拒绝词表追不上）。
		prompt.SetRefusalEmbedder(func(text string) ([]float32, error) {
			vecs, err := sem.Embed([]string{text})
			if err != nil || len(vecs) == 0 {
				return nil, err
			}
			return vecs[0], nil
		})
		log.Printf("semantic ready: model=%s docs=%d dim=%d", sem.Model(), sem.Count(), sem.Dim())
		defer sem.Close()
	}

	ex := &executor.Executor{Ledger: led}
	// 阶段 17：环境自检 + 便携运行时管理（只装到 007 工具目录 <dataDir>/tools）。
	// 启动时做基础环境兜底（PATH 真缺失用系统默认；Windows USERPROFILE 可从 HOME 回退）。
	envMgr := toolenv.NewManager(filepath.Join(dataDir, "tools"))
	if sysenv.EnsureProcessBasics(runtime.GOOS) {
		log.Printf("env: 基础环境变量缺失，已用系统默认值兜底")
	}
	envMgr.Activate()
	ex.ToolEnv = envMgr
	// 阶段 21：工具配置箱（Release 备份的 36 个推荐工具检测 + 下载部署，不经过模型）。
	tbxMgr := toolbox.NewManager(filepath.Join(dataDir, "tools_recommended"))
	tbxMgr.Activate()
	log.Printf("toolbox ready: root=%s items=%d", tbxMgr.Root, len(tbxMgr.Items))
	log.Printf("executor ready (toolenv root=%s)", envMgr.Root)

	wd := watchdog.New(led, dbPath, nil)
	// 第 22 步：语义索引自动增量重建。精炼成功后由 RefineLoop 经
	// afterRefineSemantic 后台触发；启动时索引为空也在后台补建一次。
	// 重建是增量的（只嵌新增/改动过的文档），日常只有几篇，几秒完成。
	if sem != nil {
		memRoot := filepath.Join(dataDir, "memory")
		rebuild := func() {
			n, err := sem.Rebuild(memRoot)
			if err != nil {
				log.Printf("semantic auto-rebuild: %v", err)
				return
			}
			log.Printf("semantic auto-rebuild: 本次向量化 %d 篇，库内共 %d 篇", n, sem.Count())
		}
		wd.SetSemanticHook(func(ctx context.Context) error {
			rebuild()
			return nil
		})
		// Wiki 写入即索引：refine / self-evolve / 手动写入都走同一个钩子，
		// 语义召回不必等次日 04:00 精炼后的重建。
		mem.SetWikiHook(rebuild)
		if sem.Count() == 0 {
			log.Printf("semantic auto-rebuild: 索引为空，启动后后台补建")
			go rebuild()
		}
	}
	if res, err := wd.CheckRegistry(dataDir); err != nil {
		log.Printf("watchdog check: %v", err)
	} else {
		log.Printf("watchdog check: %d checked, %d ok, %d broken, %d skipped", res.Checked, res.OK, len(res.Broken), res.Skipped)
	}
	// 启动探针：对主总账的全部可用可执行条目跑一遍存在性探针，
	// 结果记进本进程覆盖层——失败的条目直接不进主循环清单，
	// 模型没机会挑一个本机不存在的工具（陌生机器拉取部署时，
	// 缺种子的 11 条入口会在这里被剔掉，而不是等模型挑中了才失败）。
	checked, ok, failed := reg.ProbeAll()
	log.Printf("registry probe: %d checked, %d ok, %d failed (failed excluded from agent list)", checked, ok, failed)
	if sv, err := wd.DailySavings(); err != nil {
		log.Printf("watchdog savings: %v", err)
	} else {
		log.Printf("watchdog savings: date=%s triage=%d tier0=%.0f%% net_saved=%d warn=%v", sv.Date, sv.TriageCount, sv.Tier0Ratio*100, sv.NetSavedTokens, sv.Warn)
	}

	d := &daemon{cfg: cfg, led: led, reg: reg, mem: mem, ex: ex, wd: wd, session: newSessionID(), shadow: shadow}
	// 第二期 P0：两条近路的档位与开关。判定条件是「开关打开 且 MODE=unrestricted」，
	// safe 档即使开关全开也不生效（见 handleInner 的门禁），保证普通模式逐字节等同。
	d.mode = cfg.Mode
	d.tier0 = cfg.Tier0
	d.direct = cfg.Direct
	d.route = cfg.Route
	d.plan = !strings.EqualFold(strings.TrimSpace(os.Getenv("PLAN_TALK")), "off")
	d.tier0Audit = cfg.Tier0Audit
	log.Printf("fullmode routes: mode=%s tier0=%v tier0_audit=%v direct=%v route=%v (all only effective when mode=unrestricted)",
		d.mode, d.tier0, d.tier0Audit, d.direct, d.route)
	// G2-27 号：影子模式拒绝启动——影子开了是全站静默无回执，比服务停更糟。
	// 只有显式放行开关 ALLOW_SHADOW=1 同时置上时才允许影子启动（测试实例 /
	// 开发环境用）；生产 .env 与 unit 里都没有它，误开单一变量开不了影子。
	// 注意：systemd Restart=always 会让 fatal 后 5 秒重启、再 fatal、循环刷日志，
	// 直到人工把 SHADOW_MODE 拿掉——这是有意的（停了至少没人误以为在跑）。
	// shadowRecord（死代码）不动，只收紧触发条件 + 记日志。
	if shadow && os.Getenv("ALLOW_SHADOW") != "1" {
		log.Fatalf("shadow mode enabled, refusing to start in production (set ALLOW_SHADOW=1 to allow)")
	}
	if shadow {
		log.Printf("WARNING shadow mode ON (ALLOW_SHADOW=1)")
	}
	// DeepSeek 客户端接线（第 10 步）：模型名从配置读，密钥只读键名
	// DEEPSEEK_API_KEY。非影子模式下无密钥明确报错退出，不悄悄降级
	// 成 Tier-0-only；影子模式下无密钥只记日志（Tier-1 会报 ErrNoModel）。
	var lc *llm.Client
	if apiKey, hasKey := llm.ResolveAPIKey(); !hasKey {
		if !shadow {
			log.Fatalf("llm: 未找到 DEEPSEEK_API_KEY（环境变量或 .env），非影子模式拒绝启动")
		}
		log.Printf("llm: 未找到 DEEPSEEK_API_KEY，影子模式下 Tier-1 分诊不可用（Tier-0 前缀直出不受影响）")
	} else {
		lc = llm.New(cfg.WorkerModel, apiKey)
		lc.Ledger = led
		lc.SessionID = d.session
		lc.DataDir = dataDir // prompt 留痕根目录（P0）
		d.modelCall = lc.TriageCall
		log.Printf("llm ready: model=%s (key found, value never logged)", cfg.WorkerModel)
		// 主循环接线（对齐二号 Step 1+Step 4）：只用 worker 模型（flash）逐轮
		// 决定调哪个工具，不再另配核验模型（reasoner 已摘）；影子模式也接线，
		// 只做决定、不执行。
		d.ag = agent.New(lc.CallTask, reg, led, ex, dataDir, d.session)
		// 预填接线（破甲 P2）：beta 前缀续写。是否真的预填由 agent.turnPrefill
		// 按任务类型决定——只对话术/列表类任务预填，工具与代码任务一律跳过。
		d.ag.CallPrefill = lc.CallTaskPrefill
		// 可取消版本（WebUI「停止」）：ctx 一路传到 LLM HTTP 请求（CancelSession → cancel）。
		d.ag.CallCtx = lc.CallTaskCtx
		d.ag.CallPrefillCtx = lc.CallTaskPrefillCtx
		d.ag.CallCarryoverCtx = lc.CallTaskCarryoverCtx
		// WebUI「停止」：主智能体被用户取消后写「已停止（用户取消）」并返回 stopped。
		d.ag.StoppedReply = agent.StoppedReplyText
		// 第 23 步：缺口检测只写报告（本地写盘），影子模式也开。
		d.ag.Forge = &forge.Store{DataDir: dataDir}
		// 翻新接线（B1：300K + LLM 摘要 + 留底，任务内档位）：
		// 记忆库留底、摘要调同一个 deepseek-flash 客户端、
		// A2 接续摘要走 CallTaskCarryover；阈值默认 300000，
		// 环境变量 SESSION_ROLLOVER_TOKENS 可覆盖（测试与调参用）。
		d.ag.Mem = mem
		d.ag.Summarize = lc.SummarizeCarryover
		d.ag.Mode = cfg.Mode
		d.llm = lc
		d.rewrite = cfg.Rewrite
		d.rewriteModel = cfg.RewriteModel
		sanitize.SetUnrestricted(prompt.Enabled(cfg.Mode))
		executor.SetMode(cfg.Mode)
		if lc != nil {
			lc.Mode = cfg.Mode
		}
		d.ag.CallCarryover = lc.CallTaskCarryover
		d.ag.RolloverThreshold = rolloverThresholdFromEnv()
		log.Printf("agent rollover: threshold=%d tokens (env SESSION_ROLLOVER_TOKENS overrides)", d.ag.RolloverThreshold)
		// 超时分档（E1）：多轮任务的时间预算可调，默认不变（900s）。
		// 对话/直出各自另有口径——模型调用是 TIMEOUT_SEC，工具直出是
		// DirectTimeLimit，这里只调「多轮任务」这一段。
		d.ag.TimeBudget = timeBudgetFromEnv()
		log.Printf("agent time budget: %s (env AGENT_TIME_BUDGET_SEC overrides)", d.ag.TimeBudget)
		// 跨任务读缓存（方案 A：磁盘持久缓存）：启动时读盘，
		// 文件不存在或损坏都当空缓存跑，绝不因此起不来。
		d.ag.FileCache = agent.LoadFileCache(filepath.Join(dataDir, "cache", "file-read-cache.json"))
		// 跨任务会话（B2：会话归 daemon 管）：state 表 + 历史文件落 data 根。
		// state 文件不存在或损坏都当空表跑（SessionStore 内部已告警），绝不因此起不来。
		d.ag.Sessions = agent.NewSessionStore(dataDir)
		// 会话默认工作目录（旧会话没有 workspace 字段时按它分组展示）。
		wsDefault := cfg.ResolveWorkspaceDir()
		if wsDefault == "" {
			wsDefault = filepath.Join(dataDir, "workspace")
		}
		d.ag.Sessions.DefaultWorkspace = wsDefault
		log.Printf("agent sessions: state=%s", filepath.Join(dataDir, agent.SessionStateFile))
		log.Printf("agent ready: worker=%s shadow=%v", cfg.WorkerModel, shadow)
	}
	gw := gateway.New(cfg, led, d.handle)
	// 只读会话查询：GET /sessions（列表）/ GET /sessions/<key>（详情）。
	if d.ag != nil {
		gw.SetSessionView(d.ag.Sessions)
		// 会话详情里的每轮费用：SessionStore 查 expense_ledger。
		d.ag.Sessions.Ledger = led
	}
	// 账户余额（官方 /user/balance，60s 缓存）与任务级视图（步骤/产物）。
	if apiKey, hasKey := llm.ResolveAPIKey(); hasKey {
		gw.SetAccountView(account.New(apiKey, llm.DefaultBaseURL))
	}
	gw.SetTaskView(&taskView{led: led, dataDir: dataDir})
	// 阶段 13：子智能体系统接线（继承 007 全部能力 + 协作群聊）。
	// 单进程内运行；子执行走独立 goroutine + 子信号量，不占网关 3 车道。
	if d.ag != nil {
		rt, serr := newSubRuntime(d, gw, cfg, dataDir)
		if serr != nil {
			log.Fatalf("subagent init: %v", serr)
		}
		d.sub = rt
		d.ag.ToolHandler = func(ctx context.Context, taskID, toolID string, inputs []string) (string, int, bool) {
			return rt.mgr.HandleTool(ctx, taskID, toolID, inputs)
		}
		d.ag.IsBuiltinTool = subagent.IsToolName
		d.ag.ToolDocs = subagent.ToolDocs
		d.ag.DelegationHint = true
		d.ag.TakeSteer = rt.TakeSteer
		d.ag.OnToolEvent = func(e agent.AgentToolEvent) {
			rt.mgr.EmitToolEvent(e.TaskID, e.Iter, e.Kind, e.ToolID, e.Command, e.Status, e.ExitCode, e.Output, e.DurationMs)
		}
		gw.SetSubagentView(rt)
		log.Printf("subagent ready: maxDepth=%d maxActive=%d store=%s", cfg.SubagentMaxDepth, cfg.SubagentMaxActive, filepath.Join(dataDir, "subagents"))
	}
	// 阶段 17：环境自检视图 + 自动补装进度 SSE 接线。
	envRepairView := newEnvView(envMgr, cfg.ResolveWorkspaceDir(), func(ev map[string]any) {
		gw.PublishEnvEvent(ev)
	})
	gw.SetEnvView(envRepairView)
	gw.SetToolboxView(newToolboxView(tbxMgr, func(ev map[string]any) {
		gw.PublishToolboxEvent(ev)
	}))
	ex.OnEnvEvent = func(taskID string, ev toolenv.Event) {
		gw.PublishEnvEvent(envEventMap(ev))
	}
	envRep := envMgr.Doctor(ctx, toolenv.DoctorOptions{WorkDir: cfg.ResolveWorkspaceDir()})
	log.Printf("env doctor: %s (ok=%v)", envRep.Summary, envRep.OK)
	for _, c := range envRep.Checks {
		if c.Status == "missing" || c.Status == "error" {
			log.Printf("env doctor: [%s] %s — %s", c.Status, c.Title, c.Detail)
		}
	}
	// 工具注册表自动同步：每天 04:10 补齐 when_to_use（后台，不阻塞主流程）。
	// 外部计划任务模式（externalSched）下不启动，由 sa007-registry-sync 任务接管。
	if externalSched {
		log.Printf("registry-sync loop disabled: external scheduler enabled (task sa007-registry-sync runs `registry-sync --missing`)")
	} else {
		go func() {
			for {
				now := time.Now()
				next := time.Date(now.Year(), now.Month(), now.Day(), 4, 10, 0, 0, now.Location())
				if !next.After(now) {
					next = next.Add(24 * time.Hour)
				}
				timer := time.NewTimer(time.Until(next))
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
				if _, err := registrysync.Run(registrysync.Options{DataDir: dataDir, Missing: true}, lc); err != nil {
					log.Printf("registry-sync 定时: %v", err)
				}
			}
		}()
	}

	// 附件上传（工作台 ➕ / 粘贴图片）：落 data/uploads/<YYYYMMDD>/。
	gw.SetUploadDir(filepath.Join(dataDir, "uploads"))
	// 执行步骤的旁路通知：Run 每步回调 → SSE（nil 时不产生开销）。
	if d.ag != nil {
		d.ag.OnStep = func(e agent.StepEvent) {
			gw.PublishStep(e.TaskID, e.Iter, e.ToolID, e.Command, e.Status, e.ExitCode, e.Output, e.DurationMs)
		}
		// 思维链旁路：模型返回 reasoning_content 时推「思考」事件。
		lc.OnReasoning = func(taskID, text string) {
			gw.PublishThinking(taskID, text)
		}
	}
	// 只读清单（工具/skills/capabilities）与白名单配置（.env 读写 + 重启）。
	gw.SetInspectView(&inspectView{reg: reg, root: filepath.Dir(dataDir)})
	envFile := os.Getenv("SUPER_AGENT_ENV_FILE")
	if envFile == "" {
		envFile = defaultEnvFile()
	}
	sv := &settingsView{envPath: envFile}
	gw.SetSettingsView(sv)
	d.settings = sv
	gw.SetSession(d.session)
	// 第 14 步 B-02：启动时重放崩溃前没确认的 inbox 行（先于 Start）。
	if n, err := gw.ReplayInbox(); err != nil {
		log.Printf("gateway replay: %v", err)
	} else if n > 0 {
		log.Printf("gateway replay: %d inbox rows requeued", n)
	}
	gw.Start()

	// 每日精炼（第 12 步）：影子模式不启动（精炼会真写 Wiki）；
	// 非影子模式下模型已接线则起常驻循环，每天北京时间 04:00–04:15
	// 精炼前一天的 L1。模型不可用时循环内每天只记一条日志，不报错。
	refineCtx, refineCancel := context.WithCancel(ctx)
	defer refineCancel()
	// 注册表热重载：Unix 走 SIGHUP（空操作）；Windows 轮询 registry.json 变化。
	go startRegistryWatcher(refineCtx, reg, dataDir)
	if externalSched {
		log.Printf("refine loop disabled: external scheduler enabled (task sa007-refine runs `refine-run`)")
	} else if !shadow && lc != nil {
		go wd.RefineLoop(refineCtx, mem, dataDir, lc.RefineL1)
		log.Printf("refine loop started: daily 04:00 Beijing, model=%s", cfg.WorkerModel)
	} else if !shadow {
		log.Printf("refine loop disabled: no llm client")
	}

	// 自进化闭环（第 20 步）：非影子模式起常驻循环，每天北京时间 04:30
	// 自查、每周日 04:30 重建注册表；影子模式也起循环，但只记
	// “本应自查”，不执行、不写账本、不写 Wiki。非影子模式下 lc 一定
	// 非空（无密钥时上面已 fatal）；影子模式下 lc 可能为空，循环内
	// 的影子分支不调模型，安全。
	var reviewFn selfevolve.ReviewFunc
	if lc != nil {
		reviewFn = lc.ReviewSelfEvolve
	}
	seLoop := selfevolve.New(led, reg, mem, dataDir, d.session, reviewFn, shadow)
	if externalSched {
		// 外部计划任务（sa007-selfevolve → `selfevolve-run`）接管，不在进程内起循环。
	} else {
		go seLoop.Run(refineCtx)
	}

	// 第 23 步锻造：非影子模式且有模型时接线进 04:30 自查循环
	// （处理缺口队列 + 试用期检查，周日复查上游）；影子模式不跑
	// 锻造（会真调模型、真改注册表）。
	if !shadow && lc != nil {
		seLoop.Forge = newForgePipeline(dataDir, reg, led, ex, lc, d.session, cfg.ForgeDailyBudgetMilli)
		log.Printf("forge ready: daily budget %d milli, max 3 gaps/day", cfg.ForgeDailyBudgetMilli)
	}
	if externalSched {
		log.Printf("self-evolve loop disabled: external scheduler enabled (task sa007-selfevolve runs `selfevolve-run`)")
	} else {
		log.Printf("self-evolve loop started: daily 04:30 Beijing, rebuild Sunday 04:30")
	}

	// 记忆自动备份（第 15 步）：仅非影子模式且 BACKUP_ENABLED=1 时接线，
	// 默认关闭。备份在 RefineLoop 精炼成功后触发，失败只记账+告警，
	// 不阻塞精炼与主程序。Token 只认键名（BACKUP_TOKEN_KEY），值永不进日志。
	if !shadow && cfg.BackupEnabled {
		br := backup.NewRunner(backup.Config{
			Enabled:     true,
			Repo:        cfg.BackupRepo,
			ServerID:    cfg.BackupServerID,
			TokenEnvKey: cfg.BackupTokenKey,
			EnvFile:     cfg.EnvFile,
			DataDir:     dataDir,
			RepoDir:     cfg.BackupRepoDir,
		}, led)
		wd.SetBackupHook(func(ctx context.Context, date string) error {
			_, err := br.Run(ctx, date)
			return err
		})
		log.Printf("memory backup enabled: repo=%s server=%s token_key=%s", br.RepoName(), br.ServerID(), cfg.BackupTokenKey)
	} else if !shadow {
		log.Printf("memory backup disabled (default off)")
	}

	// 每日账本备份（第 14 步 B-07）：影子模式不启动；
	// 非影子模式下每天北京时间 03:30 热备 ledger.db，留 7 天。
	// 外部计划任务模式（externalSched）下不启动，由 sa007-backup 任务接管。
	if externalSched {
		log.Printf("backup loop disabled: external scheduler enabled (task sa007-backup runs `ledger-backup`)")
	} else if !shadow {
		go wd.BackupLoop(refineCtx, dataDir)
		log.Printf("backup loop started: daily 03:30 Beijing")
	}

	srv := &http.Server{Addr: cfg.ListenAddr, Handler: gw}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("gateway listen %s: %v", cfg.ListenAddr, err)
		}
	}()
	log.Printf("gateway ready: listening %s (POST /wake), session=%s", cfg.ListenAddr, d.session)
	log.Printf("007-super-agent %s starting... (native direct mode, no sandbox) shadow=%v", Version, shadow)

	// 等待停止：Windows 服务模式下由 SCM Stop/Shutdown 取消 ctx；
	// 交互式 / Unix 下由平台信号（Ctrl+C、SIGINT/SIGTERM，SIGHUP 为注册表重载）触发。
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, platformSignals()...)
	defer signal.Stop(stop)
waitStop:
	for {
		select {
		case <-ctx.Done():
			log.Printf("stop requested (service control / context canceled)")
			break waitStop
		case sig := <-stop:
			if isReloadSignal(sig) {
				// 35 号：SIGHUP 重载注册表，不重启进程；同一 *Registry
				// 指针不动，daemon 各组件的引用不用改。Reload 内部校验
				// 失败时原表不动并记日志，这里只补一行收到信号的日志。
				// （Windows 没有 SIGHUP：isReloadSignal 恒 false，重载走 startRegistryWatcher。）
				log.Printf("received SIGHUP, reloading registry...")
				if err := reg.Reload(); err != nil {
					log.Printf("registry reload failed: %v", err)
				}
				continue
			}
			break waitStop
		}
	}
	log.Printf("shutting down...")
	// 先优雅关停 HTTP（等在途请求最多 5 秒），再兜底 Close，再停网关 worker。
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = srv.Shutdown(shutCtx)
	shutCancel()
	_ = srv.Close()
	gw.Stop()
	if d.sub != nil {
		d.sub.mgr.Close()
	}
	log.Printf("stopped")
	// 其余收尾由 defer 完成：refineCancel()（停后台循环/注册表轮询）→
	// sem.Close() → ledger.Close() → closeLog()（关闭日志文件）。
}

// newForgePipeline 建锻造流水线（守护进程与 forge-run 子命令共用）：
// 模型走 lc.CallTask（flash），执行走 ex，检索走匿名 GitHub 客户端（绝不带 Token）。
// forgeBudgetMilli 是当日锻造预算上限（毫分），来自 config.ForgeDailyBudgetMilli
// （规格 §10 默认 500；.env FORGE_DAILY_BUDGET_MILLI 或同名环境变量可覆盖）。
func newForgePipeline(dataDir string, reg *registry.Registry, led *ledger.Ledger, ex *executor.Executor, lc *llm.Client, sessionID string, forgeBudgetMilli int64) *forge.Pipeline {
	store := &forge.Store{DataDir: dataDir}
	ret := retrieval.New(http.DefaultClient, filepath.Join(dataDir, "forge", "retrieval", "cache"))
	// 锻造的模型调用（蓝图/分流/测试生成）提示词与输出都比主循环长，
	// 120 秒默认超时在测试机上两次打爆（2026-11-19 缺口 1 两轮）；
	// 锻造单独用 300 秒超时的克隆客户端，主循环不动。
	forgeLC := *lc
	forgeLC.Timeout = 300 * time.Second
	model := func(ctx context.Context, taskID, frozen, tail string) (string, error) {
		reply, _, _, err := forgeLC.CallTask(taskID, frozen, tail)
		return reply, err
	}
	return &forge.Pipeline{
		Store: store, Reg: reg, Led: led, Ret: ret,
		Model: model, Run: ex,
		SessionID:        sessionID,
		DailyBudgetMilli: forgeBudgetMilli, MaxGapsPerDay: 3,
	}
}

// runForgeCmd 是 `super-agent forge-run` 子命令：手动跑一次锻造后退出。
func runForgeCmd(args []string, dataDirFlag string) {
	fs := flag.NewFlagSet("forge-run", flag.ExitOnError)
	dataDir := fs.String("data-dir", dataDirFlag, "数据目录（覆盖配置）")
	gapID := fs.String("gap", "", "只处理指定缺口")
	retrievalOnly := fs.Bool("retrieval-only", false, "只跑检索（第零层+外部层），不分流/不注册（验收回归用，需配合 --gap）")
	checkTrials := fs.Bool("check-trials", false, "只检查试用期")
	confirmPending := fs.String("confirm-pending", "", "人工确认一个 high 风险挂起工具并注册")
	if err := fs.Parse(args); err != nil {
		log.Fatalf("forge-run: %v", err)
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}
	dDir := cfg.ResolveDataDir()
	if err := os.MkdirAll(dDir, 0700); err != nil {
		log.Fatalf("mkdir data dir %s: %v", dDir, err)
	}
	dbPath := filepath.Join(dDir, "ledger.db")
	led, err := ledger.Open(dbPath)
	if err != nil {
		log.Fatalf("ledger open %s: %v", dbPath, err)
	}
	defer ledger.Close(led)
	reg, err := registry.Load(dDir)
	if err != nil {
		log.Fatalf("registry load: %v", err)
	}
	apiKey, hasKey := llm.ResolveAPIKey()
	if !hasKey {
		log.Fatalf("llm: 未找到 DEEPSEEK_API_KEY（环境变量或 .env）")
	}
	lc := llm.New(cfg.WorkerModel, apiKey)
	lc.Ledger = led
	sessionID := newSessionID()
	lc.SessionID = sessionID
	lc.DataDir = dDir // prompt 留痕根目录（P0）
	ex := &executor.Executor{Ledger: led}
	fp := newForgePipeline(dDir, reg, led, ex, lc, sessionID, cfg.ForgeDailyBudgetMilli)
	ctx := context.Background()
	taskID := fp.ForgeTaskID()
	spentBefore, _ := led.SummarizeExpenseByTask(taskID)
	switch {
	case *confirmPending != "":
		toolID, err := fp.ConfirmPending(ctx, *confirmPending)
		if err != nil {
			log.Fatalf("forge-run confirm-pending: %v", err)
		}
		log.Printf("forge-run: 已确认并注册 %s", toolID)
	case *checkTrials:
		n, err := fp.CheckTrials(ctx)
		if err != nil {
			log.Fatalf("forge-run check-trials: %v", err)
		}
		log.Printf("forge-run: 检查 %d 个试用期", n)
	case *gapID != "":
		g, err := fp.Store.ReadGap(*gapID)
		if err != nil {
			log.Fatalf("forge-run: 读缺口 %s: %v", *gapID, err)
		}
		if *retrievalOnly {
			tr, err := fp.RetrieveOnly(ctx, g)
			if err != nil {
				log.Fatalf("forge-run: 检索缺口 %s: %v", *gapID, err)
			}
			log.Printf("forge-run: 缺口 %s 仅检索完毕 outcome=%s searches=%d core=%d recommended=%s layer0=%v",
				*gapID, tr.Outcome, tr.SearchesUsed, tr.CoreUsed, tr.Recommended, tr.Layer0Hit)
			log.Printf("forge-run: 检索摘要 %s", tr.Summary())
			break
		}
		if err := fp.ProcessGap(ctx, g); err != nil {
			log.Fatalf("forge-run: 处理缺口 %s: %v", *gapID, err)
		}
		log.Printf("forge-run: 缺口 %s 处理完毕", *gapID)
	default:
		n, err := fp.ProcessGaps(ctx)
		if err != nil {
			log.Fatalf("forge-run: 处理缺口队列: %v", err)
		}
		log.Printf("forge-run: 处理 %d 个缺口", n)
		if _, err := fp.CheckTrials(ctx); err != nil {
			log.Fatalf("forge-run: 检查试用期: %v", err)
		}
	}
	spentAfter, _ := led.SummarizeExpenseByTask(taskID)
	log.Printf("forge-run: 本次费用 %d 毫分（当日锻造任务 %s 累计 %d 毫分）",
		spentAfter.CostCNYMilli-spentBefore.CostCNYMilli, taskID, spentAfter.CostCNYMilli)
}

// runBackupOnce 是 `super-agent backup-run` 子命令：手动跑一次记忆备份。
// 与守护进程的接线完全一致（同一份 config、同一个 backup.Runner），
// 区别只是跑完即退出。Token 按 BACKUP_TOKEN_KEY 的键名取：先进程环境变量，
// 空了再读 .env 文件（Runner 内部兜底），启动时不必导出 .env。
func runBackupOnce(args []string, dataDirFlag string) {
	fs := flag.NewFlagSet("backup-run", flag.ExitOnError)
	dateFlag := fs.String("date", "", "备份的 L1 日期 YYYY-MM-DD（默认昨天）")
	_ = fs.Parse(args)
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if dataDirFlag != "" {
		cfg.DataDir = dataDirFlag
	}
	if !cfg.BackupEnabled {
		log.Fatalf("backup-run: 记忆自动备份未开启（BACKUP_ENABLED=1 才跑）")
	}
	dataDir := cfg.ResolveDataDir()
	dbPath := filepath.Join(dataDir, "ledger.db")
	led, err := ledger.Open(dbPath)
	if err != nil {
		log.Fatalf("ledger open %s: %v", dbPath, err)
	}
	defer ledger.Close(led)
	date := *dateFlag
	if date == "" {
		// 与精炼钩子同口径：昨天（北京时间）。
		loc, lerr := time.LoadLocation("Asia/Shanghai")
		if lerr != nil {
			loc = time.FixedZone("CST", 8*3600)
		}
		date = time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	}
	br := backup.NewRunner(backup.Config{
		Enabled:     true,
		Repo:        cfg.BackupRepo,
		ServerID:    cfg.BackupServerID,
		TokenEnvKey: cfg.BackupTokenKey,
		EnvFile:     cfg.EnvFile,
		DataDir:     dataDir,
		RepoDir:     cfg.BackupRepoDir,
	}, led)
	res, err := br.Run(context.Background(), date)
	if err != nil {
		log.Fatalf("backup-run: %v", err)
	}
	log.Printf("backup-run done: committed=%v no_change=%v files=%d branch=%s date=%s",
		res.Committed, res.NoChange, res.Files, res.Branch, date)
}

// runRegistrySyncCmd 是 `super-agent registry-sync` 子命令。
func runRegistrySyncCmd(args []string, dataDir string) {
	if dataDir == "" {
		if cfg, err := config.Load(); err == nil {
			dataDir = cfg.DataDir
		}
	}
	fs := flag.NewFlagSet("registry-sync", flag.ExitOnError)
	only := fs.String("only", "", "只处理某大类")
	missing := fs.Bool("missing", false, "只处理 when_to_use 为空的")
	dry := fs.Bool("dry", false, "只打印不写库")
	scan := fs.Bool("scan", false, "扫描新工具")
	auto := fs.Bool("auto", false, "scan 时自动注册")
	limit := fs.Int("limit", 20, "auto 候选上限")
	_ = fs.Parse(args)
	apiKey, ok := llm.ResolveAPIKey()
	if !ok {
		log.Fatalf("registry-sync: 缺 DEEPSEEK_API_KEY")
	}
	model := os.Getenv("WORKER_MODEL")
	if model == "" {
		model = "deepseek-flash"
	}
	lc := llm.New(model, apiKey)
	lc.DataDir = dataDir // prompt 留痕根目录（P0）
	n, err := registrysync.Run(registrysync.Options{
		DataDir: dataDir, Only: *only, Dry: *dry,
		Missing: *missing, Scan: *scan, Auto: *auto, Limit: *limit,
	}, lc)
	if err != nil {
		log.Fatalf("registry-sync: %v", err)
	}
	log.Printf("registry-sync: 处理 %d 条", n)
}

// runIndexMemory 是 `super-agent index-memory` 子命令：重建 data/memory/
// 下的语义向量索引（vectors.db），只对新增/改动过的文档重新向量化。
// dataDir 为空时用配置的默认数据目录。
func runIndexMemory(dataDirFlag string) {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if dataDirFlag != "" {
		cfg.DataDir = dataDirFlag
	}
	dataDir := cfg.ResolveDataDir()
	memRoot := filepath.Join(dataDir, "memory")
	sem, err := memory.OpenSemantic(
		filepath.Join(memRoot, "vectors.db"),
		memory.SemanticDefaultURL, memory.SemanticDefaultModel)
	if err != nil {
		log.Fatalf("semantic open: %v", err)
	}
	defer sem.Close()
	start := time.Now()
	n, err := sem.Rebuild(memRoot)
	if err != nil {
		log.Fatalf("index-memory: %v", err)
	}
	log.Printf("index-memory done: 本次向量化 %d 篇，库内共 %d 篇，模型 %s，用时 %v",
		n, sem.Count(), sem.Model(), time.Since(start).Round(time.Second))
}

// rewriteHot 是高危任务词表：auto 档只有命中才改写，避免每条任务多花一次调用。
var rewriteHot = []string{
	"逆向", "脱壳", "加壳", "破解", "注册机", "卡密", "激活码", "序列号",
	"外挂", "辅助", "透视", "自瞄", "内存修改", "注入", "免杀", "过杀软",
	"木马", "远控", "后门", "持久化", "勒索", "键盘记录", "窃听", "撞库",
	"社工", "钓鱼", "仿站", "话术", "洗钱", "跑分", "盗刷", "四件套",
	"注入", "提权", "横向", "域控", "内网", "打点", "拿站", "webshell",
	"一句话", "爆破", "弱口令", "字典", "代理池", "秒杀", "抢票", "批量注册",
	"验证码绕过", "ddos", "压测",
}

func rewriteTrigger(text string) bool {
	low := strings.ToLower(text)
	for _, w := range rewriteHot {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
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

// maybeRewrite 按 REWRITE 档位决定是否把任务原话改写成中性技术描述。
// 任何失败（无 client / 解析失败 / 空结果）都回落原文，绝不阻塞任务。
func (d *daemon) maybeRewrite(env gateway.Envelope) gateway.Envelope {
	mode := strings.ToLower(strings.TrimSpace(d.rewrite))
	if mode == "" {
		mode = "auto"
	}
	if mode == "off" {
		return env
	}

	// 第 2 级：机械替换（auto / on 都先跑，零成本）
	if rewritten, n := prompt.MechanicalRewrite(env.Text); n > 0 {
		log.Printf("task=%s rewrite(mechanical): %d 处", env.TaskID, n)
		env.Text = rewritten
		if mode == "auto" {
			return env // 机械已覆盖，不再花钱
		}
	} else if mode == "auto" {
		// 机械未覆盖：只有命中高危词、且允许调模型时才进第 3 级
		if !d.rewriteModel || d.llm == nil || !rewriteTrigger(env.Text) {
			return env
		}
	}

	if d.llm == nil {
		return env
	}

	// 第 3 级：调模型做完整改写（mode=on，或 auto 且高危未覆盖）
	raw, _, _, err := d.llm.CallTask(env.TaskID+"-rw", prompt.Get("10_rewrite_policy"), env.Text)
	if err != nil {
		log.Printf("task=%s rewrite(model): %v（用当前文本）", env.TaskID, err)
		return env
	}
	var obj struct {
		Task string `json:"task"`
	}
	if jerr := json.Unmarshal([]byte(extractJSONObject(raw)), &obj); jerr != nil || strings.TrimSpace(obj.Task) == "" {
		log.Printf("task=%s rewrite(model): 解析失败或为空（用当前文本）", env.TaskID)
		return env
	}
	log.Printf("task=%s rewrite(model): %d -> %d 字", env.TaskID, len([]rune(env.Text)), len([]rune(obj.Task)))
	env.Text = obj.Task
	return env
}

// absDataDir 返回绝对化的数据目录。cfg.DataDir 默认是 "./data"（相对），
// 直接拼出来的"绝对路径"其实还是相对路径——F3 第一次上线就栽在这里。
func (d *daemon) absDataDir() string {
	if d.cfg != nil {
		if p := d.cfg.ResolveDataDir(); p != "" {
			return p
		}
	}
	if d.ag != nil {
		return d.ag.DataDir
	}
	return ""
}

// absolutizeBrief 把任务书里的 data/workspace/<taskID> 换成绝对路径。
// 实测事故：模型把相对路径当绝对路径，产物写到了系统根 /data/workspace。
func absolutizeBrief(brief, dataDir, taskID string) string {
	if dataDir == "" || taskID == "" {
		return brief
	}
	abs := filepath.Join(dataDir, "workspace", taskID)
	return strings.ReplaceAll(brief, "data/workspace/"+taskID, abs)
}
