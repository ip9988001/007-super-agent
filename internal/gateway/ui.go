package gateway

import (
	_ "embed"
	"net/http"
	"path/filepath"
	"strings"
)

//go:embed ui.html
var uiHTML []byte

// serveUI 返回工作台页面（单文件，无外部依赖）。
func (g *Gateway) serveUI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(uiHTML)
}

// serveTaskFile 返回 artifacts/<task>/<name> 的文件内容（路径已校验）。
func (g *Gateway) serveTaskFile(w http.ResponseWriter, r *http.Request) {
	if g.tasks == nil {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/tasks/")
	i := strings.LastIndex(rest, "/file")
	if i <= 0 {
		http.NotFound(w, r)
		return
	}
	taskID := rest[:i]
	name := r.URL.Query().Get("name")
	if name == "" || strings.ContainsAny(name, "/\\") || strings.Contains(name, "..") {
		http.Error(w, "bad file name", http.StatusBadRequest)
		return
	}
	data, ok := g.tasks.ReadFile(taskID, name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", mimeFor(name))
	w.Header().Set("Content-Disposition", "inline; filename=\""+name+"\"")
	_, _ = w.Write(data)
}

// mimeFor 按扩展名给 Content-Type。图片必须给对类型：一律 text/plain 的话
// 前端 <img> 只会显示裂图，右栏的图片预览也就成了摆设。
func mimeFor(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".pdf":
		return "application/pdf"
	case ".json", ".jsonl":
		return "application/json; charset=utf-8"
	case ".csv":
		return "text/csv; charset=utf-8"
	case ".md":
		return "text/markdown; charset=utf-8"
	default:
		return "text/plain; charset=utf-8"
	}
}
