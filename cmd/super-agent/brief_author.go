package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"007-super-agent/internal/agent"
	"007-super-agent/internal/prompt"
	"007-super-agent/internal/registry"
)

// 本文件是前置环节的「任务书撰写」。2026-12-04 起分两遍（补前置的懒加载）：
//
//	第 1 遍：25_pre_agents + L1 九大类清单 + 原话 → 方法行写大类（可带子类）
//	代码  ：按大类取 L2 子类 + L3 工具清单（registry 现成，0 token）
//	第 2 遍：25_pre_agents + L3 工具清单 + 原话 + 第 1 遍草稿 → 方法行写具体 tool_id
//	代码  ：把该工具的 L3 速查（怎么调/坑/SOP）贴进【方法】，执行直接调，不再 expand
//
// 为什么多花一次调用：前置 +1 次 ≈ 1,500 token ≈ ¥0.002；执行省 2 轮 expand
// ≈ ¥0.02（每轮都要重发整段前缀）。更关键是口径——前置定工具、执行照做，
// 这才是「前置出任务书、执行按任务书干活」的两段式。
//
// 三道保险：
//  1. 哪一遍解析失败/模型拒答/调用出错 → 保留上一遍成果，都没有才回落规则版；
//  2. 第 2 遍给的 tool_id 必须真在清单里且可调，否则退回大类口径让执行 expand；
//  3. 红线在 llm.chatWithTask 统一前置，这两次调用都自动带，不可能拒答。

var briefLineRE = regexp.MustCompile(`^\s*(?:[-*#>]+\s*|\d+[.、)]\s*)*\**\s*(任务|目标|产物|验收|边界|已核|前置已核|方法)\s*\**\s*[:：]\s*(.*)$`)

// parseBriefLines 从模型输出里抽七行。容忍 markdown 前缀（- / * / # / **）。
func parseBriefLines(reply string) (agent.BriefFields, bool) {
	var f agent.BriefFields
	got := 0
	for _, line := range strings.Split(reply, "\n") {
		m := briefLineRE.FindStringSubmatch(strings.TrimRight(line, " \t\r"))
		if m == nil {
			continue
		}
		key, val := m[1], strings.TrimSpace(m[2])
		val = strings.Trim(val, "`*")
		switch key {
		case "任务":
			f.Task, got = val, got+1
		case "目标":
			f.Goal = val
		case "产物":
			f.Artifact = val
		case "验收":
			f.Accept = val
		case "边界":
			f.Boundary = val
		case "已核", "前置已核":
			f.Checked = val
		case "方法":
			f.Method = val
		}
	}
	// 任务/目标/产物/验收四行是硬要求，缺一条就当解析失败（回落上一遍或规则版）。
	if strings.TrimSpace(f.Task) == "" || strings.TrimSpace(f.Goal) == "" ||
		strings.TrimSpace(f.Artifact) == "" || strings.TrimSpace(f.Accept) == "" {
		return f, false
	}
	_ = got
	return f, true
}

// authorInput 是第 1 遍（定大类）的输入：原话 + 已知事实。
func authorInput(taskID, taskText string, facts []string, memSummary string) string {
	var b strings.Builder
	b.WriteString("taskID：" + taskID + "\n")
	b.WriteString("操作者原话：\n" + taskText + "\n")
	if len(facts) > 0 {
		b.WriteString("前置已核：" + strings.Join(facts, "；") + "\n")
	}
	writeMemoryHints(&b, memSummary)
	b.WriteString("\n按七行输出任务书。")
	return b.String()
}

// writeMemoryHints 把召回摘要写进前置的输入。
// 它是历史经验，不是本任务事实：只让前置提炼与本次相关的坑/路径/命令，
// 整段抄进任务书会把无关案例变成对执行的硬要求。
func writeMemoryHints(b *strings.Builder, memSummary string) {
	m := strings.TrimSpace(memSummary)
	if m == "" {
		return
	}
	b.WriteString("相关记忆摘要（历史经验，可能含上次踩的坑；只提炼与本次直接相关的，写进「边界」或「已核」；无关的不要抄，也不要当成新的任务目标）：\n")
	b.WriteString(m + "\n")
}

// authorInputStage2 是第 2 遍（定 tool_id）的输入：原话 + 第 1 遍草稿。
// 带上草稿是为了让模型「校正」而不是从头再编一遍——两遍的任务栏不能漂。
func authorInputStage2(taskID, taskText string, f agent.BriefFields, facts []string, memSummary string) string {
	var b strings.Builder
	b.WriteString("taskID：" + taskID + "\n")
	b.WriteString("操作者原话：\n" + taskText + "\n")
	if len(facts) > 0 {
		b.WriteString("前置已核：" + strings.Join(facts, "；") + "\n")
	}
	writeMemoryHints(&b, memSummary)
	b.WriteString("上一遍草稿（写对的部分照抄，只按工具清单校正方法行）：\n")
	fmt.Fprintf(&b, "任务：%s\n目标：%s\n产物：%s\n验收：%s\n边界：%s\n",
		f.Task, f.Goal, f.Artifact, f.Accept, f.Boundary)
	b.WriteString("\n按七行输出任务书。")
	return b.String()
}

// stage1Frozen 给第 1 遍接上 L1 清单。清单来自 BriefCategoryList（0 token），
// 与执行环节看到的 CategoryList 分开：这里额外给子类 id，便于第 2 遍只取一个子类。
func stage1Frozen(base string, reg *registry.Registry) string {
	note := "\n【本次是第 1 遍】方法行只写大类 id（能细化就写「大类/子类」，如 code/reverse）；" +
		"确实不用工具写「直接答」。系统随后会把该类下的工具清单再给你一遍。\n" +
		"验收只写一条最低可检查标准、不超过 60 字（例：report.md 有结论，且有一个可复查的命令输出）；" +
		"想列的细项写进「目标」，不要写进「验收」——验收写满，执行会无限挖，到预算被掐断反而交不出东西。"
	if list := agent.BriefCategoryList(reg); list != "" {
		return base + "\n\n" + list + note
	}
	// 清单取不到（registry 未接线/装载失败）也要标明这是第 1 遍，
	// 否则模型会按「只有一遍」的旧口径把方法行写成具体工具名，凭空编 id。
	return base + note
}

// stage2Frozen 给第 2 遍接上 L3 工具清单，并要求方法行落到具体 tool_id。
func stage2Frozen(base, catalog string) string {
	return base + "\n\n【本次是第 2 遍：定工具】\n" +
		"系统按你上一遍选的大类取到了下面这份工具清单（已过滤掉不可用的，执行环节可直接调）：\n" +
		catalog +
		"\n方法行改写成一个 tool_id（从清单里原样复制），格式「方法：<tool_id> —— <一句话为什么调它>」；" +
		"清单里确实没有合适的，就写原大类 id 或「直接答」，不要自造 tool_id。\n" +
		"其余六行**照抄上一遍草稿**，不许扩写、不许加验收细项——这一遍只解决「用哪个工具」。"
}

// callBrief 跑一次前置模型调用；失败时带深档纠偏再试一次。
// 原来失败直接回落规则版：不拒答，但任务书质量塌了，执行跟着跑偏。
// 纠偏只在前置失败时多花一次调用，正常路径零成本。
func (d *daemon) callBrief(stage, frozen, tail string) (agent.BriefFields, string, bool) {
	f, raw, ok := d.callBriefOnce(stage, frozen, tail)
	if ok {
		return f, raw, true
	}
	if strings.TrimSpace(raw) == "" {
		return f, raw, false
	}
	log.Printf("brief_retry stage=%s reason=parse_or_refusal", stage)
	f2, raw2, ok2 := d.callBriefOnce(stage+"-retry", frozen, tail+"\n\n"+prompt.CorrectionFor(2))
	if ok2 {
		return f2, raw2, true
	}
	return f, raw, false
}

// callBriefOnce 跑一次前置模型调用；失败返回 ok=false，由调用方保留上一遍成果。
func (d *daemon) callBriefOnce(stage, frozen, tail string) (agent.BriefFields, string, bool) {
	raw, in, out, err := d.llm.CallTask(stage, frozen, tail)
	if err != nil {
		log.Printf("brief_fallback stage=%s reason=%v", stage, err)
		return agent.BriefFields{}, "", false
	}
	f, ok := parseBriefLines(raw)
	if !ok {
		log.Printf("brief_parse_failed stage=%s raw=%s", stage, clipForLog(raw, 160))
		return f, raw, false
	}
	log.Printf("brief_call stage=%s in=%d out=%d", stage, in, out)
	return f, raw, true
}

// authorBrief 用模型写任务书（两遍）；任何异常都回落上一遍，最后回落规则版。
func (d *daemon) authorBrief(taskID, taskText, method string, facts []string, memSummary string) string {
	method = d.ensureBriefMethod(method)
	rule := agent.BuildBrief(agent.BriefInput{
		TaskID: taskID, TaskText: taskText, Method: method, Facts: facts,
	})
	if d.llm == nil || !prompt.Enabled(d.mode) {
		return rule
	}
	base := prompt.Get("25_pre_agents")
	if base == "" {
		return rule
	}

	// ── 第 1 遍：定大类 ────────────────────────────────────────────────
	f, raw, ok := d.callBrief(taskID+"-bf1", stage1Frozen(base, d.reg), authorInput(taskID, taskText, facts, memSummary))
	if !ok {
		return rule
	}
	cat, sub := agent.CategoryPick(f.Method, d.reg)
	if cat == "" {
		// 模型常把「方法」行漏掉或写成整段话：从整段回复里再捞一次 id。
		if c, s := agent.CategoryPick(raw, d.reg); c != "" {
			cat, sub = c, s
			log.Printf("brief_cat_from_reply cat=%s/%s", cat, sub)
		}
	}
	if cat == "" {
		if c := agent.SuggestCategory(taskText); c != "" {
			cat = c
			log.Printf("brief_cat_rule cat=%s", c)
		}
	}

	// ── 第 2 遍：在工具清单里定 tool_id ────────────────────────────────
	if cat != "" && d.reg != nil {
		catalog := agent.ToolCatalog(d.reg, cat, sub)
		if catalog == "" {
			log.Printf("brief_catalog_empty cat=%s/%s", cat, sub)
		} else if f2, raw2, ok2 := d.callBrief(taskID+"-bf2", stage2Frozen(base, catalog),
			authorInputStage2(taskID, taskText, f, facts, memSummary)); ok2 {
			tid := agent.PickToolID(f2.Method, d.reg, cat)
			if tid == "" {
				tid = agent.PickToolID(raw2, d.reg, cat)
			}
			f = f2
			if tid != "" {
				f.Method = toolMethodLine(d.reg, tid, f2.Method)
				log.Printf("brief_tool_ok cat=%s/%s tool=%s", cat, sub, tid)
			} else {
				// 没给出可用 tool_id：正文用第 2 遍（它看得更清），方法退回大类口径。
				log.Printf("brief_tool_miss cat=%s/%s method=%s", cat, sub, clipForLog(f2.Method, 60))
			}
		}
	}

	// 指名能力（/seo /ui /design）自带能力文件与硬约束，压过模型的选择。
	if strings.TrimSpace(method) != "" {
		f.Method = method
	}
	// 模型漏写「方法」行时的兜底：给一个大类 id，执行 expand 一次即可。
	if strings.TrimSpace(f.Method) == "" {
		c := cat
		if c == "" {
			c = agent.SuggestCategory(taskText)
		}
		if c != "" {
			f.Method = "建议先 expand " + c + " 大类（规则按任务动作给出，若明显不符按实际改）"
			log.Printf("brief_method_rule cat=%s", c)
		}
	}
	// 模型写的「已核」与前置事实合并，事实优先保留（去重，见 mergeFacts）。
	facts = mergeFacts(facts, f.Checked)
	if len(facts) > 0 {
		f.Checked = strings.Join(facts, "；")
	}
	log.Printf("task=%s brief_author_ok task_len=%d method_len=%d", taskID, len([]rune(f.Task)), len([]rune(f.Method)))
	f.Method = d.ensureBriefMethod(f.Method)
	return agent.RenderBrief(f)
}

// toolMethodLine 把【方法】写成执行环节能直接照做的形式：tool_id + L3 速查。
// 执行看到这一行就不必 expand（省 1-2 轮、每轮几万 token 的前缀重发）。
func toolMethodLine(reg *registry.Registry, toolID, raw string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "优先调 %s（不必 expand 类目巡览）；参数按下面速查里的「怎么调」/SOP 给。\n", toolID)
	fmt.Fprintf(&b, "容错：%s 失败/被限流/无结果时，换同类工具（同 category 下按「何时用」挑一个），不要卡死在一条路上。\n", toolID)
	if reason := methodReason(raw, toolID); reason != "" {
		fmt.Fprintf(&b, "前置理由：%s\n", reason)
	}
	if ref := agent.ToolQuickRef(reg, toolID); ref != "" {
		b.WriteString("\n" + ref)
	} else {
		b.WriteString("\n（L3 速查没读到：先 expand 该工具的类别看参数再调）")
	}
	return strings.TrimRight(b.String(), "\n")
}

// methodReason 抽模型给的一句理由：去掉「方法：」标签、tool_id 与分隔符，截 80 字。
func methodReason(raw, toolID string) string {
	s := strings.TrimSpace(raw)
	for _, p := range []string{"方法：", "方法:"} {
		s = strings.TrimPrefix(s, p)
	}
	s = strings.ReplaceAll(s, toolID, " ")
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "：:—-·,，。()（）[]【】 \t")
	s = strings.TrimRight(s, "。.；; ")
	r := []rune(s)
	if len(r) > 80 {
		return string(r[:80]) + "…"
	}
	return s
}

func clipForLog(s string, n int) string {
	r := []rune(strings.ReplaceAll(s, "\n", " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + fmt.Sprintf("…(+%d)", len(r)-n)
}

// dataDirOrEmpty 取数据目录：生产走 cfg，测试构造的 daemon 只有 ag，都空就返回空。
func (d *daemon) dataDirOrEmpty() string {
	if d.cfg != nil && d.cfg.DataDir != "" {
		return d.cfg.DataDir
	}
	if d.ag != nil {
		return d.ag.DataDir
	}
	return ""
}

// saveTaskText 把原话/任务书落进 artifacts（不进 prompt）：
// original.txt 是改写前的真原话，brief.txt 是这次交给执行环节的任务书。
func saveTaskText(dataDir, taskID, name, text string) {
	dir := filepath.Join(dataDir, "artifacts", taskID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600)
}

// mergeFacts 把模型写的「已核」并进前置事实，去掉重复与包含关系：
// 模型常把输入里的「前置已核」原样抄一遍，机械叠加会让同一条事实写两次，
// 任务书凭空多出一倍字数。分号切段逐条判重，"无" 一律忽略。
func mergeFacts(facts []string, extra string) []string {
	for _, part := range strings.Split(extra, "；") {
		part = strings.TrimSpace(part)
		if part == "" || part == "无" || factDuplicated(facts, part) {
			continue
		}
		facts = append(facts, part)
	}
	return facts
}

// factDuplicated 判一条事实是否与已有事实重复：精确相同、互相包含，
// 或指向同一个路径 / 同一个 host:port。最后一条是必需的——模型会把
// 「路径 /x 存在（315 行）」改写成「/x 存在，共 315 行」，字面不同、
// 说的是同一件事，只按字面判重挡不住。
func factDuplicated(facts []string, part string) bool {
	partKeys := factKeys(part)
	for _, f := range facts {
		if f == part || strings.Contains(part, f) || strings.Contains(f, part) {
			return true
		}
		for k := range factKeys(f) {
			if partKeys[k] {
				return true
			}
		}
	}
	return false
}

// factPathRE 抓事实里的绝对路径（至少 3 个字符，避免 /tmp 这类误伤不算——
// 单层目录照样抓，反正只用来判重）。
var factPathRE = regexp.MustCompile(`/[A-Za-z0-9_.@%+~-]{2,}(?:/[A-Za-z0-9_.@%+~-]+)*`)

// factKeys 取一条事实的「指向物」：绝对路径与 host:port。
// 用它判重比字符串比对稳：同一对象换种说法也能认出来。
func factKeys(s string) map[string]bool {
	keys := map[string]bool{}
	for _, m := range factPathRE.FindAllString(s, -1) {
		keys[strings.TrimRight(m, "/")] = true
	}
	for _, tok := range strings.Fields(precheckSeps.Replace(s)) {
		tok = strings.TrimRight(tok, ".,;!?")
		if looksHostPort(tok) {
			keys["hp:"+tok] = true
		}
	}
	return keys
}

// ensureBriefMethod：方法行必须是 registry 里真实可调的工具 id。
// 模型拒答/形状错导致 brief 降级时，方法行常常只剩大类（如 code/reverse），
// 执行层拿到大类没有任何可照做的入口——这里统一兜到 bash。
func (d *daemon) ensureBriefMethod(method string) string {
	m := strings.TrimSpace(method)
	if m == "" || d.reg == nil {
		return m
	}
	// 方法行允许「tool_id —— 说明」：只拿第一个 token 判定可调性。
	id := m
	if f := strings.Fields(m); len(f) > 0 {
		id = f[0]
	}
	if d.reg.Callable(id) {
		return m // 已经是可调工具，原样保留（幂等，避免二次包装）
	}
	if d.reg.Callable("cap-ops-bash") {
		return "cap-ops-bash —— 原方法「" + id + "」不可调，改用 bash 直接落地"
	}
	return m
}
