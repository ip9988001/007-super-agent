//go:build windows

package winenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUnixPathAlias(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"/usr/local/bin/rea", "rea", true},
		{"/usr/local/bin/ghidra", "ghidra", true},
		{"/root/.local/bin/agent-reach", "agent-reach", true},
		{"/opt/007-venv/bin/trafilatura", "trafilatura", true},
		{"/root/super-agent-007/tools/scripts/ghidra-headless.sh", "ghidra", true},
		{"/root/super-agent-007/tools/dispatch-guard", "dispatch-guard", true},
		{"/root/super-agent-007/tools/scripts/run-audit.sh", "", false},
		{"/root/super-agent-007/data/forge/staging/gap-x/tool.py", "", false},
		{"/nonexistent/path/tool", "", false},
		{"tools/scripts/totp.js", "", false},
	}
	for _, c := range cases {
		got, ok := UnixPathAlias(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("UnixPathAlias(%q) = (%q,%v)，期望 (%q,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestAdaptArgvIdentity(t *testing.T) {
	in := []string{`C:\Windows\System32\cmd.exe`, "/c", "echo", "hi"}
	got := AdaptArgv(in)
	if len(got) != len(in) || got[0] != in[0] || got[3] != in[3] {
		t.Fatalf("Windows 原生 .exe 不应被改写：%v", got)
	}
}

func TestAdaptArgvShellScript(t *testing.T) {
	bash := GitBash()
	if bash == "" {
		t.Skip("无 Git Bash，跳过 .sh 入口分流断言")
	}
	dir := t.TempDir()
	sh := filepath.Join(dir, "hello.sh")
	if err := os.WriteFile(sh, []byte("#!/bin/sh\necho hi\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := AdaptArgv([]string{sh, "arg1", "--flag"})
	if len(got) != 4 || got[0] != bash || got[1] != sh || got[2] != "arg1" || got[3] != "--flag" {
		t.Fatalf(".sh 应分流为 [bash, script, args...]，得 %v", got)
	}
	// 幂等：已改写的 argv 再跑一次原样返回。
	again := AdaptArgv(got)
	if len(again) != len(got) || again[0] != got[0] || again[1] != got[1] {
		t.Fatalf("AdaptArgv 不幂等：%v -> %v", got, again)
	}
}

func TestAdaptArgvLinuxPathAlias(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("PATH 上无 git")
	}
	got := AdaptArgv([]string{"/usr/local/bin/git", "--version"})
	if len(got) != 2 || got[1] != "--version" {
		t.Fatalf("Linux 路径镜像被改写坏：%v", got)
	}
	if !strings.HasSuffix(strings.ToLower(got[0]), "git.exe") && !strings.HasSuffix(strings.ToLower(got[0]), "git.cmd") {
		t.Fatalf("/usr/local/bin/git 应映射到 PATH 上的 git 可执行文件，得 %q", got[0])
	}
}

// makeFakeRepo 造一个最小仓库骨架（tools/scripts + install），返回仓库根。
func makeFakeRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, d := range []string{filepath.Join("tools", "scripts"), "install"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestRepoRootFromEnvAndResolveRepoPath：SUPER_AGENT_REPO_ROOT 显式指定仓库根；
// 相对 entry_point 在 cwd 下不存在时按仓库根解析成绝对路径。
func TestRepoRootFromEnvAndResolveRepoPath(t *testing.T) {
	root := makeFakeRepo(t)
	t.Setenv("SUPER_AGENT_REPO_ROOT", root)
	if got := RepoRoot(); !strings.EqualFold(filepath.Clean(got), filepath.Clean(root)) {
		t.Fatalf("RepoRoot() = %q，期望 %q", got, root)
	}
	script := filepath.Join(root, "tools", "scripts", "x.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho hi\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := ResolveRepoPath("tools/scripts/x.sh")
	if !strings.EqualFold(filepath.Clean(got), filepath.Clean(script)) {
		t.Fatalf("ResolveRepoPath = %q，期望 %q", got, script)
	}
	// 解析不到时原样返回，绝对路径原样返回。
	if got := ResolveRepoPath("tools/scripts/no-such-xyz.sh"); got != "tools/scripts/no-such-xyz.sh" {
		t.Fatalf("不存在的相对路径应原样返回：%q", got)
	}
	if got := ResolveRepoPath(script); got != script {
		t.Fatalf("绝对路径应原样返回：%q", got)
	}
}

// TestScriptKindShebang：无扩展名脚本按 shebang 判定解释器；带非脚本扩展名的不嗅探。
func TestScriptKindShebang(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		body string
		want string
	}{
		{"py-script", "#!/usr/bin/env python3\nprint(1)\n", "python"},
		{"sh-script", "#!/bin/sh\necho hi\n", "bash"},
		{"bash-script", "#!/usr/bin/env bash\necho hi\n", "bash"},
		{"node-script", "#!/usr/bin/env node\nconsole.log(1)\n", "node"},
		{"plain", "just text\n", ""},
		{"not-a-script.txt", "#!/bin/sh\necho hi\n", ""},
		{"native.exe", "MZ", ""},
	}
	for _, c := range cases {
		p := filepath.Join(dir, c.name)
		if err := os.WriteFile(p, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ScriptKind(p); got != c.want {
			t.Errorf("ScriptKind(%s) = %q，期望 %q", c.name, got, c.want)
		}
	}
}

// TestAdaptArgvRepoRelative：仓库内相对脚本入口按仓库根解析后分流到解释器。
func TestAdaptArgvRepoSRelative(t *testing.T) {
	root := makeFakeRepo(t)
	script := filepath.Join(root, "tools", "lean-ctx")
	if err := os.WriteFile(script, []byte("#!/usr/bin/env python3\nprint('x')\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SUPER_AGENT_REPO_ROOT", root)
	py := Python()
	if py == "" {
		t.Skip("无可用 python，跳过相对 python 脚本分流断言")
	}
	got := AdaptArgv([]string{"tools/lean-ctx", "status"})
	if len(got) != 3 || got[0] != py || !strings.EqualFold(filepath.Clean(got[1]), filepath.Clean(script)) || got[2] != "status" {
		t.Fatalf("相对仓库脚本应解析成 [python, <repo>/tools/lean-ctx, status]，得 %v", got)
	}
}
