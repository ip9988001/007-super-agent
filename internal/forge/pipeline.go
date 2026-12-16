package forge

import (
	"007-super-agent/internal/prompt"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"007-super-agent/internal/executor"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/registry"
	"007-super-agent/internal/retrieval"
)

// ModelCall 是锻造的模型调用（由主程序接 llm.Client.CallTask）。
// frozen 是冻结提示词，tail 是本轮证据；返回模型回复正文。
type ModelCall func(ctx context.Context, taskID, frozen, tail string) (string, error)

// Runner 是命令执行器（executor.Executor 满足；测试用桩）。
type Runner interface {
	Run(req executor.RunRequest) (*executor.Result, *executor.Handle, error)
}

// ErrBudgetPaused 是预算耗尽（PAUSED_BUDGET，次日续跑）。
var ErrBudgetPaused = errors.New("forge: 当日进化预算已用完，暂停至次日")

// Pipeline 是锻造流水线（规格 §4–§8）。
type Pipeline struct {
	Store *Store
	Reg   *registry.Registry
	Led   *ledger.Ledger
	Ret   *retrieval.Client
	Model ModelCall
	Run   Runner

	SessionID string

	Now func() time.Time // 默认 time.Now；测试可注入固定时钟

	// 预算与配额（规格 §10；默认 0.50 元/天、每天最多 3 个缺口）。
	DailyBudgetMilli int64
	MaxGapsPerDay    int
}

func (p *Pipeline) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Pipeline) budgetMilli() int64 {
	if p.DailyBudgetMilli > 0 {
		return p.DailyBudgetMilli
	}
	return 500
}

func (p *Pipeline) maxGaps() int {
	if p.MaxGapsPerDay > 0 {
		return p.MaxGapsPerDay
	}
	return 3
}

// beijingDate 返回北京时间的日期（锻造任务的 task_id 用它）。
func beijingDate(t time.Time) string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	return t.In(loc).Format("2006-01-02")
}

// ForgeTaskID 返回当天的锻造任务号（费用归属用）。
func (p *Pipeline) ForgeTaskID() string {
	return "forge-" + beijingDate(p.now())
}

// callModel 是带预算检查的模型调用：每次调用前先查当天锻造任务的
// 累计费用，超支就记 PAUSED_BUDGET 并停在步骤边界（规格 §10）。
func (p *Pipeline) callModel(ctx context.Context, taskID, frozen, tail string) (string, error) {
	spent, err := p.Led.SummarizeExpenseByTask(taskID)
	if err != nil {
		return "", fmt.Errorf("forge budget: %w", err)
	}
	if spent.CostCNYMilli >= p.budgetMilli() {
		_ = p.Store.AppendEvent(Event{
			Event: EvPausedBudget, GapID: "", Input: taskID,
			Output: fmt.Sprintf("当日锻造费用 %d 毫分已达上限 %d", spent.CostCNYMilli, p.budgetMilli()),
			Result: "halt",
		})
		return "", ErrBudgetPaused
	}
	if p.Model == nil {
		return "", fmt.Errorf("forge: 未接模型")
	}
	reply, err := p.Model(ctx, taskID, frozen, tail)
	if err != nil && isTransientModelErr(err) {
		// 瞬时失败（超时/读响应失败）：等 5 秒重试 1 次，仍失败才上报。
		// 2026-11-19 缺口 1 第二轮：修复调用死于 context deadline exceeded。
		time.Sleep(5 * time.Second)
		return p.Model(ctx, taskID, frozen, tail)
	}
	return reply, err
}

// isTransientModelErr 判断模型调用错误是否值得重试（瞬时网络/超时）。
func isTransientModelErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "deadline exceeded") ||
		strings.Contains(msg, "timeout") ||
		strings.Contains(msg, "context deadline") ||
		strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "eof")
}

// localCheck 是第零层（规格 §2A.1）：本机注册表 + 已隔离记录强制全查。
// 2026-11-19 修正：判定改模型驱动——关键词重叠只做粗筛召回 top 5
// （不做决定），把缺口 + 候选喂给模型判 hit/coverage；覆盖 ≥80%
// 才算命中，不确定的一律算没命中。模型不可用/解析失败时默认没命中，
// 绝不误命中（宁可多搜一次，也不错杀一个缺口）；预算耗尽时返回
// ErrBudgetPaused 向上传。命中与未命中都写摘要进检索留痕。
func (p *Pipeline) localCheck(ctx context.Context, taskID, taskText string) (bool, string, error) {
	type cand struct {
		id, desc string
		hit      int
	}
	kws := retrieval.ExtractKeywords(taskText)
	if len(kws) == 0 {
		return false, "关键词为空，未做本地比对", nil
	}
	// 粗筛召回：按关键词重叠数排序，只取前 5 个候选（不做决定）。
	var cands []cand
	for _, e := range p.Reg.AllEntries() {
		hay := strings.ToLower(e.ToolID + " " + e.OneLiner + " " + e.Category + " " + e.Subcategory)
		hit := 0
		for _, kw := range kws {
			if strings.Contains(hay, strings.ToLower(kw)) {
				hit++
			}
		}
		if hit > 0 {
			cands = append(cands, cand{e.ToolID, e.OneLiner, hit})
		}
	}
	trials, _ := p.ListTrials()
	nBad := 0
	for _, tr := range trials {
		if tr.Status != "quarantined" && tr.Status != "deprecated" {
			continue
		}
		nBad++
		hay := strings.ToLower(tr.ToolID + " " + tr.GapID)
		hit := 0
		for _, kw := range kws {
			if strings.Contains(hay, strings.ToLower(kw)) {
				hit++
			}
		}
		if hit > 0 {
			cands = append(cands, cand{tr.ToolID, "已隔离/已废弃工具（状态 " + tr.Status + "）", hit})
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].hit > cands[j].hit })
	if len(cands) > 5 {
		cands = cands[:5]
	}
	if len(cands) == 0 {
		return false, fmt.Sprintf("注册表 %d 条：无关键词重叠候选；隔离/弃用记录 %d 条：无候选", len(p.Reg.AllEntries()), nBad), nil
	}
	var tail strings.Builder
	fmt.Fprintf(&tail, "缺口：%s\n候选（粗筛 top %d，只做召回，不做决定）：\n", taskText, len(cands))
	for i, c := range cands {
		fmt.Fprintf(&tail, "%d. %s：%s（关键词重叠 %d 个）\n", i+1, c.id, c.desc, c.hit)
	}
	reply, err := p.callModel(ctx, taskID, prompt.Get("15_forge_layer0"), tail.String())
	if err != nil {
		if errors.Is(err, ErrBudgetPaused) {
			return false, "第零层模型判定遇预算耗尽", err
		}
		// 模型不可用 → 默认没命中（绝不误命中），走外部搜索。
		return false, fmt.Sprintf("第零层模型判定失败（%v），按未命中处理；粗筛候选 %d 个", err, len(cands)), nil
	}
	d, perr := ParseLayer0Decision(reply)
	if perr != nil {
		return false, fmt.Sprintf("第零层模型回复解析失败（%v），按未命中处理；粗筛候选 %d 个", perr, len(cands)), nil
	}
	if !d.Hit || d.Coverage < 80 || strings.TrimSpace(d.ToolID) == "" {
		return false, fmt.Sprintf("第零层模型判定未命中（覆盖 %d%%，%s）；粗筛候选 %d 个", d.Coverage, d.Reason, len(cands)), nil
	}
	return true, fmt.Sprintf("注册表已有工具 %s（模型判定覆盖 %d%%：%s）", d.ToolID, d.Coverage, d.Reason), nil
}

// genQueries 让模型写检索查询词（聚焦 + 放宽各一条）。
func (p *Pipeline) genQueries(ctx context.Context, taskID, taskText string) (string, string, error) {
	reply, err := p.callModel(ctx, taskID, prompt.Get("13_forge_query"), "缺口："+taskText)
	if err != nil {
		return "", "", err
	}
	d, err := ParseQueryDecision(reply)
	if err != nil {
		return "", "", err
	}
	return d.Focused, d.Broad, nil
}

// rewriteQuery 让模型在 0 结果时重写查询。
func (p *Pipeline) rewriteQuery(ctx context.Context, taskID, taskText, prior string) (string, error) {
	reply, err := p.callModel(ctx, taskID, prompt.Get("14_forge_query_rewrite"), "缺口："+taskText+"\n已搜情况："+prior)
	if err != nil {
		return "", err
	}
	return ParseRewriteDecision(reply)
}

// judgeCoverage 让模型判单个候选的覆盖度（R4）。
func (p *Pipeline) judgeCoverage(ctx context.Context, taskID, taskText, candidate string) (int, string, error) {
	reply, err := p.callModel(ctx, taskID, prompt.Get("16_forge_coverage"), "缺口："+taskText+"\n候选："+candidate)
	if err != nil {
		return 0, "", err
	}
	return ParseCoverageDecision(reply)
}

// ProcessGaps 处理当天的缺口队列（规格 §4）：pending 在先、deferred
// （顺延的）在后，按 created_ts 排序，最多 MaxGapsPerDay 个。
// 30 天禁令：同一缺口签名被废弃过（DEPRECATED）则跳过。
func (p *Pipeline) ProcessGaps(ctx context.Context) (int, error) {
	if err := p.Store.EnsureDirs(); err != nil {
		return 0, err
	}
	pending, err := p.Store.ListGaps("pending")
	if err != nil {
		return 0, err
	}
	deferred, err := p.Store.ListGaps("deferred")
	if err != nil {
		return 0, err
	}
	var queue []Gap
	queue = append(queue, pending...)
	queue = append(queue, deferred...) // 顺延的在队列最高位续跑
	sort.Slice(queue, func(i, j int) bool { return queue[i].CreatedTS < queue[j].CreatedTS })
	// 30 天禁令：同一签名（task_text 前 200 字）被废弃过则跳过。
	banned := map[string]bool{}
	trials, _ := p.ListTrials()
	for _, tr := range trials {
		if tr.Status != "deprecated" || tr.DeprecatedUntil == "" {
			continue
		}
		if until, err := time.Parse(time.RFC3339, tr.DeprecatedUntil); err == nil && p.now().Before(until) {
			banned[firstRunes(tr.Signature, 200)] = true
		}
	}
	processed := 0
	for _, g := range queue {
		if processed >= p.maxGaps() {
			break
		}
		if banned[firstRunes(g.TaskText, 200)] {
			_ = p.Store.UpdateGapStatus(g.GapID, "rejected")
			_ = p.Store.AppendEvent(Event{
				Event: EvGapReported, GapID: g.GapID,
				Output: "同一缺口签名 30 天内被废弃，跳过重造",
				Result: "rejected",
			})
			continue
		}
		if err := p.ProcessGap(ctx, g); err != nil {
			if errors.Is(err, ErrBudgetPaused) {
				return processed, nil // 预算耗尽：停在步骤边界，次日续跑
			}
			return processed, err
		}
		processed++
	}
	return processed, nil
}

// retrieve 跑一次复用优先检索（第零层 + 外部层），ProcessGap 与
// RetrieveOnly 共用同一段代码，避免两处分叉。
func (p *Pipeline) retrieve(ctx context.Context, taskID string, gap Gap) (*retrieval.Trace, error) {
	return p.Ret.Retrieve(ctx, retrieval.GapInput{
		GapID: gap.GapID, TaskText: gap.TaskText,
		Keywords: gap.Keywords,
		LocalCheck: func(ctx context.Context, taskText string) (bool, string, error) {
			return p.localCheck(ctx, taskID, taskText)
		},
		QueryGen: func(ctx context.Context, taskText string) (string, string, error) {
			return p.genQueries(ctx, taskID, taskText)
		},
		RewriteQuery: func(ctx context.Context, taskText, prior string) (string, error) {
			return p.rewriteQuery(ctx, taskID, taskText, prior)
		},
		CoverageJudge: func(ctx context.Context, taskText, candidate string) (int, string, error) {
			return p.judgeCoverage(ctx, taskID, taskText, candidate)
		},
	})
}

// RetrieveOnly 只跑检索（第零层 + 外部层），写 trace 与留痕，
// 不分流、不画蓝图、不进 staging、不注册。
// 供验收回归用（旧缺口只验检索与第零层，不必全量重造）。
// 缺口状态不动（不改 pending/done），trace 文件照常落盘。
func (p *Pipeline) RetrieveOnly(ctx context.Context, gap Gap) (*retrieval.Trace, error) {
	taskID := p.ForgeTaskID()
	tr, err := p.retrieve(ctx, taskID, gap)
	if err != nil {
		_ = p.saveTrace(gap.GapID, tr)
		return tr, err
	}
	_ = p.saveTrace(gap.GapID, tr)
	_ = p.Store.AppendEvent(Event{
		Event: EvReuseSearchDone, GapID: gap.GapID,
		Input:  gap.TaskText,
		Output: fmt.Sprintf("outcome=%s searches=%d core=%d（仅检索验收，不分流/不注册）", tr.Outcome, tr.SearchesUsed, tr.CoreUsed),
		Result: "ok",
	})
	return tr, nil
}

// ProcessGap 跑通一个缺口的全流程：检索 → 分流 → 采用/包装或自造 →
// staging 试造 → 注册（风险分级门禁）。
func (p *Pipeline) ProcessGap(ctx context.Context, gap Gap) error {
	taskID := p.ForgeTaskID()
	if err := p.Store.UpdateGapStatus(gap.GapID, "processing"); err != nil {
		return err
	}
	// ---- 检索（复用优先；2026-11-19 修正：查询词、第零层、覆盖度
	// 三处关键判断全部改模型驱动，机械规则只做召回与回退） ----
	tr, err := p.retrieve(ctx, taskID, gap)
	if err != nil {
		// 限流顺延：记 SEARCH_DEFERRED_RATE_LIMIT，缺口留队列最高位，
		// 次日续跑，不转自造（交互-23 Q5）。
		var rlErr *retrieval.ErrRateLimited
		if errors.As(err, &rlErr) {
			_ = p.saveTrace(gap.GapID, tr)
			_ = p.Store.AppendEvent(Event{
				Event: EvSearchDeferredRateLimit, GapID: gap.GapID,
				Output:        fmt.Sprintf("检索到限顺延：%v", err),
				Result:        "halt",
				SelfCoreCalls: tr.CoreUsed,
			})
			_ = p.Store.UpdateGapStatus(gap.GapID, "deferred")
			return nil
		}
		_ = p.Store.UpdateGapStatus(gap.GapID, "pending")
		return fmt.Errorf("forge retrieve %s: %w", gap.GapID, err)
	}
	_ = p.saveTrace(gap.GapID, tr)
	_ = p.Store.AppendEvent(Event{
		Event: EvReuseSearchDone, GapID: gap.GapID,
		Input:  gap.TaskText,
		Output: fmt.Sprintf("outcome=%s searches=%d core=%d", tr.Outcome, tr.SearchesUsed, tr.CoreUsed),
		Result: "ok",
	})
	switch tr.Outcome {
	case "layer0":
		// 第零层命中：已有工具/已隔离记录，不做任何外部搜索，缺口关闭。
		_ = p.Store.UpdateGapStatus(gap.GapID, "done")
		return nil
	case "exhausted":
		_ = p.Store.AppendEvent(Event{
			Event: EvSearchExhaustedNoMatch, GapID: gap.GapID,
			Output: "3 次搜索无合格候选，转自造",
			Result: "ok",
		})
		return p.selfBuild(ctx, taskID, gap, tr, nil)
	case "recommend":
		// 模型分流：采用/包装 vs 自造。
		decision, err := p.triage(ctx, taskID, gap, tr)
		if err != nil {
			_ = p.Store.UpdateGapStatus(gap.GapID, "pending")
			return err
		}
		switch decision.Branch {
		case "adopt", "wrap":
			_ = p.Store.AppendEvent(Event{
				Event: map[string]string{"adopt": EvAdopted, "wrap": EvWrapped}[decision.Branch],
				GapID: gap.GapID,
				Output: fmt.Sprintf("candidate=%s coverage=%d%% wrapper_lines=%d license=%s reason=%s",
					decision.Candidate, decision.Coverage, decision.WrapperLines, decision.LicenseTier, decision.Reason),
				Result: "ok",
			})
			return p.adoptOrWrap(ctx, taskID, gap, tr, decision)
		default:
			_ = p.Store.AppendEvent(Event{
				Event: EvSelfBuild, GapID: gap.GapID,
				Output: fmt.Sprintf("分流结论：自造（%s）", decision.Reason),
				Result: "ok",
			})
			return p.selfBuild(ctx, taskID, gap, tr, decision)
		}
	default:
		return fmt.Errorf("forge: 未知检索结果 %q", tr.Outcome)
	}
}

// saveTrace 把检索留痕存到 data/forge/retrieval/<gap-id>.json（不进 wiki）。
func (p *Pipeline) saveTrace(gapID string, tr *retrieval.Trace) error {
	if tr == nil {
		return nil
	}
	b, err := json.MarshalIndent(tr, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(p.Store.RetrievalDir(), gapID+".json"), append(b, '\n'), 0o600)
}

// triage 调模型做分流判定。
func (p *Pipeline) triage(ctx context.Context, taskID string, gap Gap, tr *retrieval.Trace) (*TriageDecision, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "缺口 %s：%s\n触发：%s\n", gap.GapID, gap.TaskText, gap.Trigger)
	fmt.Fprintf(&b, "检索留痕：%s\n", tr.Summary())
	for i, c := range tr.Candidates {
		fmt.Fprintf(&b, "候选 %d：%s（运行需求 %s）stars=%d 许可=%s 最后提交=%s 安全标记=%s 红线=%v\n",
			i+1, c.FullName, c.RuntimeNeed, c.Stars, c.License, c.LastCommit, c.SecurityFlag, c.RedLines)
	}
	reply, err := p.callModel(ctx, taskID, prompt.Get("17_forge_triage"), b.String())
	if err != nil {
		return nil, err
	}
	return ParseTriageDecision(reply)
}

// ---- 自造分支 ----

// selfBuild 自造分支：蓝图 → staging 试造（测试不过时模型修脚本，
// 最多 2 轮）→ 注册。
func (p *Pipeline) selfBuild(ctx context.Context, taskID string, gap Gap, tr *retrieval.Trace, decision *TriageDecision) error {
	var tail strings.Builder
	fmt.Fprintf(&tail, "缺口 %s：%s\n触发：%s\n", gap.GapID, gap.TaskText, gap.Trigger)
	fmt.Fprintf(&tail, "检索留痕：%s\n", tr.Summary())
	if decision != nil {
		fmt.Fprintf(&tail, "分流结论：自造（%s）\n", decision.Reason)
	}
	if tr.Recommended != "" {
		// 有推荐候选却判自造：必须查覆盖矩阵（2026-11-19 缺口 1
		// 教训）。缺口分析里逐候选列：候选、覆盖率%、缺失能力
		// 清单、预估胶水行数；没有这张表，蓝图一定被打回。
		fmt.Fprintf(&tail, "注意：检索给出了推荐候选 %s，但分流判自造。缺口分析里必须逐候选列覆盖矩阵（候选、覆盖率%%、缺失能力清单、预估胶水行数、为何不采用），否则按误分流处理。\n", tr.Recommended)
	}
	fmt.Fprintf(&tail, "补充要求：JSON 里再加两个字段——category（9 大类之一：fetch/code/seo/design/security/runtime/media/ops/memory）与 subcategory（该大类的子类，见注册表 v1.7）；name 用英文 kebab-case。\n")
	reply, err := p.callModel(ctx, taskID, prompt.Get("12_forge_blueprint"), tail.String())
	if err != nil {
		_ = p.Store.UpdateGapStatus(gap.GapID, "pending")
		return err
	}
	bp, extra, err := p.parseAndWriteBlueprint(reply, gap, tr, decision)
	if err != nil {
		_ = p.Store.UpdateGapStatus(gap.GapID, "pending")
		return fmt.Errorf("forge blueprint %s: %w", gap.GapID, err)
	}
	stageDir := filepath.Join(p.Store.StagingDir(), gap.GapID)
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		return err
	}
	// staging 试造：先清空上轮残留（重跑/采用失败转自造时），再写脚本 + 静态检查。
	if ents, rerr := os.ReadDir(stageDir); rerr == nil {
		for _, de := range ents {
			_ = os.RemoveAll(filepath.Join(stageDir, de.Name()))
		}
	}
	scriptPath := filepath.Join(stageDir, bp.ScriptName)
	if err := os.WriteFile(scriptPath, []byte(bp.Script), 0o700); err != nil {
		return err
	}
	findings, err := ScanStagingFiles(stageDir)
	if err != nil {
		return err
	}
	if len(findings) > 0 {
		_ = p.Store.AppendEvent(Event{
			Event: EvTestFail, GapID: gap.GapID, BlueprintID: bp.ID,
			Output: "静态检查命中：" + strings.Join(findings, "; "),
			Result: "fail",
		})
		_ = p.Store.UpdateGapStatus(gap.GapID, "rejected")
		return nil
	}
	// 测试用例（缺口类必须回放 ≥1 条真实历史失败输入）。
	replay := p.replayInput(gap)
	tests, err := p.genTests(ctx, taskID, gap, bp.Name, bp.Description, bp.ScriptName, bp.Script, stageDir, replay)
	if err != nil {
		_ = p.Store.UpdateGapStatus(gap.GapID, "pending")
		return err
	}
	// 跑测试；不过时模型诊断修复（脚本/测试/输入文件三选一），最多 2 轮。
	// 失败的测试结果也落盘（排障无据是 2026-11-19 的教训）。
	resultMD, _, err := p.runTestsWithFix(ctx, taskID, gap, bp, stageDir, tests)
	_ = os.WriteFile(filepath.Join(stageDir, "test-result.md"), []byte(resultMD), 0o600)
	if err != nil {
		_ = p.Store.UpdateGapStatus(gap.GapID, "pending")
		return err
	}
	// 注册（风险分级门禁）。
	entry := registry.Entry{
		ToolID:         "forge-" + bp.Name,
		OneLiner:       bp.Description,
		WhenToUse:      extra.WhenToUse,
		EntryPoint:     scriptPath,
		CallType:       "cli",
		OutputContract: "stdout 输出处理结果，exit 0 为成功，非 0 为失败",
		SourceFile:     "forge:" + gap.GapID,
		Category:       p.validCategory(extra.Category),
		Subcategory:    p.validSubcategory(extra.Category, extra.Subcategory),
		Forged:         true,
		Experimental:   true,
		BlueprintID:    bp.ID,
		Risk:           bp.RiskLevel,
	}
	return p.register(ctx, taskID, gap, bp, entry)
}

// parseAndWriteBlueprint 解析模型输出的蓝图 JSON，校验后落盘并记账。
func (p *Pipeline) parseAndWriteBlueprint(reply string, gap Gap, tr *retrieval.Trace, decision *TriageDecision) (*Blueprint, blueprintExtra, error) {
	bp, err := ParseBlueprint(reply, gap.GapID)
	if err != nil {
		return nil, blueprintExtra{}, err
	}
	var extra blueprintExtra
	_ = json.Unmarshal([]byte(reply[strings.Index(reply, "{"):strings.LastIndex(reply, "}")+1]), &extra)
	bp.ReuseSearch = tr.Summary()
	if decision != nil {
		bp.ReuseSearch += fmt.Sprintf("\n分流结论：自造——%s", decision.Reason)
	}
	if err := p.Store.WriteBlueprint(bp); err != nil {
		return nil, blueprintExtra{}, err
	}
	_ = p.Store.AppendEvent(Event{
		Event: EvBlueprintWritten, GapID: gap.GapID, BlueprintID: bp.ID,
		Output: fmt.Sprintf("name=%s risk=%s", bp.Name, bp.RiskLevel),
		Result: "ok",
	})
	return bp, extra, nil
}

type blueprintExtra struct {
	Category    string `json:"category"`
	Subcategory string `json:"subcategory"`
	WhenToUse   string `json:"when_to_use"`
}

// runTestsWithFix 跑测试；不过时把失败结果喂给模型诊断修复
// （脚本错 / 测试错 / 输入文件缺失三选一，错哪边改哪边），最多 2 轮。
// 2 轮仍不过返回错误（缺口回 pending，次日人工看）。
// 同时返回最后一轮的逐条核验结果。
func (p *Pipeline) runTestsWithFix(ctx context.Context, taskID string, gap Gap, bp *Blueprint, stageDir string, plan *TestPlan) (string, []testVerdict, error) {
	resultMD, verdicts, err := p.runTests(ctx, taskID, gap, stageDir, bp.ScriptName, plan, true)
	for round := 0; round < 2 && err != nil; round++ {
		var b strings.Builder
		fmt.Fprintf(&b, "工具：%s（%s）\n缺口：%s\n", bp.Name, bp.Description, gap.TaskText)
		fmt.Fprintf(&b, "当前脚本（%s）：\n```\n%s\n```\n", bp.ScriptName, bp.Script)
		planB, _ := json.MarshalIndent(plan, "", "  ")
		fmt.Fprintf(&b, "当前测试计划：\n```json\n%s\n```\n", string(planB))
		if ents, rerr := os.ReadDir(stageDir); rerr == nil {
			var names []string
			for _, de := range ents {
				names = append(names, de.Name())
			}
			fmt.Fprintf(&b, "staging 现有文件：%s\n", strings.Join(names, ", "))
		}
		fmt.Fprintf(&b, "测试失败结果：\n%s\n", resultMD)
		reply, merr := p.callModel(ctx, taskID, prompt.Get("19_forge_fix"), b.String())
		if merr != nil {
			return resultMD, verdicts, merr
		}
		fixed, ferr := ParseFixPlan(reply, bp.ScriptName)
		if ferr != nil {
			return resultMD, verdicts, ferr
		}
		bp.Script = fixed.Script
		if fixed.ScriptName != "" {
			bp.ScriptName = fixed.ScriptName
		}
		scriptPath := filepath.Join(stageDir, bp.ScriptName)
		if werr := os.WriteFile(scriptPath, []byte(bp.Script), 0o700); werr != nil {
			return resultMD, verdicts, werr
		}
		// 蓝图里的脚本同步更新（留痕一致）。
		_ = p.Store.WriteBlueprint(bp)
		plan = &TestPlan{Tests: fixed.Tests, Fixtures: fixed.Fixtures}
		resultMD, verdicts, err = p.runTests(ctx, taskID, gap, stageDir, bp.ScriptName, plan, true)
	}
	return resultMD, verdicts, err
}

// replayInput 取该缺口对应的真实历史失败输入（执行账本）。
// 有则返回原命令文本，供 genTests 强制回放；没有返回空串。
func (p *Pipeline) replayInput(gap Gap) string {
	toolID := ""
	if gap.Evidence != nil {
		if v, ok := gap.Evidence["tool_id"].(string); ok {
			toolID = v
		}
	}
	if toolID == "" {
		return ""
	}
	failed, err := p.Led.FailedInputs(toolID, 1)
	if err != nil || len(failed) == 0 {
		return ""
	}
	return failed[0].Command
}

// genTests 调模型生成 staging 测试计划（≥3 条用例 + 输入文件）。
// 把真实脚本文件名与全文、staging 现有文件清单都给模型，测试必须
// 按真实接口写、引用的输入文件必须在 fixtures 里声明。
func (p *Pipeline) genTests(ctx context.Context, taskID string, gap Gap, toolName, toolDesc, scriptName, script, stageDir, replay string) (*TestPlan, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "工具：%s\n说明：%s\n缺口：%s\n", toolName, toolDesc, gap.TaskText)
	fmt.Fprintf(&b, "staging 目录：%s\n", stageDir)
	fmt.Fprintf(&b, "真实脚本文件名：%s（测试的 argv 里必须出现它）\n", scriptName)
	fmt.Fprintf(&b, "真实脚本全文：\n```\n%s\n```\n", script)
	if ents, err := os.ReadDir(stageDir); err == nil {
		var names []string
		for _, de := range ents {
			names = append(names, de.Name())
		}
		fmt.Fprintf(&b, "staging 现有文件：%s\n", strings.Join(names, ", "))
	}
	if replay != "" {
		fmt.Fprintf(&b, "真实历史失败输入（必须回放其中至少 1 条）：%s\n", replay)
	}
	reply, err := p.callModel(ctx, taskID, prompt.Get("18_forge_tests"), b.String())
	if err != nil {
		return nil, err
	}
	return ParseTestCases(reply, scriptName)
}

// runTests 在 staging 里跑测试用例，返回 test-result.md 全文与逐条核验
// 结果。
// 先写 fixtures（测试用的输入文件），再跑；argv 里与 staging 文件
// 同名的相对路径解析成绝对路径（执行器的工作目录不是 staging，
// 相对路径不解析就找不到文件）；offlineCapable 时用 unshare -n 断网跑
// （离线类工具强制断网试跑）。
func (p *Pipeline) runTests(ctx context.Context, taskID string, gap Gap, stageDir, entryName string, plan *TestPlan, offlineCapable bool) (string, []testVerdict, error) {
	// 测试留痕（复活重跑用）：把用例与输入文件原样存进 staging。
	if tb, err := json.MarshalIndent(plan, "", "  "); err == nil {
		_ = os.WriteFile(filepath.Join(stageDir, "tests.json"), append(tb, '\n'), 0o600)
	}
	// 写 fixtures。
	for _, f := range plan.Fixtures {
		dst := filepath.Join(stageDir, filepath.Base(f.Name))
		if err := os.WriteFile(dst, []byte(f.Content), 0o600); err != nil {
			return "", nil, fmt.Errorf("forge tests %s: 写 fixture %s 失败: %w", gap.GapID, f.Name, err)
		}
	}
	tests := plan.Tests
	var b strings.Builder
	fmt.Fprintf(&b, "# 测试结果 %s\n\n", gap.GapID)
	fmt.Fprintf(&b, "- 工具：%s\n- 时间：%s\n\n", entryName, p.now().UTC().Format(time.RFC3339))
	passed := 0
	verdicts := make([]testVerdict, 0, len(tests))
	for i, tc := range tests {
		argv := append([]string{}, tc.Argv...)
		if offlineCapable {
			argv = append([]string{"unshare", "-n"}, argv...)
		}
		// 工作目录 = staging：argv 原样传（入口脚本名与输入文件
		// 都是 staging 内的相对路径）。2026-11-19 缺口 1 第五轮教训：
		// 把相对路径解析成绝对路径后，要求相对路径的脚本直接报错
		// exit 2（3/4 个用例因此失败），改走工作目录才是正解。
		res, h, err := p.Run.Run(executor.RunRequest{
			TaskID: taskID, SessionID: p.SessionID,
			ToolID: "forge-staging", Argv: argv, Dir: stageDir,
			Timeout: 25 * time.Second,
		})
		if err != nil {
			fmt.Fprintf(&b, "## %d. %s — FAIL\n- 命令：%v\n- 错误：%v\n\n", i+1, tc.Name, argv, err)
			verdicts = append(verdicts, testVerdict{Name: tc.Name, ExitCode: -1, Expect: tc.ExpectContains, ExpectFail: tc.ExpectFail})
			continue
		}
		if h != nil {
			res, err = h.Wait()
			if err != nil {
				fmt.Fprintf(&b, "## %d. %s — FAIL\n- 命令：%v\n- 错误：%v\n\n", i+1, tc.Name, argv, err)
				verdicts = append(verdicts, testVerdict{Name: tc.Name, ExitCode: -1, Expect: tc.ExpectContains, ExpectFail: tc.ExpectFail})
				continue
			}
		}
		var ok bool
		if tc.ExpectFail {
			// 失败用例：工具应正确报错（退出码非 0）。
			ok = res.ExitCode != 0
		} else {
			ok = res.ExitCode == 0
		}
		// 期望子串在完整输出里找，不是在 20 行尾巴里找（2026-11-19
		// 缺口 1 教训：脚本输出 pretty-JSON 时 `"item_count": 5` 在
		// 第 4 行，StdoutTail 只留末尾 20 行，断言在正确输出上必然
		// 失败，修理工两轮修不好——bug 在 harness 不在脚本。
		// 执行器 Result 自带 StdoutFull/StderrFull（1MB 封顶）；
		// 桩/旧调用方没填时回退到尾巴/错误头）。
		stdout := res.StdoutFull
		if stdout == "" {
			stdout = res.StdoutTail
		}
		stderr := res.StderrFull
		if stderr == "" {
			stderr = res.ErrHead
		}
		matched := tc.ExpectContains == "" || strings.Contains(stdout+stderr, tc.ExpectContains)
		if ok && !matched {
			ok = false
		}
		status := "PASS"
		if !ok {
			status = "FAIL"
		} else {
			passed++
		}
		verdicts = append(verdicts, testVerdict{Name: tc.Name, ExitCode: res.ExitCode, Expect: tc.ExpectContains, ExpectFail: tc.ExpectFail, Passed: ok, Matched: matched})
		fmt.Fprintf(&b, "## %d. %s — %s\n- 命令：%v\n- 退出码：%d\n- 期望 stdout 含：%q\n- stdout 尾部：\n```\n%s\n```\n- stderr 头部：%s\n\n",
			i+1, tc.Name, status, argv, res.ExitCode, tc.ExpectContains, res.StdoutTail, res.ErrHead)
	}
	fmt.Fprintf(&b, "## 汇总\n通过 %d/%d\n", passed, len(tests))
	if passed < len(tests) {
		_ = p.Store.AppendEvent(Event{
			Event: EvTestFail, GapID: gap.GapID,
			Output: fmt.Sprintf("测试通过 %d/%d", passed, len(tests)),
			Result: "fail",
		})
		return b.String(), verdicts, fmt.Errorf("forge tests %s: 只通过 %d/%d", gap.GapID, passed, len(tests))
	}
	_ = p.Store.AppendEvent(Event{
		Event: EvTestPass, GapID: gap.GapID,
		Output: fmt.Sprintf("测试通过 %d/%d", passed, len(tests)),
		Result: "ok",
	})
	return b.String(), verdicts, nil
}

// testVerdict 是一条 staging 测试用例的逐条核验结果
// （完整 stdout 全文在 test-result.md 里）。
type testVerdict struct {
	Name       string
	ExitCode   int
	Expect     string // 期望 stdout（含）/stderr 里出现的子串；空表示只看退出码
	ExpectFail bool
	Passed     bool
	Matched    bool // Expect 非空时，子串是否在 stdout+stderr 里命中
}

// commonPrefixRunes 返回一组字符串的最长公共前缀（按 rune 计）。
func commonPrefixRunes(ss []string) string {
	if len(ss) == 0 {
		return ""
	}
	rs := [][]rune{[]rune(ss[0])}
	for _, s := range ss[1:] {
		rs = append(rs, []rune(s))
	}
	n := len(rs[0])
	for _, r := range rs[1:] {
		if len(r) < n {
			n = len(r)
		}
	}
	i := 0
	for ; i < n; i++ {
		for _, r := range rs[1:] {
			if r[i] != rs[0][i] {
				return string(rs[0][:i])
			}
		}
	}
	return string(rs[0][:n])
}

// validCategory 校验分类（9 大类）；非法回退到 ops。
func (p *Pipeline) validCategory(c string) string {
	if c == "" {
		return "ops"
	}
	for _, cat := range p.Reg.CategoryMetas() {
		if cat.ID == c {
			return c
		}
	}
	return "ops"
}

// validSubcategory 校验子类；非法回退到该大类的第一个子类。
func (p *Pipeline) validSubcategory(category, sub string) string {
	if sub == "" {
		return ""
	}
	subs := p.Reg.SubcategoriesOf(category)
	for _, s := range subs {
		if s.ID == sub {
			return sub
		}
	}
	if len(subs) > 0 {
		return subs[0].ID
	}
	return ""
}
