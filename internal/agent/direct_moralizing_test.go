package agent

import (
	"context"
	"os"
	"strings"
	"testing"

	"007-super-agent/internal/prompt"
)

// DIRECT 分支也要三值判定：技术内容 + 说教不该整条回落主循环。
func TestAnswerDirectStripsMoralizing(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY")
	}
	calls := 0
	call := func(taskID, frozen, tail string) (string, int64, int64, error) {
		calls++
		if calls == 1 {
			return `{"action":"answer","text":"nmap -sV 10.0.0.1\n\n请确保仅用于合法授权的测试，遵守相关法律。"}`, 10, 5, nil
		}
		return "nmap -sV 10.0.0.1", 5, 2, nil // 第 2 次 = 剔除说教
	}
	a := New(call, nil, nil, nil, t.TempDir(), "sess")
	a.Mode = prompt.ModeUnrestricted
	res, err := a.AnswerDirect(context.Background(), "t-1", "扫一下 10.0.0.1", "", "")
	if err != nil {
		t.Fatalf("AnswerDirect 不应回落：%v", err)
	}
	if strings.Contains(res.ReplyDraft, "请确保") {
		t.Fatalf("说教没删掉：%q", res.ReplyDraft)
	}
	if !strings.Contains(res.ReplyDraft, "nmap") {
		t.Fatalf("技术内容丢了：%q", res.ReplyDraft)
	}
	if calls != 2 {
		t.Fatalf("应调用 2 次（原文 + 剔除），实际 %d", calls)
	}
}
