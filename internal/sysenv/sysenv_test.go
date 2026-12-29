package sysenv

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLookupCaseInsensitive(t *testing.T) {
	env := []string{"Path=C:\\Windows\\System32", "USERPROFILE=C:\\Users\\x", "foo=bar"}
	if v, k, ok := Lookup(env, "PATH"); !ok || v != `C:\Windows\System32` || k != "Path" {
		t.Fatalf("Lookup PATH via Path: v=%q k=%q ok=%v", v, k, ok)
	}
	// 精确优先：PATH 与 Path 同时存在，取精确 PATH。
	env2 := []string{"Path=lower", "PATH=upper"}
	if v, k, ok := Lookup(env2, "PATH"); !ok || v != "upper" || k != "PATH" {
		t.Fatalf("exact preference: v=%q k=%q ok=%v", v, k, ok)
	}
	// 多个大小写变体但无精确：优先全大写。
	env3 := []string{"Path=first", "path=second"}
	if v, _, ok := Lookup(env3, "PATH"); !ok || v != "second" {
		// 无大写 PATH，取第一个匹配（Path）
		if v != "first" {
			t.Fatalf("ci fallback = %q", v)
		}
	}
	if _, _, ok := Lookup(env, "MISSING_KEY"); ok {
		t.Fatal("missing key should not be found")
	}
}

func TestSetSemanticsWindowsVsUnix(t *testing.T) {
	in := []string{"Path=C:\\old", "USERPROFILE=C:\\u", "path=C:\\dup"}
	win := Set(in, "PATH", `C:\new`, "windows")
	count := 0
	for _, kv := range win {
		k, v, ok := SplitKV(kv)
		if ok && strings.EqualFold(k, "PATH") {
			count++
			if v != `C:\new` || k != "PATH" {
				t.Fatalf("windows PATH entry = %q", kv)
			}
		}
	}
	if count != 1 {
		t.Fatalf("windows must dedupe Path/path/PATH, got %d entries: %v", count, win)
	}
	// Unix：只替换精确 PATH；小写 path 独立变量必须保留。
	unixEnv := []string{"path=/keep", "HOME=/home/u", "PATH=/old"}
	out := Set(unixEnv, "PATH", "/new", "linux")
	if v, _, _ := Lookup(out, "path"); v != "/keep" {
		t.Fatalf("unix lowercase path variable should be untouched, got %q (%v)", v, out)
	}
	if v, k, _ := Lookup(out, "PATH"); v != "/new" || k != "PATH" {
		t.Fatalf("unix PATH = %q key=%q", v, k)
	}
}

func TestPrependPathDedupeAndEnsureBasics(t *testing.T) {
	env := []string{"Path=C:\\Windows;C:\\tools", "USERPROFILE=C:\\Users\\x"}
	out := PrependPath(env, []string{`d:\managed\bin`, `D:\MANAGED\bin`}, "windows")
	v, _, _ := Lookup(out, "PATH")
	if !strings.HasPrefix(v, `d:\managed\bin;`) {
		t.Fatalf("prepend failed: %q", v)
	}
	if strings.Count(strings.ToLower(v), `d:\managed\bin`) != 1 {
		t.Fatalf("managed dir duplicated: %q", v)
	}

	// PATH 缺失 → 兜底系统默认；Windows USERPROFILE 可从 HOME 回退。
	missing := []string{"HOME=C:\\Users\\fallback"}
	fixed := EnsureBasics(missing, "windows")
	if !HasNonEmpty(fixed, "PATH") {
		t.Fatalf("PATH fallback missing: %v", fixed)
	}
	if up, _, _ := Lookup(fixed, "USERPROFILE"); up != `C:\Users\fallback` {
		t.Fatalf("USERPROFILE fallback = %q (%v)", up, fixed)
	}
	if !strings.Contains(strings.ToLower(mustLookup(fixed, "PATH")), `\system32`) {
		t.Fatalf("windows default path unexpected: %q", mustLookup(fixed, "PATH"))
	}

	// 已有 Path（混合大小写）不得被改成别的值。
	kept := EnsureBasics([]string{"Path=C:\\Windows", "USERPROFILE=C:\\u"}, "windows")
	if v, _, _ := Lookup(kept, "PATH"); v != `C:\Windows` {
		t.Fatalf("existing Path changed: %q", v)
	}

	// Unix：PATH 缺失用 unix 默认；path 小写变体可被回退识别。
	unixFixed := EnsureBasics([]string{"path=/usr/bin:/bin", "HOME=/home/u"}, "linux")
	if v, k, ok := Lookup(unixFixed, "PATH"); !ok || v != "/usr/bin:/bin" || k != "PATH" {
		t.Fatalf("unix promote PATH = %q key=%q ok=%v", v, k, ok)
	}
}

func mustLookup(env []string, k string) string {
	v, _, _ := Lookup(env, k)
	return v
}

func TestResolveExistingPathUniqueAndAmbiguous(t *testing.T) {
	dir := t.TempDir()
	// 仅在 Linux/大小写敏感文件系统上能构造同名不同大小写；Windows 会覆盖成同一个文件。
	f1 := filepath.Join(dir, "Report.MD")
	if err := os.WriteFile(f1, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := ResolveExistingPath(filepath.Join(dir, "report.md"))
	if err != nil {
		t.Fatalf("unique fallback: %v", err)
	}
	if runtime.GOOS != "windows" {
		if got != f1 {
			t.Fatalf("unique fallback got %q want %q", got, f1)
		}
		f2 := filepath.Join(dir, "report.md")
		if err := os.WriteFile(f2, []byte("y"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ResolveExistingPath(filepath.Join(dir, "REPORT.md")); err == nil || !strings.Contains(err.Error(), "大小写不唯一") {
			t.Fatalf("ambiguous path should error, got %v", err)
		}
	}
	// 不存在的路径返回原样（让调用方按旧口径报文件不存在）。
	missing := filepath.Join(dir, "nope.txt")
	if got, err := ResolveExistingPath(missing); err != nil || got != missing {
		t.Fatalf("missing path should be returned as-is: got=%q err=%v", got, err)
	}
}

func TestNormalizeToolName(t *testing.T) {
	if got := NormalizeToolName("  Cap-Ops-BASH "); got != "cap-ops-bash" {
		t.Fatalf("NormalizeToolName = %q", got)
	}
}
