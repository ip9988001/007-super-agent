package prompt

import (
	"strings"
	"testing"
)

// 这些用例只验证 1b 的取值/解密分支，不依赖真实 PROMPT_KEY，也不触碰包级
// assetMu / assetMap / assetErr（避免影响同包其它用例）。

func saveBuiltinKey(t *testing.T) {
	t.Helper()
	orig := builtinPromptKey
	t.Cleanup(func() { builtinPromptKey = orig })
}

// env 空且内置空 → resolvePromptKey 为空，decryptAll 返回原错误文本。
func TestPromptKeyMissingWhenEnvAndBuiltinEmpty(t *testing.T) {
	saveBuiltinKey(t)
	t.Setenv("PROMPT_KEY", "")
	builtinPromptKey = ""
	if got := resolvePromptKey(); got != "" {
		t.Fatalf("env 与内置都为空时应返回空串，实际 %q", got)
	}
	_, err := decryptAll(resolvePromptKey())
	if err == nil {
		t.Fatal("空口令应返回错误")
	}
	if !strings.Contains(err.Error(), "prompt: 缺少 PROMPT_KEY，无法解密内置提示词资产") {
		t.Fatalf("错误文本应保持原样，实际：%v", err)
	}
}

// env 为空（含纯空白）→ 回退到 builtinPromptKey。
func TestPromptKeyFallsBackToBuiltin(t *testing.T) {
	saveBuiltinKey(t)
	for _, envVal := range []string{"", "   ", "\t"} {
		t.Setenv("PROMPT_KEY", envVal)
		builtinPromptKey = "unit-test-builtin-key"
		if got := resolvePromptKey(); got != "unit-test-builtin-key" {
			t.Fatalf("PROMPT_KEY=%q 时应回退内置值，实际 %q", envVal, got)
		}
	}
}

// env 非空 → 优先于 builtinPromptKey（内置值被覆盖）。
func TestPromptKeyEnvOverridesBuiltin(t *testing.T) {
	saveBuiltinKey(t)
	t.Setenv("PROMPT_KEY", "  env-key  ")
	builtinPromptKey = "unit-test-builtin-key"
	if got := resolvePromptKey(); got != "env-key" {
		t.Fatalf("env 应优先于内置值并去空白，实际 %q", got)
	}
}

// 内置值生效后确实进入解密分支：错误口令 → “解密失败（PROMPT_KEY 不匹配？）”。
func TestPromptKeyBuiltinWrongKeyFailsDecrypt(t *testing.T) {
	saveBuiltinKey(t)
	t.Setenv("PROMPT_KEY", "")
	builtinPromptKey = "unit-test-wrong-builtin-key"
	_, err := decryptAll(resolvePromptKey())
	if err == nil {
		t.Fatal("错误内置口令应解密失败")
	}
	if !strings.Contains(err.Error(), "失败（PROMPT_KEY 不匹配？）") {
		t.Fatalf("应返回解密不匹配错误，实际：%v", err)
	}
}

// 环境变量口令错误时同样报解密失败，且不会偷偷回退到内置值（env 优先语义）。
func TestPromptKeyEnvWrongKeyDoesNotFallBackToBuiltin(t *testing.T) {
	saveBuiltinKey(t)
	t.Setenv("PROMPT_KEY", "unit-test-wrong-env-key")
	builtinPromptKey = "unit-test-another-wrong-key"
	_, err := decryptAll(resolvePromptKey())
	if err == nil || !strings.Contains(err.Error(), "PROMPT_KEY 不匹配") {
		t.Fatalf("env 口令错误时应直接失败、不回退内置值，实际：%v", err)
	}
}
