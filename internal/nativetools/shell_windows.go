//go:build windows

package nativetools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// shellKind 区分不同 shell 的参数形式。
type shellKind int

const (
	shellBash shellKind = iota
	shellPowerShell
	shellCmd
)

// shellSpec 是选中的 shell 及其参数风格。
type shellSpec struct {
	path string
	kind shellKind
}

// resolveShell 按优先级选 Windows 上实际可用的 shell：
//  1. SUPER_AGENT_SHELL 环境变量显式指定；
//  2. 由 PATH 上的 git.exe 推导 PortableGit / Git for Windows 的 bin\bash.exe；
//  3. PATH 上的 bash.exe（排除 System32 下的 WSL stub）；
//  4. pwsh.exe → powershell.exe；
//  5. 都没有：返回 bash（必然启动失败，让上层走统一的「启动失败」文案）。
func resolveShell() shellSpec {
	if s := strings.TrimSpace(os.Getenv("SUPER_AGENT_SHELL")); s != "" {
		return specForPath(s)
	}
	if p := bashFromGit(); p != "" {
		return shellSpec{path: p, kind: shellBash}
	}
	if p := bashOnPath(); p != "" {
		return shellSpec{path: p, kind: shellBash}
	}
	for _, name := range []string{"pwsh.exe", "powershell.exe"} {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return shellSpec{path: p, kind: shellPowerShell}
		}
	}
	return shellSpec{path: "bash", kind: shellBash}
}

// specForPath 按可执行文件名猜参数风格（用于 SUPER_AGENT_SHELL 覆盖）。
func specForPath(p string) shellSpec {
	base := strings.ToLower(filepath.Base(p))
	switch {
	case strings.Contains(base, "powershell") || strings.HasPrefix(base, "pwsh"):
		return shellSpec{path: p, kind: shellPowerShell}
	case base == "cmd.exe" || base == "cmd":
		return shellSpec{path: p, kind: shellCmd}
	default:
		return shellSpec{path: p, kind: shellBash}
	}
}

// bashFromGit 由 PATH 上的 git 推导 Git for Windows / PortableGit 的 bash.exe：
//   - <root>\cmd\git.exe            → <root>\bin\bash.exe（PortableGit 布局）
//   - <root>\mingw64\bin\git.exe    → <root>\bin\bash.exe（..\..\bin\bash.exe）
//   - <root>\usr\bin\git.exe        → <root>\bin\bash.exe
//
// 另保留 C:\Program Files\Git\bin\bash.exe 等常见安装位置的兜底。
func bashFromGit() string {
	gitPath, err := exec.LookPath("git")
	if err != nil || gitPath == "" {
		return ""
	}
	if abs, aerr := filepath.Abs(gitPath); aerr == nil {
		gitPath = abs
	}
	gitDir := filepath.Dir(gitPath)
	root := filepath.Dir(gitDir)
	var cands []string
	cands = append(cands,
		// cmd\git.exe / bin\git.exe → <root>\bin\bash.exe
		filepath.Join(root, "bin", "bash.exe"),
		// mingw64\bin\git.exe → <root>\bin\bash.exe（相对 bin 目录 ..\..\bin）
		filepath.Join(gitDir, "..", "..", "bin", "bash.exe"),
		// usr\bin\git.exe → <root>\bin\bash.exe
		filepath.Join(gitDir, "..", "..", "..", "bin", "bash.exe"),
	)
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		cands = append(cands, filepath.Join(pf, "Git", "bin", "bash.exe"))
	}
	if pf86 := os.Getenv("ProgramFiles(x86)"); pf86 != "" {
		cands = append(cands, filepath.Join(pf86, "Git", "bin", "bash.exe"))
	}
	seen := map[string]bool{}
	for _, c := range cands {
		c = filepath.Clean(c)
		key := strings.ToLower(c)
		if seen[key] {
			continue
		}
		seen[key] = true
		if isRegularFile(c) {
			return c
		}
	}
	return ""
}

// bashOnPath 找 PATH 上的 bash.exe，排除 C:\Windows\System32\bash.exe（WSL stub，
// 它的 -c 语义是 Linux 命令，不能当 Git Bash 用）。
func bashOnPath() string {
	p, err := exec.LookPath("bash")
	if err != nil || p == "" {
		return ""
	}
	if abs, aerr := filepath.Abs(p); aerr == nil {
		p = abs
	}
	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	sys32 := strings.ToLower(filepath.Clean(filepath.Join(sysRoot, "System32")))
	if strings.ToLower(filepath.Dir(p)) == sys32 {
		return ""
	}
	return p
}

func isRegularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// shellCommand 按选中的 shell 构造命令：
//   - bash：<shell> -c <script>
//   - PowerShell：先设 UTF-8 控制台输出编码，再用 & { <script> } 执行并把
//     $LASTEXITCODE 透传成进程退出码（脚本里的 exit N 也会直接生效）。
//   - cmd：cmd /C <script>
func shellCommand(ctx context.Context, script string) *exec.Cmd {
	sh := resolveShell()
	switch sh.kind {
	case shellPowerShell:
		wrapped := "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; & { " + script + " }; exit $LASTEXITCODE"
		return exec.CommandContext(ctx, sh.path, "-NoProfile", "-NonInteractive", "-Command", wrapped)
	case shellCmd:
		return exec.CommandContext(ctx, sh.path, "/C", script)
	default:
		return exec.CommandContext(ctx, sh.path, "-c", script)
	}
}
