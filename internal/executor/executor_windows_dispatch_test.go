//go:build windows

package executor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"007-super-agent/internal/winenv"
)

// TestRunShEntryViaGitBash：executor 直接收到 .sh 入口（不经过 llm.BuildArgv）
// 时，Windows 分派到 Git Bash 执行并拿到 stdout/exit 0。
func TestRunShEntryViaGitBash(t *testing.T) {
	if winenv.GitBash() == "" {
		t.Skip("无 Git Bash，跳过 .sh 入口执行断言")
	}
	dir := t.TempDir()
	sh := filepath.Join(dir, "hi.sh")
	if err := os.WriteFile(sh, []byte("#!/bin/sh\necho from-git-bash\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ex := newTestExecutor(openTestLedger(t))
	r, h, err := ex.Run(RunRequest{
		TaskID: "t-sh", SessionID: "s1", Argv: []string{sh}, Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if h != nil {
		t.Fatal("短任务不应返回后台句柄")
	}
	if r.ExitCode != 0 || !strings.Contains(r.StdoutTail, "from-git-bash") {
		t.Fatalf(".sh 入口应经 Git Bash 执行成功：%+v", r)
	}
}

// TestRunCmdEntryDirectly：.cmd 入口（最小可执行单元）能被 executor 直接跑起来。
func TestRunCmdEntryDirectly(t *testing.T) {
	dir := t.TempDir()
	cmd := filepath.Join(dir, "hi.cmd")
	if err := os.WriteFile(cmd, []byte("@echo off\r\necho from-cmd\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ex := newTestExecutor(openTestLedger(t))
	r, h, err := ex.Run(RunRequest{
		TaskID: "t-cmd", SessionID: "s1", Argv: []string{cmd}, Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if h != nil {
		t.Fatal("短任务不应返回后台句柄")
	}
	if r.ExitCode != 0 || !strings.Contains(r.StdoutTail, "from-cmd") {
		t.Fatalf(".cmd 入口应执行成功：%+v", r)
	}
}

// TestRunLinuxPathEntryAlias：registry 里 Linux 绝对路径（/usr/local/bin/git）
// 在 Windows 上执行时映射到 PATH 上的 git。
func TestRunLinuxPathEntryAlias(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("PATH 上无 git")
	}
	ex := newTestExecutor(openTestLedger(t))
	r, h, err := ex.Run(RunRequest{
		TaskID: "t-alias", SessionID: "s1",
		Argv: []string{"/usr/local/bin/git", "--version"}, Timeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if h != nil {
		t.Fatal("短任务不应返回后台句柄")
	}
	if r.ExitCode != 0 || !strings.Contains(strings.ToLower(r.StdoutTail), "git version") {
		t.Fatalf("Linux 路径入口应映射到 Windows git 执行成功：%+v", r)
	}
}
