package main

import (
	"os"
	"path/filepath"
	"testing"
)

// 右栏要"点开就能看"：产物既在 artifacts（reply.md/step-N.txt），也在
// workspace（交付型任务的 report.md/result.md）。两处都要列出来、都能读。

func TestTaskViewFilesCoversWorkspace(t *testing.T) {
	dir := t.TempDir()
	art := filepath.Join(dir, "artifacts", "t-1")
	ws := filepath.Join(dir, "workspace", "t-1")
	for _, d := range []string{art, ws} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("建目录: %v", err)
		}
	}
	if err := os.WriteFile(filepath.Join(art, "reply.md"), []byte("hi"), 0o600); err != nil {
		t.Fatalf("写 reply.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "report.md"), []byte("report"), 0o600); err != nil {
		t.Fatalf("写 report.md: %v", err)
	}

	v := &taskView{dataDir: dir}
	files, ok := v.Files("t-1").([]map[string]any)
	if !ok {
		t.Fatalf("Files 应返回列表")
	}
	scopes := map[string]string{}
	for _, f := range files {
		scopes[f["name"].(string)] = f["scope"].(string)
	}
	if scopes["reply.md"] != "artifacts" {
		t.Fatalf("reply.md 应标 artifacts，得到 %v", scopes)
	}
	if scopes["report.md"] != "workspace" {
		t.Fatalf("report.md 应标 workspace，得到 %v", scopes)
	}
}

func TestTaskViewReadFileFallsBackToWorkspace(t *testing.T) {
	dir := t.TempDir()
	ws := filepath.Join(dir, "workspace", "t-2")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatalf("建目录: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ws, "result.md"), []byte("交付物"), 0o600); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	v := &taskView{dataDir: dir}
	data, ok := v.ReadFile("t-2", "result.md")
	if !ok || string(data) != "交付物" {
		t.Fatalf("应回落到 workspace 读取，得到 ok=%v data=%q", ok, data)
	}
	// 仍要挡住穿越。
	if _, ok := v.ReadFile("t-2", "../secret"); ok {
		t.Fatal("路径穿越必须拒绝")
	}
}
