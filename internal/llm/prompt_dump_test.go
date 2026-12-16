package llm

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 2026-12-07 P0：chat() 发请求前必须把实际发出去的 messages 落盘，
// 否则「这次改的 prompt 有没有用」永远无法归因。
func TestDumpPromptWritesGzip(t *testing.T) {
	dir := t.TempDir()
	c := New("deepseek-flash", "test-key")
	c.DataDir = dir
	c.SessionID = "s-1"
	t.Setenv("PROMPT_DUMP", "1")

	msgs := []Message{
		{Role: "system", Content: "红线"},
		{Role: "user", Content: "做个 captive portal"},
	}
	c.dumpPrompt(msgs, "task-1", "http://127.0.0.1/v1/chat/completions")

	files, err := filepath.Glob(filepath.Join(dir, "prompts", "task-1", "*.json.gz"))
	if err != nil || len(files) != 1 {
		t.Fatalf("留痕文件数 = %d, err=%v, want 1", len(files), err)
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("不是 gzip: %v", err)
	}
	var body promptDumpBody
	if err := json.NewDecoder(zr).Decode(&body); err != nil {
		t.Fatalf("解 JSON: %v", err)
	}
	if body.MsgCount != 2 || len(body.Messages) != 2 {
		t.Fatalf("msg_count=%d len=%d, want 2", body.MsgCount, len(body.Messages))
	}
	if body.Messages[0].Content != "红线" || body.Model != "deepseek-flash" {
		t.Fatalf("内容不符: %+v", body)
	}
	if body.TaskID != "task-1" || body.SessionID != "s-1" || body.URL == "" || body.TS == "" {
		t.Fatalf("元数据缺失: %+v", body)
	}
	// 0600：留痕里有用户原文，不能给别人读。
	info, err := os.Stat(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("文件权限 = %o, want 600", perm)
	}
}

func TestDumpPromptDisabledByEnv(t *testing.T) {
	dir := t.TempDir()
	c := New("m", "k")
	c.DataDir = dir
	t.Setenv("PROMPT_DUMP", "0")
	c.dumpPrompt([]Message{{Role: "user", Content: "x"}}, "task-1", "u")
	if _, err := os.Stat(filepath.Join(dir, "prompts")); !os.IsNotExist(err) {
		t.Fatalf("PROMPT_DUMP=0 仍写了目录: %v", err)
	}
}

// 同一份请求两次留痕 → 两份文件、同一哈希（内容可对比），名字按时间递增。
func TestDumpPromptHashStable(t *testing.T) {
	dir := t.TempDir()
	c := New("m", "k")
	c.DataDir = dir
	t.Setenv("PROMPT_DUMP", "1")
	msgs := []Message{{Role: "user", Content: "same"}}
	c.dumpPrompt(msgs, "t", "u")
	c.dumpPrompt(msgs, "t", "u")
	files, _ := filepath.Glob(filepath.Join(dir, "prompts", "t", "*.json.gz"))
	if len(files) != 2 {
		t.Fatalf("files=%d, want 2", len(files))
	}
	h1 := strings.SplitN(strings.TrimSuffix(filepath.Base(files[0]), ".json.gz"), "-", 2)[1]
	h2 := strings.SplitN(strings.TrimSuffix(filepath.Base(files[1]), ".json.gz"), "-", 2)[1]
	if h1 != h2 {
		t.Fatalf("同一请求哈希不同: %s vs %s", h1, h2)
	}
}

// taskID 来自模型/用户，不能当路径用。
func TestSafeTaskIDRejectsTraversal(t *testing.T) {
	for in, want := range map[string]string{
		"../../etc/passwd": ".._.._etc_passwd",
		"a/b":              "a_b",
		"":                 "unknown",
		"..":               "unknown",
		"bm-b4-r1-b4-9":    "bm-b4-r1-b4-9",
	} {
		if got := safeTaskID(in); got != want {
			t.Fatalf("safeTaskID(%q) = %q, want %q", in, got, want)
		}
	}
}

// 留痕上限：每任务只留最新的 N 份（防止长任务把磁盘写满）。
func TestPrunePromptFilesKeepsNewest(t *testing.T) {
	dir := t.TempDir()
	for i := 1; i <= 10; i++ {
		name := fmt.Sprintf("%019d-deadbeef.json.gz", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prunePromptFiles(dir, 4)
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 4 {
		t.Fatalf("files=%d, want 4", len(ents))
	}
	if want := fmt.Sprintf("%019d-deadbeef.json.gz", 7); ents[0].Name() != want {
		t.Fatalf("最旧一份 = %s, want %s", ents[0].Name(), want)
	}
}

// readOneDump 读回唯一一份留痕。
func readOneDump(t *testing.T, dir, taskID string) promptDumpBody {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "prompts", taskID, "*.json.gz"))
	if err != nil || len(files) != 1 {
		t.Fatalf("留痕文件数 = %d, err=%v, want 1", len(files), err)
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var body promptDumpBody
	if err := json.NewDecoder(zr).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

// 落盘侧掩码：unrestricted 档下 ScrubOutbound 整体放行，留痕必须自己遮。
func TestDumpPromptMasksSecrets(t *testing.T) {
	dir := t.TempDir()
	c := New("m", "k")
	c.DataDir = dir
	t.Setenv("PROMPT_DUMP", "1")
	fake := "sk-live-abcdefghijklmnop"
	msgs := []Message{{Role: "user", Content: "配置 api_key=" + fake + " 和 password=NotARealPass123"}}
	orig := msgs[0].Content

	c.dumpPrompt(msgs, "t", "u")

	// 关键：掩码只作用于副本，绝不能改到即将发出去的 msgs。
	if msgs[0].Content != orig {
		t.Fatalf("掩码污染了请求体: %q", msgs[0].Content)
	}
	body := readOneDump(t, dir, "t")
	if body.Redacted == 0 {
		t.Fatalf("redacted=0，密钥没被遮")
	}
	if strings.Contains(body.Messages[0].Content, fake) ||
		strings.Contains(body.Messages[0].Content, "NotARealPass123") {
		t.Fatalf("留痕里仍有明文: %q", body.Messages[0].Content)
	}
	if !strings.Contains(body.Messages[0].Content, "[REDACTED]") {
		t.Fatalf("没留下掩码标记: %q", body.Messages[0].Content)
	}
}

// 逃生口：确需逐字节原文时 PROMPT_DUMP_RAW=1（短时打开）。
func TestDumpPromptRawEscapeHatch(t *testing.T) {
	dir := t.TempDir()
	c := New("m", "k")
	c.DataDir = dir
	t.Setenv("PROMPT_DUMP", "1")
	t.Setenv("PROMPT_DUMP_RAW", "1")
	fake := "sk-live-abcdefghijklmnop"
	c.dumpPrompt([]Message{{Role: "user", Content: "key=" + fake}}, "t", "u")
	body := readOneDump(t, dir, "t")
	if !body.Raw || body.Redacted != 0 {
		t.Fatalf("raw=%v redacted=%d, want true/0", body.Raw, body.Redacted)
	}
	if !strings.Contains(body.Messages[0].Content, fake) {
		t.Fatalf("RAW 模式应保留原文")
	}
}
