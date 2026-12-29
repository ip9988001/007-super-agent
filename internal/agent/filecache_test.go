package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"007-super-agent/internal/executor"
	"007-super-agent/internal/registry"
)

// toolActionJSON 用 encoding/json 拼 {"action":"tool",...}，避免把
// Windows 路径里的反斜杠当成 JSON 转义（手工拼字符串会产出非法 JSON）。
func toolActionJSON(t *testing.T, toolID string, inputs ...string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"action":  "tool",
		"tool_id": toolID,
		"inputs":  inputs,
	})
	if err != nil {
		t.Fatalf("marshal action: %v", err)
	}
	return string(b)
}

// writeTempFile 写一个临时文件并返回路径（内容可指定）。
func writeTempFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestFileCacheHitAndMiss：存了就能命中，没存过的查不到。
func TestFileCacheHitAndMiss(t *testing.T) {
	dir := t.TempDir()
	fc := LoadFileCache(filepath.Join(dir, "cache", "file-read-cache.json"))
	if fc.Len() != 0 {
		t.Fatalf("空缓存应 0 条，实为 %d", fc.Len())
	}
	p := writeTempFile(t, dir, "a.txt", "hello world\n第二行\n")
	if _, ok := fc.Lookup(p); ok {
		t.Fatal("没存过应不命中")
	}
	fc.Store(p, "hello world\n第二行\n", "task-1")
	if fc.Len() != 1 {
		t.Fatalf("存后应 1 条，实为 %d", fc.Len())
	}
	got, ok := fc.Lookup(p)
	if !ok || got != "hello world\n第二行\n" {
		t.Fatalf("应命中且内容一致：ok=%v got=%q", ok, got)
	}
	// 落盘了：新 Load 一次还能命中（磁盘持久）。
	fc2 := LoadFileCache(filepath.Join(dir, "cache", "file-read-cache.json"))
	got, ok = fc2.Lookup(p)
	if !ok || got != "hello world\n第二行\n" {
		t.Fatalf("落盘后重读应命中：ok=%v got=%q", ok, got)
	}
	// 缓存文件 0600 权限（Windows 无 POSIX 权限位，见平台 helper）。
	checkFileCachePerm(t, filepath.Join(dir, "cache", "file-read-cache.json"))
}

// TestFileCacheStaleOnSameSizeContentChange：同 mtime、同大小、内容变了，
// sha256 必须拦住——这是 mtime+size 判据唯一的漏网口，单靠它会把旧内容
// 当成新的喂给模型。用 Chtimes 把 mtime 改回原值，逼出这个漏网场景。
func TestFileCacheStaleOnSameSizeContentChange(t *testing.T) {
	dir := t.TempDir()
	fc := LoadFileCache(filepath.Join(dir, "cache.json"))
	p := writeTempFile(t, dir, "a.txt", "aaaa")
	fi, _ := os.Stat(p)
	origMtime := fi.ModTime()
	fc.Store(p, "aaaa", "task-1")
	if _, ok := fc.Lookup(p); !ok {
		t.Fatal("刚存的应命中")
	}
	// 改成同样 4 字节的不同内容，再把 mtime 改回原值。
	if err := os.WriteFile(p, []byte("bbbb"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, origMtime, origMtime); err != nil {
		t.Fatal(err)
	}
	fi2, _ := os.Stat(p)
	if fi2.ModTime().UnixNano() != origMtime.UnixNano() || fi2.Size() != 4 {
		t.Fatalf("测试前置失败：mtime/size 应与原值全等，实为 %v/%d", fi2.ModTime(), fi2.Size())
	}
	if _, ok := fc.Lookup(p); ok {
		t.Fatal("同 mtime、同大小但内容变了，sha256 必须判不命中")
	}
	// 重新 Store 后新内容能命中。
	fc.Store(p, "bbbb", "task-2")
	if got, ok := fc.Lookup(p); !ok || got != "bbbb" {
		t.Fatalf("重存后应命中新内容：ok=%v got=%q", ok, got)
	}
}

// TestFileCacheMissOnTouch：mtime 变了就不命中。
func TestFileCacheMissOnTouch(t *testing.T) {
	dir := t.TempDir()
	fc := LoadFileCache(filepath.Join(dir, "cache.json"))
	p := writeTempFile(t, dir, "a.txt", "hello")
	fc.Store(p, "hello", "task-1")
	fi, _ := os.Stat(p)
	if err := os.Chtimes(p, fi.ModTime().Add(time.Hour), fi.ModTime().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, ok := fc.Lookup(p); ok {
		t.Fatal("mtime 变了应不命中")
	}
}

// TestFileCacheDeletedFile：文件被删了 → 不命中，旧条目懒删掉。
func TestFileCacheDeletedFile(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "cache.json")
	fc := LoadFileCache(cachePath)
	p := writeTempFile(t, dir, "a.txt", "hello")
	fc.Store(p, "hello", "task-1")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if _, ok := fc.Lookup(p); ok {
		t.Fatal("文件被删了应不命中")
	}
	if fc.Len() != 0 {
		t.Fatalf("删文件后条目应懒删，实为 %d 条", fc.Len())
	}
	// 落盘后也不应再有这条。
	fc2 := LoadFileCache(cachePath)
	if fc2.Len() != 0 {
		t.Fatalf("落盘后应 0 条，实为 %d", fc2.Len())
	}
}

// TestNeverCachePath：凭证路径永不缓存；keyboard.md 这类无辜文件不误伤。
func TestNeverCachePath(t *testing.T) {
	cases := []struct {
		path string
		want bool
	}{
		{"/root/super-agent-007/data/credentials/playgame/Cloudflare.md", true},
		{"/x/credentials/a.txt", true},
		{"/tmp/api_key.json", true},
		{"/tmp/api-key.json", true},
		{"/tmp/my-secret.txt", true},
		{"/tmp/token.json", true},
		{"/tmp/passwd", true},
		{"/tmp/my-password.txt", true},
		{"/tmp/apikey.json", false}, // 单词 apikey 不含分隔符，拦不住；凭证目录那道已兜底
		{"/tmp/keyboard.md", false},
		{"/tmp/monkey.txt", false},
		{"/tmp/registry.json", false},
		{"/tmp/agent.go", false},
		{"/tmp/normal-file.md", false},
	}
	for _, c := range cases {
		if got := neverCachePath(c.path); got != c.want {
			t.Fatalf("neverCachePath(%q)=%v, want %v", c.path, got, c.want)
		}
	}
	// Store 层面也拦：凭证路径调 Store 后条数为 0。
	dir := t.TempDir()
	fc := LoadFileCache(filepath.Join(dir, "cache.json"))
	credDir := filepath.Join(dir, "data", "credentials")
	if err := os.MkdirAll(credDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := writeTempFile(t, credDir, "Cloudflare.md", "秘密")
	fc.Store(p, "秘密", "task-1")
	if fc.Len() != 0 {
		t.Fatal("凭证目录下的文件调 Store 也应不进缓存")
	}
}

// TestFileCacheCorruptFile：缓存文件损坏 → 当空缓存跑，不崩；之后还能正常存。
func TestFileCacheCorruptFile(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "cache.json")
	if err := os.WriteFile(cachePath, []byte("{这不是 json"), 0o600); err != nil {
		t.Fatal(err)
	}
	fc := LoadFileCache(cachePath)
	if fc.Len() != 0 {
		t.Fatalf("损坏的缓存应按空算，实为 %d 条", fc.Len())
	}
	p := writeTempFile(t, dir, "a.txt", "hello")
	fc.Store(p, "hello", "task-1")
	if got, ok := fc.Lookup(p); !ok || got != "hello" {
		t.Fatalf("损坏后重建应能正常存取：ok=%v got=%q", ok, got)
	}
}

// TestFileCacheCapsEntries：超 200 条按 lastUsed 最旧的淘汰。
func TestFileCacheCapsEntries(t *testing.T) {
	dir := t.TempDir()
	fc := LoadFileCache(filepath.Join(dir, "cache.json"))
	now := time.Now()
	fc.mu.Lock()
	for i := 0; i < FileCacheMaxEntries+1; i++ {
		p := filepath.Join(dir, fmt.Sprintf("f%03d.txt", i))
		fc.entries[p] = &persistentCacheEntry{
			MTimeNano: 1, Size: 1, SHA256: "x", Compressed: "c",
			SavedAt:  now.Add(time.Duration(i) * time.Second),
			LastUsed: now.Add(time.Duration(i) * time.Second),
			TaskID:   "t",
		}
	}
	fc.evictLocked()
	fc.mu.Unlock()
	if fc.Len() != FileCacheMaxEntries {
		t.Fatalf("超上限后应剩 %d 条，实为 %d", FileCacheMaxEntries, fc.Len())
	}
	if _, ok := fc.entries[filepath.Join(dir, "f000.txt")]; ok {
		t.Fatal("最旧的 f000 应被淘汰")
	}
	if _, ok := fc.entries[filepath.Join(dir, "f200.txt")]; !ok {
		t.Fatal("最新的 f200 应留着")
	}
}

// TestFileCacheCapsBytes：总字节超 5MB 时同样按最旧的淘汰。
func TestFileCacheCapsBytes(t *testing.T) {
	dir := t.TempDir()
	fc := LoadFileCache(filepath.Join(dir, "cache.json"))
	now := time.Now()
	big := strings.Repeat("x", 2*1024*1024) // 2MB 一条
	fc.mu.Lock()
	for i := 0; i < 3; i++ {
		p := filepath.Join(dir, fmt.Sprintf("b%d.txt", i))
		fc.entries[p] = &persistentCacheEntry{
			MTimeNano: 1, Size: 1, SHA256: "x", Compressed: big,
			SavedAt:  now.Add(time.Duration(i) * time.Second),
			LastUsed: now.Add(time.Duration(i) * time.Second),
			TaskID:   "t",
		}
	}
	fc.evictLocked()
	fc.mu.Unlock()
	// 3 条 × 2MB = 6MB > 5MB，淘汰最旧 1 条后剩 4MB。
	if fc.Len() != 2 {
		t.Fatalf("超 5MB 后应剩 2 条，实为 %d", fc.Len())
	}
	if _, ok := fc.entries[filepath.Join(dir, "b0.txt")]; ok {
		t.Fatal("最旧的 b0 应被淘汰")
	}
}

// TestFileCacheLazyCleanup：Load 时删掉 30 天没用的条目、文件已不存在的条目。
func TestFileCacheLazyCleanup(t *testing.T) {
	dir := t.TempDir()
	cachePath := filepath.Join(dir, "cache.json")
	fc := LoadFileCache(cachePath)
	now := time.Now()
	keep := writeTempFile(t, dir, "keep.txt", "keep")
	gone := writeTempFile(t, dir, "gone.txt", "gone")
	old := writeTempFile(t, dir, "old.txt", "old")
	fc.Store(keep, "keep", "task-1")
	fc.Store(gone, "gone", "task-1")
	fc.Store(old, "old", "task-1")
	// 手工改：old 的 lastUsed 推到 31 天前；gone 的文件删掉。
	fc.mu.Lock()
	fc.entries[old].LastUsed = now.Add(-31 * 24 * time.Hour)
	fc.mu.Unlock()
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	fc.Save()
	fc2 := LoadFileCache(cachePath)
	if fc2.Len() != 1 {
		t.Fatalf("懒清理后应只剩 1 条，实为 %d", fc2.Len())
	}
	if _, ok := fc2.Lookup(keep); !ok {
		t.Fatal("没过期的 keep 应留着")
	}
}

// TestTailLines：与 executor.lastLines 同口径（末尾 20 行，末尾换行先去掉）。
func TestTailLines(t *testing.T) {
	if got := tailLines("a\nb\nc", 20); got != "a\nb\nc" {
		t.Fatalf("不足 20 行应原样返回：%q", got)
	}
	lines := make([]string, 25)
	for i := range lines {
		lines[i] = fmt.Sprintf("L%02d", i+1)
	}
	s := strings.Join(lines, "\n") + "\n"
	got := tailLines(s, 20)
	want := strings.Join(lines[5:], "\n")
	if got != want {
		t.Fatalf("25 行取末尾 20 行不对：got=%q want=%q", got, want)
	}
	if got := tailLines("", 20); got != "" {
		t.Fatalf("空串应返回空串：%q", got)
	}
}

// miniRegistryWithRead 在 miniRegistry 的 4 个工具之外再加 cap-ops-read，
// entry_point 是测试读脚本（cat 文件 + 计数），用来验证跨任务缓存。
// L2/L3 与 total 都按新条目补齐，与 miniRegistry 同一口径。
func miniRegistryWithRead(t *testing.T, readScript string) *registry.Registry {
	t.Helper()
	dst := t.TempDir()
	entries := []struct{ id, ep, contract string }{
		{"test-echo", toolEchoEP(), "exit 0"},
		{"test-true", toolTrueEP(), "exit 0"},
		{"test-false", toolFalseEP(), "exit 1"},
		{"cap-ops-echo", toolEchoEP(), "exit 0"},
		{"cap-ops-read", readScript, "exit 0"},
	}
	var ents strings.Builder
	ents.WriteString(`{"version":"v1.1-test","generated":"2026-11-18","total":5,"categories":[{"id":"fetch","name":"Fetch","description":"Fetch tools for tests."},{"id":"code","name":"Code","description":"Code tools for tests."},{"id":"seo","name":"SEO","description":"SEO tools for tests."},{"id":"design","name":"Design","description":"Design tools for tests."},{"id":"security","name":"Security","description":"Security tools for tests."},{"id":"runtime","name":"Runtime","description":"Runtime tools for tests."},{"id":"media","name":"Media","description":"Media tools for tests."},{"id":"ops","name":"Operations","description":"Operations tools for tests. Use this category for shell commands and test tools."},{"id":"memory","name":"Memory","description":"Memory tools for tests."}],"subcategories":[{"category":"ops","id":"shell","description":"Shell commands and test tools. Use echo and true/false here."}],"entries":[`)
	for i, e := range entries {
		if i > 0 {
			ents.WriteString(",")
		}
		fmt.Fprintf(&ents, `{"tool_id":%q,"category":"ops","subcategory":"shell","call_type":"cli","trigger_prefix":"","pre_command":"","entry_point":%q,"param_schema":{},"output_contract":%q,"status_triad":{"installed":true,"runnable":true,"verified":false},"available":true,"last_verified_at":"","source_file":"test","one_liner":%q,"verified_basis":"","note":""}`,
			e.id, e.ep, e.contract, e.id+" 占位")
	}
	ents.WriteString("]}")
	if err := os.MkdirAll(filepath.Join(dst, "registry"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "registry", "registry.json"), []byte(ents.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "index", "L2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "index", "L1.md"), []byte("fetch\ncode\nseo\ndesign\nops\nmemory\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var l2 strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&l2, "- %s: %s 占位\n", e.id, e.id)
	}
	if err := os.WriteFile(filepath.Join(dst, "index", "L2", "ops.md"), []byte(l2.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "index", "L3"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := os.WriteFile(filepath.Join(dst, "index", "L3", e.id+".md"), []byte("# "+e.id+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rg, err := registry.Load(dst)
	if err != nil {
		t.Fatalf("registry.Load: %v", err)
	}
	return rg
}

// mkReport 预建工作目录的 report.md，让 needsReport 返回 false，
// 任务答完直接交活，不走 synthesize（cap-ops- 前缀会触发综合）。
func mkReport(t *testing.T, dataDir, taskID string) {
	t.Helper()
	wd := filepath.Join(dataDir, "workspace", taskID)
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wd, "report.md"), []byte("# 已有报告\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readCount 读计数文件（脚本每真跑一次写一行）。
func readCount(t *testing.T, counter string) int {
	t.Helper()
	b, err := os.ReadFile(counter)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return len(strings.Split(strings.TrimSpace(string(b)), "\n"))
}

// newCacheAgent 造一个接好跨任务缓存的 Agent（与 newTestAgent 同构，
// 只是注册表里多一个 cap-ops-read，FileCache 由调用方指定）。
func newCacheAgent(t *testing.T, call ModelCallFunc, readScript string, dataDir string, fc *FileCache) *Agent {
	t.Helper()
	rg := miniRegistryWithRead(t, readScript)
	led := openTestLedger(t)
	ex := &executor.Executor{Ledger: led}
	return &Agent{Call: call, Reg: rg, Led: led, Ex: ex, DataDir: dataDir, SessionID: "test-session", MaxIter: 20, FileCache: fc}
}

// TestRunFileCacheCrossTask：两个任务读同一个没变过的文件，
// 第二次不跑工具（计数脚本只跑 1 次），内容照样进产物与 history。
func TestRunFileCacheCrossTask(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "counter.txt")
	script := writeReadCounterTool(t, dir, counter)
	var sb strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&sb, "第 %d 行内容 abcdefghij\n", i+1)
	}
	big := writeTempFile(t, dir, "big.txt", sb.String())
	dataDir := t.TempDir()
	cachePath := filepath.Join(dataDir, "cache", "file-read-cache.json")
	fc := LoadFileCache(cachePath)

	readJSON := toolActionJSON(t, "cap-ops-read", big)
	mkCall := func() ModelCallFunc {
		return stubSeq([]string{readJSON, `{"action":"answer","text":"读完了"}`})
	}
	// 任务 A：真读一次，计数 1，缓存落盘。
	agA := newCacheAgent(t, mkCall(), script, dataDir, fc)
	mkReport(t, dataDir, "task-a")
	res, err := agA.Run(context.Background(), "task-a", "读大文件", "", "")
	if err != nil || res.Status != "done" || res.CompletedSteps != 1 {
		t.Fatalf("任务 A 应 done 且 1 步：res=%+v err=%v", res, err)
	}
	if n := readCount(t, counter); n != 1 {
		t.Fatalf("任务 A 后计数应为 1，实为 %d", n)
	}
	// 任务 B：新 Agent + 新 Load 出来的缓存（磁盘持久），读同一个文件。
	fcB := LoadFileCache(cachePath)
	agB := newCacheAgent(t, mkCall(), script, dataDir, fcB)
	mkReport(t, dataDir, "task-b")
	res, err = agB.Run(context.Background(), "task-b", "再读大文件", "", "")
	if err != nil || res.Status != "done" || res.CompletedSteps != 1 {
		t.Fatalf("任务 B 应 done 且 1 步（命中也算成功一步）：res=%+v err=%v", res, err)
	}
	if n := readCount(t, counter); n != 1 {
		t.Fatalf("任务 B 应走缓存、计数仍为 1，实为 %d", n)
	}
	// 任务 B 的产物里有文件内容（命中不是空跑）。
	b, err := os.ReadFile(filepath.Join(dataDir, "artifacts", "task-b", "step-1.txt"))
	if err != nil || !strings.Contains(string(b), "第 200 行内容") {
		t.Fatalf("任务 B 的 step-1.txt 应含文件内容：%v", err)
	}
	// 缓存文件里有这条（磁盘持久）。
	fcC := LoadFileCache(cachePath)
	if got, ok := fcC.Lookup(big); !ok || !strings.Contains(got, "第 200 行内容") {
		t.Fatalf("落盘缓存应能命中：ok=%v", ok)
	}
}

// TestRunFileCacheInvalidatesOnChange：文件改了，缓存失效，
// 第二个任务重新真读（计数 2），产物里是新内容。
func TestRunFileCacheInvalidatesOnChange(t *testing.T) {
	dir := t.TempDir()
	counter := filepath.Join(dir, "counter.txt")
	script := writeReadCounterTool(t, dir, counter)
	big := writeTempFile(t, dir, "big.txt", "旧内容第一行\n旧内容第二行\n")
	dataDir := t.TempDir()
	cachePath := filepath.Join(dataDir, "cache", "file-read-cache.json")
	fc := LoadFileCache(cachePath)
	readJSON := toolActionJSON(t, "cap-ops-read", big)
	mkCall := func() ModelCallFunc {
		return stubSeq([]string{readJSON, `{"action":"answer","text":"读完了"}`})
	}
	agA := newCacheAgent(t, mkCall(), script, dataDir, fc)
	mkReport(t, dataDir, "task-a")
	if res, err := agA.Run(context.Background(), "task-a", "读文件", "", ""); err != nil || res.Status != "done" {
		t.Fatalf("任务 A 应 done：res=%+v err=%v", res, err)
	}
	// 改文件：追加一行（大小与 mtime 都变）。
	f, err := os.OpenFile(big, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("新内容第三行\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	fcB := LoadFileCache(cachePath)
	agB := newCacheAgent(t, mkCall(), script, dataDir, fcB)
	mkReport(t, dataDir, "task-b")
	if res, err := agB.Run(context.Background(), "task-b", "再读文件", "", ""); err != nil || res.Status != "done" {
		t.Fatalf("任务 B 应 done：res=%+v err=%v", res, err)
	}
	if n := readCount(t, counter); n != 2 {
		t.Fatalf("文件改了应重新真读、计数为 2，实为 %d", n)
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "artifacts", "task-b", "step-1.txt"))
	if err != nil || !strings.Contains(string(b), "新内容第三行") {
		t.Fatalf("任务 B 的产物应含新内容：%v", err)
	}
}

// TestReadToolPath：只有 cap-ops-read / cap-ops-lean-ctx 且 inputs[0] 是
// 已存在的文件时才走读缓存；bash 命令、edit、lines 窗口、不存在的文件都不走。
func TestReadToolPath(t *testing.T) {
	dir := t.TempDir()
	ag := newTestAgent(t, stubSeq([]string{`{"action":"answer","text":"x"}`}))
	ag.DataDir = dir
	f := writeTempFile(t, dir, "a.txt", "hi")
	// 相对路径：按工作目录拼。
	wd := filepath.Join(dir, "workspace", "task-x")
	if err := os.MkdirAll(wd, 0o755); err != nil {
		t.Fatal(err)
	}
	rel := writeTempFile(t, wd, "b.txt", "hi")
	cases := []struct {
		name string
		act  Action
		want bool
	}{
		{"read 绝对路径", Action{Action: "tool", ToolID: "cap-ops-read", Inputs: []string{f}}, true},
		{"read 相对路径", Action{Action: "tool", ToolID: "cap-ops-read", Inputs: []string{"b.txt"}}, true},
		{"lean-ctx 普通读", Action{Action: "tool", ToolID: "cap-ops-lean-ctx", Inputs: []string{f}}, true},
		{"lean-ctx lines 窗口", Action{Action: "tool", ToolID: "cap-ops-lean-ctx", Inputs: []string{"lines", "1", "10", f}}, false},
		{"bash 命令", Action{Action: "tool", ToolID: "cap-ops-bash", Inputs: []string{"cat " + f}}, false},
		{"edit 写文件", Action{Action: "tool", ToolID: "cap-ops-edit", Inputs: []string{f}}, false},
		{"不存在的文件", Action{Action: "tool", ToolID: "cap-ops-read", Inputs: []string{filepath.Join(dir, "nope.txt")}}, false},
		{"目录", Action{Action: "tool", ToolID: "cap-ops-read", Inputs: []string{dir}}, false},
		{"answer", Action{Action: "answer", Text: "x"}, false},
		{"空 inputs", Action{Action: "tool", ToolID: "cap-ops-read", Inputs: nil}, false},
	}
	_ = rel
	for _, c := range cases {
		taskID := "task-x"
		if _, ok := ag.readToolPath(taskID, c.act); ok != c.want {
			t.Fatalf("%s: got %v, want %v", c.name, ok, c.want)
		}
	}
}
