package executor

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestCheckEnvCaseInsensitive：Windows 环境里 Path（混合大小写）必须被接受；
// 只有真正缺 PATH / 用户目录时才报 ErrMissingEnv。
func TestCheckEnvCaseInsensitive(t *testing.T) {
	if err := checkEnvSlice([]string{"Path=C:\\Windows\\System32", "USERPROFILE=C:\\Users\\x"}, "windows"); err != nil {
		t.Fatalf("mixed-case Path on windows should pass: %v", err)
	}
	if err := checkEnvSlice([]string{"PATH=C:\\Windows", "userprofile=C:\\Users\\x"}, "windows"); err != nil {
		t.Fatalf("lowercase userprofile on windows should pass: %v", err)
	}
	if err := checkEnvSlice([]string{"USERPROFILE=C:\\Users\\x"}, "windows"); !errors.Is(err, ErrMissingEnv) || !strings.Contains(err.Error(), "PATH") {
		t.Fatalf("missing PATH should still error, got %v", err)
	}
	if err := checkEnvSlice([]string{"Path=C:\\Windows"}, "windows"); !errors.Is(err, ErrMissingEnv) || !strings.Contains(err.Error(), "USERPROFILE") {
		t.Fatalf("missing user profile should error, got %v", err)
	}
	if err := checkEnvSlice([]string{"path=/usr/bin:/bin", "HOME=/home/u"}, "linux"); err != nil {
		t.Fatalf("unix case-insensitive PATH fallback should pass: %v", err)
	}
	if err := checkEnvSlice([]string{"PATH=/usr/bin:/bin"}, "linux"); !errors.Is(err, ErrMissingEnv) || !strings.Contains(err.Error(), "HOME") {
		t.Fatalf("unix missing HOME should error, got %v", err)
	}
}

// TestRunAcceptsMixedCasePathEnv：真实执行 echo，环境里 PATH 只有混合/大小写变体，
// 仍应成功（旧代码在 Windows 服务里会在这里报缺 PATH）。
func TestRunAcceptsMixedCasePathEnv(t *testing.T) {
	l := openTestLedger(t)
	ex := &Executor{Ledger: l}
	if runtime.GOOS == "windows" {
		ex.Env = []string{
			`Path=C:\Windows\System32;C:\Windows`, `USERPROFILE=C:\Users\x`,
			`SystemRoot=C:\Windows`, `SystemDrive=C:`, `ComSpec=C:\Windows\System32\cmd.exe`,
			`PATHEXT=.COM;.EXE;.BAT;.CMD`,
		}
	} else {
		ex.Env = []string{"path=/usr/bin:/bin", "HOME=/tmp"}
	}
	r, h, err := ex.Run(RunRequest{TaskID: "t-envcase", SessionID: "s1", Argv: testEchoArgv("hi-path"), Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("Run should accept case-variant PATH: %v", err)
	}
	if h != nil || r.Status != "success" || !strings.Contains(r.StdoutTail, "hi-path") {
		t.Fatalf("unexpected result: h=%v r=%+v", h, r)
	}
}

// TestNativeToolNotBlockedByBrokenEnv：环境变量为空时，进程内原生工具（native:ls）
// 不应被环境自检拦下（阶段 17 降级：外部 shell 坏了，原生 read/ls/edit 仍可用）。
func TestNativeToolNotBlockedByBrokenEnv(t *testing.T) {
	l := openTestLedger(t)
	ex := &Executor{Ledger: l, Env: []string{}}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, h, err := ex.Run(RunRequest{TaskID: "t-native-env", SessionID: "s1", Dir: dir, Argv: []string{"native:ls"}, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatalf("native tool should not be blocked by env check: %v", err)
	}
	if h != nil || r.Status != "success" || !strings.Contains(r.StdoutFull, "hello.txt") {
		t.Fatalf("native ls result unexpected: h=%v r=%+v", h, r)
	}
}
