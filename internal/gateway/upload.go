package gateway

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MaxUploadBytes 是单个附件的上限（20 MB）。
const MaxUploadBytes = 20 << 20

// allowedUploadExt 是允许的附件扩展名（图片 + 常见文本/文档/压缩包）。
var allowedUploadExt = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true,
	".txt": true, ".md": true, ".json": true, ".csv": true, ".log": true, ".yaml": true, ".yml": true,
	".pdf": true, ".zip": true, ".tar": true, ".gz": true, ".7z": true, ".rar": true,
	".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".odt": true, ".ods": true, ".odp": true, ".rtf": true, ".epub": true,
	".mp3": true, ".mp4": true, ".wav": true, ".webm": true, ".mov": true, ".m4a": true,
	".go": true, ".py": true, ".js": true, ".ts": true, ".sh": true, ".c": true, ".h": true,
	".java": true, ".rs": true, ".rb": true, ".php": true, ".ps1": true, ".bat": true,
	".xml": true, ".html": true, ".css": true, ".sql": true, ".toml": true, ".ini": true,
}

// SetUploadDir 设置附件落盘目录（main 注入 data/uploads）。
func (g *Gateway) SetUploadDir(dir string) { g.uploadDir = dir }

// serveUpload 处理 POST /upload（multipart，字段名 file，可多个）。
// 返回每个文件的落盘路径与访问 URL；路径只含安全字符。
func (g *Gateway) serveUpload(w http.ResponseWriter, r *http.Request) {
	if g.uploadDir == "" {
		http.Error(w, "upload disabled", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBytes*4)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		http.Error(w, "bad multipart: "+err.Error(), http.StatusBadRequest)
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		http.Error(w, "no file", http.StatusBadRequest)
		return
	}
	day := time.Now().Format("20060102")
	dir := filepath.Join(g.uploadDir, day)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		http.Error(w, "mkdir failed", http.StatusInternalServerError)
		return
	}
	out := make([]map[string]any, 0, len(files))
	for _, fh := range files {
		if fh.Size > MaxUploadBytes {
			http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
			return
		}
		ext := strings.ToLower(filepath.Ext(fh.Filename))
		if !allowedUploadExt[ext] {
			http.Error(w, "unsupported file type: "+ext, http.StatusBadRequest)
			return
		}
		var b [8]byte
		_, _ = rand.Read(b[:])
		name := hex.EncodeToString(b[:]) + ext
		dst := filepath.Join(dir, name)
		src, err := fh.Open()
		if err != nil {
			http.Error(w, "open upload failed", http.StatusInternalServerError)
			return
		}
		f, err := os.Create(dst)
		if err != nil {
			_ = src.Close()
			http.Error(w, "create failed", http.StatusInternalServerError)
			return
		}
		n, cerr := io.Copy(f, io.LimitReader(src, MaxUploadBytes+1))
		_ = src.Close()
		_ = f.Close()
		if cerr != nil || n > MaxUploadBytes {
			_ = os.Remove(dst)
			http.Error(w, "write failed", http.StatusInternalServerError)
			return
		}
		out = append(out, map[string]any{
			"name": fh.Filename,
			"path": dst,
			"url":  "/uploads/" + day + "/" + name,
			"size": n,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	data, _ := json.Marshal(map[string]any{"ok": true, "files": out})
	_, _ = w.Write(data)
}

// serveUploadGet 提供已上传附件的读取（只读，路径已校验）。
func (g *Gateway) serveUploadGet(w http.ResponseWriter, r *http.Request) {
	if g.uploadDir == "" {
		http.NotFound(w, r)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/uploads/")
	if rel == "" || strings.Contains(rel, "..") || strings.Contains(rel, "\\") {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	full := filepath.Join(g.uploadDir, filepath.FromSlash(rel))
	if !strings.HasPrefix(full, filepath.Clean(g.uploadDir)+string(os.PathSeparator)) {
		http.Error(w, "bad path", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(full); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, full)
}
