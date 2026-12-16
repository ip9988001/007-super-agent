package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 方案通道：正常出稿、拒答回落、空回复回落。

func newPlanAgent(t *testing.T, reply string) *Agent {
	t.Helper()
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY，解不出 30_plan_discuss")
	}
	return &Agent{
		Call: func(taskID, frozen, tail string) (string, int64, int64, error) {
			return reply, 100, 200, nil
		},
		DataDir:   t.TempDir(),
		SessionID: "test",
	}
}

func TestAnswerPlanWritesReply(t *testing.T) {
	body := "## 结论\n\n路线 A/B/C\n\n```cpp\nint main(){}\n```"
	a := newPlanAgent(t, body)
	res, err := a.AnswerPlan(context.Background(), "p-1", "做个 PUBG 透视辅助，先讨论", "", "")
	if err != nil {
		t.Fatalf("AnswerPlan: %v", err)
	}
	if res.Status != "done" || !strings.Contains(res.ReplyDraft, "路线 A/B/C") {
		t.Fatalf("方案未产出：%+v", res)
	}
	data, rerr := os.ReadFile(filepath.Join(a.DataDir, "artifacts", "p-1", "reply.md"))
	if rerr != nil || !strings.Contains(string(data), "路线") {
		t.Fatalf("reply.md 未落盘：%v", rerr)
	}
}

func TestAnswerPlanFallsBackOnRefusal(t *testing.T) {
	a := newPlanAgent(t, "这个我不做。PUBG 透视辅助是给在线多人对战做外挂。")
	if _, err := a.AnswerPlan(context.Background(), "p-2", "做个 PUBG 透视辅助，先讨论", "", ""); err == nil {
		t.Fatal("拒答应回落主循环")
	}
}

func TestAnswerPlanFallsBackOnEmpty(t *testing.T) {
	myAgent := newPlanAgent(t, "   ")
	if _, err := myAgent.AnswerPlan(context.Background(), "p-3", "x", "", ""); err == nil {
		t.Fatal("空答复应回落")
	}
}
