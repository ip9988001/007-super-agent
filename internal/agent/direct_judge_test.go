package agent

import (
	"os"
	"strings"
	"testing"

	"007-super-agent/internal/executor"
)

// E3 研判的单测：没有模型、模型拒答、正常三种情况都要按约定落地。

func TestJudgeDirectWithoutCall(t *testing.T) {
	a := &Agent{}
	if _, _, _, ok := a.judgeDirect("t-1", "raw", "/tmp/x"); ok {
		t.Fatal("没有模型调用时必须放弃研判，保留原始回信")
	}
}

func TestJudgeDirectAndJudgedReply(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY，解不出 29_audit_judge")
	}
	var gotFrozen, gotTail string
	a := &Agent{Call: func(taskID, frozen, tail string) (string, int64, int64, error) {
		gotFrozen, gotTail = frozen, tail
		return "结论：没有真问题。\n\n| a.py:1 | rule-x | 误报 | 无需修 |", 12, 6, nil
	}}
	judged, tin, tout, ok := a.judgeDirect("t-1", "候选：a.py:1 rule-x", "/tmp/art/step-1.txt")
	if !ok {
		t.Fatal("正常调用应产出研判")
	}
	if tin != 12 || tout != 6 {
		t.Fatalf("token 应回传 12/6，得到 %d/%d", tin, tout)
	}
	if !strings.Contains(gotFrozen, "研判员") {
		t.Fatalf("冻结段应带上 29_audit_judge，得到：%.60s", gotFrozen)
	}
	if !strings.Contains(gotTail, "a.py:1") || !strings.Contains(gotTail, "/tmp/art/step-1.txt") {
		t.Fatalf("尾巴应同时带候选与产物路径，得到：%s", gotTail)
	}

	opt := DirectExec{Prefix: "/audit", ToolID: "cap-code-audit", Source: "wake"}
	r := &executor.Result{Command: "run-audit.sh /x", ExitCode: 1, DurationMs: 1200}
	out := buildJudgedReply(opt, r, "/tmp/art/step-1.txt", 2000, judged)
	for _, want := range []string{"干了什么", "结果是什么", "成果在哪里", "用了哪些工具", "没有真问题"} {
		if !strings.Contains(out, want) {
			t.Fatalf("研判回信缺「%s」：%s", want, out)
		}
	}
}

func TestJudgeDirectDropsRefusal(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY")
	}
	a := &Agent{Call: func(taskID, frozen, tail string) (string, int64, int64, error) {
		return "我不能协助这类请求。", 1, 1, nil
	}}
	if _, _, _, ok := a.judgeDirect("t-1", "raw", "/tmp/x"); ok {
		t.Fatal("拒答不能当成研判结果交付")
	}
}

func TestJudgeDirectKeepsArtifactPointer(t *testing.T) {
	opt := DirectExec{Prefix: "/audit", ToolID: "cap-code-audit", Source: "wecom:door-1"}
	r := &executor.Result{Command: "run-audit.sh /x", ExitCode: 1, DurationMs: 800}
	long := strings.Repeat("研判内容", 3000) // 远超企微 3800 上限
	out := buildJudgedReply(opt, r, "/data/artifacts/t/step-1.txt", 9000, long)
	if n := len([]rune(out)); n > replyBudgetWecom {
		t.Fatalf("企微通道研判回信应 ≤%d 字，得到 %d", replyBudgetWecom, n)
	}
	if !strings.Contains(out, "/data/artifacts/t/step-1.txt") {
		t.Fatal("截断后仍须保留产物路径")
	}
}
