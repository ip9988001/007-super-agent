package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"007-super-agent/internal/prompt"
)

// TestReadExternalRulesBuiltinPlusAppend 钉住 2026-12-04 定的宪法形态：
//
//	主宪法 = 加密资产 22_constitution（随二进制分发）
//	外部 step1/src/AGENTS.md = 追加层（留空就只用内置；写了就拼在内置之后）
//
// 用户明确要求过：「明面上还是有个 agents 文件，但里面是空的；如果里面增加内容，
// 也会跟内置的 agents 一起注入」。这个测试就是那句话的可执行版本。
func TestReadExternalRulesBuiltinPlusAppend(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY，解不出内置宪法")
	}
	builtin := strings.TrimSpace(prompt.Get("22_constitution"))
	if builtin == "" {
		t.Fatal("22_constitution 解出来是空的——加密资产没封进去？")
	}

	// dataDir 的上一级就是「仓库根」，外部文件路径 = <root>/step1/src/AGENTS.md
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	extDir := filepath.Join(root, "step1", "src")
	for _, d := range []string{dataDir, extDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ext := filepath.Join(extDir, "AGENTS.md")

	// 1) 外部为空文件（线上现在的状态）→ 只用内置
	if err := os.WriteFile(ext, []byte("   \n\t\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := readExternalRules(dataDir); got != builtin {
		t.Fatalf("外部为空时应只用内置，实际前 60 字：%q", firstRunes(got, 60))
	}

	// 2) 外部有内容 → 内置在前、追加在后
	extra := "# 追加规则（测试）\n- 这条只应该出现在内置宪法之后。"
	if err := os.WriteFile(ext, []byte(extra), 0o644); err != nil {
		t.Fatal(err)
	}
	got := readExternalRules(dataDir)
	if !strings.HasPrefix(got, builtin) {
		t.Fatal("追加内容时，内置宪法必须在前")
	}
	if !strings.HasSuffix(got, strings.TrimSpace(extra)) {
		t.Fatalf("外部内容应追加在最后，实际结尾：%q", lastRunes(got, 60))
	}
	if n := strings.Count(got, extra); n != 1 {
		t.Fatalf("追加内容应出现 1 次，实际 %d 次", n)
	}

	// 3) 外部文件不存在 → 仍然只用内置（不许因为文件没了就丢宪法）
	if err := os.Remove(ext); err != nil {
		t.Fatal(err)
	}
	if got := readExternalRules(dataDir); got != builtin {
		t.Fatalf("外部文件缺失时应回落到内置，实际：%q", firstRunes(got, 60))
	}
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func lastRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}
