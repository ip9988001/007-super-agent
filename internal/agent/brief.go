package agent

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"007-super-agent/internal/registry"
)

// 本文件是第二期 P1 的「任务书」（brief）：前置环节把用户原话包成执行环节
// 能直接用的五段，替掉现在「裸原话丢给主循环」的做法。
//
// 依据（代码事实）：
//   - 执行环节 = 主循环 agent.Run（独立会话，每轮调模型选工具）；
//   - 它拿到的输入只有 buildTail 里的「任务：<原话>」；
//   - needsReport() 查的是 data/workspace/<taskID>/report.md，但**模型不知道自己的
//     taskID** —— 所以它写不到那个位置，系统再判「没有报告」，白烧一次 synthesize。
//
// 所以任务书至少要补三样执行环节拿不到的信息：产物路径（含 taskID）、验收标准、
// 前置已核事实。全部用规则拼，0 token，不调模型。
//
// 门禁：只在 MODE=unrestricted 下生成（与 Tier0/DIRECT/ROUTE 同一套门禁），
// 保证 safe 档行为逐字节不变（golden 基线就是靠这条）。

// BriefInput 是前置环节交给 buildBrief 的原料。
type BriefInput struct {
	TaskID   string
	TaskText string   // 交给执行环节的任务文本（改写后的原话）
	Method   string   // 指名能力派单时的「按哪个能力文件、什么硬约束」
	Facts    []string // 前置已核（前缀命中、别名归一、改写等）
}

// BriefFields 是任务书的六段。规则版（BuildBrief）与模型版（AuthorBrief）
// 都填这一份结构，再交给 RenderBrief 渲染——格式只有一处定义，两者不会漂移。
type BriefFields struct {
	Task     string // 任务：原话
	Goal     string // 目标
	Artifact string // 产物
	Accept   string // 验收
	Boundary string // 边界
	Checked  string // 已核（前置已核对的事实，一句话）
	Budget   string // 预算（轮次上限），防止任务书验收写太满把执行拖死
	Method   string // 【方法】指名能力的能力文件与硬约束
}

// RenderBrief 把六段渲染成任务书正文。
func RenderBrief(f BriefFields) string {
	task := strings.TrimSpace(f.Task)
	var b strings.Builder
	b.WriteString("【任务书】\n")
	fmt.Fprintf(&b, "任务：%s\n", task)
	fmt.Fprintf(&b, "目标：%s\n", firstNonEmpty(f.Goal, "按原话理解"))
	fmt.Fprintf(&b, "产物：%s\n", firstNonEmpty(f.Artifact, "写在任务工作目录下，具体路径在交付里说明"))
	fmt.Fprintf(&b, "验收：%s\n", firstNonEmpty(f.Accept, "exit 0 且有实际输出（exit 0 但没有任何输出 = 没拿到东西，不算成功）"))
	fmt.Fprintf(&b, "边界：%s\n", firstNonEmpty(f.Boundary, "没特别说明的按宪法第七节——记忆/wiki/能力 md/账本可以直接改；.env、运行参数、自己的二进制不许动"))
	fmt.Fprintf(&b, "预算：%s\n", firstNonEmpty(f.Budget, budgetLine(estimateBudget(f.Task))))
	if c := strings.TrimSpace(f.Checked); c != "" {
		fmt.Fprintf(&b, "前置已核：%s\n", c)
	}
	if m := strings.TrimSpace(f.Method); m != "" {
		b.WriteString("\n【方法】\n" + m + "\n")
	}
	b.WriteString("\n【原话】\n" + task)
	return b.String()
}

func firstNonEmpty(v, def string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return def
}

// BuildBrief 把原话包成任务书（规则版）。纯字符串拼接，不调模型。
func BuildBrief(f BriefInput) string {
	task := strings.TrimSpace(f.TaskText)
	checked := ""
	if len(f.Facts) > 0 {
		checked = strings.Join(f.Facts, "；") + "（直接用，不要重扫）"
	}
	return RenderBrief(BriefFields{
		Task:     task,
		Goal:     inferGoal(task),
		Artifact: fmt.Sprintf("写在 data/workspace/%s/ 下；需要成文报告就写 data/workspace/%s/report.md", f.TaskID, f.TaskID),
		Accept:   inferAcceptance(task),
		Checked:  checked,
		Method:   f.Method,
	})
}

// goalRules 是「目标」的推断规则：按任务动作归类，认不出就说按原话理解。
// 只做粗分类，不追求精确——写错也只是让模型多看一眼原话。
var goalRules = []struct {
	words []string
	goal  string
}{
	{[]string{"分析", "调研", "审计", "检查", "排查", "诊断", "看看", "看一下", "评估"},
		"给出结论与依据：做了什么、发现什么、证据出自哪一步"},
	{[]string{"逆向", "破解", "脱壳", "反编译", "复刻"},
		"给出目标的结构与关键逻辑，并说明用什么工具、怎么验证"},
	{[]string{"写", "生成", "创建", "改", "重构", "修"},
		"产出可用的文件或改动，并说明改了哪些、怎么验证"},
	{[]string{"跑", "执行", "部署", "安装", "启动", "重启", "配置"},
		"把命令跑通，给出执行结果与关键输出"},
	{[]string{"抓", "爬", "下载", "取数", "采集"},
		"取到目标数据，说明来源、条数、落在哪个文件"},
	{[]string{"对比", "比较", "差异"},
		"给出差异清单，逐条说明两侧分别是什么"},
}

// inferGoal 按动作词粗判这次任务的「目标」。
func inferGoal(task string) string {
	for _, r := range goalRules {
		for _, w := range r.words {
			if strings.Contains(task, w) {
				return r.goal
			}
		}
	}
	return "按原话理解；如果原话没说要什么产物，就把结论直接写进 answer"
}

// inferAcceptance 给一条可检查的验收标准。
func inferAcceptance(task string) string {
	switch {
	case strings.Contains(task, "报告") || strings.Contains(task, "report"):
		return "报告落盘且含「结论」一节；结论要能对上原话问的事，不能只有过程"
	case strings.Contains(task, "审计") || strings.Contains(task, "扫描") || strings.Contains(task, "检查"):
		return "exit 0 且有实际输出；零发现也要说明扫了什么范围、用什么规则"
	default:
		return "exit 0 且有实际输出（exit 0 但没有任何输出 = 没拿到东西，不算成功）"
	}
}

// categoryRules 是「方法」的规则兜底：模型漏写「方法」行时，按任务动作
// 猜一个工具大类，让执行只需 expand 一次而不是两三轮。
// 只给大类 id（L1），不给 tool_id——前置看不到 L3，硬编 tool_id 必错。
var categoryRules = []struct {
	words []string
	cat   string
}{
	{[]string{"逆向", "二进制", "反编译", "脱壳", "固件", "符号表", "反汇编"}, "code"},
	{[]string{"抓", "爬", "下载", "网页", "接口", "页面", "rss"}, "fetch"},
	{[]string{"审计", "扫描", "漏洞", "渗透", "弱口令"}, "security"},
	{[]string{"部署", "服务", "进程", "磁盘", "日志", "端口", "定时"}, "ops"},
	{[]string{"seo", "关键词", "排名", "收录", "外链"}, "seo"},
	{[]string{"界面", "ui", "设计", "配色", "原型"}, "ui"},
	{[]string{"记忆", "wiki", "召回"}, "memory"},
}

// SuggestCategory 按原话猜一个工具大类；认不出返回空（让执行自己 expand）。
func SuggestCategory(task string) string {
	low := strings.ToLower(task)
	for _, r := range categoryRules {
		for _, w := range r.words {
			if strings.Contains(low, w) {
				return r.cat
			}
		}
	}
	return ""
}

// ─────────────────────────────────────────────────────────────────────────
// 前置环节的两级展开（2026-12-04）
//
// 背景：前置原来只能看到 L1 九大类，任务书里最多写「建议 expand code 大类」，
// 执行还得自己 expand 两轮才知道有什么工具。用户的派单设计是「前置定工具与
// 调用方式」——所以给前置补两级：第 1 遍选大类（可带子类），代码按大类生成
// L2+L3 清单（0 token），第 2 遍在清单里挑具体 tool_id 写进【方法】。
//
// 本文件只放「取清单 / 认 id」的纯函数，调模型的部分在 cmd/super-agent/brief_author.go。
// 一条硬约束：清单里只列执行环节真能调的（available && executable && 探针没失败），
// 与主循环 toolList 同一口径——否则前置会派一个坏工具，执行白跑。
// ─────────────────────────────────────────────────────────────────────────

// briefCategoryCN 是 9 大类给前置看的一句话，口径是「什么任务该用它」。
// 不复用 registry 的 Description：那是 200-400 词英文工具文档，取首句会出现
// 「Container init documentation: PID 1 is docker-init…」这种与派单无关的开头。
var briefCategoryCN = map[string]string{
	"fetch":    "抓外部内容：网页/接口/RSS/下载，把外面的信息或文件拿回来",
	"code":     "代码与二进制：搜代码、读代码、审计、逆向/反编译/脱壳、构建",
	"seo":      "SEO/GEO：关键词、排名、收录、站点体检与内容优化",
	"design":   "设计与界面：生成 UI/设计规范、配色、视觉检查、视频合成",
	"security": "安全：漏洞扫描、依赖与密钥检查、渗透与利用",
	"runtime":  "运行时：Python/Node/jq 这类解释器与数据处理引擎，多数时候被别的工具带着用",
	"media":    "文档与媒体：格式转换、图像/视频处理、文本提取、语音合成",
	"ops":      "系统运维：容器、服务、进程、磁盘、日志、端口、定时任务、凭据",
	"memory":   "记忆系统：召回、wiki、账本（系统类，通常不用调工具）",
}

// BriefCategoryList 是给前置环节看的 L1 清单：大类 id + 一句人话 + 子类 id。
// 与 CategoryList（执行环节用，进了 golden 基线）分开：这里加子类 id，
// 让前置能直接写 code/reverse，第 2 遍的工具清单就只剩一个子类，省 token。
func BriefCategoryList(reg *registry.Registry) string {
	if reg == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("工具大类（第 1 遍只定大类；能细化就写 大类/子类）：\n")
	for _, c := range reg.CategoryMetas() {
		line := briefCategoryCN[c.ID]
		if line == "" {
			line = registry.FirstSentence(c.Description)
		}
		if line == "" {
			line = c.Name
		}
		var subs []string
		for _, s := range reg.SubcategoriesOf(c.ID) {
			subs = append(subs, s.ID)
		}
		if len(subs) == 0 {
			fmt.Fprintf(&b, "- %s: %s\n", c.ID, line)
			continue
		}
		fmt.Fprintf(&b, "- %s: %s（子类：%s）\n", c.ID, line, strings.Join(subs, "、"))
	}
	return b.String()
}

// pickID 在一段文本里找出现过的 id（最长者胜），要求前后不是 id 字符。
// 边界检查是为了不把 "cap-code-rea" 里的 code 认成大类、不把 "droplets" 认成 ops。
func pickID(text string, ids []string) string {
	low := strings.ToLower(text)
	best := ""
	for _, id := range ids {
		if id == "" || len(id) <= len(best) {
			continue
		}
		if containsID(low, strings.ToLower(id)) {
			best = id
		}
	}
	return best
}

// containsID 判断 id 是否作为独立词出现在 low 里（前后不是字母/数字/-/_）。
func containsID(low, id string) bool {
	for from := 0; from <= len(low)-len(id); {
		i := strings.Index(low[from:], id)
		if i < 0 {
			return false
		}
		i += from
		var before, after byte
		if i > 0 {
			before = low[i-1]
		}
		if j := i + len(id); j < len(low) {
			after = low[j]
		}
		if !idChar(before) && !idChar(after) {
			return true
		}
		from = i + 1
	}
	return false
}

func idChar(b byte) bool {
	return b == '_' || b == '-' ||
		(b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// CategoryPick 从「方法」行里解析出大类与子类 id（registry 里真实存在的才算）。
// 认不出返回空串，调用方用 SuggestCategory / 不展开 兜底。
func CategoryPick(method string, reg *registry.Registry) (cat, sub string) {
	if reg == nil || strings.TrimSpace(method) == "" {
		return "", ""
	}
	var cats []string
	for _, c := range reg.CategoryMetas() {
		cats = append(cats, c.ID)
	}
	cat = pickID(method, cats)
	if cat == "" {
		return "", ""
	}
	var subs []string
	for _, s := range reg.SubcategoriesOf(cat) {
		subs = append(subs, s.ID)
	}
	return cat, pickID(method, subs)
}

// ToolCatalog 生成某大类（或其中某个子类）的可用工具清单，0 token。
// sub 为空时列该大类下所有子类，每类一段——前置第 2 遍据此挑 tool_id。
// 列不出任何可用工具返回空串（调用方据此跳过第 2 遍）。
func ToolCatalog(reg *registry.Registry, category, sub string) string {
	if reg == nil || strings.TrimSpace(category) == "" {
		return ""
	}
	var b strings.Builder
	subs := reg.SubcategoriesOf(category)
	if sub != "" {
		if reg.SubcategoryDescription(category, sub) == "" {
			return ""
		}
		subs = []registry.SubcategoryMeta{{
			Category: category, ID: sub,
			Description: reg.SubcategoryDescription(category, sub),
		}}
	} else {
		if d := strings.TrimSpace(reg.CategoryDescription(category)); d != "" {
			fmt.Fprintf(&b, "大类 %s 说明：\n%s\n", category, d)
		}
	}
	total := 0
	for _, s := range subs {
		if d := strings.TrimSpace(s.Description); d != "" {
			fmt.Fprintf(&b, "\n子类 %s/%s 说明：\n%s\n", category, s.ID, d)
		}
		b.WriteString("工具（挑一个调）：\n")
		total += appendToolLines(&b, reg, category, s.ID)
	}
	if total == 0 {
		return ""
	}
	return b.String()
}

// appendToolLines 往 b 里写一个子类下的可调工具，返回条数。
// 过滤条件与执行环节 toolList 完全一致：available + 可执行 + 探针没失败。
func appendToolLines(b *strings.Builder, reg *registry.Registry, category, sub string) int {
	n := 0
	for _, e := range reg.EntriesByCategory(category) {
		if sub != "" && e.Subcategory != sub {
			continue
		}
		if !e.Available || !e.Executable() || reg.ProbeFailed(e.ToolID) {
			continue
		}
		if e.WhenToUse != "" {
			fmt.Fprintf(b, "- %s: %s（何时用：%s）\n", e.ToolID, e.OneLiner, e.WhenToUse)
		} else {
			fmt.Fprintf(b, "- %s: %s\n", e.ToolID, e.OneLiner)
		}
		n++
	}
	return n
}

// PickToolID 在文本里挑一个清单内的 tool_id（最长者胜）。
// 只认可调的：前置派一个不可用/探针失败的工具，执行第一步就废。
func PickToolID(text string, reg *registry.Registry, category string) string {
	if reg == nil || strings.TrimSpace(text) == "" {
		return ""
	}
	var ids []string
	entries := reg.AllEntries()
	if category != "" {
		entries = reg.EntriesByCategory(category)
	}
	for _, e := range entries {
		if !e.Available || !e.Executable() || reg.ProbeFailed(e.ToolID) {
			continue
		}
		ids = append(ids, e.ToolID)
	}
	return pickID(text, ids)
}

// ToolQuickRef 取工具的 L3 速查（一句话/怎么调/坑/SOP），用于写进【方法】。
// 读不到返回空串——调用方只写 tool_id，执行再 expand 一次，不至于卡死。
func ToolQuickRef(reg *registry.Registry, toolID string) string {
	if reg == nil || strings.TrimSpace(toolID) == "" {
		return ""
	}
	ref, err := reg.L3(toolID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(ref)
}

// iterBudgetRE 只认任务书里的「预算：≤N 轮」行。
// 不认裸的「N 轮」：操作者原话里出现「跑 20 轮」不该改变循环上限。
var iterBudgetRE = regexp.MustCompile(`预算\s*[:：]\s*(?:≤|<=)?\s*(\d+)\s*轮`)

// ParseIterBudget 从任务书里取出轮次预算；没有/不可解析返回 0。
// 上限夹在 3..60：太小会掐掉正常任务，太大等于没设。
func ParseIterBudget(text string) int {
	m := iterBudgetRE.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n < 3 || n > 60 {
		return 0
	}
	return n
}

// budgetLine 把轮次预算渲染成任务书的一行。
func budgetLine(n int) string {
	return fmt.Sprintf("≤%d 轮工具调用；拿不全就交付已有成果并说明缺什么", n)
}

// estimateBudget 按任务复杂度粗估轮次预算（2026-12-05）：
// 原来所有任务都写死 15 轮——"写 5 行代码"浪费，"遍历 20 个页面"不够。
//
//	多目标/批量/遍历类        → 35
//	带数量且 ≥10（20 个页面） → 35
//	带数量且 ≥5（5 个站点）   → 25
//	其余                       → 15
//
// 只看任务本身，不看【方法】：方法里的工具名会把判断带偏。
func estimateBudget(task string) int {
	s := task
	for _, w := range []string{"多个", "批量", "遍历", "所有", "全量", "逐个", "每个", "逐台", "整站", "全部页面", "全站"} {
		if strings.Contains(s, w) {
			return 35
		}
	}
	if n := maxCount(s); n >= 10 {
		return 35
	} else if n >= 5 {
		return 25
	}
	return 15
}

// countRE 抓「20 个页面」「5 台主机」「10 条规则」这类量词短语。
var countRE = regexp.MustCompile(`(\d+)\s*(个|台|条|份|张|页|站|站点|页面|文件|目录|目标|主机|域名)`)

// maxCount 返回文本里量词短语中的最大数字，没有返回 0。
func maxCount(s string) int {
	best := 0
	for _, m := range countRE.FindAllStringSubmatch(s, -1) {
		n := 0
		for _, c := range m[1] {
			n = n*10 + int(c-'0')
		}
		if n > best {
			best = n
		}
	}
	return best
}
