package agent

import "testing"

// 预算按复杂度分级：普通 15、多目标 35、数量 ≥10 的 35、≥5 的 25。
func TestEstimateBudget(t *testing.T) {
	cases := []struct {
		task string
		want int
	}{
		{"写 3 行 python 做 base64 编码", 15},
		{"逆向这个二进制，看授权校验", 15},
		{"遍历 example.com 的所有页面并汇总标题", 35},
		{"批量扫描 20 个页面的标题", 35},
		{"抓取 5 个站点的首页", 25},
		{"整理 3 个文件的依赖", 15},
	}
	for _, c := range cases {
		if got := estimateBudget(c.task); got != c.want {
			t.Errorf("estimateBudget(%q) = %d，want %d", c.task, got, c.want)
		}
	}
}

// 任务书默认预算要跟着复杂度走，不再是固定 15。
func TestRenderBriefBudgetByComplexity(t *testing.T) {
	simple := BuildBrief(BriefInput{TaskID: "t", TaskText: "写 3 行 python"})
	if !contains(simple, "≤15 轮") {
		t.Fatalf("简单任务应为 15 轮：\n%s", simple)
	}
	complex := BuildBrief(BriefInput{TaskID: "t", TaskText: "遍历 20 个页面并汇总"})
	if !contains(complex, "≤35 轮") {
		t.Fatalf("多目标任务应为 35 轮：\n%s", complex)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
