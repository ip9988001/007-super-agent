package agent

import (
	"strings"
	"testing"
)

// TestBuildBriefFiveParts 任务书必须五段齐全，而且**把 taskID 写进去**——
// 这是修「模型不知道 taskID、写不对 report.md」那个老问题的关键。
func TestBuildBriefFiveParts(t *testing.T) {
	got := BuildBrief(BriefInput{
		TaskID:   "t-123",
		TaskText: "分析一下这个目录的结构",
	})
	for _, want := range []string{
		"【任务书】", "任务：分析一下这个目录的结构", "目标：",
		"data/workspace/t-123/", "data/workspace/t-123/report.md",
		"验收：", "边界：", "【原话】",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("任务书缺 %q\n---\n%s", want, got)
		}
	}
	if strings.Contains(got, "前置已核") {
		t.Error("没有事实时不该出现「前置已核」段")
	}
}

// TestBuildBriefGoalRules 「目标」按动作词归类，认不出就退回原话理解。
func TestBuildBriefGoalRules(t *testing.T) {
	cases := []struct{ task, want string }{
		{"审计一下 /root 的权限", "给出结论与依据"},
		{"逆向这个二进制", "给出目标的结构与关键逻辑"},
		{"写一个 report 脚本", "产出可用的文件或改动"},
		{"部署到线上", "把命令跑通"},
		{"抓一下这个站点的列表", "取到目标数据"},
		{"你好", "按原话理解"},
	}
	for _, c := range cases {
		if g := inferGoal(c.task); !strings.Contains(g, c.want) {
			t.Errorf("inferGoal(%q) = %q，want 含 %q", c.task, g, c.want)
		}
	}
}

// TestBuildBriefAcceptance 验收标准按任务类型给，默认那条要写明
// 「exit 0 但没输出不算成功」——这是代码里 no_output 的实际判定。
func TestBuildBriefAcceptance(t *testing.T) {
	if a := inferAcceptance("写一份报告"); !strings.Contains(a, "报告落盘") {
		t.Errorf("报告类验收不对：%q", a)
	}
	if a := inferAcceptance("审计一下"); !strings.Contains(a, "扫了什么范围") {
		t.Errorf("审计类验收不对：%q", a)
	}
	if a := inferAcceptance("随便跑一下"); !strings.Contains(a, "不算成功") {
		t.Errorf("默认验收应写明无输出不算成功：%q", a)
	}
}

// TestBuildBriefWithMethod 指名能力派单时，【方法】段要带上能力文件与硬约束。
func TestBuildBriefWithMethod(t *testing.T) {
	got := BuildBrief(BriefInput{
		TaskID:   "t-9",
		TaskText: "/seo https://example.com",
		Method:   "按 tools/capabilities/03-SEO与内容/S-seo-gateway.md 执行",
		Facts:    []string{"已指定能力文件与硬约束"},
	})
	if !strings.Contains(got, "【方法】") || !strings.Contains(got, "S-seo-gateway.md") {
		t.Fatalf("【方法】段没带上：\n%s", got)
	}
	if !strings.Contains(got, "前置已核") {
		t.Fatalf("有事实时应出现「前置已核」：\n%s", got)
	}
}

// TestSuggestCategory 「方法」的规则兜底：模型漏写时按动作猜大类。
func TestSuggestCategory(t *testing.T) {
	cases := []struct{ task, want string }{
		{"逆向一下这个二进制，看看授权校验", "code"},
		{"抓一下这个站点的列表", "fetch"},
		{"审计一下 /root 的权限", "security"},
		{"把服务重启一下", "ops"},
		{"你好", ""},
	}
	for _, c := range cases {
		if got := SuggestCategory(c.task); got != c.want {
			t.Errorf("SuggestCategory(%q) = %q，want %q", c.task, got, c.want)
		}
	}
}

// 任务书必须能带上「方法」，否则执行要自己摸工具。
func TestRenderBriefCarriesMethod(t *testing.T) {
	got := RenderBrief(BriefFields{
		Task: "逆向这个二进制", Goal: "G", Artifact: "A", Accept: "C",
		Method: "建议先 expand code 大类",
	})
	if !strings.Contains(got, "【方法】") || !strings.Contains(got, "expand code") {
		t.Fatalf("【方法】没渲染出来：\n%s", got)
	}
}

// ── 前置两级展开的纯函数（2026-12-04）─────────────────────────────────
// 这里不造 registry（内部字段不可见、L3 需要落盘文件），只测纯字符串那层；
// 真实清单由生产机上的 regdump 眼验（见交接文档）。

func TestPickIDBoundary(t *testing.T) {
	ids := []string{"code", "ops", "reverse", "cap-code-rea"}
	cases := []struct{ text, want string }{
		{"方法：expand code 看子类", "code"},
		{"方法：code/reverse 做一个逆向", "reverse"}, // 最长者胜
		{"直接调 cap-code-rea", "cap-code-rea"}, // 不被 code 抢
		{"在 stops 里没有它", ""},                 // 词内不算
		{"cap-code-rea 之外的 cap-code-ghidra", "cap-code-rea"},
		{"方法：直接答", ""},
	}
	for _, c := range cases {
		if got := pickID(c.text, ids); got != c.want {
			t.Errorf("pickID(%q) = %q，want %q", c.text, got, c.want)
		}
	}
}

// nil registry 是测试 daemon 的常态，这些函数必须全部空转而不是 panic。
func TestCatalogHelpersNilRegistry(t *testing.T) {
	if BriefCategoryList(nil) != "" {
		t.Error("nil registry 应返回空清单")
	}
	if c, s := CategoryPick("方法：code", nil); c != "" || s != "" {
		t.Error("nil registry 不该认出大类")
	}
	if ToolCatalog(nil, "code", "") != "" {
		t.Error("nil registry 应返回空工具清单")
	}
	if PickToolID("cap-code-rea", nil, "code") != "" {
		t.Error("nil registry 不该挑出 tool_id")
	}
	if ToolQuickRef(nil, "cap-code-rea") != "" {
		t.Error("nil registry 不该读到 L3")
	}
}

// BriefCategoryList 是给前置看的人话清单：必须带子类 id，否则第 2 遍只能整类展开。
func TestBriefCategoryListShape(t *testing.T) {
	// 直接构造 RegistryMeta 不可行（无导出构造器），用带 id/name 的路径只验 nil；
	// 非 nil 分支由 TestBriefCategoryCNHasAllNine 守住覆盖。
	if len(briefCategoryCN) != 9 {
		t.Fatalf("大类中文描述应覆盖 9 类，实际 %d", len(briefCategoryCN))
	}
	for _, id := range []string{"fetch", "code", "seo", "design", "security", "runtime", "media", "ops", "memory"} {
		if strings.TrimSpace(briefCategoryCN[id]) == "" {
			t.Errorf("大类 %s 缺人话描述", id)
		}
	}
}

// 任务书「预算」是真预算：代码要能从任务书里取出来，别让执行无限挖。
func TestParseIterBudget(t *testing.T) {
	cases := []struct {
		text string
		want int
	}{
		{"预算：≤15 轮工具调用；拿不全就交付已有成果并说明缺什么", 15},
		{"预算：<=25 轮", 25},
		{"预算：8 轮", 8},
		{"操作者说跑 20 轮试试（没有预算行）", 0},
		{"预算：≤2 轮", 0},   // 太小，等于掐掉正常任务
		{"预算：≤999 轮", 0}, // 太大，等于没设
	}
	for _, c := range cases {
		if got := ParseIterBudget(c.text); got != c.want {
			t.Errorf("ParseIterBudget(%q) = %d，want %d", c.text, got, c.want)
		}
	}
}
