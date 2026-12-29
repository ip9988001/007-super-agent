package toolbox

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func zipBytes(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func shaHex(b []byte) string {
	h := sha256.Sum256(b)
	return strings.ToUpper(hex.EncodeToString(h[:]))
}

// TestDefaultManifest36：内嵌清单必须包含 36 项、6 个分类，且 Check 能完整跑完。
func TestDefaultManifest36(t *testing.T) {
	mgr := NewManager(t.TempDir())
	if len(mgr.Items) != 36 {
		t.Fatalf("manifest items = %d, want 36", len(mgr.Items))
	}
	rep := mgr.Check(context.Background())
	if rep.Summary.Total != 36 || len(rep.Items) != 36 {
		t.Fatalf("report total=%d items=%d", rep.Summary.Total, len(rep.Items))
	}
	if len(rep.Categories) != 6 {
		t.Fatalf("categories = %v", rep.Categories)
	}
	byCat := map[string]int{}
	for _, it := range rep.Items {
		byCat[it.Category]++
		if it.Title == "" || it.Asset == "" || it.ReleaseTag == "" || it.SHA256 == "" {
			t.Fatalf("manifest item incomplete: %+v", it)
		}
		if it.What == "" || it.Functions == "" || it.Usage == "" {
			t.Fatalf("item %s missing what/functions/usage explanation: what=%q functions=%q usage=%q", it.ID, it.What, it.Functions, it.Usage)
		}
	}
	want := map[string]int{"逆向": 11, "修改": 3, "游戏": 9, "编译": 5, "运环": 4, "系统": 4}
	for k, v := range want {
		if byCat[k] != v {
			t.Fatalf("category %s = %d, want %d", k, byCat[k], v)
		}
	}
}

// TestInstallPortableZipAndInstallerDownload：下载→SHA256→外层 zip→内层 zip→验活→
// 状态变 ok；安装器类只下载保存为 downloaded（需管理员）。
func TestInstallPortableZipAndInstallerDownload(t *testing.T) {
	inner := zipBytes(t, map[string][]byte{"testtool.exe": []byte("MZfake-portable")})
	outerPortable := zipBytes(t, map[string][]byte{"testtool.zip": inner})
	outerInstaller := zipBytes(t, map[string][]byte{"setup-test.exe": []byte("MZfake-installer")})
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		switch {
		case strings.HasSuffix(r.URL.Path, "/portable.zip"):
			_, _ = w.Write(outerPortable)
		case strings.HasSuffix(r.URL.Path, "/installer.zip"):
			_, _ = w.Write(outerInstaller)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	root := t.TempDir()
	mgr := NewManager(root)
	mgr.HTTPClient = srv.Client()
	mgr.BaseURL = func(tag, asset string) string { return srv.URL + "/" + asset }
	mgr.Items = []Item{
		{
			ID: "test-portable", Category: "运环", CatSlug: "runtime", Name: "testtool.zip",
			Title: "Test Portable", Desc: "test", Kind: "portable",
			ReleaseTag: "tools-test-v1.0.0", Asset: "portable.zip", Original: "testtool.zip",
			Size: int64(len(outerPortable)), SHA256: shaHex(outerPortable),
			Bins: []string{"testtool.exe"}, SystemDetect: "managed_only",
		},
		{
			ID: "test-installer", Category: "运环", CatSlug: "runtime", Name: "setup-test.exe",
			Title: "Test Installer", Desc: "test installer", Kind: "installer",
			ReleaseTag: "tools-test-v1.0.0", Asset: "installer.zip", Original: "setup-test.exe",
			Size: int64(len(outerInstaller)), SHA256: shaHex(outerInstaller),
			SystemDetect: "managed_only",
		},
	}

	rep := mgr.Check(context.Background())
	for _, st := range rep.Items {
		if st.Status != "missing" || !st.CanInstall {
			t.Fatalf("before install want missing/canInstall, got %+v", st)
		}
	}
	var events []Event
	res := mgr.Install(context.Background(), InstallOptions{
		IDs:          []string{"test-portable", "test-installer"},
		DownloadOnly: true,
		Progress:     func(ev Event) { events = append(events, ev) },
	})
	if res.Attempted != 2 || res.Installed != 2 || res.Failed != 0 {
		t.Fatalf("install result = %+v (events=%v)", res, events)
	}
	rep = mgr.Check(context.Background())
	byID := map[string]ItemStatus{}
	for _, st := range rep.Items {
		byID[st.ID] = st
	}
	ps := byID["test-portable"]
	if ps.Status != "ok" || ps.Source != "managed" || !strings.HasSuffix(strings.ToLower(ps.Path), "testtool.exe") {
		t.Fatalf("portable status = %+v", ps)
	}
	if _, err := os.Stat(ps.Path); err != nil {
		t.Fatalf("installed file missing: %v", err)
	}
	is := byID["test-installer"]
	if is.Status != "downloaded" || !is.NeedsAdmin || is.CanInstall {
		t.Fatalf("installer status = %+v", is)
	}
	if _, err := os.Stat(is.Path); err != nil {
		t.Fatalf("downloaded installer missing: %v", err)
	}
	dirs := mgr.BinDirs()
	found := false
	for _, d := range dirs {
		if strings.EqualFold(filepath.Clean(d), filepath.Clean(filepath.Dir(ps.Path))) {
			found = true
		}
	}
	if !found {
		t.Fatalf("BinDirs should contain %s, got %v", filepath.Dir(ps.Path), dirs)
	}
	// 已可用再装 → 跳过，不重复下载。
	before := atomic.LoadInt32(&hits)
	res2 := mgr.Install(context.Background(), InstallOptions{IDs: []string{"test-portable"}})
	if res2.Skipped != 1 || res2.Installed != 0 || atomic.LoadInt32(&hits) != before {
		t.Fatalf("reinstall should skip without download: res=%+v hits %d->%d", res2, before, atomic.LoadInt32(&hits))
	}
}

func TestInstallChecksumMismatch(t *testing.T) {
	inner := zipBytes(t, map[string][]byte{"testtool.exe": []byte("MZfake")})
	outer := zipBytes(t, map[string][]byte{"testtool.zip": inner})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(outer)
	}))
	defer srv.Close()
	mgr := NewManager(t.TempDir())
	mgr.HTTPClient = srv.Client()
	mgr.BaseURL = func(tag, asset string) string { return srv.URL + "/" + asset }
	mgr.Items = []Item{{
		ID: "test-portable", Category: "运环", CatSlug: "runtime", Name: "testtool.zip",
		Title: "Test", Kind: "portable", ReleaseTag: "tools-test-v1.0.0", Asset: "portable.zip",
		Original: "testtool.zip", Size: int64(len(outer)), SHA256: strings.Repeat("0", 64),
		Bins: []string{"testtool.exe"}, SystemDetect: "managed_only",
	}}
	res := mgr.Install(context.Background(), InstallOptions{IDs: []string{"test-portable"}})
	if res.Failed != 1 || len(res.Errors) == 0 || !strings.Contains(strings.Join(res.Errors, " "), "SHA-256 校验失败") {
		t.Fatalf("want checksum failure, got %+v", res)
	}
	if _, err := os.Stat(mgr.destDir(mgr.Items[0])); err == nil {
		t.Fatal("dest should not exist after checksum failure")
	}
}

func TestExtractZipRejectsTraversal(t *testing.T) {
	bad := zipBytes(t, map[string][]byte{"../evil.txt": []byte("x")})
	zp := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(zp, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	err := extractZipTo(zp, filepath.Join(t.TempDir(), "out"))
	if err == nil || !strings.Contains(err.Error(), "路径穿越") {
		t.Fatalf("zip slip should be rejected, got %v", err)
	}
}

func TestFindPrimaryWildcardAndRelative(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "support"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "support", "analyzeHeadless.bat"), []byte("@echo off"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ReClass.NET.exe"), []byte("MZx"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p := findPrimary(dir, []string{"support/analyzeHeadless.bat"}); p == "" {
		t.Fatal("relative bin not found")
	}
	if p := findPrimary(dir, []string{"ReClass*.exe"}); p == "" || filepath.Base(p) != "ReClass.NET.exe" {
		t.Fatalf("wildcard match = %q", p)
	}
}

// TestSuiteBundleDetection：安装套件后，套件内已有单项应显示 ok_bundled（随套件可用），不再误报缺失。
func TestSuiteBundleDetection(t *testing.T) {
	inner := zipBytes(t, map[string][]byte{
		"procexp64.exe":  []byte("MZfake-procexp"),
		"procdump64.exe": []byte("MZfake-procdump"),
	})
	outer := zipBytes(t, map[string][]byte{"suite.zip": inner})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(outer)
	}))
	defer srv.Close()
	mgr := NewManager(t.TempDir())
	mgr.HTTPClient = srv.Client()
	mgr.BaseURL = func(tag, asset string) string { return srv.URL + "/" + asset }
	mgr.Items = []Item{
		{
			ID: "test-suite", Category: "系统", CatSlug: "sys", Name: "suite.zip", Title: "Test Suite",
			Kind: "suite", ReleaseTag: "tools-test-v1.0.0", Asset: "suite.zip", Original: "suite.zip",
			Size: int64(len(outer)), SHA256: shaHex(outer), Bins: []string{"procexp64.exe"},
			SystemDetect: "managed_only",
		},
		{
			ID: "test-procdump", Category: "系统", CatSlug: "sys", Name: "procdump64.exe", Title: "ProcDump",
			Kind: "portable", ReleaseTag: "tools-test-v1.0.0", Asset: "procdump.zip", Original: "procdump64.exe",
			SHA256: shaHex(outer), Bins: []string{"procdump64.exe"}, SystemDetect: "managed_only",
			BundleOf: "test-suite", BundleBin: "procdump64.exe",
		},
	}
	if res := mgr.Install(context.Background(), InstallOptions{IDs: []string{"test-suite"}}); res.Failed != 0 || res.Installed != 1 {
		t.Fatalf("install suite: %+v", res)
	}
	rep := mgr.Check(context.Background())
	byID := map[string]ItemStatus{}
	for _, st := range rep.Items {
		byID[st.ID] = st
	}
	if byID["test-suite"].Status != "ok" {
		t.Fatalf("suite status = %+v", byID["test-suite"])
	}
	bd := byID["test-procdump"]
	if bd.Status != "ok_bundled" || bd.Source != "bundled" {
		t.Fatalf("bundle status = %+v", bd)
	}
}

// TestAllSelectsPortableAndInstaller：All 模式会同时选中便携工具与安装器（DownloadOnly 时安装器只下载）。
func TestAllSelectsPortableAndInstaller(t *testing.T) {
	innerP := zipBytes(t, map[string][]byte{"tool.exe": []byte("MZfake-tool")})
	outerP := zipBytes(t, map[string][]byte{"tool.zip": innerP})
	outerI := zipBytes(t, map[string][]byte{"setup.exe": []byte("MZfake-setup")})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "setup") {
			_, _ = w.Write(outerI)
			return
		}
		_, _ = w.Write(outerP)
	}))
	defer srv.Close()
	mgr := NewManager(t.TempDir())
	mgr.HTTPClient = srv.Client()
	mgr.BaseURL = func(tag, asset string) string { return srv.URL + "/" + asset }
	mgr.Items = []Item{
		{
			ID: "test-portable", Category: "运环", CatSlug: "runtime", Name: "tool.zip", Title: "Tool",
			Kind: "portable", ReleaseTag: "tools-test-v1.0.0", Asset: "portable.zip", Original: "tool.zip",
			Size: int64(len(outerP)), SHA256: shaHex(outerP), Bins: []string{"tool.exe"}, SystemDetect: "managed_only",
		},
		{
			ID: "test-installer", Category: "运环", CatSlug: "runtime", Name: "setup.exe", Title: "Setup",
			Kind: "installer", ReleaseTag: "tools-test-v1.0.0", Asset: "setup.zip", Original: "setup.exe",
			Size: int64(len(outerI)), SHA256: shaHex(outerI), SystemDetect: "managed_only",
		},
	}
	res := mgr.Install(context.Background(), InstallOptions{All: true, DownloadOnly: true})
	if res.Attempted != 2 || res.Installed != 2 || res.Failed != 0 {
		t.Fatalf("all install result = %+v", res)
	}
	rep := mgr.Check(context.Background())
	for _, st := range rep.Items {
		if st.ID == "test-installer" && st.Status != "downloaded" {
			t.Fatalf("installer status = %+v, want downloaded", st)
		}
		if st.ID == "test-portable" && st.Status != "ok" {
			t.Fatalf("portable status = %+v, want ok", st)
		}
	}
}

func TestHumanSize(t *testing.T) {
	if runtime.GOOS == "" {
		return
	}
	if got := humanSize(569712826); !strings.Contains(got, "MB") {
		t.Fatalf("humanSize = %q", got)
	}
	if got := humanSize(0); got == "" {
		t.Fatal("humanSize(0) empty")
	}
}

var _ = io.EOF
