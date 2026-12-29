package executor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEffectiveDirPrecedence(t *testing.T) {
	SetWorkspaceDir("")
	defer SetWorkspaceDir("")

	ex := &Executor{}
	if got := ex.effectiveDir(""); got != "" {
		t.Fatalf("no workspace => %q, want empty（旧行为）", got)
	}
	if got := ex.effectiveDir("/req"); got != "/req" {
		t.Fatalf("req.Dir should win: %q", got)
	}

	SetWorkspaceDir(filepath.Join(t.TempDir(), "ws-default"))
	if got := ex.effectiveDir(""); got == "" {
		t.Fatalf("package default workspace not used")
	}
	ex.WorkspaceDir = filepath.Join(t.TempDir(), "ws-explicit")
	if got := ex.effectiveDir(""); got != ex.WorkspaceDir {
		t.Fatalf("Executor.WorkspaceDir should beat package default: %q", got)
	}
	if got := ex.effectiveDir("/req"); got != "/req" {
		t.Fatalf("req.Dir should still win: %q", got)
	}
}

func TestNativeDefaultsToWorkspaceWhenDirEmpty(t *testing.T) {
	root := t.TempDir()
	SetWorkspaceDir(root)
	defer SetWorkspaceDir("")
	ex := &Executor{}
	req := RunRequest{
		TaskID: "t-ws", SessionID: "s1", ToolID: "native:write",
		Argv: []string{"native:write", "from-native.txt", "hello-ws"},
	}
	r, err := ex.runNative(context.Background(), req, "native:write from-native.txt hello-ws", 5*time.Second)
	if err != nil {
		t.Fatalf("runNative: %v", err)
	}
	if r.Status != "success" || r.ExitCode != 0 {
		t.Fatalf("native write failed: %+v", r)
	}
	if b, err := os.ReadFile(filepath.Join(root, "from-native.txt")); err != nil || string(b) != "hello-ws" {
		t.Fatalf("relative native write should land in workspace: %v %q", err, string(b))
	}
}

func TestNativeExplicitDirOverridesWorkspace(t *testing.T) {
	wsRoot := t.TempDir()
	other := t.TempDir()
	SetWorkspaceDir(wsRoot)
	defer SetWorkspaceDir("")
	ex := &Executor{}
	req := RunRequest{
		TaskID: "t-ws2", SessionID: "s1", ToolID: "native:write",
		Argv: []string{"native:write", "in-other.txt", "x"},
		Dir:  other,
	}
	r, err := ex.runNative(context.Background(), req, "native:write in-other.txt x", 5*time.Second)
	if err != nil || r.Status != "success" {
		t.Fatalf("native write failed: %v %+v", err, r)
	}
	if _, err := os.Stat(filepath.Join(other, "in-other.txt")); err != nil {
		t.Fatalf("explicit req.Dir should be honored: %v", err)
	}
}
