package nativetools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// resetWS 每个用例结束后恢复「未启用工作区」的旧状态，避免包级配置串扰。
func resetWS(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		SetWorkspace("", false, nil)
		SetWorkspaceDataDir("")
		SetWorkspaceReadStrict(false)
	})
}

// wsFixture 建一个工作区根 + 一个工作区外的目录，并设置包级工作区配置。
func wsFixture(t *testing.T, strict bool, allow ...string) (root, outside string) {
	t.Helper()
	resetWS(t)
	base := t.TempDir()
	root = filepath.Join(base, "ws")
	outside = filepath.Join(base, "outside")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}
	SetWorkspace(root, strict, allow)
	return root, outside
}

func TestWorkspaceDisabledLegacyRelativeResolve(t *testing.T) {
	resetWS(t)
	dir := t.TempDir()
	_, _, code := Dispatch(context.Background(), "write", []string{"a.txt", "legacy"}, dir)
	if code != 0 {
		t.Fatalf("write code=%d", code)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(b) != "legacy" {
		t.Fatalf("legacy write wrong: %v %q", err, string(b))
	}
}

func TestWorkspaceRelativeWriteLandsInRoot(t *testing.T) {
	root, _ := wsFixture(t, true)
	_, errOut, code := Dispatch(context.Background(), "write", []string{"sub/rel.txt", "hello"}, "")
	if code != 0 {
		t.Fatalf("write code=%d stderr=%s", code, errOut)
	}
	if b, err := os.ReadFile(filepath.Join(root, "sub", "rel.txt")); err != nil || string(b) != "hello" {
		t.Fatalf("relative write should land in workspace: %v", err)
	}
	// ls 用空 dir 也应以工作区为基准。
	out, _, code := Dispatch(context.Background(), "ls", []string{"."}, "")
	if code != 0 || !strings.Contains(out, "sub") {
		t.Fatalf("ls empty-dir should list workspace: code=%d out=%q", code, out)
	}
}

func TestWorkspaceDirOutsideFallsBackToRoot(t *testing.T) {
	root, outside := wsFixture(t, true)
	_, errOut, code := Dispatch(context.Background(), "write", []string{"fallback.txt", "x"}, outside)
	if code != 0 {
		t.Fatalf("write code=%d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(root, "fallback.txt")); err != nil {
		t.Fatalf("write should fall back to workspace root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "fallback.txt")); err == nil {
		t.Fatalf("strict mode must not write into outside dir")
	}
}

func TestWorkspaceWriteDotDotEscapeRejected(t *testing.T) {
	root, _ := wsFixture(t, true)
	_, errOut, code := Dispatch(context.Background(), "write", []string{"../escape.txt", "bad"}, "")
	if code == 0 {
		t.Fatalf("dotdot escape should be rejected")
	}
	if !strings.Contains(errOut, "workspace: 路径超出工作区") || !strings.Contains(errOut, "WORKSPACE_STRICT=1") {
		t.Fatalf("unexpected error: %q", errOut)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape.txt")); err == nil {
		t.Fatalf("escape file created outside workspace")
	}
}

func TestWorkspaceWriteAbsoluteOutsideRejected(t *testing.T) {
	_, outside := wsFixture(t, true)
	target := filepath.Join(outside, "abs.txt")
	_, errOut, code := Dispatch(context.Background(), "write", []string{target, "bad"}, "")
	if code == 0 {
		t.Fatalf("absolute outside write should be rejected")
	}
	if !strings.Contains(errOut, "workspace: 路径超出工作区") {
		t.Fatalf("unexpected error: %q", errOut)
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatalf("file written outside workspace: %s", target)
	}
}

func TestWorkspaceEditOutsideRejected(t *testing.T) {
	_, outside := wsFixture(t, true)
	target := filepath.Join(outside, "e.txt")
	os.WriteFile(target, []byte("alpha"), 0o644)
	_, errOut, code := Dispatch(context.Background(), "edit", []string{target, "alpha", "beta"}, "")
	if code == 0 || !strings.Contains(errOut, "workspace: 路径超出工作区") {
		t.Fatalf("edit outside should be rejected: code=%d err=%q", code, errOut)
	}
	if b, _ := os.ReadFile(target); string(b) != "alpha" {
		t.Fatalf("outside file was modified: %q", string(b))
	}
}

func TestWorkspaceAllowDirAllowed(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "ws")
	allow := filepath.Join(base, "proj")
	os.MkdirAll(root, 0o755)
	os.MkdirAll(allow, 0o755)
	resetWS(t)
	SetWorkspace(root, true, []string{allow})
	target := filepath.Join(allow, "ok.txt")
	_, errOut, code := Dispatch(context.Background(), "write", []string{target, "allowed"}, "")
	if code != 0 {
		t.Fatalf("write into allow dir should pass: code=%d err=%s", code, errOut)
	}
	if b, _ := os.ReadFile(target); string(b) != "allowed" {
		t.Fatalf("allow write wrong: %q", string(b))
	}
}

func TestWorkspaceDataArtifactsAllowed(t *testing.T) {
	root, outside := wsFixture(t, true)
	dataDir := filepath.Join(filepath.Dir(root), "data")
	SetWorkspaceDataDir(dataDir)
	for _, sub := range []string{"workspace", "artifacts"} {
		p := filepath.Join(dataDir, sub, "out.txt")
		_, errOut, code := Dispatch(context.Background(), "write", []string{p, "deliverable"}, "")
		if code != 0 {
			t.Fatalf("write into data/%s should pass: code=%d err=%s", sub, code, errOut)
		}
		if b, _ := os.ReadFile(p); string(b) != "deliverable" {
			t.Fatalf("data/%s write wrong: %q", sub, string(b))
		}
	}
	// 数据目录下除 workspace/artifacts 以外的位置不在白名单内。
	bad := filepath.Join(dataDir, "other", "x.txt")
	if _, _, code := Dispatch(context.Background(), "write", []string{bad, "bad"}, ""); code == 0 {
		t.Fatalf("write into data/other should be rejected")
	}
	_ = outside
}

func TestWorkspaceStrictZeroAllowsOutsideWrite(t *testing.T) {
	root, outside := wsFixture(t, false)
	target := filepath.Join(outside, "loose.txt")
	_, errOut, code := Dispatch(context.Background(), "write", []string{target, "loose"}, "")
	if code != 0 {
		t.Fatalf("strict=0 should allow outside write: code=%d err=%s", code, errOut)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("strict=0 write missing: %v", err)
	}
	// strict=0 仍保留工作区作为相对路径基准。
	_, _, code = Dispatch(context.Background(), "write", []string{"rel.txt", "x"}, "")
	if code != 0 {
		t.Fatalf("strict=0 relative write code=%d", code)
	}
	if _, err := os.Stat(filepath.Join(root, "rel.txt")); err != nil {
		t.Fatalf("strict=0 relative write should still land in workspace: %v", err)
	}
}

func TestWorkspaceSymlinkEscapeRejected(t *testing.T) {
	root, outside := wsFixture(t, true)
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("当前环境不能创建符号链接（%v），跳过 symlink 逃逸用例", err)
	}
	target := filepath.Join(link, "via-link.txt")
	_, errOut, code := Dispatch(context.Background(), "write", []string{target, "bad"}, "")
	if code == 0 || !strings.Contains(errOut, "workspace: 路径超出工作区") {
		t.Fatalf("symlink escape should be rejected: code=%d err=%q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(outside, "via-link.txt")); err == nil {
		t.Fatalf("symlink escape wrote outside workspace")
	}
	// 悬空符号链接指向工作区外文件：写它也必须被拒绝。
	dangling := filepath.Join(root, "dangling.txt")
	if err := os.Symlink(filepath.Join(outside, "dangling-target.txt"), dangling); err == nil {
		_, errOut, code = Dispatch(context.Background(), "write", []string{dangling, "bad"}, "")
		if code == 0 || !strings.Contains(errOut, "workspace: 路径超出工作区") {
			t.Fatalf("dangling symlink escape should be rejected: code=%d err=%q", code, errOut)
		}
		if _, err := os.Stat(filepath.Join(outside, "dangling-target.txt")); err == nil {
			t.Fatalf("dangling symlink escape wrote outside workspace")
		}
	}
}

func TestWorkspaceReadDefaultOpenStrictReadBlocks(t *testing.T) {
	root, outside := wsFixture(t, true)
	os.WriteFile(filepath.Join(root, "in.txt"), []byte("inside"), 0o644)
	outFile := filepath.Join(outside, "out.txt")
	os.WriteFile(outFile, []byte("outside-secret"), 0o644)

	// 默认：读放开（旧行为）。
	out, errOut, code := Dispatch(context.Background(), "read", []string{outFile}, "")
	if code != 0 || !strings.Contains(out, "outside-secret") {
		t.Fatalf("default read outside should be allowed: code=%d err=%s", code, errOut)
	}
	// WORKSPACE_STRICT_READ=1：越界读被拦截，工作区内仍可读。
	SetWorkspaceReadStrict(true)
	_, errOut, code = Dispatch(context.Background(), "read", []string{outFile}, "")
	if code == 0 || !strings.Contains(errOut, "workspace: 路径超出工作区") {
		t.Fatalf("strict read should block outside read: code=%d err=%q", code, errOut)
	}
	out, errOut, code = Dispatch(context.Background(), "read", []string{"in.txt"}, "")
	if code != 0 || !strings.Contains(out, "inside") {
		t.Fatalf("strict read should allow inside read: code=%d err=%s", code, errOut)
	}
	_, errOut, code = Dispatch(context.Background(), "ls", []string{outside}, "")
	if code == 0 || !strings.Contains(errOut, "workspace: 路径超出工作区") {
		t.Fatalf("strict read ls outside should block: code=%d err=%q", code, errOut)
	}
	// grep 的越界路径同样被严格读拦截。
	_, errOut, code = Dispatch(context.Background(), "grep", []string{"secret", outside}, "")
	if code == 0 || !strings.Contains(errOut, "workspace: 路径超出工作区") {
		t.Fatalf("strict read grep outside should block: code=%d err=%q", code, errOut)
	}
}

func TestWorkspaceBashCwdIsWorkspace(t *testing.T) {
	root, _ := wsFixture(t, true)
	_, errOut, code := Dispatch(context.Background(), "bash", []string{"echo bashok > bash-rel.txt"}, "")
	if code != 0 {
		t.Fatalf("bash code=%d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(root, "bash-rel.txt")); err != nil {
		t.Fatalf("bash relative write should land in workspace root: %v", err)
	}
}

// bashLike 探测当前环境实际选中的 shell 是否 bash（Git Bash/Unix bash）。
// 用来把 /dev/null 这类 bash 专属语法只放在 bash 上断言，避免 PowerShell 回退误报。
func bashLike() bool {
	out, _, code := Dispatch(context.Background(), "bash", []string{"echo $BASH_VERSION"}, "")
	return code == 0 && strings.TrimSpace(out) != ""
}

func TestWorkspaceBashNormalCommandsNotBlocked(t *testing.T) {
	wsFixture(t, true)
	cases := []string{
		"echo hi; echo bye",
		"echo abc | echo def",
		"echo https://example.com/a/b",
	}
	if bashLike() {
		cases = append(cases, "echo hello > /dev/null")
	}
	for _, c := range cases {
		_, errOut, code := Dispatch(context.Background(), "bash", []string{c}, "")
		if code != 0 {
			t.Fatalf("normal command %q blocked: code=%d stderr=%s", c, code, errOut)
		}
	}
}

func TestWorkspaceBashEscapeBlocked(t *testing.T) {
	root, outside := wsFixture(t, true)
	cases := []string{
		"cd ..",
		"cat ../x",
		"ls ../../",
		"echo x > " + filepath.Join(outside, "b.txt"),
	}
	if runtime.GOOS == "windows" {
		cases = append(cases, `dir C:\Windows\System32`, `type \\server\share\a.txt`)
	} else {
		cases = append(cases, "cat /etc/hostname", "ls /")
	}
	for _, c := range cases {
		_, errOut, code := Dispatch(context.Background(), "bash", []string{c}, "")
		if code == 0 {
			t.Fatalf("escape command %q should be blocked", c)
		}
		if !strings.Contains(errOut, "workspace:") {
			t.Fatalf("escape command %q stderr missing workspace msg: %q", c, errOut)
		}
	}
	// /dev/null 属于安全设备，不误杀（仅 bash 口径）。
	if bashLike() {
		for _, c := range []string{"ls /dev/null > /dev/null", "pwd > /dev/null"} {
			if _, errOut, code := Dispatch(context.Background(), "bash", []string{c}, ""); code != 0 {
				t.Fatalf("safe command %q blocked: code=%d stderr=%s", c, code, errOut)
			}
		}
	}
	_ = root
}

func TestWorkspaceBashStrictZeroAllowsCdParent(t *testing.T) {
	wsFixture(t, false)
	_, errOut, code := Dispatch(context.Background(), "bash", []string{"cd ..; echo ok"}, "")
	if code != 0 {
		t.Fatalf("strict=0 should allow cd ..: code=%d stderr=%s", code, errOut)
	}
}

func TestWorkspaceBashDirOutsideFallsBackToRoot(t *testing.T) {
	root, outside := wsFixture(t, true)
	_, errOut, code := Dispatch(context.Background(), "bash", []string{"echo x > fallback-bash.txt"}, outside)
	if code != 0 {
		t.Fatalf("bash code=%d stderr=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(root, "fallback-bash.txt")); err != nil {
		t.Fatalf("bash outside dir should fall back to workspace cwd: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "fallback-bash.txt")); err == nil {
		t.Fatalf("bash wrote into outside dir")
	}
}
