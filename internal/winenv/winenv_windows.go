//go:build windows

package winenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// IsUnixAbsolute 判断路径是否是 Linux 风格绝对路径（/usr/local/bin/x）。
func IsUnixAbsolute(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//")
}

// UnixPathAlias 把 Linux 绝对入口路径映射成 Windows 命令名：
//  1. 精确映射表（unixPathAliases）；
//  2. 常见 bin 目录前缀（/usr/local/bin、/root/.local/bin、/opt/007-venv/bin、
//     /usr/bin、/bin）取 basename（去扩展名）。
//
// 其余 Linux 路径（如 /root/super-agent-007/data/forge/staging/...）不映射，
// 由探针按「Windows 上不存在」报失败——不把 Linux 路径上的坏条目当正常。
func UnixPathAlias(p string) (string, bool) {
	p = strings.ReplaceAll(p, "\\", "/")
	if a, ok := unixPathAliases[p]; ok {
		return a, true
	}
	for _, prefix := range []string{"/usr/local/bin/", "/root/.local/bin/", "/opt/007-venv/bin/", "/usr/bin/", "/bin/"} {
		if strings.HasPrefix(p, prefix) {
			base := strings.TrimPrefix(p, prefix)
			if base == "" || strings.Contains(base, "/") {
				return "", false
			}
			if ext := filepath.Ext(base); ext != "" {
				base = strings.TrimSuffix(base, ext)
			}
			if base == "" {
				return "", false
			}
			return base, true
		}
	}
	return "", false
}

// ArgvRuntimeKind 判断 argv[0] 需要的运行时类型（大小写不敏感）：
// "bash" / "python" / "node" / "ps1"，无法判断返回 ""。
// 与 AdaptArgv 使用同一套目标解析规则（.sh/.py/.js 扩展名与 shebang）。
func ArgvRuntimeKind(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	first := argv[0]
	target := first
	if !filepath.IsAbs(first) && !IsUnixAbsolute(first) && strings.ContainsAny(first, `/\`) {
		target = ResolveRepoPath(first)
	}
	kind := kindByExt(target)
	if kind == "" {
		kind = kindByShebang(target)
	}
	if kind != "" {
		return kind
	}
	base := strings.ToLower(filepath.Base(first))
	switch {
	case base == "bash" || base == "bash.exe" || base == "sh" || base == "sh.exe":
		return "bash"
	case base == "python" || base == "python.exe" || base == "python3" || base == "python3.exe" || base == "py" || base == "py.exe":
		return "python"
	case base == "node" || base == "node.exe":
		return "node"
	case base == "pwsh" || base == "pwsh.exe" || base == "powershell" || base == "powershell.exe":
		return "ps1"
	}
	return ""
}

// AdaptArgv 把 argv 改写成 Windows 上实际可执行的命令：
//   - .sh        → Git Bash: <bash.exe> <script> ...
//   - .py        → python/python3 shim: <python> <script> ...
//   - .js/.cjs/.mjs → node: <node> <script> ...
//   - Linux 绝对路径 → 映射成 Windows 命令名（PATH 上找到就用绝对路径）
//
// 幂等：对已改写的 argv（argv[0] 是 bash.exe/python/node）再次调用原样返回。
func AdaptArgv(argv []string) []string {
	if len(argv) == 0 {
		return argv
	}
	first := argv[0]
	// 相对脚本路径（如 tools/lean-ctx、tools/scripts/totp.js）：服务进程 cwd
	// 不是仓库根，先按仓库根解析；cwd 下本来就有的相对路径保持原样。
	target := first
	if !filepath.IsAbs(first) && !IsUnixAbsolute(first) && strings.ContainsAny(first, `/\`) {
		target = ResolveRepoPath(first)
	}
	// 先按扩展名判（保持旧语义：.sh/.py/.js 即使文件暂时不在也分流），
	// 无扩展名（或未知扩展名）再嗅探 shebang（claude-seo / lean-ctx / dispatch-guard 等）。
	kind := kindByExt(target)
	if kind == "" {
		kind = kindByShebang(target)
	}
	switch kind {
	case "bash":
		if bash := GitBash(); bash != "" {
			out := make([]string, 0, len(argv)+1)
			out = append(out, bash, target)
			out = append(out, argv[1:]...)
			return out
		}
	case "python":
		if py := Python(); py != "" {
			out := make([]string, 0, len(argv)+1)
			out = append(out, py, target)
			out = append(out, argv[1:]...)
			return out
		}
	case "node":
		if node := Node(); node != "" {
			out := make([]string, 0, len(argv)+1)
			out = append(out, node, target)
			out = append(out, argv[1:]...)
			return out
		}
	case "ps1":
		if ps := PowerShell(); ps != "" {
			out := make([]string, 0, len(argv)+4)
			out = append(out, ps, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", target)
			out = append(out, argv[1:]...)
			return out
		}
	}
	if IsUnixAbsolute(first) {
		if alias, ok := UnixPathAlias(first); ok {
			if p, err := exec.LookPath(alias); err == nil && p != "" {
				out := append([]string(nil), argv...)
				out[0] = p
				return out
			}
		}
	}
	return argv
}

// ScriptKind 判断一个脚本入口该由哪个解释器执行（bash/python/node/ps1）。
// 先看扩展名（.sh→bash、.py→python、.js/.cjs/.mjs→node、.ps1→ps1），
// 没有扩展名时读文件头 shebang 判定（claude-seo、lean-ctx、dispatch-guard、
// chrome-nosandbox、impeccable 等仓库内无扩展名脚本）。原生可执行/非脚本返回 ""。
func ScriptKind(path string) string {
	if k := kindByExt(path); k != "" {
		return k
	}
	return kindByShebang(path)
}

// kindByExt 只看扩展名（不碰磁盘）。
func kindByExt(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sh", ".bash":
		return "bash"
	case ".py":
		return "python"
	case ".js", ".cjs", ".mjs":
		return "node"
	case ".ps1":
		return "ps1"
	}
	return ""
}

// kindByShebang 只对「无扩展名」的现存文件读 shebang：
//
//	#!/bin/sh、#!/usr/bin/env bash  → bash
//	#!/usr/bin/env python3          → python
//	#!/usr/bin/env node             → node
//
// 带扩展名的文件不嗅探（.txt/.json 之类不能被当成脚本执行）。
func kindByShebang(path string) string {
	if path == "" || filepath.Ext(path) != "" || !isFile(path) {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 128)
	n, _ := f.Read(buf)
	line := string(buf[:n])
	if !strings.HasPrefix(line, "#!") {
		return ""
	}
	line = strings.TrimSpace(strings.SplitN(line[2:], "\n", 2)[0])
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	name := strings.ToLower(filepath.Base(fields[len(fields)-1]))
	// `#!/usr/bin/env -S python3 -u` 之类：-S 后的第一个非 flag 词才是解释器名
	for _, f := range fields {
		if strings.HasPrefix(f, "-") {
			continue
		}
		name = strings.ToLower(filepath.Base(f))
	}
	switch {
	case strings.HasPrefix(name, "python"):
		return "python"
	case name == "node", name == "nodejs":
		return "node"
	case name == "sh", name == "bash", name == "dash", name == "zsh":
		return "bash"
	}
	return ""
}

// RepoRoot 解析 007 仓库根目录（含 tools/scripts 与 install 的目录）。
// 解析顺序（全部为配置/推导，不写死盘符）：
//  1. 环境变量 SUPER_AGENT_REPO_ROOT（显式配置；安装脚本会写入 Machine 级变量）；
//  2. 从可执行文件所在目录向上逐级（≤6 级）查找，并对 ≥1 级的每级做一次
//     直接子目录扫描（覆盖 <root>\sa007\bin 与 <root>\<repo> 并列的部署布局）；
//  3. 从当前工作目录向上逐级查找（开发/测试时 cwd 在仓库内）。
//
// 找不到返回空串（调用方保持原行为：相对路径按 cwd 解析）。
func RepoRoot() string {
	env := strings.TrimSpace(os.Getenv("SUPER_AGENT_REPO_ROOT"))
	exe, _ := os.Executable()
	wd, _ := os.Getwd()
	repoRootMu.Lock()
	defer repoRootMu.Unlock()
	if repoRootValid && repoRootEnv == env && repoRootExe == exe && repoRootWd == wd {
		return repoRootCache
	}
	root := computeRepoRoot(env, exe, wd)
	repoRootCache, repoRootEnv, repoRootExe, repoRootWd, repoRootValid = root, env, exe, wd, true
	return root
}

var (
	repoRootMu    sync.Mutex
	repoRootCache string
	repoRootEnv   string
	repoRootExe   string
	repoRootWd    string
	repoRootValid bool
)

func computeRepoRoot(env, exe, wd string) string {
	if env != "" {
		if abs, err := filepath.Abs(env); err == nil && isRepoDir(abs) {
			return abs
		}
	}
	if exe != "" {
		if abs, err := filepath.Abs(exe); err == nil {
			if r := findRepoNear(filepath.Dir(abs)); r != "" {
				return r
			}
		}
	}
	if wd != "" {
		if r := findRepoUp(wd); r != "" {
			return r
		}
	}
	return ""
}

// isRepoDir 判断 dir 是不是 007 仓库根：同时有 tools/scripts 与 install。
func isRepoDir(dir string) bool {
	if dir == "" {
		return false
	}
	if st, err := os.Stat(filepath.Join(dir, "tools", "scripts")); err != nil || !st.IsDir() {
		return false
	}
	if st, err := os.Stat(filepath.Join(dir, "install")); err != nil || !st.IsDir() {
		return false
	}
	return true
}

// findRepoUp 从 dir 向上最多 6 级找仓库根。
func findRepoUp(dir string) string {
	cur := filepath.Clean(dir)
	for i := 0; i < 6; i++ {
		if isRepoDir(cur) {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
	return ""
}

// findRepoNear 从 dir 向上最多 6 级：每级先看自身，从第 2 级起再看直接子目录
// （例如 exe 在 <root>\sa007\bin，仓库在同级的 <root>\win-007）。
func findRepoNear(dir string) string {
	cur := filepath.Clean(dir)
	for i := 0; i < 6; i++ {
		if isRepoDir(cur) {
			return cur
		}
		if i >= 1 {
			if ents, err := os.ReadDir(cur); err == nil {
				for _, e := range ents {
					if !e.IsDir() {
						continue
					}
					cand := filepath.Join(cur, e.Name())
					if isRepoDir(cand) {
						return cand
					}
				}
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
	return ""
}

// ResolveRepoPath 把「仓库内相对路径」解析成实际存在的路径：
//   - 空串 / 绝对路径 / Linux 绝对路径 / cwd 下已存在 → 原样返回；
//   - 否则拼 RepoRoot()，存在则返回该绝对路径；解析不到原样返回。
func ResolveRepoPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || filepath.IsAbs(p) || IsUnixAbsolute(p) {
		return p
	}
	if _, err := os.Stat(p); err == nil {
		return p
	}
	root := RepoRoot()
	if root == "" {
		return p
	}
	cand := filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(p, `\`, "/")))
	if _, err := os.Stat(cand); err == nil {
		return cand
	}
	return p
}

// GitBash 定位 Git for Windows / PortableGit 的 bash.exe：
//  1. SUPER_AGENT_BASH 显式指定；
//  2. PATH 上的 git.exe 推导（<root>\cmd\git.exe / mingw64\bin\git.exe / usr\bin\git.exe）；
//  3. 常见安装位置（%ProgramFiles%\Git\bin\bash.exe、C:\tools\PortableGit\bin\bash.exe）；
//  4. PATH 上的 bash.exe（排除 System32 下的 WSL stub）。
func GitBash() string {
	if p := strings.TrimSpace(os.Getenv("SUPER_AGENT_BASH")); p != "" && isFile(p) {
		return p
	}
	if gitPath, err := exec.LookPath("git"); err == nil && gitPath != "" {
		if abs, aerr := filepath.Abs(gitPath); aerr == nil {
			gitPath = abs
		}
		gitDir := filepath.Dir(gitPath)
		root := filepath.Dir(gitDir)
		cands := []string{
			filepath.Join(root, "bin", "bash.exe"),
			filepath.Join(gitDir, "..", "..", "bin", "bash.exe"),
			filepath.Join(gitDir, "..", "..", "..", "bin", "bash.exe"),
		}
		if p := firstFile(cands...); p != "" {
			return p
		}
	}
	var common []string
	if pf := os.Getenv("ProgramFiles"); pf != "" {
		common = append(common, filepath.Join(pf, "Git", "bin", "bash.exe"))
	}
	if pf86 := os.Getenv("ProgramFiles(x86)"); pf86 != "" {
		common = append(common, filepath.Join(pf86, "Git", "bin", "bash.exe"))
	}
	common = append(common, `C:\tools\PortableGit\bin\bash.exe`, `C:\tools\Git\bin\bash.exe`, `C:\Program Files\Git\bin\bash.exe`)
	if p := firstFile(common...); p != "" {
		return p
	}
	if p, err := exec.LookPath("bash"); err == nil && p != "" {
		if abs, aerr := filepath.Abs(p); aerr == nil {
			p = abs
		}
		sysRoot := os.Getenv("SystemRoot")
		if sysRoot == "" {
			sysRoot = `C:\Windows`
		}
		sys32 := strings.ToLower(filepath.Clean(filepath.Join(sysRoot, "System32")))
		if strings.ToLower(filepath.Dir(p)) != sys32 {
			return p
		}
	}
	return ""
}

// Python 定位可用的 Python 解释器：依次试 python3 / python / py，跳过
// Microsoft Store 的 WindowsApps 占位 stub（执行会失败）。
func Python() string {
	for _, name := range []string{"python3", "python", "py"} {
		p, err := exec.LookPath(name)
		if err != nil || p == "" {
			continue
		}
		if isStoreStub(p) {
			continue
		}
		return p
	}
	return ""
}

// Node 定位 node.exe/node.cmd。
func Node() string {
	p, err := exec.LookPath("node")
	if err != nil {
		return ""
	}
	return p
}

// PowerShell 定位 PowerShell：优先 pwsh.exe（PowerShell 7+），再 powershell.exe（5.1）。
func PowerShell() string {
	for _, name := range []string{"pwsh.exe", "pwsh", "powershell.exe", "powershell"} {
		if p, err := exec.LookPath(name); err == nil && p != "" {
			return p
		}
	}
	return ""
}

func isStoreStub(p string) bool {
	return strings.Contains(strings.ToLower(filepath.Clean(p)), `\windowsapps\`)
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func firstFile(cands ...string) string {
	for _, c := range cands {
		c = filepath.Clean(c)
		if isFile(c) {
			return c
		}
	}
	return ""
}
