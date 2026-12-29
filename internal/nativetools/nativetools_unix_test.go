//go:build !windows

package nativetools

import (
	"context"
	"strings"
	"testing"
)

// bash 语义用例（Unix 专属）：循环、变量展开等 bash 语法只在 Unix 上断言。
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
