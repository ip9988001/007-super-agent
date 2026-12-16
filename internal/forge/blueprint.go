package forge

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Blueprint 是蓝图（规格 §3，存 data/forge/blueprints/<gap-id>.md）。
// 模型输出 JSON，解析校验后渲染成 Markdown 落盘。
type Blueprint struct {
	ID                 string `json:"id"`
	Name               string `json:"name"` // 工具名，英文 kebab-case
	Description        string `json:"description"`
	WhenToUse          string `json:"when_to_use"`
	GapAnalysis        string `json:"gap_analysis"`
	SolutionDesign     string `json:"solution_design"`
	ImplementationPlan string `json:"implementation_plan"`
	RiskLevel          string `json:"risk_level"` // low / medium / high
	RiskMitigation     string `json:"risk_mitigation"`
	SafetyChecks       string `json:"safety_checks"`
	Credentials        string `json:"credentials"` // 会访问的凭据/环境变量，没有写 none，必须声明
	SourceGap          string `json:"source_gap"`
	ReuseSearch        string `json:"reuse_search"` // 检索留痕引用 + 分流结论 + 参考链接清单
	ScriptName         string `json:"script_name"`  // 试造脚本文件名，如 tool.py
	Script             string `json:"script"`       // 完整脚本内容（自造分支）
}

// prompt.Get("12_forge_blueprint") 是蓝图生成的冻结提示词。

// ParseBlueprint 解析模型输出的蓝图 JSON（模型常在 JSON 外包一层解释文字，
// 先取最外层 JSON 对象）。必填字段缺失、risk_level 非法都返回错误。
// flexString 接受 JSON 字符串或字符串数组（数组按行拼接成一段文本）。
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*f = flexString(s)
		return nil
	}
	var arr []string
	if err := json.Unmarshal(b, &arr); err == nil {
		*f = flexString(strings.Join(arr, "\n"))
		return nil
	}
	return fmt.Errorf("既不是字符串也不是字符串数组")
}

func ParseBlueprint(reply, gapID string) (*Blueprint, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < 0 || end < start {
		return nil, fmt.Errorf("forge blueprint: 回复里没有 JSON 对象")
	}
	// 模型偶尔把文本字段写成字符串数组（如 safety_checks 列成清单），
	// 用 flexString 容忍两种形式（数组按行拼接）。2026-11-19 缺口 1
	// 第四轮：safety_checks 回了数组，整轮直接失败。
	var raw struct {
		Name               string     `json:"name"`
		Description        flexString `json:"description"`
		GapAnalysis        flexString `json:"gap_analysis"`
		SolutionDesign     flexString `json:"solution_design"`
		ImplementationPlan flexString `json:"implementation_plan"`
		RiskLevel          string     `json:"risk_level"`
		RiskMitigation     flexString `json:"risk_mitigation"`
		SafetyChecks       flexString `json:"safety_checks"`
		Credentials        string     `json:"credentials"`
		ScriptName         string     `json:"script_name"`
		Script             flexString `json:"script"`
		Category           string     `json:"category"`
		Subcategory        string     `json:"subcategory"`
		ReuseSearch        flexString `json:"reuse_search"`
	}
	if err := json.Unmarshal([]byte(reply[start:end+1]), &raw); err != nil {
		return nil, fmt.Errorf("forge blueprint: JSON 非法: %w", err)
	}
	bp := Blueprint{
		Name: raw.Name, Description: string(raw.Description),
		GapAnalysis:        string(raw.GapAnalysis),
		SolutionDesign:     string(raw.SolutionDesign),
		ImplementationPlan: string(raw.ImplementationPlan),
		RiskLevel:          raw.RiskLevel,
		RiskMitigation:     string(raw.RiskMitigation),
		SafetyChecks:       string(raw.SafetyChecks),
		Credentials:        raw.Credentials, ScriptName: raw.ScriptName,
		Script:      string(raw.Script),
		ReuseSearch: string(raw.ReuseSearch),
	}
	bp.ID = "bp-" + gapID
	bp.SourceGap = gapID
	for field, v := range map[string]string{
		"name": bp.Name, "description": bp.Description,
		"gap_analysis": bp.GapAnalysis, "solution_design": bp.SolutionDesign,
		"implementation_plan": bp.ImplementationPlan,
		"risk_level":          bp.RiskLevel, "risk_mitigation": bp.RiskMitigation,
		"safety_checks": bp.SafetyChecks, "credentials": bp.Credentials,
		"script_name": bp.ScriptName, "script": bp.Script,
	} {
		if strings.TrimSpace(v) == "" {
			return nil, fmt.Errorf("forge blueprint: 字段 %q 为空", field)
		}
	}
	switch bp.RiskLevel {
	case "low", "medium", "high":
	default:
		return nil, fmt.Errorf("forge blueprint: risk_level %q 非法", bp.RiskLevel)
	}
	if len([]rune(bp.Description)) < 10 || len([]rune(bp.Description)) > 1200 {
		return nil, fmt.Errorf("forge blueprint: description 长度 %d 不在合理范围",
			len([]rune(bp.Description)))
	}
	return &bp, nil
}

// RenderMarkdown 把蓝图渲染成 Markdown（落盘格式，规格 §3）。
func (bp *Blueprint) RenderMarkdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 蓝图 %s\n\n", bp.ID)
	fmt.Fprintf(&b, "- 工具名：%s\n- 风险等级：%s\n- 来源缺口：%s\n- 凭据声明：%s\n\n",
		bp.Name, bp.RiskLevel, bp.SourceGap, bp.Credentials)
	fmt.Fprintf(&b, "## 描述\n%s\n\n", bp.Description)
	fmt.Fprintf(&b, "## 缺口分析\n%s\n\n", bp.GapAnalysis)
	fmt.Fprintf(&b, "## 方案设计\n%s\n\n", bp.SolutionDesign)
	fmt.Fprintf(&b, "## 实施计划\n%s\n\n", bp.ImplementationPlan)
	fmt.Fprintf(&b, "## 风险缓解\n%s\n\n", bp.RiskMitigation)
	fmt.Fprintf(&b, "## 安全检查\n%s\n\n", bp.SafetyChecks)
	fmt.Fprintf(&b, "## 复用检索\n%s\n\n", bp.ReuseSearch)
	fmt.Fprintf(&b, "## 试造脚本（%s）\n```\n%s\n```\n", bp.ScriptName, bp.Script)
	return b.String()
}

// WriteBlueprint 写蓝图文件（0600）。
func (s *Store) WriteBlueprint(bp *Blueprint) error {
	if err := s.EnsureDirs(); err != nil {
		return err
	}
	return os.WriteFile(
		filepath.Join(s.BlueprintsDir(), bp.SourceGap+".md"),
		[]byte(bp.RenderMarkdown()), 0o600)
}

// ReadBlueprint 读蓝图文件（只读 Markdown 原文）。
func (s *Store) ReadBlueprint(gapID string) (string, error) {
	b, err := os.ReadFile(filepath.Join(s.BlueprintsDir(), gapID+".md"))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ---- 查询词生成（2026-11-19 修正：关键判断改 LLM 驱动） ----

// prompt.Get("13_forge_query") 是查询词生成的冻结提示词：模型按缺口写两条查询。

// QueryDecision 是查询词生成的模型输出。
type QueryDecision struct {
	Focused string `json:"focused"`
	Broad   string `json:"broad"`
}

// ParseQueryDecision 解析查询词生成 JSON（focused 必填）。
func ParseQueryDecision(reply string) (*QueryDecision, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < 0 || end < start {
		return nil, fmt.Errorf("forge queries: 回复里没有 JSON 对象")
	}
	var d QueryDecision
	if err := json.Unmarshal([]byte(reply[start:end+1]), &d); err != nil {
		return nil, fmt.Errorf("forge queries: JSON 非法: %w", err)
	}
	if strings.TrimSpace(d.Focused) == "" {
		return nil, fmt.Errorf("forge queries: focused 为空")
	}
	return &d, nil
}

// prompt.Get("14_forge_query_rewrite") 是查询重写（0 结果时）的冻结提示词。

// ParseRewriteDecision 解析查询重写 JSON（query 必填）。
func ParseRewriteDecision(reply string) (string, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < 0 || end < start {
		return "", fmt.Errorf("forge rewrite: 回复里没有 JSON 对象")
	}
	var d struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal([]byte(reply[start:end+1]), &d); err != nil {
		return "", fmt.Errorf("forge rewrite: JSON 非法: %w", err)
	}
	if strings.TrimSpace(d.Query) == "" {
		return "", fmt.Errorf("forge rewrite: query 为空")
	}
	return d.Query, nil
}

// ---- 第零层模型判定（2026-11-19 修正：关键判断改 LLM 驱动） ----

// prompt.Get("15_forge_layer0") 是第零层判定的冻结提示词：模型判已有工具是否
// 真能覆盖缺口。只输出 JSON，不要解释。

// Layer0Decision 是第零层判定的模型输出。
type Layer0Decision struct {
	Hit      bool   `json:"hit"`
	ToolID   string `json:"tool_id"`
	Coverage int    `json:"coverage"`
	Reason   string `json:"reason"`
}

// ParseLayer0Decision 解析第零层判定 JSON。
func ParseLayer0Decision(reply string) (*Layer0Decision, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < 0 || end < start {
		return nil, fmt.Errorf("forge layer0: 回复里没有 JSON 对象")
	}
	var d Layer0Decision
	if err := json.Unmarshal([]byte(reply[start:end+1]), &d); err != nil {
		return nil, fmt.Errorf("forge layer0: JSON 非法: %w", err)
	}
	return &d, nil
}

// ---- 覆盖度判定（2026-11-19 修正：关键判断改 LLM 驱动） ----

// prompt.Get("16_forge_coverage") 是候选覆盖度判定的冻结提示词。

// ParseCoverageDecision 解析覆盖度判定 JSON。
func ParseCoverageDecision(reply string) (int, string, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < 0 || end < start {
		return 0, "", fmt.Errorf("forge coverage: 回复里没有 JSON 对象")
	}
	var d struct {
		Coverage int    `json:"coverage"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(reply[start:end+1]), &d); err != nil {
		return 0, "", fmt.Errorf("forge coverage: JSON 非法: %w", err)
	}
	if d.Coverage < 0 || d.Coverage > 100 {
		return 0, "", fmt.Errorf("forge coverage: 覆盖度 %d 超出 0-100", d.Coverage)
	}
	return d.Coverage, d.Reason, nil
}

// ---- 分流判定（规格 §2A.4，锻造侧模型调用） ----

// prompt.Get("17_forge_triage") 是分流判定的冻结提示词：决定采用/包装 vs 自造。

// TriageDecision 是分流判定的模型输出。
type TriageDecision struct {
	Branch       string `json:"branch"` // adopt / wrap / self_build
	Candidate    string `json:"candidate"`
	Coverage     int    `json:"coverage"`
	Reason       string `json:"reason"`
	WrapperLines int    `json:"wrapper_lines"`
	LicenseTier  string `json:"license_tier"`
}

// minAdoptCoverage 是「采用 / 包装」分支要求的最低覆盖度。
//
// 2026-12-07 从 80 降到 60：摸排实测 39 份检索里 25 份有候选（含 8821 星
// 的 cloudflare/agentic-inbox），但 80% 硬门槛几乎全否，一律强制改判自造；
// 而自造那条路当时是死的（22 个 forged 工具 0 个可用）——两条路都不通。
// 60% 放「包一层就够用」的候选进来，剩余缺口由胶水行数上限（100 行）兜住。
const minAdoptCoverage = 60

// ParseTriageDecision 解析分流判定 JSON，校验硬规则（模型判错时
// 在这里兜底：覆盖 <60% 或胶水 >100 行却判了采用/包装 → 强制改判自造）。
func ParseTriageDecision(reply string) (*TriageDecision, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < 0 || end < start {
		return nil, fmt.Errorf("forge triage: 回复里没有 JSON 对象")
	}
	var d TriageDecision
	if err := json.Unmarshal([]byte(reply[start:end+1]), &d); err != nil {
		return nil, fmt.Errorf("forge triage: JSON 非法: %w", err)
	}
	switch d.Branch {
	case "adopt", "wrap", "self_build":
	default:
		return nil, fmt.Errorf("forge triage: branch %q 非法", d.Branch)
	}
	if d.Branch != "self_build" {
		if strings.TrimSpace(d.Candidate) == "" {
			return nil, fmt.Errorf("forge triage: 采用/包装分支缺 candidate")
		}
		// 硬规则兜底：模型判错时强制改判自造（不静默放行）。
		// 许可证不参与兜底（2026-11-19 用户定：只记录，不否决）。
		if d.Coverage < minAdoptCoverage || d.WrapperLines > 100 {
			d.Branch = "self_build"
			d.Reason = fmt.Sprintf("硬规则兜底改判自造（coverage=%d wrapper_lines=%d license=%s 只记录）：%s",
				d.Coverage, d.WrapperLines, d.LicenseTier, d.Reason)
		}
	}
	return &d, nil
}

// ---- 测试用例生成（规格 §5，staging 用） ----

// prompt.Get("18_forge_tests") 是测试用例生成的冻结提示词。
// 关键契约（2026-11-19 实测教训）：测试必须调用下面给出的真实脚本文件
// 名与真实命令行接口，不许凭空编一个 tool.py / --input；测试引用的
// 每个输入文件必须在 fixtures 里声明（流水线会先写进 staging），
// 否则测试跑不到输入文件、必然失败。

// TestCase 是一条 staging 测试用例。
// ExpectFail 为 true 时通过标准是退出码非 0（工具应正确报错）。
type TestCase struct {
	Name           string   `json:"name"`
	Argv           []string `json:"argv"`
	ExpectContains string   `json:"expect_contains"`
	ExpectFail     bool     `json:"expect_fail,omitempty"`
}

// TestFixture 是测试用的输入文件（流水线先写进 staging 再跑测试）。
type TestFixture struct {
	Name    string `json:"name"`
	Content string `json:"content"`
}

// TestPlan 是一次测试生成的完整计划：输入文件 + 用例。
type TestPlan struct {
	Tests    []TestCase    `json:"tests"`
	Fixtures []TestFixture `json:"fixtures"`
}

// ParseTestCases 解析测试计划 JSON（须 ≥3 条用例；每条 argv 必须含
// entryName——测试测的是这个工具，不是凭空编的别的文件）。
func ParseTestCases(reply, entryName string) (*TestPlan, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < 0 || end < start {
		return nil, fmt.Errorf("forge tests: 回复里没有 JSON 对象")
	}
	var plan TestPlan
	if err := json.Unmarshal([]byte(reply[start:end+1]), &plan); err != nil {
		return nil, fmt.Errorf("forge tests: JSON 非法: %w", err)
	}
	if len(plan.Tests) < 3 {
		return nil, fmt.Errorf("forge tests: 只有 %d 条，须 ≥3 条", len(plan.Tests))
	}
	for i, tc := range plan.Tests {
		if strings.TrimSpace(tc.Name) == "" || len(tc.Argv) == 0 {
			return nil, fmt.Errorf("forge tests: 第 %d 条用例缺 name 或 argv", i+1)
		}
		hit := false
		for _, a := range tc.Argv {
			if a == entryName {
				hit = true
				break
			}
		}
		if entryName != "" && !hit {
			return nil, fmt.Errorf("forge tests: 第 %d 条用例 argv 里没有入口脚本 %q（测试必须测这个工具）", i+1, entryName)
		}
	}
	for i, f := range plan.Fixtures {
		if strings.TrimSpace(f.Name) == "" {
			return nil, fmt.Errorf("forge tests: 第 %d 个 fixture 缺 name", i+1)
		}
	}
	return &plan, nil
}

// ---- 诊断式修复（规格 §5：测试不过时先判哪边错，再改错的那边） ----

// prompt.Get("19_forge_fix") 是诊断式修复的冻结提示词：模型先判是脚本错、
// 测试错、还是测试引用的输入文件缺失，再返回完整修正集（没错的
// 一边原样返回）。只修脚本的旧路子在接口错配时永远修不好。

// FixPlan 是诊断式修复的模型输出（脚本 + 测试 + 输入文件全套）。
type FixPlan struct {
	ScriptName string        `json:"script_name"`
	Script     string        `json:"script"`
	Tests      []TestCase    `json:"tests"`
	Fixtures   []TestFixture `json:"fixtures"`
}

// ParseFixPlan 解析诊断式修复 JSON（script 必须非空，tests 须 ≥3 条，
// 每条 argv 须含入口脚本）。
func ParseFixPlan(reply, entryName string) (*FixPlan, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < 0 || end < start {
		return nil, fmt.Errorf("forge fix: 回复里没有 JSON 对象")
	}
	var f FixPlan
	if err := json.Unmarshal([]byte(reply[start:end+1]), &f); err != nil {
		return nil, fmt.Errorf("forge fix: JSON 非法: %w", err)
	}
	if strings.TrimSpace(f.Script) == "" {
		return nil, fmt.Errorf("forge fix: script 为空")
	}
	if len(f.Tests) < 3 {
		return nil, fmt.Errorf("forge fix: 测试只有 %d 条，须 ≥3 条", len(f.Tests))
	}
	for i, tc := range f.Tests {
		hit := false
		for _, a := range tc.Argv {
			if a == entryName || a == f.ScriptName {
				hit = true
				break
			}
		}
		if !hit {
			return nil, fmt.Errorf("forge fix: 第 %d 条用例 argv 里没有入口脚本", i+1)
		}
	}
	return &f, nil
}
