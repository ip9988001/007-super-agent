package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// 图片必须按扩展名给 Content-Type，否则前端 <img> 只会显示裂图。

func TestTaskFileMime(t *testing.T) {
	cases := map[string]string{
		"a.png":  "image/png",
		"a.JPG":  "image/jpeg",
		"a.webp": "image/webp",
		"a.md":   "text/markdown; charset=utf-8",
		"a.json": "application/json; charset=utf-8",
		"a.log":  "text/plain; charset=utf-8",
	}
	for name, want := range cases {
		if got := mimeFor(name); got != want {
			t.Fatalf("%s 的 MIME 应为 %s，得到 %s", name, want, got)
		}
	}
}

// pngTasks 是最小 TaskView 桩：只为验 Content-Type。
type pngTasks struct{}

func (pngTasks) Steps(string) any                { return nil }
func (pngTasks) Files(string) any                { return nil }
func (pngTasks) Step(string, int) ([]byte, bool) { return nil, false }
func (pngTasks) ReadFile(taskID, name string) ([]byte, bool) {
	if taskID == "t-3" && name == "shot.png" {
		return []byte("\x89PNG"), true
	}
	return nil, false
}

func TestServeTaskFileSetsImageMime(t *testing.T) {
	g := &Gateway{tasks: pngTasks{}}
	req := httptest.NewRequest(http.MethodGet, "/tasks/t-3/file?name=shot.png", nil)
	rec := httptest.NewRecorder()
	g.serveTaskFile(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("应返回 200，得到 %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("图片要给 image/png，得到 %q", ct)
	}
}
