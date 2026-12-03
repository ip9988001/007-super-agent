package nativetools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadSmall(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\nworld\n"), 0o644)
	out, _, code := Dispatch(context.Background(), "read", []string{"a.txt"}, dir)
	if code != 0 {
		t.Fatalf("read code=%d out=%s", code, out)
	}
	if !strings.Contains(out, "hello") || !strings.Contains(out, "world") {
		t.Fatalf("read missing content: %s", out)
	}
}

func TestReadLarge(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 500; i++ {
		b.WriteString("line number here\n")
	}
	os.WriteFile(filepath.Join(dir, "big.txt"), []byte(b.String()), 0o644)
	out, _, code := Dispatch(context.Background(), "read", []string{"big.txt"}, dir)
	if code != 0 {
		t.Fatalf("read code=%d", code)
	}
	if !strings.Contains(out, "中间省略") {
		t.Fatalf("large read should compress: %s", out[:500])
	}
}

func TestWriteEdit(t *testing.T) {
	dir := t.TempDir()
	_, _, code := Dispatch(context.Background(), "write", []string{"sub/x.txt", "alpha\nbeta\n"}, dir)
	if code != 0 {
		t.Fatalf("write code=%d", code)
	}
	out, _, code := Dispatch(context.Background(), "edit", []string{"sub/x.txt", "alpha", "ALPHA"}, dir)
	if code != 0 {
		t.Fatalf("edit code=%d out=%s", code, out)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "sub/x.txt"))
	if string(data) != "ALPHA\nbeta\n" {
		t.Fatalf("edit result wrong: %q", string(data))
	}
}

func TestBash(t *testing.T) {
	dir := t.TempDir()
	out, _, code := Dispatch(context.Background(), "bash", []string{"echo hi; echo bye"}, dir)
	if code != 0 {
		t.Fatalf("bash code=%d", code)
	}
	if !strings.Contains(out, "hi") || !strings.Contains(out, "bye") {
		t.Fatalf("bash output wrong: %s", out)
	}
	// loop in one call
	out, _, code = Dispatch(context.Background(), "bash", []string{"for i in 1 2 3; do echo n$i; done"}, dir)
	if code != 0 || !strings.Contains(out, "n3") {
		t.Fatalf("bash loop failed: code=%d out=%s", code, out)
	}
}

func TestFindLs(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("x"), 0o644)
	out, _, code := Dispatch(context.Background(), "find", []string{".", "*.py"}, dir)
	if code != 0 || !strings.Contains(out, "a.py") || strings.Contains(out, "b.txt") {
		t.Fatalf("find wrong: code=%d out=%s", code, out)
	}
	out, _, code = Dispatch(context.Background(), "ls", []string{"."}, dir)
	if code != 0 || !strings.Contains(out, "a.py") || !strings.Contains(out, "b.txt") {
		t.Fatalf("ls wrong: code=%d out=%s", code, out)
	}
}

func TestFindUnix(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.py"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.txt"), []byte("x"), 0o644)
	os.Mkdir(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub", "c.py"), []byte("x"), 0o644)
	// Unix 风格 -name
	out, _, code := Dispatch(context.Background(), "find", []string{".", "-name", "*.py"}, dir)
	if code != 0 || !strings.Contains(out, "a.py") || !strings.Contains(out, "c.py") || strings.Contains(out, "b.txt") {
		t.Fatalf("find -name wrong: code=%d out=%s", code, out)
	}
	// Unix 风格 -type d
	out, _, code = Dispatch(context.Background(), "find", []string{".", "-type", "d"}, dir)
	if code != 0 || !strings.Contains(out, "sub") || strings.Contains(out, "a.py") {
		t.Fatalf("find -type d wrong: code=%d out=%s", code, out)
	}
	// Unix 风格 -maxdepth 1（只要顶层，不进 sub）
	out, _, code = Dispatch(context.Background(), "find", []string{".", "-name", "*.py", "-maxdepth", "1"}, dir)
	if code != 0 || !strings.Contains(out, "a.py") || strings.Contains(out, "c.py") {
		t.Fatalf("find -maxdepth wrong: code=%d out=%s", code, out)
	}
	// --help
	out, _, code = Dispatch(context.Background(), "find", []string{"--help"}, dir)
	if code != 0 || !strings.Contains(out, "find 用法") {
		t.Fatalf("find --help wrong: code=%d out=%s", code, out)
	}
	// 老口径仍可用
	out, _, code = Dispatch(context.Background(), "find", []string{".", "*.txt"}, dir)
	if code != 0 || !strings.Contains(out, "b.txt") || strings.Contains(out, "a.py") {
		t.Fatalf("find old style wrong: code=%d out=%s", code, out)
	}
}

func TestGrep(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("foo\nbar foo\nbaz\n"), 0o644)
	out, _, code := Dispatch(context.Background(), "grep", []string{"foo", "a.txt"}, dir)
	if code != 0 {
		t.Fatalf("grep code=%d", code)
	}
	if !strings.Contains(out, "a.txt:1:foo") || !strings.Contains(out, "a.txt:2:bar foo") {
		t.Fatalf("grep output wrong: %s", out)
	}
}

func TestUnknown(t *testing.T) {
	_, _, code := Dispatch(context.Background(), "nope", []string{}, t.TempDir())
	if code == 0 {
		t.Fatalf("unknown tool should fail")
	}
}
