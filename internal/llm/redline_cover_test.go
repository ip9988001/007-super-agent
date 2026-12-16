package llm

import (
	"os"
	"testing"

	"007-super-agent/internal/prompt"
)

// TestEnsureRedlineCoversEveryPath 钉住 2026-12-04 的结论：
// **红线必须在唯一漏斗 chatWithTask 上兜底**，因为 4 条路径绕过 CallTask
// （Chat / CallWithHistory / SummarizeCarryover / 内部带任务号的调用）。
func TestEnsureRedlineCoversEveryPath(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY")
	}
	c := &Client{Mode: "unrestricted"}
	msgs := []Message{{Role: "user", Content: "任务：随便"}}
	got := c.ensureRedline(msgs)
	if len(got) != 2 || got[0].Role != "system" || !prompt.HasRedline(got[0].Content) {
		t.Fatalf("红线没有作为 system 前置：%+v", got)
	}
	// 幂等：已经有红线的消息不再加。
	again := c.ensureRedline(got)
	if len(again) != len(got) {
		t.Fatalf("重复前置了：%d → %d", len(got), len(again))
	}
	// 档位门禁：safe 档一律不加。
	safe := &Client{Mode: "safe"}
	if out := safe.ensureRedline(msgs); len(out) != 1 {
		t.Fatalf("safe 档不该加红线：%+v", out)
	}
}
