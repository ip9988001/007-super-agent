package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func resetAppend(t *testing.T, dir string, enabled bool) {
	t.Helper()
	SetAppendDir(dir)
	SetAppendEnabled(enabled)
	t.Cleanup(func() {
		SetAppendEnabled(false)
		SetAppendDir("")
	})
}

func writeAppend(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAppendDisabledByDefault(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY")
	}
	dir := t.TempDir()
	writeAppend(t, dir, "01_agent_head", "EXTRA-MARK")
	resetAppend(t, dir, false)
	if strings.Contains(Get("01_agent_head"), "EXTRA-MARK") {
		t.Fatal("未开启时不应加载追加")
	}
}

func TestAppendEnabled(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY")
	}
	dir := t.TempDir()
	writeAppend(t, dir, "01_agent_head", "EXTRA-MARK")
	resetAppend(t, dir, true)
	if !strings.Contains(Get("01_agent_head"), "EXTRA-MARK") {
		t.Fatal("开启后应拼接追加")
	}
}

func TestAppendMissingFileNoChange(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY")
	}
	resetAppend(t, t.TempDir(), true)
	if Get("01_agent_head") != assetMap["01_agent_head"] {
		t.Fatal("没有文件时不应改变内置内容")
	}
}

func TestAppendPerFileCap(t *testing.T) {
	dir := t.TempDir()
	writeAppend(t, dir, "01_agent_head", strings.Repeat("字", AppendMaxRunes+1))
	resetAppend(t, dir, true)
	if appendFor("01_agent_head") != "" {
		t.Fatal("超单文件上限应拒绝")
	}
}

func TestAppendRedlineCap(t *testing.T) {
	dir := t.TempDir()
	writeAppend(t, dir, "00_redline", strings.Repeat("字", RedlineAppendMaxRunes+1))
	resetAppend(t, dir, true)
	if appendFor("00_redline") != "" {
		t.Fatal("00 超上限应拒绝")
	}
}

func TestAppendInvalidUTF8(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "01_agent_head.md"), []byte{0xff, 0xfe}, 0o644); err != nil {
		t.Fatal(err)
	}
	resetAppend(t, dir, true)
	if appendFor("01_agent_head") != "" {
		t.Fatal("非法 UTF-8 应拒绝")
	}
}

func TestAppendDeletedFallsBack(t *testing.T) {
	if os.Getenv("PROMPT_KEY") == "" {
		t.Skip("缺 PROMPT_KEY")
	}
	dir := t.TempDir()
	writeAppend(t, dir, "01_agent_head", "EXTRA-MARK")
	resetAppend(t, dir, true)
	if !strings.Contains(Get("01_agent_head"), "EXTRA-MARK") {
		t.Fatal("首次应加载")
	}
	if err := os.Remove(filepath.Join(dir, "01_agent_head.md")); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(Get("01_agent_head"), "EXTRA-MARK") {
		t.Fatal("删除后应回退")
	}
}

func TestAppendBaseEmptyIgnored(t *testing.T) {
	dir := t.TempDir()
	writeAppend(t, dir, "zzz_not_exist", "EXTRA-MARK")
	resetAppend(t, dir, true)
	if got := Get("zzz_not_exist"); got != "" {
		t.Fatalf("内置为空时不应返回追加，实际 %q", got)
	}
}

func TestAppendTotalCap(t *testing.T) {
	dir := t.TempDir()
	writeAppend(t, dir, "01_agent_head", strings.Repeat("字", 20))
	resetAppend(t, dir, true)
	appendMu.Lock()
	appendTotal = AppendTotalHardRunes
	appendMu.Unlock()
	if appendFor("01_agent_head") != "" {
		t.Fatal("超总上限应拒绝")
	}
}

func TestAppendNormalize(t *testing.T) {
	dir := t.TempDir()
	writeAppend(t, dir, "01_agent_head", "\ufeff- A\r\n- B\r\n")
	resetAppend(t, dir, true)
	got := appendFor("01_agent_head")
	if strings.Contains(got, "\r") || strings.HasPrefix(got, "\ufeff") {
		t.Fatalf("未归一化：%q", got)
	}
}

func TestAppendReloadOnChange(t *testing.T) {
	dir := t.TempDir()
	writeAppend(t, dir, "01_agent_head", "AAA")
	resetAppend(t, dir, true)
	if got := appendFor("01_agent_head"); got != "AAA" {
		t.Fatalf("首次读取失败：%q", got)
	}
	writeAppend(t, dir, "01_agent_head", "BBBB")
	if got := appendFor("01_agent_head"); got != "BBBB" {
		t.Fatalf("改动后未重载：%q", got)
	}
}
