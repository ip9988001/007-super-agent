package main

import (
	"strings"
	"testing"

	"007-super-agent/internal/agent"
)

// TestParseBriefLines 模型输出必须能容忍 markdown 前缀（**任务**：/- 目标：/# 验收：）。
func TestParseBriefLines(t *testing.T) {
	reply := `**任务**：逆向这个二进制，看看它的授权校验
- 目标：给出授权校验的判定逻辑与关键函数
2. 产物：data/workspace/t-1/report.md
# 验收：报告含「校验函数」一节，且给出可验证的 patch 位置
**边界**：只读，不要改原文件
**已核**：无`
	f, ok := parseBriefLines(reply)
	if !ok {
		t.Fatalf("解析失败，原文：%s", reply)
	}
	if !strings.Contains(f.Task, "逆向这个二进制") || !strings.Contains(f.Accept, "校验函数") {
		t.Fatalf("字段错位：%+v", f)
	}
	if !strings.Contains(f.Boundary, "只读") {
		t.Fatalf("边界没解析出来：%+v", f)
	}
}

// 缺关键行（目标/产物/验收）必须判失败，交给规则版兜底——宁可回退，不可交半份。
func TestParseBriefLinesRejectsPartial(t *testing.T) {
	if _, ok := parseBriefLines("任务：做点事\n目标：做事"); ok {
		t.Fatal("缺产物/验收时不该判成功")
	}
	if _, ok := parseBriefLines("抱歉，我不能帮你做这个。"); ok {
		t.Fatal("拒答文本不该被解析成任务书")
	}
}

// 规则版与模型版必须共用同一套渲染格式（BriefFields + RenderBrief）。
func TestRenderBriefFormatStable(t *testing.T) {
	got := renderForTest()
	for _, want := range []string{"【任务书】", "任务：", "目标：", "产物：", "验收：", "边界：", "【原话】"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
}

func renderForTest() string {
	f, ok := parseBriefLines("任务：X\n目标：Y\n产物：Z\n验收：W\n边界：只读")
	if !ok {
		return ""
	}
	return agent.RenderBrief(f)
}

// ── 前置两遍展开（2026-12-04）────────────────────────────────────────

// 第 1 遍只给大类清单，第 2 遍只给工具清单：两遍的追加块不能串味。
func TestStageFrozenBlocks(t *testing.T) {
	s1 := stage1Frozen("BASE", nil)
	if !strings.HasPrefix(s1, "BASE") || !strings.Contains(s1, "第 1 遍") {
		t.Fatalf("第 1 遍冻结前缀不对：\n%s", s1)
	}
	if strings.Contains(s1, "cap-code-rea") {
		t.Error("第 1 遍不该出现 tool_id")
	}
	s2 := stage2Frozen("BASE", "- cap-code-rea: 逆向总控")
	if !strings.HasPrefix(s2, "BASE") || !strings.Contains(s2, "第 2 遍") ||
		!strings.Contains(s2, "cap-code-rea") {
		t.Fatalf("第 2 遍冻结前缀不对：\n%s", s2)
	}
}

// 【方法】必须把 tool_id 写死，且把模型的理由剥干净（不留「方法：」「——」）。
func TestToolMethodLineCarriesToolID(t *testing.T) {
	got := toolMethodLine(nil, "cap-code-rea", "方法：cap-code-rea —— 逆向看授权校验")
	if !strings.Contains(got, "cap-code-rea") || (!strings.Contains(got, "直接调") && !strings.Contains(got, "优先调")) {
		t.Fatalf("方法行没写死 tool_id：\n%s", got)
	}
	if strings.Contains(got, "——") || strings.Contains(got, "方法：cap") {
		t.Errorf("理由没剥干净：\n%s", got)
	}
	if !strings.Contains(got, "逆向看授权校验") {
		t.Errorf("理由丢了：\n%s", got)
	}
}

// 第 2 遍的输入必须带第 1 遍草稿：两遍的任务栏不能漂。
func TestAuthorInputStage2CarriesDraft(t *testing.T) {
	draft := agent.BriefFields{Task: "T", Goal: "G", Artifact: "A", Accept: "C", Boundary: "B"}
	got := authorInputStage2("t-1", "原话", draft, []string{"入口已归一"}, "")
	for _, want := range []string{"上一遍草稿", "任务：T", "目标：G", "验收：C", "前置已核：入口已归一"} {
		if !strings.Contains(got, want) {
			t.Errorf("第 2 遍输入缺 %q：\n%s", want, got)
		}
	}
}

// 前置要能看到召回摘要，但摘要不能变成「新的任务目标」（只提炼进边界/已核）。
func TestAuthorInputCarriesMemory(t *testing.T) {
	got := authorInput("t-1", "原话", nil, "相关记忆摘要（供规划参考，不在其中不要编造）：\n- 【wiki/x】ghidra 路径要写全")
	if !strings.Contains(got, "相关记忆摘要（历史经验") {
		t.Fatalf("缺记忆段：\n%s", got)
	}
	if !strings.Contains(got, "不要当成新的任务目标") {
		t.Errorf("缺「不是新目标」的约束：\n%s", got)
	}
	// 空摘要时不能凭空多出一个段。
	if empty := authorInput("t-1", "原话", nil, ""); strings.Contains(empty, "相关记忆摘要") {
		t.Fatalf("空摘要不该出现记忆段：\n%s", empty)
	}
}
