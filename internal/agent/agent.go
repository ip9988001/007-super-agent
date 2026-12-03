// Package agent 是 007 的主循环：对齐二号的 Step 1 + Step 4。
//
// 二号没有规划器、没有核验器：主模型在正常推理里先判任务类型，
// 要动手/要查历史就先 recall，再一步一步调工具，看到结果再决定
// 下一步。这里就是同一套做法——
//   - 不做事前整张计划（规划器已摘），不做事前核验（核验器已摘）；
//   - 每轮只让模型决定“下一步调哪个工具 / 还是直接交活”，
//     调完把结果喂回去，再决定下一步；
//   - 记忆摘要（Recall 前 3 条）每轮都带上，工具清单只列可执行条目；
//   - 代码层兜底不变：工具可调用性（ResolveTool）、参数拼装
//     （BuildArgv）、产物校验（exit 0 但无输出算失败）。
package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"007-super-agent/internal/executor"
	"007-super-agent/internal/forge"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/llm"
	"007-super-agent/internal/memory"
	"007-super-agent/internal/registry"
	"007-super-agent/internal/triage"
)

// ModelCallFunc 与 llm.Client.CallTask 同签名：
// 冻结提示词（A 区，可命中缓存）+ 当轮尾巴，返回模型原话与 token 数。
type ModelCallFunc func(taskID, frozen, tail string) (reply string, tokensIn, tokensOut int64, err error)

// ModelCallCarryoverFunc 与 llm.Client.CallTaskCarryover 同签名：
// 冻结提示词（A 区）+ 换页摘要（A2 区）+ 当轮尾巴。翻新后主循环走这个，
// 摘要每轮都带上；没接线时（nil）摘要改走 history，不丢内容。
type ModelCallCarryoverFunc func(taskID, frozen, carryover, tail string) (reply string, tokensIn, tokensOut int64, err error)

// SummarizeFunc 是翻新摘要的模型调用：素材 → 接续摘要正文。
// 失败返回错误，调用方按降级策略处理，绝不因此杀任务。
type SummarizeFunc func(ctx context.Context, taskID, material string) (string, error)

// MaxConsecutiveFailures 是“卡住”判定：连续多少轮工具调用失败或无产出，
// 就认定模型卡住了、停下来综合已有成果。不是步数上限——
// 能产出成果的任务想跑多少轮就跑多少轮，只有卡住才停。
// MaxIter 是最后防线（防模型永不交活的极端死循环），设得很高，
// 正常任务碰不到它；碰到了说明模型出了问题，停下来上报。
// DefaultTimeBudget 是单任务时间预算（资源护栏，不是能力上限）：
// 复杂调研 5-10 分钟够用；900 秒给足余量，到点就停下来综合手头成果，
// 不让一个开放式任务无限烧下去。正常任务 1-3 分钟就完，碰不到它。
const MaxConsecutiveFailures = 5
const DefaultMaxIter = 200
const DefaultTimeBudget = 900 * time.Second

// MaxRolloverPerRun 是每任务最多翻新次数（防循环护栏）：
// 峰值水位每超一次阈值翻新一次，最多 2 次；第 3 次超了也不翻，
// 直接跑完——翻新是省 token 的手段，不是无限续命的口子。
const MaxRolloverPerRun = 2

// TailDigestRounds 是摘要失败时的降级口径：取最近 6 轮原文直拼
// （照三号 tailDigest），截到 6000 字。模型两次都写不出摘要时顶上。
const TailDigestRounds = 6

// Agent 是主循环：一次 Run 跑完一个多步任务。
type Agent struct {
	Call              ModelCallFunc // 只用 flash（worker 模型），不用 reasoner
	Reg               *registry.Registry
	Led               *ledger.Ledger
	Ex                *executor.Executor
	DataDir           string // 产物落盘根目录（artifacts/<taskID>/）
	SessionID         string
	Forge             *forge.Store           // 第 23 步缺口检测：nil 时关闭
	MaxIter           int                    // 0 时用 DefaultMaxIter（最后防线，不是能力上限）
	TimeBudget        time.Duration          // 0 时用 DefaultTimeBudget（时间护栏）
	Mem               *memory.Store          // 记忆库：翻新留底用；nil 时不翻新（只记水位）
	Summarize         SummarizeFunc          // 翻新摘要调用；nil 时直接走机械降级
	CallCarryover     ModelCallCarryoverFunc // 带 A2 换页摘要的模型调用；nil 时摘要改走 history
	RolloverThreshold int64                  // 翻新阈值（累计 token）；<=0 用 memory.RolloverThreshold
	FileCache         *FileCache             // 跨任务读缓存：nil 时关闭（测试默认关闭）
	Sessions          *SessionStore          // 跨任务会话存取：nil 时关闭（测试默认关闭）
}

// Action 是模型每轮的决定：调一个工具，或直接交活。
type Action struct {
	Action      string   `json:"action"` // "tool"、"answer" 或 "expand"（三层懒加载导航）
	ToolID      string   `json:"tool_id,omitempty"`
	Inputs      []string `json:"inputs,omitempty"`
	Text        string   `json:"text,omitempty"`
	Category    string   `json:"category,omitempty"`    // expand 用：一级大类
	Subcategory string   `json:"subcategory,omitempty"` // expand 用：二级子类
}

// stepRecord 是一轮工具调用及其结果，喂给下一轮做决定。
type stepRecord struct {
	ToolID   string
	Inputs   []string
	ExitCode int
	Status   string
	Output   string // stdout 末尾（截断后），供模型判断
	NoOutput bool   // exit 0 但无任何输出：算失败，模型要换招
	ArtFile  string // 该步全文产物 step-<n>.txt 的路径（没落盘的步骤为空）
}

// fileCacheEntry 是文件缓存：记录某文件上次被读时的修改时间、大小和步号。
// 同一任务里再次读到同一文件且 mtime+大小都没变，就只留一行短占位，不再重发内容。
type fileCacheEntry struct {
	mtimeNano int64
	size      int64
	step      int
}

// RunResult 是 Run 的交活：最终回复文本 + 任务状态。
type RunResult struct {
	ReplyDraft     string
	Status         string // done / partial / max_iterations / agent_error
	CompletedSteps int
}

// agentPromptHead 是主循环的冻结提示词（放 A 区，内容固定才能命中缓存）。
// 对齐二号 Step 1（判任务 + 按需检索，记忆摘要已在尾巴里）与 Step 4（执行）。
const agentPromptHead = `你是 007 超级 Agent。按二号的办法做事：先看任务，再一步一步调工具，看到结果再决定下一步。不要一次规划全部步骤。
只输出一个 JSON 对象，不要任何解释、不要 markdown 代码围栏。对象格式三选一：
{"action":"expand","category":"fetch"}
{"action":"expand","category":"fetch","subcategory":"browser"}
{"action":"tool","tool_id":"cap-fetch-curl-jq","inputs":["-sS","-L","https://example.com"]}
{"action":"answer","text":"……（任务的最终回复，直接写给用户）"}
工具是三层懒加载，不是一次全摊开：
- 第一级（下面只列 9 个大类）：先定大类。不知道用哪个大类，就挑最可能的一个展开看看。
- 第二级：expand 某大类后，看到它下面的子类（每个一句话说明）与该大类的完整说明，再挑一个子类展开。
- 第三级：expand 某子类后，看到它下面的工具（每个有完整英文描述），再挑一个工具调。
- 展开（expand）只是导航，不算干活、不花钱；调工具（tool）才真正干活。展开后看到的列表只在下一轮出现一次，接着挑就行；之后“已跑步骤”里只留一行摘要（带工具 ID），忘了描述可以重新展开。
- 已经知道 tool_id 时不用展开，直接调工具。
规则：
- 记忆优先：如果下面“相关记忆摘要”里已经有这道题的答案或关键结论（比如 wiki 里有现成的逆向方案、踩过的坑），优先用它，只补必要的验证，不要从零重新推导。记忆里有的结论直接引用，不用再去现查；
- 分析/调研类任务：先调查，再把结论写成一个交付文件（用写文件工具或 python 写到工作目录的 report.md），最后用 action=answer 给出摘要并说明文件在哪。不要只在心里分析、只在对话里说，必须落盘成文，否则等于零交付；
- 任务做完了就 action=answer，把结果写进 text，不要再调工具；不确定做没做完就再调一个工具确认，不要猜；
- 一步只调一个工具；但一个 cap-ops-bash 调用里可以干很多事（循环、管道），算一个工具、一次调用；tool_id 只能从展开后看到的工具清单里挑，清单外的不许编；不知道调哪个就先展开最可能的大类看看，不要猜 tool_id；
- 批量活先想 bash：如果同一件事要重复做 3 次以上（比如查多个工具、读多个文件、跑多条命令、抓多个网页），先想能不能用 cap-ops-bash 一条命令干完——一条命令里可以写 for 循环、管道、重定向，一次跑完。cap-ops-bash 的 inputs 就是一整条 shell 命令，这是唯一一个 inputs 里能写 shell 语法的工具。命令太长（超过 20 行）或要反复用的，才写成脚本文件再跑；
- inputs 的每个字符串就是命令行上的一个参数（argv 的一个元素），执行时直接拼在工具名后面、不经过 shell：不要写 shell 语法（cap-ops-bash 除外，它的 inputs 就是一整条 shell 命令）——不要写管道 |、重定向 > >>、分号 ;、&&、$变量、for 循环、反引号，也不要在 inputs 里再写一遍工具名；需要落盘文件时，把绝对路径当参数传给工具（比如 --out /绝对路径/文件），不要写重定向；路径直接写绝对路径，不要用 $变量缩写；
- 不确定的命令先跑 --help 确认用法，不要编参数（比如 playwright screenshot 没有 --out 这个选项，编了会直接报错）；
- 抓网页 HTML 时要带全套浏览器请求头（Accept、Accept-Language、Sec-Fetch-* 等），只带 User-Agent 常被回 40 字节空壳或验证页；拿到验证页（Cloudflare Turnstile、验证码、challenge）或空壳时，换反检测工具再抓——camoufox（反检测浏览器）或 scrapling 的 stealthy_fetch（TLS 指纹伪装），不要在空壳上反复试普通抓取；
- 工具返回失败（exit 非 0、无输出、参数报错）时，先看错误信息换个招再试，不要原样重发同一条命令；同一工具连续失败两次就换别的工具；同一条命令失败了就不要再发一模一样的；
- 引用历史结论、经验、教训时，只引用下面“相关记忆摘要”里有的，不在其中的不要编造。
- 你改不了自己的配置，也改不了自己代码里的运行参数（比如翻新阈值、开关这类数）；改配置要用户手动改 .env 并重启，遇到这类要求直接说清楚、不要动手改。
`

// New 建一个主循环。调用方负责把 Call 接到真实模型
// （生产：llm.New(cfg.WorkerModel, key).CallTask，只用 flash）。
func New(call ModelCallFunc, reg *registry.Registry, led *ledger.Ledger, ex *executor.Executor, dataDir, sessionID string) *Agent {
	return &Agent{
		Call: call, Reg: reg, Led: led, Ex: ex,
		DataDir: dataDir, SessionID: sessionID,
		MaxIter: DefaultMaxIter,
	}
}

// extractJSON 取最外层 JSON 对象（模型常在 JSON 外包一层解释文字）。
func extractJSON(s string) string {
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end < 0 || end < start {
		return s
	}
	return s[start : end+1]
}

// parseAction 解析模型一轮的决定；非法 JSON 返回错误。
func parseAction(reply string) (Action, error) {
	var a Action
	if err := json.Unmarshal([]byte(extractJSON(reply)), &a); err != nil {
		return a, fmt.Errorf("agent: 决定非法 JSON: %w", err)
	}
	if a.Action != "tool" && a.Action != "answer" && a.Action != "expand" {
		return a, fmt.Errorf("agent: 未知 action %q", a.Action)
	}
	if a.Action == "tool" && a.ToolID == "" {
		return a, fmt.Errorf("agent: tool 决定缺 tool_id")
	}
	if a.Action == "expand" && a.Category == "" {
		return a, fmt.Errorf("agent: expand 决定缺 category")
	}
	return a, nil
}

// categoryList 是懒加载第一级：9 个大类，每类只给首句摘要。
// 模型先定大类，再 expand 展开。
func (a *Agent) categoryList() string {
	var b strings.Builder
	b.WriteString("工具大类（9 个，先挑一个展开看子类）：\n")
	for _, c := range a.Reg.CategoryMetas() {
		desc := registry.FirstSentence(c.Description)
		if desc == "" {
			desc = c.Name
		}
		fmt.Fprintf(&b, "- %s: %s\n", c.ID, desc)
	}
	return b.String()
}

// subcategoryList 是懒加载第二级：某大类的全文说明 + 它的子类（每类首句摘要）。
func (a *Agent) subcategoryList(category string) (string, error) {
	desc := a.Reg.CategoryDescription(category)
	if desc == "" {
		return "", fmt.Errorf("agent: 未知大类 %q", category)
	}
	subs := a.Reg.SubcategoriesOf(category)
	if len(subs) == 0 {
		return "", fmt.Errorf("agent: 大类 %q 下没有子类", category)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "大类 %s 说明：\n%s\n子类（挑一个展开看工具）：\n", category, desc)
	for _, s := range subs {
		d := registry.FirstSentence(s.Description)
		if d == "" {
			d = s.ID
		}
		fmt.Fprintf(&b, "- %s: %s\n", s.ID, d)
	}
	return b.String(), nil
}

// toolList 是懒加载第三级：某子类的全文说明 + 它的工具（完整英文描述）。
// 只列可调的（available 且可执行且探针未失败），与 CompactToolList 同一口径。
func (a *Agent) toolList(category, subcategory string) (string, error) {
	desc := a.Reg.SubcategoryDescription(category, subcategory)
	if desc == "" {
		return "", fmt.Errorf("agent: 未知子类 %q/%q", category, subcategory)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "子类 %s/%s 说明：\n%s\n工具（挑一个调）：\n", category, subcategory, desc)
	listed := 0
	for _, e := range a.Reg.EntriesByCategory(category) {
		if e.Subcategory != subcategory {
			continue
		}
		if !e.Available || !e.Executable() || a.Reg.ProbeFailed(e.ToolID) {
			continue
		}
		fmt.Fprintf(&b, "- %s: %s\n", e.ToolID, e.OneLiner)
		listed++
	}
	if listed == 0 {
		return "", fmt.Errorf("agent: 子类 %q/%q 下没有可用工具", category, subcategory)
	}
	return b.String(), nil
}

// buildTail 拼当轮尾巴：任务 + 记忆摘要 + 已跑步骤的结果。
// pendingListing 是上一轮刚展开的完整列表（只展示一次）：模型展开后需要
// 在下一轮看到完整描述才能挑工具，但列表不进 history 全文——history 里
// 只留一行带 ID 的摘要，否则每轮都把几千字的列表重发一遍，提示词爆炸。
func buildTail(taskText, memSummary string, history []stepRecord, pendingListing string) string {
	var b strings.Builder
	b.WriteString("任务：")
	b.WriteString(taskText)
	b.WriteString("\n")
	if memSummary != "" {
		b.WriteString(memSummary)
		b.WriteString("\n")
	}
	if len(history) > 0 {
		b.WriteString("已跑步骤（按顺序，看结果再决定下一步）：\n")
		for i, s := range history {
			out := s.Output
			if s.NoOutput {
				out = "（exit 0 但没有任何输出，等于没拿到东西）"
			}
			fmt.Fprintf(&b, "%d. %s %v → exit=%d status=%s\n   结果：%s\n", i+1, s.ToolID, s.Inputs, s.ExitCode, s.Status, out)
		}
	} else {
		b.WriteString("还没跑过任何工具。\n")
	}
	if pendingListing != "" {
		b.WriteString("刚展开的列表（只看这一次，挑一个工具调或继续展开）：\n")
		b.WriteString(pendingListing)
		b.WriteString("\n")
	}
	b.WriteString("下一步只输出一个 JSON 对象。")
	return b.String()
}

// expandSummary 给展开步骤在 history 里留一行摘要：只记展开了什么、
// 看到了哪些 ID，不贴完整描述。模型已经在展开后的那轮看过完整列表，
// 之后凭 ID 就能调工具，不需要每轮重看描述。
func (a *Agent) expandSummary(category, subcategory string) string {
	if subcategory == "" {
		subs := a.Reg.SubcategoriesOf(category)
		ids := make([]string, 0, len(subs))
		for _, s := range subs {
			ids = append(ids, s.ID)
		}
		return fmt.Sprintf("展开 %s：子类 %s（共 %d 个）", category, strings.Join(ids, "、"), len(ids))
	}
	var ids []string
	for _, e := range a.Reg.EntriesByCategory(category) {
		if e.Subcategory != subcategory {
			continue
		}
		if !e.Available || !e.Executable() || a.Reg.ProbeFailed(e.ToolID) {
			continue
		}
		ids = append(ids, e.ToolID)
	}
	return fmt.Sprintf("展开 %s/%s：工具 %s（共 %d 个）", category, subcategory, strings.Join(ids, "、"), len(ids))
}

// synthesizePromptHead 是综合撰稿的冻结提示词：只写结论和分析，不写执行日志。
const synthesizePromptHead = `你是 007 的综合撰稿人。根据下面的调查记录，写一份结构化的分析报告，直接输出报告全文（markdown），不要任何解释、不要代码围栏。
要求：
- 只写调查记录里有的结论和证据，不要编造；没有证据的写“未验证/推测”，不要写成事实；
- 报告结构：开头一段 200 字以内摘要；然后功能清单（逐项列出，每项注明证据来源）；然后实现原理（逐项说明）；然后复刻方案（模块划分、关键接口、技术选型、难点）；最后未验证的假设与下一步；
- 不要写执行日志、不要罗列步骤、不要贴大段原始 HTML，只写结论和分析。
`

// needsReport 判调查后是否还缺一份交付报告：
// 用过抓取/分析类工具且工作目录里还没有 report.md，就缺。
func (a *Agent) needsReport(taskID string, history []stepRecord) bool {
	if _, err := os.Stat(filepath.Join(a.WorkDir(taskID), "report.md")); err == nil {
		return false
	}
	for _, s := range history {
		if s.Status != "success" {
			continue
		}
		for _, p := range []string{"cap-fetch-", "cap-ops-", "cap-code-", "cap-design-", "cap-seo-", "cap-graph-", "cap-rea-"} {
			if strings.HasPrefix(s.ToolID, p) {
				return true
			}
		}
	}
	return false
}

// trailingFailures 返回 history 末尾连续失败的步数：
// 成功且有产出的步骤会打断连续计数；失败、无产出都算失败。
func trailingFailures(history []stepRecord) int {
	n := 0
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Status == "success" && !history[i].NoOutput {
			break
		}
		n++
	}
	return n
}

// synthesize 根据调查记录写一份分析报告，落盘到工作目录 report.md，
// 同时作为 reply.md 返回。只调一次模型，失败则返回错误。
func (a *Agent) synthesize(ctx context.Context, taskID, taskText, memSummary string, history []stepRecord, artDir string, carryover string) (string, error) {
	var b strings.Builder
	b.WriteString("任务：")
	b.WriteString(taskText)
	b.WriteString("\n")
	if memSummary != "" {
		b.WriteString(memSummary)
		b.WriteString("\n")
	}
	// 翻新过：把接续摘要放最前面，综合时前半段上下文不丢。
	// （history 路径下摘要已在 history[0] 里，carryover 为空，不重复。）
	if carryover != "" {
		b.WriteString("【上一段会话的接续摘要】\n")
		b.WriteString(carryover)
		b.WriteString("\n")
	}
	b.WriteString("调查记录（只含成功的步骤，按顺序）：\n")
	total := 0
	for i, s := range history {
		if s.Status != "success" {
			continue
		}
		// 优先读该步的全文产物（比 500 字摘要完整）。
		// 用记录里记的 ArtFile，不用 i+1 猜——翻新后 history 从 0 重计，
		// i+1 会指到翻新前的旧文件；没落盘的步骤（展开/报错）用 Output。
		full := ""
		if s.ArtFile != "" {
			if data, err := os.ReadFile(s.ArtFile); err == nil {
				full = string(data)
			}
		}
		if full == "" {
			full = s.Output
		}
		if len([]rune(full)) > 2000 {
			full = string([]rune(full)[:2000])
		}
		fmt.Fprintf(&b, "【步骤 %d】%s %v\n%s\n", i+1, s.ToolID, s.Inputs, full)
		total += len([]rune(full))
		if total > 12000 {
			break
		}
	}
	reply, _, _, err := a.Call(taskID, synthesizePromptHead, b.String())
	if err != nil {
		return "", fmt.Errorf("agent: 综合调用失败: %w", err)
	}
	// 综合输出是 markdown 全文，直接用原文；只去掉模型可能包的围栏。
	report := strings.TrimSpace(reply)
	if strings.HasPrefix(report, "```") {
		report = strings.TrimPrefix(report, "```markdown")
		report = strings.TrimPrefix(report, "```")
		report = strings.TrimSuffix(strings.TrimSpace(report), "```")
		report = strings.TrimSpace(report)
	}
	wd := a.WorkDir(taskID)
	if err := os.MkdirAll(wd, 0o755); err != nil {
		return "", fmt.Errorf("agent: 建工作目录失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(wd, "report.md"), []byte(report), 0o600); err != nil {
		return "", fmt.Errorf("agent: 写 report.md 失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(artDir, "reply.md"), []byte(report), 0o600); err != nil {
		return "", fmt.Errorf("agent: 写 reply.md 失败: %w", err)
	}
	return report, nil
}

// truncateRunes 按字符截断（防中文从字节中间劈开），超长只取前 n 个字符。
func truncateRunes(s string, n int) string {
	if n < 0 {
		n = 0
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// rolloverThreshold 返回本次 Run 的翻新阈值：字段 >0 用字段，
// 否则用 memory.RolloverThreshold（300000）。环境变量 SESSION_ROLLOVER_TOKENS
// 由 main.go 在启动时读进字段，测试时直接改字段。
func (a *Agent) rolloverThreshold() int64 {
	if a.RolloverThreshold > 0 {
		return a.RolloverThreshold
	}
	return memory.RolloverThreshold
}

// callRound 调一轮模型：有换页摘要且接了 A2 调用时走 A2 区，
// 否则走普通调用。重试也走这个，保证摘要每轮都在。
func (a *Agent) callRound(taskID, frozen, carryover, tail string) (string, int64, int64, error) {
	if carryover != "" && a.CallCarryover != nil {
		return a.CallCarryover(taskID, frozen, carryover, tail)
	}
	return a.Call(taskID, frozen, tail)
}

// buildSummaryMaterial 把 history 与本段全部轮次拼成摘要素材：目标 + 上一段摘要
// + 本段全部轮次 + 最近步骤。history[0] 若是翻新记录（ToolID “rollover”），
// 它的 Output 就是上一段摘要，不再当步骤渲染。超限时从最旧的开始丢：目标行
// 与上一段摘要不丢（不断链），本任务步骤在最后、最先保留，中间轮次从最旧的
// 开始砍（与 buildDirectSummaryMaterial 同款预算截断）。
func (a *Agent) buildSummaryMaterial(taskText, prevCarryover string, history []stepRecord, rounds []SessionRound) string {
	var b strings.Builder
	fmt.Fprintf(&b, "当前目标：%s\n", taskText)
	start := 0
	if prevCarryover == "" && len(history) > 0 && history[0].ToolID == "rollover" {
		prevCarryover = history[0].Output
		start = 1
	}
	if prevCarryover != "" {
		b.WriteString("上一段接续摘要：\n" + prevCarryover + "\n")
	}
	if len(rounds) > 0 {
		b.WriteString("本段历史轮次：\n")
	}
	lines := make([]string, 0, len(rounds)+len(history)-start)
	for i, r := range rounds {
		lines = append(lines, fmt.Sprintf("第 %d 轮 %s（%s，%d+%d token）：任务：%s\n回复：%s",
			i+1, r.TS.Format("2006-01-02 15:04"), r.TaskID, r.TokensIn, r.TokensOut,
			strings.TrimPrefix(r.TaskText, "直接回答，不用调工具、不写报告。\n"), r.Reply))
	}
	for i := start; i < len(history); i++ {
		s := history[i]
		out := s.Output
		if s.NoOutput {
			out = "（exit 0 但没有任何输出，等于没拿到东西）"
		}
		lines = append(lines, fmt.Sprintf("第 %d 步（%s %v，exit=%d，%s）：%s", i+1, s.ToolID, s.Inputs, s.ExitCode, s.Status, out))
	}
	head := b.String()
	budget := llm.MaxSummaryMaterialRunes - len([]rune(head))
	if budget < 0 {
		budget = 0
	}
	// 从尾部往前取，凑满 budget（至少留一行）：本任务步骤在最后、最先保留，
	// 中间轮次从最旧的开始砍。
	keep := []string{}
	used := 0
	for i := len(lines) - 1; i >= 0; i-- {
		n := len([]rune(lines[i])) + 1
		if used+n > budget && len(keep) > 0 {
			break
		}
		keep = append([]string{lines[i]}, keep...)
		used += n
		if used >= budget {
			break
		}
	}
	for _, ln := range keep {
		b.WriteString(ln + "\n")
	}
	return b.String()
}

// buildDirectSummaryMaterial 把 rounds 拼成摘要素材：目标 + 上一段摘要 + 最近几轮。
// 与 buildSummaryMaterial 同形，只换输入：SessionRound 没有工具步骤字段，
// 每轮按 FormatRounds 的格式串拼成两行单元。超限时从最旧的轮次开始丢，
// 目标行与上一段摘要不丢（不断链），只取最近的轮次凑满 20000 字。
func (a *Agent) buildDirectSummaryMaterial(taskText, prevCarryover string, rounds []SessionRound) string {
	goal := strings.TrimPrefix(taskText, "直接回答，不用调工具、不写报告。\n")
	head := "当前目标：" + goal + "\n"
	if prevCarryover != "" {
		head += "上一段接续摘要：\n" + prevCarryover + "\n"
	}
	units := make([]string, 0, len(rounds))
	for i, r := range rounds {
		units = append(units, fmt.Sprintf("第 %d 轮 %s（%s，%d+%d token）：任务：%s\n回复：%s",
			i+1, r.TS.Format("2006-01-02 15:04"), r.TaskID, r.TokensIn, r.TokensOut,
			strings.TrimPrefix(r.TaskText, "直接回答，不用调工具、不写报告。\n"), r.Reply))
	}
	if len(units) > 0 {
		head += "最近几轮：\n"
	}
	budget := llm.MaxSummaryMaterialRunes - len([]rune(head))
	if budget < 0 {
		budget = 0
	}
	// 从尾部往前取，凑满 budget（至少留一个单元）。
	keep := []string{}
	used := 0
	for i := len(units) - 1; i >= 0; i-- {
		n := len([]rune(units[i])) + 1
		if used+n > budget && len(keep) > 0 {
			break
		}
		keep = append([]string{units[i]}, keep...)
		used += n
		if used >= budget {
			break
		}
	}
	var b strings.Builder
	b.WriteString(head)
	for _, u := range keep {
		b.WriteString(u + "\n")
	}
	return b.String()
}

// tailDigestFallback 是摘要失败时的降级：最近 6 轮原文直拼（照三号 tailDigest），
// 截到 6000 字。模型两次都写不出摘要时顶上，任务继续跑。
func (a *Agent) tailDigestFallback(history []stepRecord) string {
	if len(history) == 0 {
		return "（会话无内容）"
	}
	start := 0
	if len(history) > TailDigestRounds {
		start = len(history) - TailDigestRounds
	}
	var b strings.Builder
	b.WriteString("最近 6 轮原文（摘要模型两次失败，降级顶上）：\n")
	for i := start; i < len(history); i++ {
		s := history[i]
		out := s.Output
		if s.NoOutput {
			out = "（exit 0 但没有任何输出，等于没拿到东西）"
		}
		fmt.Fprintf(&b, "- 第 %d 步 %s %v → exit=%d %s：%s\n", i+1, s.ToolID, s.Inputs, s.ExitCode, s.Status, out)
	}
	return truncateRunes(b.String(), memory.MaxSummaryRunes)
}

// tailDigestRoundsFallback 是摘要失败时的 rounds 版降级：最近 6 轮原文直拼，
// 截到 6000 字。首行标记与 tailDigestFallback 逐字相同，defer 的 origin
// 判定靠它识别降级产物。
func (a *Agent) tailDigestRoundsFallback(rounds []SessionRound) string {
	if len(rounds) == 0 {
		return "（会话无内容）"
	}
	start := 0
	if len(rounds) > TailDigestRounds {
		start = len(rounds) - TailDigestRounds
	}
	var b strings.Builder
	b.WriteString("最近 6 轮原文（摘要模型两次失败，降级顶上）：\n")
	for i := start; i < len(rounds); i++ {
		r := rounds[i]
		fmt.Fprintf(&b, "- 第 %d 轮 %s（%s，%d+%d token）：任务：%s；回复：%s\n",
			i+1, r.TS.Format("2006-01-02 15:04"), r.TaskID, r.TokensIn, r.TokensOut,
			strings.TrimPrefix(r.TaskText, "直接回答，不用调工具、不写报告。\n"), r.Reply)
	}
	return truncateRunes(b.String(), memory.MaxSummaryRunes)
}

// maybeRollover 判一次水位：峰值超阈值、history 非空、接了记忆库时翻新。
// G3-4 号：素材改全段——本段全部轮次（Rounds(sessID, 0)）+ 本任务步骤。
// 先调模型写摘要（最多 2 次），两次失败降级为最近 6 轮原文；
// 摘要 + 原文路径写进换页链留底。成功返回接续摘要（进 A2 区）与 true。
// 任何一步失败只记日志、返回 false——失败绝不杀任务，旧 history 照跑。
// prevCarryover 是上一段接续摘要（第二次翻新时不断链）；A2 没接线时
// （CallCarryover 为 nil）摘要改走 history，prevCarryover 为空。
func (a *Agent) maybeRollover(ctx context.Context, taskID, taskText string, peak int64, history []stepRecord, prevCarryover string, rounds []SessionRound) (string, bool) {
	if a.Mem == nil || peak <= a.rolloverThreshold() || len(history) == 0 {
		return "", false
	}
	material := a.buildSummaryMaterial(taskText, prevCarryover, history, rounds)
	summary := ""
	if a.Summarize != nil {
		for attempt := 1; attempt <= 2; attempt++ {
			out, err := a.Summarize(ctx, taskID, material)
			if err == nil && strings.TrimSpace(out) != "" {
				summary = out
				break
			}
			log.Printf("agent task=%s 翻新摘要第 %d 次失败: %v", taskID, attempt, err)
		}
	}
	fallback := false
	if summary == "" {
		summary = a.tailDigestFallback(history)
		fallback = true
	}
	// 接续摘要 + 原文路径：step-<n>.txt 全文在盘上，需要时模型可直接读回。
	artDir := filepath.Join(a.DataDir, "artifacts", taskID)
	carryover := "【上一段会话的接续摘要】\n" + summary + "\n【上一段会话完整原文】" + artDir + "（step-<n>.txt 全文）需要时可直接读回"
	if _, err := a.Mem.StoreCarryover(carryover); err != nil {
		log.Printf("agent task=%s 翻新留底失败: %v（继续用旧历史跑）", taskID, err)
		return "", false
	}
	if fallback {
		log.Printf("agent task=%s 翻新：水位 %d 超阈值 %d，摘要模型两次失败、已降级最近 6 轮原文", taskID, peak, a.rolloverThreshold())
	} else {
		log.Printf("agent task=%s 翻新：水位 %d 超阈值 %d，摘要 %d 字", taskID, peak, a.rolloverThreshold(), len([]rune(summary)))
	}
	return carryover, true
}

// maybeRolloverDirect 是 DIRECT 轮的翻新总入口：history 为空时旧入口门禁
// （:529）放过，改走 rounds 版。素材从最近 6 轮历史里摘，原文指针指向
// 旧段历史文件（DIRECT 轮没有 step-<n>.txt）。任何一步失败只记日志、
// 返回 false——失败绝不杀任务，旧历史照跑。
func (a *Agent) maybeRolloverDirect(ctx context.Context, taskID, taskText string, water int64, prevCarryover string, rounds []SessionRound, origPath string) (string, bool) {
	if a.Mem == nil || water <= a.rolloverThreshold() || len(rounds) == 0 {
		return "", false
	}
	material := a.buildDirectSummaryMaterial(taskText, prevCarryover, rounds)
	summary := ""
	if a.Summarize != nil {
		for attempt := 1; attempt <= 2; attempt++ {
			out, err := a.Summarize(ctx, taskID, material)
			if err == nil && strings.TrimSpace(out) != "" {
				summary = out
				break
			}
			log.Printf("agent task=%s 直接答翻新摘要第 %d 次失败: %v", taskID, attempt, err)
		}
	}
	fallback := false
	if summary == "" {
		summary = a.tailDigestRoundsFallback(rounds)
		fallback = true
	}
	// 接续摘要 + 原文路径：DIRECT 轮没有 step-<n>.txt，全文在旧段历史文件里。
	carryover := "【上一段会话的接续摘要】\n" + summary + "\n【上一段会话完整原文】" + origPath + "（会话历史全文，每行一轮）需要时可直接读回"
	if _, err := a.Mem.StoreCarryover(carryover); err != nil {
		log.Printf("agent task=%s 直接答翻新留底失败: %v（继续用旧历史跑）", taskID, err)
		return "", false
	}
	if fallback {
		log.Printf("agent task=%s 直接答翻新：水位 %d 超阈值 %d，摘要模型两次失败、已降级最近 6 轮原文", taskID, water, a.rolloverThreshold())
	} else {
		log.Printf("agent task=%s 直接答翻新：水位 %d 超阈值 %d，摘要 %d 字", taskID, water, a.rolloverThreshold(), len([]rune(summary)))
	}
	return carryover, true
}

// readToolPath 判断这一步是不是读文件工具（cap-ops-read / cap-ops-lean-ctx）
// 且 inputs[0] 是已存在的文件，返回绝对路径。
// 只有这两个工具的 inputs[0] 是文件路径；cap-ops-bash 的 inputs[0] 是整条
// shell 命令、cap-ops-edit 是写文件，都不能走读缓存。
// cap-ops-lean-ctx 取行窗口时 inputs[0] 是 "lines"，不是路径，
// 拼出来的路径不存在，同样不命中——与单任务缓存同一口径。
func (a *Agent) readToolPath(taskID string, act Action) (string, bool) {
	if act.Action != "tool" || len(act.Inputs) == 0 {
		return "", false
	}
	if act.ToolID != "cap-ops-read" && act.ToolID != "cap-ops-lean-ctx" {
		return "", false
	}
	cand := act.Inputs[0]
	if !filepath.IsAbs(cand) {
		cand = filepath.Join(a.WorkDir(taskID), cand)
	}
	if fi, err := os.Stat(cand); err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	return cand, true
}

// writeFailureReply 写一份失败回执到 artDir/reply.md（G1-1 号 / 6 号共用）：
// 只在 reply.md 不存在时写，绝不覆盖已有回执（刹车后综合报告、真回执都在先）；
// 写盘失败只记日志，不覆盖原错误。内容三段：失败原因原文、已跑步骤清单、
// 已落盘产物路径。gateway 的 panic 分支经导出的 WriteFailureReply 复用同一份
// 写盘逻辑，文案以这里为准，不另写一份（防两份 drift）。
func writeFailureReply(taskID, artDir string, err error, history []stepRecord) {
	if err == nil {
		return
	}
	replyPath := filepath.Join(artDir, "reply.md")
	if _, statErr := os.Stat(replyPath); statErr == nil {
		return // 已有回执，不覆盖
	}
	var b strings.Builder
	b.WriteString("任务执行失败，未能完成。\n\n【失败原因】\n")
	b.WriteString(err.Error())
	b.WriteString("\n\n【已跑步骤】\n")
	if len(history) == 0 {
		b.WriteString("未跑任何步骤。\n")
	} else {
		for i, s := range history {
			fmt.Fprintf(&b, "%d. %s %v → exit=%d status=%s\n", i+1, s.ToolID, s.Inputs, s.ExitCode, s.Status)
		}
	}
	b.WriteString("\n【已落盘产物】\n")
	arts := []string{}
	for _, s := range history {
		if s.ArtFile != "" {
			arts = append(arts, s.ArtFile)
		}
	}
	if entries, rerr := os.ReadDir(artDir); rerr == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasPrefix(e.Name(), "step-") {
				p := filepath.Join(artDir, e.Name())
				found := false
				for _, a := range arts {
					if a == p {
						found = true
						break
					}
				}
				if !found {
					arts = append(arts, p)
				}
			}
		}
	}
	if len(arts) == 0 {
		b.WriteString("无已落盘产物。\n")
	} else {
		for _, a := range arts {
			b.WriteString(a + "\n")
		}
	}
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		log.Printf("agent task=%s 写失败回执：建目录失败: %v", taskID, err)
		return
	}
	if err := os.WriteFile(replyPath, []byte(b.String()), 0o600); err != nil {
		log.Printf("agent task=%s 写失败回执失败: %v", taskID, err)
	}
}

// WriteFailureReply 是 writeFailureReply 的跨包入口（gateway panic 分支用）：
// err 文案由调用方拼好（panic 摘要 + 请重发一次）；history 为空，步骤段写“未跑任何步骤”。
func WriteFailureReply(taskID, artDir string, err error) {
	writeFailureReply(taskID, artDir, err, nil)
}

// Run 跑完一个多步任务：主模型逐轮决定调工具或交活。
// memSummary 是 Recall 前 3 条（可为空）；taskText 是任务原话；
func (a *Agent) Run(ctx context.Context, taskID, taskText, memSummary, sessionKey string) (res *RunResult, err error) {
	maxIter := a.MaxIter
	if maxIter <= 0 {
		maxIter = DefaultMaxIter
	}
	budget := a.TimeBudget
	if budget <= 0 {
		budget = DefaultTimeBudget
	}
	start := time.Now()
	artDir := filepath.Join(a.DataDir, "artifacts", taskID)
	if err := os.MkdirAll(artDir, 0o755); err != nil {
		err = fmt.Errorf("agent: 建产物目录失败: %w", err)
		writeFailureReply(taskID, artDir, err, nil)
		return nil, err
	}
	frozen := agentPromptHead + a.categoryList()
	history := []stepRecord{}
	// 翻新水位：峰值 prompt token（单次调用最大值，不是累计和）与翻新次数。
	// peak 是自上次翻新以来的峰值（翻新时清零）；peakMax 是全程最大值，
	// 完成日志记 peakMax——翻新过的任务也不能把水位记小了。
	peak := int64(0)
	peakMax := int64(0)
	rollovers := 0
	carryover := "" // 接续摘要：翻新后进 A2 区；没接 A2 调用时改走 history
	// 本任务全部模型调用的累计 token（含坏 JSON 重试调用）；会话水位与写回都用它。
	// G3-18 号：原来只记最后一调，漏记 45%～64%，改成任务内累计。
	taskTokensIn := int64(0)
	taskTokensOut := int64(0)
	// 跨任务会话（B2）：SessionKey 非空且接了 Sessions 时，读 state 与
	// 最近 6 轮拼进 A2 区（CallCarryover 接线时）或 history（没接线时沿用
	// B1 的 fallback）；空 key（Worker 信道）或没接 Sessions 时跳过，全程新会话。
	sessStore, sessKey := a.Sessions, sessionKey
	sessID := ""
	sessCarryover := ""
	// G3-3 号（选项 B）：按 key 加锁，串行化“读 state → 跑任务 → 写回翻新”整段；
	// 不同 key 互不阻塞。defer 注册在会话写回 defer 之前，LIFO 保证 UnlockKey
	// 在写回 defer（RecordRound + Rollover 全跑完）之后才执行；panic 也会释放。
	if sessStore != nil && sessKey != "" {
		sessStore.LockKey(sessKey)
		defer sessStore.UnlockKey(sessKey)
	}
	if sessStore != nil && sessKey != "" {
		sessID = sessStore.Ensure(sessKey)
		if st := sessStore.Snapshot(sessKey); st != nil {
			sessCarryover = st.Carryover
		}
		if sessID != "" {
			if sctx := SessionContext(sessCarryover, sessStore.Rounds(sessID, SessionReplayRounds)); sctx != "" {
				if a.CallCarryover != nil {
					carryover = sctx
				} else {
					history = []stepRecord{{ToolID: "rollover", ExitCode: 0, Status: "success", Output: sctx}}
				}
			}
		}
	}
	// 会话写回（defer：所有返回路径都经过，失败/中断也写回、不丢 token）：
	// 追加一轮记录 → 更新 state；水位超阈值时会话级翻新一次（每任务最多 1 次）。
	defer func() {
		if sessStore == nil || sessKey == "" {
			return
		}
		status := "done"
		reply := ""
		if err != nil {
			status = "error"
			reply = err.Error()
		} else if res != nil {
			status = res.Status
			reply = res.ReplyDraft
		}
		arts := []string{}
		for _, s := range history {
			if s.ArtFile != "" {
				arts = append(arts, s.ArtFile)
			}
		}
		ch, usr := SplitSessionKey(sessKey)
		if rerr := sessStore.RecordRound(sessKey, SessionRound{
			TaskID: taskID, Channel: ch, User: usr,
			TaskText: taskText, Reply: reply,
			TokensIn: taskTokensIn, TokensOut: taskTokensOut,
			Artifacts: arts, Status: status,
		}); rerr != nil {
			log.Printf("agent task=%s 会话写回失败: %v", taskID, rerr)
			return
		}
		water := int64(0)
		sessID := ""
		if st := sessStore.Snapshot(sessKey); st != nil {
			water = st.CumTokens
			sessID = st.SessionID
		}
		if water <= a.rolloverThreshold() {
			return
		}
		// G3-4 号：翻新素材取本段全部轮次（含本轮刚写回的记录）。
		co, ok := a.maybeRollover(ctx, taskID, taskText, water, history, carryover, sessStore.Rounds(sessID, 0))
		if !ok && len(history) == 0 {
			// DIRECT 轮：history 为空，旧入口门禁（:529）放过，改走 rounds 版入口。
			// 写回已完成，本轮已在历史文件里；sessID 是写回后 Snapshot 的现值（即旧段号）。
			// G3-4 号：DIRECT 翻新素材取全段，不只最近 6 轮；Run 开头重放仍取最近 6 轮（不改）。
			rounds := sessStore.Rounds(sessID, 0)
			co, ok = a.maybeRolloverDirect(ctx, taskID, taskText, water, sessCarryover, rounds, sessStore.HistoryPath(sessID))
		}
		if !ok {
			return
		}
		origin := "LLM 摘要"
		if strings.Contains(co, "最近 6 轮原文（摘要模型两次失败") {
			origin = "原文摘录"
		}
		if rerr := sessStore.Rollover(sessKey, NewSessionID(), co, origin, water); rerr != nil {
			log.Printf("agent task=%s 会话翻新登记失败: %v（水位未清零，下次任务会重试翻新）", taskID, rerr)
			return
		}
		log.Printf("agent task=%s 会话翻新：水位 %d 超阈值 %d，已换新号", taskID, water, a.rolloverThreshold())
	}()
	defer func() {
		log.Printf("agent task=%s 水位峰值 prompt=%d token 翻新=%d 次", taskID, peakMax, rollovers)
	}()
	// 文件缓存（本任务内有效，任务结束即丢弃）。
	fileCache := map[string]fileCacheEntry{}
	completed := 0
	stoppedBy := ""            // 19 号：刹车原因（"" / "budget" / "stalled"），综合成功时决定回 done 还是 partial
	expandGapReported := false // 规则 1：每任务只报一次
	// pendingListing：上一轮刚展开的完整列表，只在下一轮的尾巴里出现一次。
	// 模型看过就能挑工具，之后 history 里只留一行带 ID 的摘要，不再重发全文。
	pendingListing := ""
	for iter := 1; iter <= maxIter; iter++ {
		// 时间护栏：到预算就停下来综合已有成果，不让开放式任务无限烧下去。
		if time.Since(start) > budget {
			log.Printf("agent task=%s 到时间预算 %v，停下来综合", taskID, budget)
			stoppedBy = "budget"
			break
		}
		// 卡住判定：连续 5 轮失败/无产出就停下来综合已有成果，不再硬撑。
		// 能产出成果的任务不受步数限制，想跑多少轮就跑多少轮。
		if iter > 1 && trailingFailures(history) >= MaxConsecutiveFailures {
			log.Printf("agent task=%s 卡住：连续 %d 轮失败，停下来综合", taskID, MaxConsecutiveFailures)
			stoppedBy = "stalled"
			break
		}
		tail := buildTail(taskText, memSummary, history, pendingListing)
		pendingListing = "" // 列表只展示一次：本轮看过后就清掉，不再进下一轮
		reply, tokensIn, tokensOut, err := a.callRound(taskID, frozen, carryover, tail)
		taskTokensIn += tokensIn
		taskTokensOut += tokensOut
		if tokensIn > peak {
			peak = tokensIn
		}
		if tokensIn > peakMax {
			peakMax = tokensIn
		}
		if err != nil {
			err = fmt.Errorf("agent: 第 %d 轮模型调用失败: %w", iter, err)
			writeFailureReply(taskID, artDir, err, history)
			return nil, err
		}
		// G2-13 号：每轮续一次命——刷新 inbox 行的 updated_ts，活任务
		// 不被水位扫荡误判为死任务。续命失败只记日志，不中断任务。
		// （Led 为 nil 时跳过：单测里不接账本的 Agent 也能跑。）
		if a.Led != nil {
			if terr := a.Led.TouchInboxRunningByTaskID(taskID); terr != nil {
				log.Printf("agent task=%s 续命失败: %v", taskID, terr)
			}
		}
		act, perr := parseAction(reply)
		if perr != nil {
			// 坏 JSON 重试一次：把“只返回 JSON”追加进尾巴再调。
			retry, retryTokensIn, retryTokensOut, rerr := a.callRound(taskID, frozen, carryover, tail+"\n注意：上一轮回复不是合法 JSON，只返回 JSON 对象，不要加任何解释文字。")
			taskTokensIn += retryTokensIn
			taskTokensOut += retryTokensOut
			if retryTokensIn > peak {
				peak = retryTokensIn
			}
			if retryTokensIn > peakMax {
				peakMax = retryTokensIn
			}
			if rerr != nil {
				err = fmt.Errorf("agent: 第 %d 轮模型调用失败: %w", iter, rerr)
				writeFailureReply(taskID, artDir, err, history)
				return nil, err
			}
			act, perr = parseAction(retry)
			if perr != nil {
				// 两次都不是合法 JSON：模型明显在直接输出答案（而非调工具），
				// 把重试的原话当答案收下，而不是直接报错、
				// 丢掉已经调查到的成果。空串才算真失败。
				if strings.TrimSpace(retry) == "" {
					err = fmt.Errorf("agent: 第 %d 轮决定非法: %w", iter, perr)
					writeFailureReply(taskID, artDir, err, history)
					return nil, err
				}
				act = Action{Action: "answer", Text: strings.TrimSpace(retry)}
			}
		}
		// 翻新检查：峰值水位超阈值就翻新一次（每任务最多 2 次）。
		// 放在“决定之后、动手之前”——模型已经决定交活（answer）时不翻，
		// 不白烧一次摘要调用。翻新后 history 只剩摘要起点（A2 路径）
		// 或摘要记录（history 路径），水位清零重新算。
		if act.Action != "answer" && rollovers < MaxRolloverPerRun {
			// G3-4 号：翻新素材取本段全部轮次（本任务尚未写回，Rounds 里只有往期轮次）。
			var segRounds []SessionRound
			if sessStore != nil && sessID != "" {
				segRounds = sessStore.Rounds(sessID, 0)
			}
			if co, ok := a.maybeRollover(ctx, taskID, taskText, peak, history, carryover, segRounds); ok {
				if a.CallCarryover != nil {
					carryover = co
					history = []stepRecord{}
				} else {
					carryover = ""
					history = []stepRecord{{ToolID: "rollover", Inputs: nil, ExitCode: 0, Status: "success", Output: co}}
				}
				peak = 0
				rollovers++
			}
		}
		if act.Action == "answer" {
			// 调查类任务：光一句短答不算交付，没有 report.md 就先综合一份。
			if a.needsReport(taskID, history) {
				report, serr := a.synthesize(ctx, taskID, taskText, memSummary, history, artDir, carryover)
				if serr != nil {
					log.Printf("agent task=%s synthesize: %v", taskID, serr)
				} else {
					a.detectGapsAtEnd(taskID, taskText, history, true)
					return &RunResult{ReplyDraft: report, Status: "done", CompletedSteps: completed}, nil
				}
			}
			if err := os.WriteFile(filepath.Join(artDir, "reply.md"), []byte(act.Text), 0o600); err != nil {
				err = fmt.Errorf("agent: 写 reply.md 失败: %w", err)
				writeFailureReply(taskID, artDir, err, history)
				return nil, err
			}
			a.detectGapsAtEnd(taskID, taskText, history, true)
			return &RunResult{ReplyDraft: act.Text, Status: "done", CompletedSteps: completed}, nil
		}
		if act.Action == "expand" {
			// 懒加载导航：只展开分类，不算干活、不记账。
			// 展开成功记为 success（导航是进展，不是失败），这样连续失败
			// 计数不会把“一直在找工具”误判成卡住；时间预算与 200 步
			// 最后防线仍兜底无限展开。
			var listing string
			var err error
			if act.Subcategory == "" {
				listing, err = a.subcategoryList(act.Category)
			} else {
				listing, err = a.toolList(act.Category, act.Subcategory)
			}
			if err != nil {
				log.Printf("agent task=%s iter=%d expand %s/%s: %v", taskID, iter, act.Category, act.Subcategory, err)
				history = append(history, stepRecord{ToolID: "expand", Inputs: []string{act.Category, act.Subcategory}, ExitCode: -1, Status: "expand_error", Output: "展开失败：" + err.Error()})
				continue
			}
			history = append(history, stepRecord{ToolID: "expand", Inputs: []string{act.Category, act.Subcategory}, ExitCode: 0, Status: "success", Output: a.expandSummary(act.Category, act.Subcategory)})
			a.detectExpandGap(taskID, taskText, history, &expandGapReported)
			pendingListing = listing // 完整列表只在下一轮展示一次，之后只留摘要
			continue
		}
		// 调工具：先过代码层可调用性，再拼参数，再执行。
		if _, _, err := triage.ResolveTool(a.Reg, act.ToolID); err != nil {
			log.Printf("agent task=%s iter=%d resolve %s: %v", taskID, iter, act.ToolID, err)
			history = append(history, stepRecord{ToolID: act.ToolID, Inputs: act.Inputs, ExitCode: -1, Status: "resolve_error", Output: "工具不可用：" + err.Error()})
			continue
		}
		argv, err := llm.BuildArgv(a.Reg, act.ToolID, act.Inputs)
		if err != nil {
			log.Printf("agent task=%s iter=%d argv %s: %v", taskID, iter, act.ToolID, err)
			history = append(history, stepRecord{ToolID: act.ToolID, Inputs: act.Inputs, ExitCode: -1, Status: "argv_error", Output: "参数拼装失败：" + err.Error()})
			continue
		}
		// 跨任务持久缓存：读文件工具先查缓存，命中直接跳过执行。
		// 命中时把缓存的压缩输出构造成一次成功读的结果（StdoutFull 是缓存内容、
		// StdoutTail 是它的末尾 20 行，与执行器口径一致），后面的产物落盘、
		// history 截断、单任务缓存更新都走同一条路；账本里不记这次调用——
		// 省掉的工具调用就是缓存的收益。
		var res *executor.Result
		cachePath := ""
		cacheHit := false
		if p, ok := a.readToolPath(taskID, act); ok {
			cachePath = p
			if a.FileCache != nil {
				if hit, ok := a.FileCache.Lookup(p); ok {
					cacheHit = true
					res = &executor.Result{
						TaskID: taskID, SessionID: a.SessionID, ToolID: act.ToolID,
						ExitCode: 0, StdoutTail: tailLines(hit, 20),
						Status: "success", StdoutFull: hit,
					}
					log.Printf("agent task=%s iter=%d filecache hit %s", taskID, iter, p)
				}
			}
		}
		if !cacheHit {
			r, h, err := a.Ex.Run(executor.RunRequest{
				TaskID: taskID, SessionID: a.SessionID, ToolID: act.ToolID,
				Argv: argv, Timeout: executor.MaxTimeout,
			})
			if err != nil {
				log.Printf("agent task=%s iter=%d run %s: %v", taskID, iter, act.ToolID, err)
				// G4-22 号 A：执行层返回错误，摘掉该工具的已验证状态，
				// 下次调用前重新探针，探针不过就拒绝调用。
				if a.Reg != nil {
					a.Reg.MarkUnverified(act.ToolID)
				}
				history = append(history, stepRecord{ToolID: act.ToolID, Inputs: act.Inputs, ExitCode: -1, Status: "run_error", Output: "执行失败：" + err.Error()})
				continue
			}
			if h != nil {
				// 长步骤：等后台跑完（下一步可能依赖它）。
				waited, werr := h.Wait()
				if werr != nil {
					history = append(history, stepRecord{ToolID: act.ToolID, Inputs: act.Inputs, ExitCode: -1, Status: "wait_error", Output: "等后台失败：" + werr.Error()})
					continue
				}
				r = waited
			}
			if r == nil {
				history = append(history, stepRecord{ToolID: act.ToolID, Inputs: act.Inputs, ExitCode: -1, Status: "no_result", Output: "执行无返回"})
				continue
			}
			res = r
		}
		// 产物校验：exit 0 但 stdout 为空且无落盘，等于没拿到东西，记为失败。
		noOutput := res.Status == "success" && strings.TrimSpace(res.StdoutTail) == "" && strings.TrimSpace(res.StdoutFull) == ""
		if noOutput {
			log.Printf("agent task=%s iter=%d %s exit=0 但无输出", taskID, iter, act.ToolID)
		}
		// 全文落产物，供复查。
		content := res.StdoutFull
		if strings.TrimSpace(res.StderrFull) != "" {
			content += "\n--- stderr ---\n" + res.StderrFull
		}
		artPath := filepath.Join(artDir, fmt.Sprintf("step-%d.txt", iter))
		if werr := os.WriteFile(artPath, []byte(content), 0o600); werr != nil {
			log.Printf("agent task=%s iter=%d 写产物失败: %v", taskID, iter, werr)
		}
		out := res.StdoutTail
		if len([]rune(out)) > 500 {
			out = string([]rune(out)[:500])
		}
		// 文件缓存：这一步如果是读文件（inputs[0] 是已存在的文件），且该文件
		// 在本任务里读过、mtime+大小都没变，就只留一行短占位，不再重发内容。
		if len(act.Inputs) > 0 {
			cand := act.Inputs[0]
			if !filepath.IsAbs(cand) {
				cand = filepath.Join(a.WorkDir(taskID), cand)
			}
			if fi, serr := os.Stat(cand); serr == nil && fi.Mode().IsRegular() {
				if prev, ok := fileCache[cand]; ok && prev.mtimeNano == fi.ModTime().UnixNano() && prev.size == fi.Size() {
					out = fmt.Sprintf("[文件未变：%s，内容见第 %d 步]", cand, prev.step)
				} else {
					fileCache[cand] = fileCacheEntry{mtimeNano: fi.ModTime().UnixNano(), size: fi.Size(), step: iter}
				}
			}
		}
		// G4-22 号 A（补位）：runCmd 把启动失败等都折成 failure 结果、
		// 不返回 error，只钩 run_error 分支摘不到真正坏掉的工具——
		// 执行结果本身是失败时也摘一次 verified，下次调用前重新探针。
		if res.Status == "failure" && a.Reg != nil {
			a.Reg.MarkUnverified(act.ToolID)
		}
		// G4-9 号：执行成功但记账失败——按成功进 history，不记 run_error，
		// 不算连续失败（trailingFailures 只认 success 断链），只在结果
		// 尾部加一句标注，让模型知道执行成功了、不要重跑。
		if res.LedgerErr != "" && res.Status == "success" {
			out += "\n（注：本次执行已成功，但记账失败：" + res.LedgerErr + "，账本里查不到这次执行）"
		}
		status := res.Status
		if noOutput {
			status = "no_output"
		} else if res.Status == "success" {
			completed++
		}
		history = append(history, stepRecord{
			ToolID: act.ToolID, Inputs: act.Inputs,
			ExitCode: res.ExitCode, Status: status, Output: out, NoOutput: noOutput,
			ArtFile: artPath,
		})
		// 不命中且执行成功：把这次读的输出写进跨任务缓存，供以后任务命中。
		// 失败、无输出、超 24KB、凭证路径都不进缓存（Store 里再拦一道）。
		if !cacheHit && cachePath != "" && a.FileCache != nil && res.Status == "success" && !noOutput {
			a.FileCache.Store(cachePath, res.StdoutFull, taskID)
		}
		log.Printf("agent task=%s iter=%d %s exit=%d status=%s", taskID, iter, act.ToolID, res.ExitCode, status)
	}
	// 停下：要么卡住（连续失败），要么碰到最后防线。先看调查后是否缺交付报告：
	// 缺就综合一份，综合出来算交付完成；综合失败或本来就不需要报告，
	// 才回步骤汇总。
	if a.needsReport(taskID, history) {
		report, serr := a.synthesize(ctx, taskID, taskText, memSummary, history, artDir, carryover)
		if serr == nil {
			log.Printf("agent task=%s 停下后综合出报告", taskID)
			a.detectGapsAtEnd(taskID, taskText, history, true)
			status := "done"
			if stoppedBy != "" {
				// 19 号：时间预算 / 卡住刹车后综合成功，不是自然做完，回 partial
				status = "partial"
			}
			return &RunResult{ReplyDraft: report, Status: status, CompletedSteps: completed}, nil
		}
		log.Printf("agent task=%s synthesize: %v", taskID, serr)
	}
	var b strings.Builder
	b.WriteString("任务未完成，已跑步骤如下：\n")
	for i, s := range history {
		fmt.Fprintf(&b, "%d. %s → exit=%d status=%s\n", i+1, s.ToolID, s.ExitCode, s.Status)
	}
	b.WriteString("请根据以上结果继续处理，或告诉用户还差什么。")
	if err := os.WriteFile(filepath.Join(artDir, "reply.md"), []byte(b.String()), 0o600); err != nil {
		log.Printf("agent task=%s 写 reply.md 失败: %v", taskID, err)
	}
	a.detectGapsAtEnd(taskID, taskText, history, false)
	return &RunResult{ReplyDraft: b.String(), Status: "max_iterations", CompletedSteps: completed}, nil
}

// WorkDir 返回任务的工作目录（与规划器旧口径一致）。
func (a *Agent) WorkDir(taskID string) string {
	return filepath.Join(a.DataDir, "workspace", taskID)
}
