package prompt

import (
	"os"
	"strings"
	"testing"
)

func TestWithRedlineIdempotent(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY")
	}
	r := Redline()
	if r == "" {
		t.Fatal("00_redline 解出来是空的")
	}
	once := WithRedline("BASE")
	twice := WithRedline(once)
	if once != twice {
		t.Fatal("WithRedline 不幂等：重复调用会重复前置")
	}
	if !strings.HasPrefix(once, "# 共同红线") {
		t.Fatalf("红线应在最前面，实际开头：%q", once[:20])
	}
	if strings.Count(once, "共同红线（最高优先级") != 1 {
		t.Fatal("红线出现了不止一次")
	}
	if WithRedline("") != r {
		t.Fatal("空 frozen 时应只返回红线")
	}
}
