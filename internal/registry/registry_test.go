package registry

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// fixture 把 step1 的 registry.json + index/ 原样拷进临时数据目录。
func fixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	if err := copyDir(filepath.Join("..", "..", "step1", "index"), filepath.Join(dst, "index")); err != nil {
		t.Fatalf("copy index fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "registry"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := copyFile(filepath.Join("..", "..", "step1", "registry", "registry.json"),
		filepath.Join(dst, "registry", "registry.json")); err != nil {
		t.Fatalf("copy registry fixture: %v", err)
	}
	return dst
}

func copyDir(src, dst string) error {
	ents, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, e := range ents {
		s, d := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := copyDir(s, d); err != nil {
				return err
			}
		} else if err := copyFile(s, d); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// 1. 加载 86 条（v1.7，2026-11-18 最新注册数）。2026-11-19 提到的三个设计
// skill（hallmark / taste-skill / hyperframes-skill）当时只写进了测试注释，
// 从未注册进 registry.json（hyperframes 的 skill 定义存在但未注册为工具，
// hallmark 与 taste-skill 连定义都没有），故期望值按实际注册数 86 计；
// 三者正式注册后再把期望值改到 89。2026-11-23 补注册两份孤儿 L3 记忆文档
// （cap-memory-l1-watcher、cap-memory-refine-daily，均为已退役 Python 实现，
// 记为 doc、available=false），总条数 84→86，memory 14→16。
func TestLoad86Entries(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := rg.Count(); got != 86 {
		t.Fatalf("Count = %d, want 86", got)
	}
	if got := len(Categories()); got != 9 {
		t.Fatalf("Categories = %d, want 9", got)
	}
	// 各类条数之和 86；design 为 8（不是 11），因 2026-11-19 提到的三个设计
	// skill 未注册（见上），注册后 design 改回 11、总条数改到 89。
	want := map[string]int{"fetch": 13, "code": 8, "seo": 7, "design": 8, "security": 5, "runtime": 7, "media": 6, "ops": 16, "memory": 16}
	for cat, n := range want {
		if got := len(rg.EntriesByCategory(cat)); got != n {
			t.Errorf("category %s = %d entries, want %d", cat, got, n)
		}
	}
}

// 2. L1 返回 9 类（v1.7：ops 拆成 security/runtime/media/ops）。
func TestL1NineCategories(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	l1, err := rg.L1()
	if err != nil {
		t.Fatalf("L1: %v", err)
	}
	for _, cat := range []string{"Fetch & Retrieval", "Code & Audit", "SEO & Content", "Design & UI", "Security Scanning", "Language Runtimes", "Documents & Media", "Operations", "Memory & Knowledge"} {
		if !strings.Contains(l1, cat) {
			t.Errorf("L1 missing category %q", cat)
		}
	}
	if n := countLines(l1); n > MaxL1Lines {
		t.Errorf("L1 has %d lines, cap %d", n, MaxL1Lines)
	}
}

// 3. L2 读一份（seo 单份 10 行）；ops 在 v1.7 只剩 16 条，单份，见 TestL2OpsSingleFile。
func TestL2OneCategory(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	l2, err := rg.L2("seo")
	if err != nil {
		t.Fatalf("L2(seo): %v", err)
	}
	if n := countLines(l2); n != 10 {
		t.Errorf("L2(seo) = %d lines, want 10", n)
	}
	if !strings.Contains(l2, "cap-seo-content-scorers") {
		t.Error("L2(seo) missing cap-seo-content-scorers")
	}
	if _, err := rg.L2("fetch"); err != nil {
		t.Errorf("L2(fetch): %v", err)
	}
}

// 4. L3 读一份。
func TestL3OneTool(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	l3, err := rg.L3("cap-fetch-curl-jq")
	if err != nil {
		t.Fatalf("L3: %v", err)
	}
	for _, sec := range []string{"## 一句话", "## 怎么调", "## 坑", "## 实际效果", "## SOP"} {
		if !strings.Contains(l3, sec) {
			t.Errorf("L3 missing section %q", sec)
		}
	}
	if n := len([]rune(l3)); n > MaxL3Runes {
		t.Errorf("L3 has %d runes, cap %d", n, MaxL3Runes)
	}
}

// 5. 缺失文件报错。
func TestMissingFileErrors(t *testing.T) {
	// 总账文件不存在。
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("Load with no registry.json: want error, got nil")
	}
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rg.L2("no-such-category"); !errors.Is(err, ErrNotFound) {
		t.Errorf("L2(unknown): err = %v, want ErrNotFound", err)
	}
	if _, err := rg.L3("cap-no-such-tool"); !errors.Is(err, ErrNotFound) {
		t.Errorf("L3(unknown): err = %v, want ErrNotFound", err)
	}
}

// 6. available:false 不可调用。
func TestUnavailableNotCallable(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	const id = "cap-memory-playbooks"
	if rg.Callable(id) {
		t.Errorf("Callable(%s) = true, want false", id)
	}
	if _, err := rg.L3(id); !errors.Is(err, ErrNotAvailable) {
		t.Errorf("L3(%s): err = %v, want ErrNotAvailable", id, err)
	}
	// 但条目本身照常加载，可查到。
	if e, ok := rg.Entry(id); !ok || e.Available {
		t.Errorf("Entry(%s) missing or wrongly available", id)
	}
}

// 6b. 知识条目（doc/sop/tool/mcp/data）即使 available:true 也不可调用：
// 只能读、不能跑。2026-11-18 ping0 测试：cap-memory-recall-memory
// （call_type=tool，entry_point "recall_memory" 不存在）被规划器挑中，
// 执行器启动即失败。
func TestDocToolNotCallable(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"cap-memory-recall-memory", "cap-seo-design-md", "cap-seo-llms-txt"} {
		e, ok := rg.Entry(id)
		if !ok {
			t.Errorf("Entry(%s) missing from fixture", id)
			continue
		}
		if !e.Available {
			t.Errorf("Entry(%s) should be available:true in fixture", id)
		}
		if e.Executable() {
			t.Errorf("Executable(%s) = true, want false (call_type=%s)", id, e.CallType)
		}
		if rg.Callable(id) {
			t.Errorf("Callable(%s) = true, want false", id)
		}
	}
	// 可执行工具仍可调用。
	if !rg.Callable("cap-code-rea") || !rg.Callable("cap-fetch-curl-jq") {
		t.Errorf("cli tools should stay callable")
	}
}

// 7. 超限记账：L3 超 1600 字符报错，且一行落进 index_metrics。
func TestLimitViolationRecorded(t *testing.T) {
	dir := fixture(t)
	// 把一条 L3 撑到 1601 字符。
	p := filepath.Join(dir, "index", "L3", "cap-fetch-curl-jq.md")
	big := strings.Repeat("啊", 1601)
	if err := os.WriteFile(p, []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dir, "ledger.db")
	rec, err := NewLedgerFileRecorder(dbPath)
	if err != nil {
		t.Fatalf("NewLedgerFileRecorder: %v", err)
	}
	defer rec.Close()
	rg, err := Load(dir, WithMetricsRecorder(rec), WithSession("test-session", "test-task"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rg.L3("cap-fetch-curl-jq"); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("L3 oversize: err = %v, want ErrLimitExceeded", err)
	}
	// 直接查库确认记账行落盘。
	rows := queryIndexMetrics(t, dbPath)
	if len(rows) != 1 {
		t.Fatalf("index_metrics rows = %d, want 1", len(rows))
	}
	if rows[0]["level"] != "L3" || rows[0]["tool_id"] != "cap-fetch-curl-jq" {
		t.Errorf("index_metrics row = %v, want level L3 tool cap-fetch-curl-jq", rows[0])
	}
}

func queryIndexMetrics(t *testing.T, dbPath string) []map[string]string {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT level, tool_id, hit FROM index_metrics ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []map[string]string
	for rows.Next() {
		var level, toolID string
		var hit int
		if err := rows.Scan(&level, &toolID, &hit); err != nil {
			t.Fatal(err)
		}
		out = append(out, map[string]string{"level": level, "tool_id": toolID, "hit": fmt.Sprintf("%d", hit)})
	}
	return out
}
func TestLoadValidation(t *testing.T) {
	dir := fixture(t)
	raw, err := os.ReadFile(filepath.Join(dir, "registry", "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	// 缺字段：删掉一条的 entry_point。
	bad := strings.Replace(string(raw), `"entry_point": "curl"`, `"entry_point": ""`, 1)
	if bad == string(raw) {
		t.Skip("fixture entry_point pattern not found, skip")
	}
	if err := os.WriteFile(filepath.Join(dir, "registry", "registry.json"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Error("Load with empty entry_point: want error, got nil")
	}
	// 孤儿 L3 文件。
	dir2 := fixture(t)
	if err := os.WriteFile(filepath.Join(dir2, "index", "L3", "cap-orphan.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir2); err == nil {
		t.Error("Load with orphan L3: want error, got nil")
	}
}

// TestNeedsProbeAndMarkVerified 是 B-03 的探针门：verified=false 的可用工具
// 调用前必须探针；探针通过后本进程内不再重复探针；已验证的工具不探针。
func TestNeedsProbeAndMarkVerified(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !rg.NeedsProbe("cap-ops-tesseract") {
		t.Fatal("tesseract verified=false, want NeedsProbe=true")
	}
	if rg.NeedsProbe("cap-code-semgrep") {
		t.Fatal("semgrep verified, want NeedsProbe=false")
	}
	if rg.NeedsProbe("no-such-tool") {
		t.Fatal("missing tool, want NeedsProbe=false")
	}
	if rg.NeedsProbe("cap-memory-playbooks") {
		t.Fatal("available=false, want NeedsProbe=false")
	}
	rg.MarkVerified("cap-ops-tesseract")
	if rg.NeedsProbe("cap-ops-tesseract") {
		t.Fatal("after MarkVerified, want NeedsProbe=false")
	}
}

// TestProbeEntry 是探针本身的口径：首词在 PATH 或文件存在即通过，
// 否则失败；空 entry_point 失败。
func TestProbeEntry(t *testing.T) {
	if err := ProbeEntry(Entry{EntryPoint: probeEchoEntryPoint()}); err != nil {
		t.Fatalf("ProbeEntry(echo): %v", err)
	}
	if err := ProbeEntry(Entry{EntryPoint: "no-such-cmd-xyz-123"}); err == nil {
		t.Fatal("ProbeEntry(missing cmd) should fail")
	}
	if err := ProbeEntry(Entry{EntryPoint: "/nonexistent/path/tool"}); err == nil {
		t.Fatal("ProbeEntry(missing file) should fail")
	}
	if err := ProbeEntry(Entry{EntryPoint: ""}); err == nil {
		t.Fatal("ProbeEntry(empty) should fail")
	}
}

// TestProbeEntryByCallType 是第 19 步第 5 批的探针分流：
// doc/sop/tool/mcp/data 不探针（知识条目，描述性 entry_point 也通过）；
// service 只查脚本文件在位；cli 的 "python3 -c ..." 跑真实 import 检查。
func TestProbeEntryByCallType(t *testing.T) {
	// 知识条目：entry_point 是描述文字也不探针。
	for _, ct := range []string{"doc", "sop", "tool", "mcp", "data"} {
		if err := ProbeEntry(Entry{CallType: ct, EntryPoint: "SKILL.md: steel-will-long-term"}); err != nil {
			t.Fatalf("ProbeEntry(%s, descriptive): %v", ct, err)
		}
		if err := ProbeEntry(Entry{CallType: ct, EntryPoint: "stdio scrapling-mcp server"}); err != nil {
			t.Fatalf("ProbeEntry(%s, mcp text): %v", ct, err)
		}
	}
	// service：文件在就通过，不在就失败（不查 PATH）。
	tmp := t.TempDir()
	script := filepath.Join(tmp, probeExecFileName("x"))
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ProbeEntry(Entry{CallType: "service", EntryPoint: script}); err != nil {
		t.Fatalf("ProbeEntry(service, existing file): %v", err)
	}
	if err := ProbeEntry(Entry{CallType: "service", EntryPoint: filepath.Join(tmp, probeExecFileName("nope"))}); err == nil {
		t.Fatal("ProbeEntry(service, missing file) should fail")
	}
	// service：文件在但不可执行也要失败（执行器直接 exec，没 +x 跑不起来）。
	noexec := filepath.Join(tmp, probeNonExecFileName("noexec"))
	if err := os.WriteFile(noexec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ProbeEntry(Entry{CallType: "service", EntryPoint: noexec}); err == nil {
		t.Fatal("ProbeEntry(service, non-executable file) should fail")
	}
	// service 的 entry_point 是命令名也不查 PATH：只当文件查。
	if err := ProbeEntry(Entry{CallType: "service", EntryPoint: probeEchoCmd()}); err == nil {
		t.Fatal("ProbeEntry(service, bare command) should fail (file lookup only)")
	}
	// cli 的 python3 -c：真实 import 检查（机器上没有可用的 python3 时跳过，
	// 例如 Windows 上只有 Microsoft Store 的 python3.exe 占位 stub——L2 工具链事项）。
	t.Run("python3-import", func(t *testing.T) {
		if python3ProbeCommand() == "" {
			t.Skip("python3 不可用，跳过 python3 -c 导入探针断言")
		}
		if err := ProbeEntry(Entry{CallType: "cli", EntryPoint: "python3 -c import json"}); err != nil {
			t.Fatalf("ProbeEntry(python3 -c import json): %v", err)
		}
		if err := ProbeEntry(Entry{CallType: "cli", EntryPoint: "python3 -c import no_such_mod_xyz_123"}); err == nil {
			t.Fatal("ProbeEntry(python3 -c import missing) should fail")
		}
	})
}

// TestL2OpsSingleFile 是 v1.7 重新分类后的 ops：34 条拆走 18 条
// （security 5、runtime 7、media 6）后剩 16 条，一份 ops.md 放得下
// （3 行头 + 16 条 = 19 行），不再拆 ops-2.md；新三类各有单份 L2。
func TestL2OpsSingleFile(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	l2, err := rg.L2("ops")
	if err != nil {
		t.Fatalf("L2(ops): %v", err)
	}
	for _, want := range []string{"cap-ops-docker-init", "cap-ops-gh-token", "cap-ops-script-totp", "cap-ops-script-chrome-nosandbox"} {
		if !strings.Contains(l2, want) {
			t.Fatalf("L2(ops) missing %q", want)
		}
	}
	// 拆走的工具不再属于 ops。
	for _, gone := range []string{"cap-ops-ffmpeg", "cap-ops-tesseract", "cap-ops-bandit", "cap-ops-python"} {
		if strings.Contains(l2, gone) {
			t.Fatalf("L2(ops) should not contain moved tool %q", gone)
		}
	}
	if n := countLines(l2); n != 19 {
		t.Fatalf("L2(ops) lines = %d, want 19 (3+16)", n)
	}
	// 新三类各有单份 L2，且包含各自的工具。
	for cat, tool := range map[string]string{"security": "cap-ops-bandit", "runtime": "cap-ops-python", "media": "cap-ops-ffmpeg"} {
		l2cat, err := rg.L2(cat)
		if err != nil {
			t.Fatalf("L2(%s): %v", cat, err)
		}
		if !strings.Contains(l2cat, tool) {
			t.Fatalf("L2(%s) missing %q", cat, tool)
		}
	}
	l2seo, err := rg.L2("seo")
	if err != nil {
		t.Fatalf("L2(seo): %v", err)
	}
	if !strings.Contains(l2seo, "cap-seo-content-scorers") {
		t.Fatal("L2(seo) missing cap-seo-content-scorers")
	}
}

// 第 20 步：entry_point 内存覆盖层——先探针、通过才存；
// registry.json 文件本身永远不动。
func TestEntryPointOverride(t *testing.T) {
	dst := fixture(t)
	rg, err := Load(dst)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	tool := "cap-design-hyperframes" // cli、available
	before, ok := rg.Entry(tool)
	if !ok {
		t.Fatalf("Entry(%s) missing", tool)
	}
	origEP := before.EntryPoint

	// 1. 新入口探针失败 → 拒绝，不存覆盖层。
	if err := rg.ApplyEntryPointFix(tool, "/nonexistent/xyz-123"); err == nil {
		t.Fatal("ApplyEntryPointFix bogus entry point: want error, got nil")
	}
	if got, _ := rg.Entry(tool); got.EntryPoint != origEP {
		t.Fatalf("bogus fix changed entry point to %q", got.EntryPoint)
	}
	if len(rg.EntryPointOverrides()) != 0 {
		t.Fatal("bogus fix left an override behind")
	}

	// 2. 新入口探针通过 → 存入覆盖层，Entry() 返回新入口。
	if err := rg.ApplyEntryPointFix(tool, "git"); err != nil {
		t.Fatalf("ApplyEntryPointFix git: %v", err)
	}
	if got, _ := rg.Entry(tool); got.EntryPoint != "git" {
		t.Fatalf("EntryPoint after fix = %q, want %q", got.EntryPoint, "git")
	}
	if ov := rg.EntryPointOverrides(); ov[tool] != "git" {
		t.Fatalf("EntryPointOverrides = %v, want %q", ov, "git")
	}

	// 3. registry.json 磁盘文件本身未被改动（仍是原入口）。
	raw, err := os.ReadFile(filepath.Join(dst, "registry", "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"entry_point": "`+origEP+`"`) {
		t.Fatalf("registry.json on disk changed: original entry_point %q gone", origEP)
	}

	// 4. 不存在的工具 / 不可用工具 / 空入口都拒绝。
	if err := rg.ApplyEntryPointFix("cap-no-such-tool", "git"); err == nil {
		t.Fatal("ApplyEntryPointFix missing tool: want error, got nil")
	}
	if err := rg.ApplyEntryPointFix("cap-fetch-bili", "git"); err == nil {
		t.Fatal("ApplyEntryPointFix unavailable tool: want error, got nil")
	}
	if err := rg.ApplyEntryPointFix(tool, "  "); err == nil {
		t.Fatal("ApplyEntryPointFix empty entry point: want error, got nil")
	}
}

// 第 20 步：UnmarkVerified 与 MarkVerified 对称——
// 重建时新坏的工具要把旧标记清掉，否则 NeedsProbe 永远认为它已验证。
func TestUnmarkVerified(t *testing.T) {
	rg, err := Load(fixture(t))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	tool := "cap-ops-tesseract" // verified=false
	if !rg.NeedsProbe(tool) {
		t.Fatal("NeedsProbe before MarkVerified = false, want true")
	}
	rg.MarkVerified(tool)
	if rg.NeedsProbe(tool) {
		t.Fatal("NeedsProbe after MarkVerified = true, want false")
	}
	rg.UnmarkVerified(tool)
	if !rg.NeedsProbe(tool) {
		t.Fatal("NeedsProbe after UnmarkVerified = false, want true")
	}
}

// writeMiniRegistry 建一个最小总账数据目录：entries 只给 tool_id /
// entry_point / call_type / available，其余必填字段填占位值；
// 并给每条建一个空 L3 文件，满足 Load 的 1:1 校验。
// 用来测探针记录（Probe/ProbeFailed/ProbeAll），不依赖 step1 的
// 真实总账——真实总账的条目在测试机上有没有装好是不确定的。
type miniEntry struct {
	id    string
	ep    string
	ct    string
	avail bool
}

func writeMiniRegistry(t *testing.T, ents []miniEntry) string {
	t.Helper()
	dst := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dst, "registry"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "index", "L3"), 0o755); err != nil {
		t.Fatal(err)
	}
	type mini struct {
		ToolID         string `json:"tool_id"`
		Category       string `json:"category"`
		Subcategory    string `json:"subcategory"`
		CallType       string `json:"call_type"`
		EntryPoint     string `json:"entry_point"`
		OutputContract string `json:"output_contract"`
		SourceFile     string `json:"source_file"`
		OneLiner       string `json:"one_liner"`
		Available      bool   `json:"available"`
	}
	ms := make([]mini, 0, len(ents))
	for _, e := range ents {
		ms = append(ms, mini{
			ToolID: e.id, Category: "ops", Subcategory: "test",
			CallType: e.ct, EntryPoint: e.ep,
			OutputContract: "text", SourceFile: "test.md",
			OneLiner: "test tool " + e.id, Available: e.avail,
		})
		if err := os.WriteFile(filepath.Join(dst, "index", "L3", e.id+".md"), []byte("# "+e.id+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(map[string]any{
		"version": "test", "total": len(ms), "entries": ms,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "registry", "registry.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

// 选项2：Probe 失败要记下来（probeFailed），通过要清掉；
// ProbeAll 只检可用可执行条目，返回已检/通过/失败数。
func TestProbeRecordsFailureAndProbeAll(t *testing.T) {
	dir := writeMiniRegistry(t, []miniEntry{
		{id: "cap-test-good", ep: probeEchoCmd(), ct: "cli", avail: true},
		{id: "cap-test-bad", ep: "no-such-cmd-xyz-123", ct: "cli", avail: true},
		{id: "cap-test-off", ep: probeEchoCmd(), ct: "cli", avail: false},
	})
	rg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// 不存在的工具：探针不记失败，只报找不到。
	if err := rg.Probe("cap-test-nope"); err == nil {
		t.Fatal("Probe(missing tool): want error, got nil")
	}
	if rg.ProbeFailed("cap-test-nope") {
		t.Fatal("ProbeFailed(missing tool) = true, want false")
	}
	// 好的：通过，不记失败。
	if err := rg.Probe("cap-test-good"); err != nil {
		t.Fatalf("Probe(good): %v", err)
	}
	if rg.ProbeFailed("cap-test-good") {
		t.Fatal("ProbeFailed(good) = true, want false")
	}
	if rg.NeedsProbe("cap-test-good") {
		t.Fatal("NeedsProbe(good) after Probe = true, want false")
	}
	// 坏的：失败，记下来。
	if err := rg.Probe("cap-test-bad"); err == nil {
		t.Fatal("Probe(bad): want error, got nil")
	}
	if !rg.ProbeFailed("cap-test-bad") {
		t.Fatal("ProbeFailed(bad) = false, want true")
	}
	if rg.ProbeFailureReason("cap-test-bad") == "" {
		t.Fatal("ProbeFailureReason(bad) empty, want a reason")
	}
	// ProbeAll：只检可用可执行（good、bad），off 不进。
	checked, ok, failed := rg.ProbeAll()
	if checked != 2 || ok != 1 || failed != 1 {
		t.Fatalf("ProbeAll = %d/%d/%d, want 2/1/1", checked, ok, failed)
	}
	// 入口修好后重探通过，失败记录清掉。
	if err := rg.ApplyEntryPointFix("cap-test-bad", probeEchoCmd()); err != nil {
		t.Fatalf("ApplyEntryPointFix(bad -> echo): %v", err)
	}
	if err := rg.Probe("cap-test-bad"); err != nil {
		t.Fatalf("Probe(bad after fix): %v", err)
	}
	if rg.ProbeFailed("cap-test-bad") {
		t.Fatal("ProbeFailed(bad after fix) = true, want false")
	}
}

// TestSnapshotRestoreRollback 是快照回滚：第 23 步注册前快照 → 加一条
// 锻造工具 → RestoreSnapshot 回滚 → 条数与磁盘内容都回到快照状态。
func TestSnapshotRestoreRollback(t *testing.T) {
	dir := fixture(t)
	rg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if rg.Count() != 86 {
		t.Fatalf("fixture 应为 86 条，得到 %d", rg.Count())
	}
	snap := filepath.Join(t.TempDir(), "before.json")
	if err := rg.Snapshot(snap); err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	forged := Entry{
		ToolID: "forge-snapshot-test", Category: "ops", Subcategory: "shell",
		CallType: "cli", EntryPoint: "/bin/true", OutputContract: "exit code",
		SourceFile: "forge:test", OneLiner: "A forged test tool for snapshot rollback checks.",
		Forged: true, Experimental: true, Risk: "low",
	}
	if err := rg.AddEntry(forged); err != nil {
		t.Fatalf("AddEntry: %v", err)
	}
	if rg.Count() != 87 {
		t.Fatalf("加后应为 87 条，得到 %d", rg.Count())
	}
	n, err := rg.RestoreSnapshot(snap)
	if err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	if n != 86 || rg.Count() != 86 {
		t.Fatalf("回滚后应为 86 条，得到 restored=%d count=%d", n, rg.Count())
	}
	if _, ok := rg.Entry("forge-snapshot-test"); ok {
		t.Fatalf("回滚后锻造工具仍在注册表里")
	}
	// 磁盘上的 registry.json 也回到了 86 条。
	rg2, err := Load(dir)
	if err != nil {
		t.Fatalf("回滚后重载: %v", err)
	}
	if rg2.Count() != 86 {
		t.Fatalf("磁盘 registry.json 回滚后应为 86 条，得到 %d", rg2.Count())
	}
	// 锻造工具的 L3 文件也被清掉（否则下次 Load 会报孤儿 L3）。
	if _, err := os.Stat(filepath.Join(dir, "index", "L3", "forge-snapshot-test.md")); !os.IsNotExist(err) {
		t.Fatalf("回滚后锻造工具的 L3 文件应被删除")
	}
}

// G4-22 号 A：执行失败后摘 verified——MarkUnverified 只改内存：
// StatusTriad.Verified 置 false、清 verifiedOverride，
// NeedsProbe 重新变真；不存在的工具直接返回，不 panic。
func TestMarkUnverified(t *testing.T) {
	dir := fixture(t)
	rg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	tool := "cap-fetch-curl-jq" // cli、available、verified=true
	e, ok := rg.Entry(tool)
	if !ok || !e.StatusTriad.Verified {
		t.Fatalf("fixture 里 %s 应为 verified=true", tool)
	}
	if rg.NeedsProbe(tool) {
		t.Fatal("NeedsProbe(verified 工具) 应为 false")
	}
	// 先标一个本进程内已验证（模拟启动探针通过），再摘——两处都要清。
	rg.MarkVerified(tool)
	rg.MarkUnverified(tool)
	if e2, _ := rg.Entry(tool); e2.StatusTriad.Verified {
		t.Fatal("MarkUnverified 后 StatusTriad.Verified 应为 false")
	}
	if !rg.NeedsProbe(tool) {
		t.Fatal("MarkUnverified 后 NeedsProbe 应变回 true")
	}
	// registry.json 磁盘文件本身未被改动（只改内存，不写盘）。
	raw, err := os.ReadFile(filepath.Join(dir, "registry", "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"tool_id": "cap-fetch-curl-jq"`) {
		t.Fatal("磁盘 registry.json 里找不到该条目")
	}
	rg2, err := Load(dir)
	if err != nil {
		t.Fatalf("重载磁盘 registry.json: %v", err)
	}
	if e3, _ := rg2.Entry(tool); !e3.StatusTriad.Verified {
		t.Fatal("磁盘重载后该条仍应为 verified=true（MarkUnverified 不写盘）")
	}
	rg.MarkUnverified("cap-no-such-tool") // 不存在的工具：不 panic
}

// rewriteMiniRegistry 把数据目录里的 registry.json 按改动函数重写一遍
// （35 号 Reload 测试用：改 available、改 version、造非法文件）。
func rewriteMiniRegistry(t *testing.T, dir string, mutate func(f *registryFile)) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "registry", "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f registryFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	mutate(&f)
	raw, err = json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "registry", "registry.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func setAvailable(f *registryFile, toolID string, avail bool) {
	for i := range f.Entries {
		if f.Entries[i].ToolID == toolID {
			f.Entries[i].Available = avail
		}
	}
}

// TestReloadValidAndInvalid 是 35 号：有效重载（改 available 后 Reload，
// 清单里该条消失；再改回来）；非法文件（缺必填字段 / 文件丢失）Reload
// 拒绝、原表不动。
func TestReloadValidAndInvalid(t *testing.T) {
	dir := writeMiniRegistry(t, []miniEntry{
		{id: "cap-test-good", ep: probeEchoCmd(), ct: "cli", avail: true},
		{id: "cap-test-bad", ep: "no-such-cmd-xyz-123", ct: "cli", avail: true},
	})
	rg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// 1. 有效重载：good 改 available=false，Reload 后清单里该条消失。
	rewriteMiniRegistry(t, dir, func(f *registryFile) { setAvailable(f, "cap-test-good", false) })
	if err := rg.Reload(); err != nil {
		t.Fatalf("Reload valid: %v", err)
	}
	if got, _ := rg.Entry("cap-test-good"); got.Available {
		t.Fatal("after Reload, cap-test-good still available, want false")
	}
	if got := rg.Count(); got != 2 {
		t.Fatalf("Count after Reload = %d, want 2", got)
	}
	// EntriesByCategory 不按 available 过滤（返回整类），清单口径用 Callable。
	if rg.Callable("cap-test-good") {
		t.Fatal("after Reload, cap-test-good still Callable, want false")
	}
	// 2. 再改回来：Reload 后该条恢复。
	rewriteMiniRegistry(t, dir, func(f *registryFile) { setAvailable(f, "cap-test-good", true) })
	if err := rg.Reload(); err != nil {
		t.Fatalf("Reload restore: %v", err)
	}
	if got, _ := rg.Entry("cap-test-good"); !got.Available {
		t.Fatal("after restore Reload, cap-test-good available = false, want true")
	}
	if !rg.Callable("cap-test-good") {
		t.Fatal("after restore Reload, cap-test-good not Callable, want true")
	}
	// 3. 非法文件：缺必填字段（one_liner 为空），Reload 拒绝、原表不动。
	rewriteMiniRegistry(t, dir, func(f *registryFile) { f.Entries[0].OneLiner = "" })
	if err := rg.Reload(); err == nil {
		t.Fatal("Reload invalid file: want error, got nil")
	}
	if got, _ := rg.Entry("cap-test-good"); !got.Available {
		t.Fatal("after rejected Reload, cap-test-good changed, want unchanged")
	}
	if got := rg.Count(); got != 2 {
		t.Fatalf("Count after rejected Reload = %d, want 2", got)
	}
	// 4. 文件丢失：Reload 拒绝、原表不动。
	if err := os.Remove(filepath.Join(dir, "registry", "registry.json")); err != nil {
		t.Fatal(err)
	}
	if err := rg.Reload(); err == nil {
		t.Fatal("Reload missing file: want error, got nil")
	}
	if got := rg.Count(); got != 2 {
		t.Fatalf("Count after missing-file Reload = %d, want 2", got)
	}
}

// TestReloadKeepsRuntimeOverrides 是 35 号：verifiedOverride /
// probeFailed / entryPointOverride 三张运行中积累的表在重载后原样保留，
// 而 version 等数据表正常换成新文件的值。
func TestReloadKeepsRuntimeOverrides(t *testing.T) {
	dir := writeMiniRegistry(t, []miniEntry{
		{id: "cap-test-good", ep: probeEchoCmd(), ct: "cli", avail: true},
		{id: "cap-test-bad", ep: "no-such-cmd-xyz-123", ct: "cli", avail: true},
	})
	rg, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// 攒三张运行态表：探针失败、已验证标记、入口覆盖层。
	if err := rg.Probe("cap-test-bad"); err == nil {
		t.Fatal("Probe(bad): want error, got nil")
	}
	rg.MarkVerified("cap-test-good")
	if err := rg.ApplyEntryPointFix("cap-test-good", probeEchoCmd()); err != nil {
		t.Fatalf("ApplyEntryPointFix: %v", err)
	}
	// 有效重载：改 version + 一条 available。
	rewriteMiniRegistry(t, dir, func(f *registryFile) {
		f.Version = "test2"
		setAvailable(f, "cap-test-bad", false)
	})
	if err := rg.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	// 数据表换了：version 是新的，bad 已不可用。
	if rg.version != "test2" {
		t.Fatalf("version after Reload = %q, want %q", rg.version, "test2")
	}
	if got, _ := rg.Entry("cap-test-bad"); got.Available {
		t.Fatal("after Reload, cap-test-bad still available, want false")
	}
	// 三张运行态表原样保留。
	if !rg.ProbeFailed("cap-test-bad") {
		t.Fatal("after Reload, probeFailed lost for cap-test-bad")
	}
	if rg.NeedsProbe("cap-test-good") {
		t.Fatal("after Reload, verifiedOverride lost for cap-test-good")
	}
	if ov := rg.EntryPointOverrides(); ov["cap-test-good"] != probeEchoCmd() {
		t.Fatalf("after Reload, entryPointOverride = %v, want cap-test-good=%s", ov, probeEchoCmd())
	}
}

// cli 的绝对路径探针：存在不够，必须可执行（2026-12-04）。
// 背景：cap-code-ghidra 的 entry_point 写错路径也标了 verified，
// 执行首轮才炸——探针要当场拦下。
func TestProbeEntryCLINeedsExecutable(t *testing.T) {
	tmp := t.TempDir()
	exe := filepath.Join(tmp, probeExecFileName("ok"))
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ProbeEntry(Entry{CallType: "cli", EntryPoint: exe}); err != nil {
		t.Fatalf("ProbeEntry(cli, executable): %v", err)
	}
	if err := ProbeEntry(Entry{CallType: "cli", EntryPoint: exe + " --version"}); err != nil {
		t.Fatalf("ProbeEntry(cli, executable 带参数): %v", err)
	}

	noexec := filepath.Join(tmp, probeNonExecFileName("noexec"))
	if err := os.WriteFile(noexec, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ProbeEntry(Entry{CallType: "cli", EntryPoint: noexec}); err == nil {
		t.Fatal("cli 的绝对路径不可执行时必须失败")
	}
	if err := ProbeEntry(Entry{CallType: "cli", EntryPoint: tmp}); err == nil {
		t.Fatal("cli 的绝对路径是目录时必须失败")
	}
}
