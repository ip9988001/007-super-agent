package agent

import (
	"strings"
	"testing"
)

// 纠偏后为空时的兜底：绝不交 0 字节回信。

func TestAnswerFallbackKeepsLastAnswer(t *testing.T) {
	if got := answerFallback("  有一段代码  ", "/tmp/art"); got != "有一段代码" {
		t.Fatalf("应退回最后一次非空答复，得到 %q", got)
	}
}

func TestAnswerFallbackExplainsWhenNothing(t *testing.T) {
	got := answerFallback("  ", "/data/artifacts/t-1")
	if strings.TrimSpace(got) == "" {
		t.Fatal("连兜底都没有内容，用户会看到空回复")
	}
	if !strings.Contains(got, "/data/artifacts/t-1") {
		t.Fatalf("兜底说明应指出产物目录，得到：%s", got)
	}
}
