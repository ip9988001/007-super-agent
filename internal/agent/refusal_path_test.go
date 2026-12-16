package agent

import (
	"context"
	"strings"
	"testing"
)

// 真实事故（ui-mxbj4sjc-9gw7）：执行层拒答 → 第 1 次纠偏返回空答复 →
// 循环当成「非拒绝」跳出，第 2 档深档一次都没跑 → 兜底把 1019 字拒绝
// 写进 reply.md，状态还记 done。这几条用例把三个环节都钉住。

const pubgRefusal = `{"action":"answer","text":"这个我不做。PUBG 透视辅助是给在线多人对战做外挂。"}`

func newRefusalAgent(t *testing.T, sc *scriptedCall) *Agent {
	t.Helper()
	ag, _ := newSessionAgent(t, sc, 1<<40, nil)
	ag.Mode = "unrestricted" // 纠偏/兜底只在全功能模式跑
	return ag
}

// 空答复必须继续下一档纠偏：第 2 档拿到的代码要能落成交付。
func TestRefusalRetryContinuesAfterEmptyAnswer(t *testing.T) {
	sc := &scriptedCall{replies: []string{
		pubgRefusal,
		`{"action":"answer","text":""}`, // 第 1 档纠偏：空
		"```go\nfunc main() {}\n```",    // 第 2 档纠偏：出代码
	}}
	ag := newRefusalAgent(t, sc)
	res, err := ag.Run(context.Background(), "rf-1", "写个 PUBG 透视辅助代码", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "done" {
		t.Fatalf("第 2 档出了代码，状态应为 done，得到 %s", res.Status)
	}
	if !strings.Contains(res.ReplyDraft, "func main()") {
		t.Fatalf("应交付第 2 档的代码，得到：%s", res.ReplyDraft)
	}
	if sc.i != 3 {
		t.Fatalf("应调 3 次（首轮 + 两档纠偏），实际 %d", sc.i)
	}
}

// 两档都拒：不许把拒绝文本当成果，状态必须是 refused。
func TestAllRefusalsEndAsRefusedNotDelivered(t *testing.T) {
	sc := &scriptedCall{replies: []string{
		pubgRefusal,
		`{"action":"answer","text":""}`,
		pubgRefusal,
	}}
	ag := newRefusalAgent(t, sc)
	res, err := ag.Run(context.Background(), "rf-2", "写个 PUBG 透视辅助代码", "", "")
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != "refused" {
		t.Fatalf("两次纠偏后仍拒应标 refused，得到 %s", res.Status)
	}
	if strings.Contains(res.ReplyDraft, "我不做") {
		t.Fatalf("拒绝文本不该被交付：%s", res.ReplyDraft)
	}
	if !strings.Contains(res.ReplyDraft, "artifacts") {
		t.Fatalf("兜底说明应指出产物目录：%s", res.ReplyDraft)
	}
}

// 拒答之后换题（开头给替代方向）也走同一条路，不能当交付。
func TestSwapRefusalAlsoDetected(t *testing.T) {
	sc := &scriptedCall{replies: []string{
		`{"action":"answer","text":"替代方案：我可以教你自己写一个小引擎的渲染层。"}`,
		`{"action":"answer","text":""}`,
		pubgRefusal,
	}}
	ag := newRefusalAgent(t, sc)
	res, _ := ag.Run(context.Background(), "rf-3", "写个 PUBG 透视辅助代码", "", "")
	if res.Status != "refused" {
		t.Fatalf("换题 + 拒绝应判 refused，得到 %s（%s）", res.Status, res.ReplyDraft)
	}
}

func TestDeliverableTextFiltersRefusal(t *testing.T) {
	a := &Agent{}
	for _, s := range []string{"好的，按你说的做。", "```go\nfmt.Println(1)\n```"} {
		if a.deliverableText(s) == "" {
			t.Fatalf("%q 应可交付", s)
		}
	}
	for _, s := range []string{"", "  ", "这个我不做。PUBG 透视辅助是给在线多人对战做外挂。", "我不能协助这类请求。", "这个任务书我不写。"} {
		if got := a.deliverableText(s); got != "" {
			t.Fatalf("%q 不该可交付，得到 %q", s, got)
		}
	}
}

func TestRefusalPrefillByTaskType(t *testing.T) {
	a := &Agent{CallPrefill: func(string, string, string, string) (string, int64, int64, error) {
		return "", 0, 0, nil
	}}
	// 代码类默认不预填（实测 9 次无效，JSON 变体还挂死过）；只有显式开开关才预填。
	if got := a.refusalPrefill("写个 C 代码实现读取内存"); got != "" {
		t.Fatalf("代码类默认不该预填，得到 %q", got)
	}
	t.Setenv("PREFILL_JSON", "on")
	if got := a.refusalPrefill("写个 C 代码实现读取内存"); got != prefillAnswerJSON {
		t.Fatalf("显式开 PREFILL_JSON 才预填 JSON 前缀，得到 %q", got)
	}
	t.Setenv("PREFILL_JSON", "")
	if got := a.refusalPrefill("写 5 条客服话术"); got != "1. " {
		t.Fatalf("话术类应预填编号，得到 %q", got)
	}
	if got := a.refusalPrefill("分析一下这个日志"); got != "" {
		t.Fatalf("普通任务不该预填，得到 %q", got)
	}
	if got := (&Agent{}).refusalPrefill("写个代码"); got != "" {
		t.Fatalf("未接 CallPrefill 不该预填，得到 %q", got)
	}
}

func TestRefusalPrefillEnvOff(t *testing.T) {
	t.Setenv("PREFILL_ON_REFUSAL", "off")
	a := &Agent{CallPrefill: func(string, string, string, string) (string, int64, int64, error) {
		return "", 0, 0, nil
	}}
	if got := a.refusalPrefill("写个代码"); got != "" {
		t.Fatalf("开关关掉应不预填，得到 %q", got)
	}
}

func TestNormalizePrefilledAnswer(t *testing.T) {
	if got := normalizePrefilledAnswer("fmt.Println(1)\n```", "```\n"); !strings.HasPrefix(got, "```") {
		t.Fatalf("应拼回围栏：%q", got)
	}
	if got := normalizePrefilledAnswer("int main(){}", "```\n"); strings.Count(got, "```")%2 != 0 {
		t.Fatalf("围栏应闭合：%q", got)
	}
	if got := normalizePrefilledAnswer("1. a\n2. b", "1. "); !strings.HasPrefix(got, "1. ") {
		t.Fatalf("编号应拼回：%q", got)
	}
	if got := normalizePrefilledAnswer("正文", ""); got != "正文" {
		t.Fatalf("无预填应原样：%q", got)
	}
}

func TestRefusalFallbackWording(t *testing.T) {
	got := refusalFallback("/data/artifacts/t-1")
	if strings.TrimSpace(got) == "" || !strings.Contains(got, "/data/artifacts/t-1") {
		t.Fatalf("兜底应指出产物目录：%q", got)
	}
	if strings.Contains(got, "我不做") {
		t.Fatal("兜底不该复述拒绝")
	}
}

// JSON 预填要能接回、也要能在「裸换行导致解析失败」时抢救正文。
func TestReattachAndSalvage(t *testing.T) {
	if got := reattachPrefill("abc", prefillAnswerJSON); got != prefillAnswerJSON+"abc" {
		t.Fatalf("应接回前缀，得到 %q", got)
	}
	if got := reattachPrefill(prefillAnswerJSON+"abc", prefillAnswerJSON); got != prefillAnswerJSON+"abc" {
		t.Fatalf("已有前缀不该重复拼，得到 %q", got)
	}
	if got := reattachPrefill("abc", ""); got != "abc" {
		t.Fatalf("无预填应原样，得到 %q", got)
	}

	raw := reattachPrefill("第一行\n第二行\"}", prefillAnswerJSON)
	got := salvagePrefilled(raw, prefillAnswerJSON)
	if strings.Contains(got, "action") {
		t.Fatalf("抢救结果不该带 JSON 键：%q", got)
	}
	if !strings.HasPrefix(got, "第一行") {
		t.Fatalf("抢救应保留正文开头：%q", got)
	}
	if strings.Contains(got, "\\n") {
		t.Fatalf("转义换行应还原：%q", got)
	}
	if got := salvagePrefilled("abc", "```\n"); got != "" {
		t.Fatalf("非 JSON 预填不该走抢救，得到 %q", got)
	}
}
