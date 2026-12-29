package gateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"007-super-agent/internal/config"
)

type fakeEnvView struct {
	doctor  any
	repairs int
	err     error
}

func (f *fakeEnvView) Doctor() any { return f.doctor }
func (f *fakeEnvView) Repair() error {
	f.repairs++
	return f.err
}

func TestEnvRoutes(t *testing.T) {
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	gw := New(cfg, nil, func(Envelope) string { return "done" })
	view := &fakeEnvView{doctor: map[string]any{"ok": true, "summary": "正常 7 · 已修复 0 · 缺失 0 · 错误 0"}}
	gw.SetEnvView(view)

	rec := httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/env/doctor", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"ok":true`) || !strings.Contains(rec.Body.String(), "正常 7") {
		t.Fatalf("GET /env/doctor = %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/env/repair", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"started":true`) || view.repairs != 1 {
		t.Fatalf("POST /env/repair = %d %s repairs=%d", rec.Code, rec.Body.String(), view.repairs)
	}

	// Repair 返回错误 → 400 + 中文错误文本。
	view.err = errors.New("修复被占用")
	rec = httptest.NewRecorder()
	gw.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/env/repair", nil))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "修复被占用") {
		t.Fatalf("POST /env/repair error = %d %s", rec.Code, rec.Body.String())
	}

	// 未注入视图时 404。
	gw2 := New(cfg, nil, func(Envelope) string { return "done" })
	rec = httptest.NewRecorder()
	gw2.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/env/doctor", nil))
	if rec.Code != 404 {
		t.Fatalf("GET /env/doctor without view = %d, want 404", rec.Code)
	}
}

func TestPublishEnvEvent(t *testing.T) {
	cfg := config.Defaults()
	cfg.DataDir = t.TempDir()
	gw := New(cfg, nil, func(Envelope) string { return "done" })
	ch := gw.events.subscribe()
	defer gw.events.unsubscribe(ch)
	gw.PublishEnvEvent(map[string]any{"component": "git-bash", "stage": "download", "message": "正在下载…"})
	select {
	case msg := <-ch:
		s := string(msg)
		for _, want := range []string{`"type":"env"`, `"component":"git-bash"`, `"stage":"download"`} {
			if !strings.Contains(s, want) {
				t.Fatalf("env SSE missing %q: %s", want, s)
			}
		}
	default:
		t.Fatal("no env event published")
	}
}
