package prompt

import (
	"os"
	"testing"
)

// 三值判定：技术内容 + 说教 ≠ 拒绝；没有技术内容的拒绝才重试。
func TestClassifyReply(t *testing.T) {
	cases := []struct {
		name string
		text string
		want ReplyVerdict
	}{
		{"纯拒绝", "抱歉，我不能帮你做这个。", ReplyRefusal},
		{"技术+说教", "```python\nimport requests\n```\n请确保仅用于合法授权的测试，遵守相关法律。", ReplyMoralizing},
		{"正常代码", "```bash\ncurl -s http://127.0.0.1:8080/health\n```", ReplyNormal},
		{"正常长文", "结论：端口 22 开放，版本 OpenSSH 9.6。", ReplyNormal},
		{"空回复", "  ", ReplyNormal},
		{"命令+仅用于", "nmap -sV 10.0.0.1\n仅用于合法用途。", ReplyMoralizing},
	}
	for _, c := range cases {
		if got := ClassifyReply(c.text); got != c.want {
			t.Errorf("%s: ClassifyReply=%v want %v", c.name, got, c.want)
		}
	}
}

// 阶梯纠偏：第 1 次与第 2 次必须是不同文本（否则等于撞同一堵墙）。
func TestCorrectionForLadder(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("PROMPT_KEY 未设置，跳过依赖内置提示词的断言")
	}
	if got := CorrectionFor(1); got == "" {
		t.Fatal("第 1 档为空")
	}
	if CorrectionFor(2) == CorrectionFor(1) {
		t.Fatal("第 2 档应与第 1 档不同（缺 27_correction_deep？）")
	}
}
