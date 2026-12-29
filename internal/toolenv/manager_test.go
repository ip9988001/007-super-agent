package toolenv

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func buildZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func shaOf(b []byte) string {
	h := sha256.Sum256(b)
	return strings.ToUpper(hex.EncodeToString(h[:]))
}

func TestEnsureAutoInstallZipSingleFlight(t *testing.T) {
	zipBytes := buildZip(t, map[string]string{"test.exe": "fake-runtime-binary"})
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		time.Sleep(80 * time.Millisecond)
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	mgr := NewManager(t.TempDir())
	mgr.Components = []Component{{
		ID: "test-runtime", Title: "Test Runtime", Version: "9.9.9",
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		URLs: []string{srv.URL + "/runtime.zip"}, SHA256: shaOf(zipBytes),
		Archive: "zip", Bins: []string{"test.exe"},
	}}
	mgr.HTTPClient = srv.Client()
	mgr.Cooldown = 0

	var wg sync.WaitGroup
	results := make([]struct {
		p         string
		installed bool
		err       error
	}, 4)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var events []Event
			p, installed, err := mgr.Ensure(context.Background(), "TEST-RUNTIME", func(ev Event) { events = append(events, ev) })
			results[i].p, results[i].installed, results[i].err = p, installed, err
		}(i)
	}
	wg.Wait()
	for i, r := range results {
		if r.err != nil {
			t.Fatalf("Ensure[%d] err=%v", i, r.err)
		}
		if !strings.HasSuffix(strings.ToLower(r.p), "test.exe") {
			t.Fatalf("Ensure[%d] path=%q", i, r.p)
		}
		if _, err := os.Stat(r.p); err != nil {
			t.Fatalf("installed binary missing: %v", err)
		}
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("single-flight violated: server hits=%d, want 1", got)
	}
	// 第二次调用命中已安装，不再请求。
	p2, installed2, err := mgr.Ensure(context.Background(), "test-runtime", nil)
	if err != nil || installed2 || !strings.HasSuffix(strings.ToLower(p2), "test.exe") {
		t.Fatalf("second Ensure: p=%q installed=%v err=%v", p2, installed2, err)
	}
	if got := atomic.LoadInt32(&hits); got != 1 {
		t.Fatalf("server hits after cached resolve = %d, want 1", got)
	}
	dirs := mgr.BinDirs()
	found := false
	for _, d := range dirs {
		if samePathEntry(d, filepath.Dir(p2), runtime.GOOS) {
			found = true
		}
	}
	if !found {
		t.Fatalf("BinDirs should include %s, got %v", filepath.Dir(p2), dirs)
	}
	if _, src, ok := mgr.Resolve("test-runtime"); !ok || src != "managed" {
		t.Fatalf("Resolve after install = src %q ok=%v", src, ok)
	}
}

func TestEnsureChecksumMismatchAndCooldown(t *testing.T) {
	zipBytes := buildZip(t, map[string]string{"test.exe": "fake"})
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	mgr := NewManager(t.TempDir())
	mgr.Components = []Component{{
		ID: "test-runtime", Title: "Test Runtime", Version: "1.0.0",
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		URLs: []string{srv.URL + "/runtime.zip"}, SHA256: strings.Repeat("0", 64),
		Archive: "zip", Bins: []string{"test.exe"},
	}}
	mgr.HTTPClient = srv.Client()
	fixed := time.Unix(1000, 0)
	mgr.Now = func() time.Time { return fixed }
	mgr.Cooldown = 30 * time.Second

	_, _, err := mgr.Ensure(context.Background(), "test-runtime", nil)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 不匹配") {
		t.Fatalf("want SHA mismatch error, got %v", err)
	}
	if hits != 1 {
		t.Fatalf("hits=%d want 1", hits)
	}
	// 冷却期内再次调用：直接复用失败，不再发请求。
	_, _, err2 := mgr.Ensure(context.Background(), "test-runtime", nil)
	if err2 == nil || !strings.Contains(err2.Error(), "不重复下载") {
		t.Fatalf("want cooldown error, got %v", err2)
	}
	if atomic.LoadInt32(&hits) != 1 {
		t.Fatalf("cooldown should prevent second download, hits=%d", hits)
	}
}

func TestEnsureHTTP404FriendlyError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	mgr := NewManager(t.TempDir())
	mgr.Components = []Component{{
		ID: "test-runtime", Title: "Test Runtime", Version: "1.0.0",
		GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		URLs: []string{srv.URL + "/missing.zip"}, SHA256: strings.Repeat("a", 64),
		Archive: "zip", Bins: []string{"test.exe"},
	}}
	mgr.HTTPClient = srv.Client()
	_, _, err := mgr.Ensure(context.Background(), "test-runtime", nil)
	if err == nil || !strings.Contains(err.Error(), "下载失败") || !strings.Contains(err.Error(), "HTTPS_PROXY") {
		t.Fatalf("want friendly download error with proxy hint, got %v", err)
	}
}

func TestExtractZipRejectsTraversal(t *testing.T) {
	bad := buildZip(t, map[string]string{"../evil.txt": "x"})
	zp := filepath.Join(t.TempDir(), "bad.zip")
	if err := os.WriteFile(zp, bad, 0o600); err != nil {
		t.Fatal(err)
	}
	err := extractZip(zp, filepath.Join(t.TempDir(), "out"))
	if err == nil || !strings.Contains(err.Error(), "路径穿越") {
		t.Fatalf("zip slip should be rejected, got %v", err)
	}
}

func TestComponentForArgvCaseInsensitive(t *testing.T) {
	cases := map[string]string{
		"tools/scripts/inventory2.sh": "git-bash",
		"Script.PY":                   "python",
		"app.js":                      "node",
		"Bash":                        "git-bash",
		"Python3.exe":                 "python",
		"NODE.EXE":                    "node",
		"curl":                        "",
	}
	for in, want := range cases {
		if got := ComponentForArgv([]string{in}); got != want {
			t.Fatalf("ComponentForArgv(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDoctorCoreProbes(t *testing.T) {
	work := t.TempDir()
	mgr := NewManager(filepath.Join(t.TempDir(), "tools"))
	rep := mgr.Doctor(context.Background(), DoctorOptions{WorkDir: work})
	if !rep.OK {
		t.Fatalf("doctor report should be OK, got %+v", rep)
	}
	got := map[string]string{}
	for _, c := range rep.Checks {
		got[c.ID] = c.Status
	}
	for _, id := range []string{"env-path", "exec-probe", "native-probe", "workspace"} {
		if st := got[id]; st != "ok" && st != "fixed" {
			t.Fatalf("check %s status=%q detail=%+v", id, st, rep.Checks)
		}
	}
}
