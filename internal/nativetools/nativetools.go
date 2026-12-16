// Package nativetools implements 007's built-in (native) tools as Go
// functions running inside 007's own process — the same 7 tools Pi ships
// as native tools (read/bash/edit/write/grep/find/ls; powershell is
// Windows-only and skipped on Linux).
//
// Calling convention matches the old Python scripts in tools/ so the
// agent prompt and L3 docs do not change:
//
//	read  [path]
//	bash  [whole shell command as ONE argument]
//	write [path, content]
//	edit  [path, old, new]  (first occurrence only)
//	find  [dir, glob pattern] 或 Unix 风格 [dir] -name pattern [-type f|d] [-maxdepth N]
//	ls    [dir]
//	grep  [pattern, path...]  (path defaults to ".")
package nativetools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Dispatch runs a native tool by name. args are the tool inputs, dir is
// the task working directory (relative paths resolve against it).
// Returns stdout, stderr and exit code (0 = success).
func Dispatch(ctx context.Context, name string, args []string, dir string) (string, string, int) {
	switch name {
	case "read":
		return toolRead(args, dir)
	case "bash":
		return toolBash(ctx, args, dir)
	case "write":
		return toolWrite(args, dir)
	case "edit":
		return toolEdit(args, dir)
	case "find":
		return toolFind(args, dir)
	case "ls":
		return toolLs(args, dir)
	case "grep":
		return toolGrep(args, dir)
	default:
		return "", fmt.Sprintf("nativetools: 未知原生工具 %q", name), 2
	}
}

// resolve joins dir with path when path is relative.
func resolve(dir, path string) string {
	if filepath.IsAbs(path) || dir == "" {
		return path
	}
	return filepath.Join(dir, path)
}

// ---------- read (same compression as lean-ctx) ----------

const (
	smallFileBytes = 8 * 1024 // <=8KB 全文
	headLines      = 40
	tailLines      = 20
)

func estimateTokens(text string) int {
	cjk := 0
	for _, ch := range text {
		if (ch >= '\u4e00' && ch <= '\u9fff') || (ch >= '\u3400' && ch <= '\u4dbf') {
			cjk++
		}
	}
	return int(float64(cjk)*0.6 + float64(len(text)-cjk)*0.25)
}

func isText(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, _ := f.Read(buf)
	return !strings.Contains(string(buf[:n]), "\x00")
}

var structPats = []*regexp.Regexp{
	regexp.MustCompile(`^\s*(func|def|class|fn|func\s+\w+)\b.*`),
	regexp.MustCompile(`^\s*(export\s+)?(function|const|let|var)\s+\w+`),
	regexp.MustCompile(`^#{1,6}\s+.*`),
	regexp.MustCompile(`^\s*//\s*[A-Z\x{4e00}-\x{9fff}].{0,60}$`),
}

func structureLines(lines []string) []string {
	out := []string{}
	for i, ln := range lines {
		s := strings.TrimRight(ln, "\n")
		if len(s) > 120 {
			continue
		}
		for _, p := range structPats {
			if p.MatchString(s) {
				out = append(out, fmt.Sprintf("  L%d: %s", i+1, strings.TrimSpace(s)))
				break
			}
		}
		if len(out) >= 60 {
			break
		}
	}
	return out
}

func toolRead(args []string, dir string) (string, string, int) {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return "", "read: 缺路径参数", 2
	}
	path := resolve(dir, args[0])
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Sprintf("read: 文件不存在: %s", args[0]), 1
	}
	if info.IsDir() {
		return "", fmt.Sprintf("read: 不是文件: %s", args[0]), 1
	}
	if !isText(path) {
		return "", fmt.Sprintf("read: 二进制文件不读: %s", args[0]), 1
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Sprintf("read: 读失败: %v", err), 1
	}
	text := string(data)
	lines := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s  (%d 字节，%d 行）\n", args[0], info.Size(), len(lines))
	if info.Size() <= smallFileBytes {
		b.WriteString(text)
		if !strings.HasSuffix(text, "\n") {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "\n[原生 read: %d 字节全文，约 %d tok]\n", info.Size(), estimateTokens(text))
		return b.String(), "", 0
	}
	head := lines
	if len(head) > headLines {
		head = head[:headLines]
	}
	var tail []string
	if len(lines) > tailLines {
		tail = lines[len(lines)-tailLines:]
	}
	omitted := len(lines) - len(head) - len(tail)
	fmt.Fprintf(&b, "--- 头 %d 行 ---\n", len(head))
	b.WriteString(strings.Join(head, "\n") + "\n")
	if st := structureLines(lines); len(st) > 0 {
		b.WriteString("--- 结构（函数/类/标题）---\n")
		b.WriteString(strings.Join(st, "\n") + "\n")
	}
	fmt.Fprintf(&b, "--- … 中间省略 %d 行 … ---\n", omitted)
	if len(tail) > 0 {
		fmt.Fprintf(&b, "--- 尾 %d 行 ---\n", len(tail))
		b.WriteString(strings.Join(tail, "\n") + "\n")
	}
	shown := strings.Join(append(append([]string{}, head...), tail...), "\n")
	fmt.Fprintf(&b, "\n[原生 read: %d 字节 → 约 %d tok（全文约 %d tok，省约 %d%%）]\n",
		info.Size(), estimateTokens(shown), estimateTokens(text),
		100*(1-estimateTokens(shown)/maxInt(estimateTokens(text), 1)))
	return b.String(), "", 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// ---------- bash ----------

func toolBash(ctx context.Context, args []string, dir string) (string, string, int) {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return "", "bash: 缺命令参数（整条 shell 命令放一个参数里）", 2
	}
	cmdStr := strings.Join(args, " ")
	// 600s cap, same as the old bash-tool.py; ctx timeout still applies.
	cctx, cancel := context.WithTimeout(ctx, 600*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "bash", "-c", cmdStr)
	if dir != "" {
		cmd.Dir = dir
	}
	// 2026-12-07 修（P1）：这三行是 executor.runCmd 早有、toolBash 漏了的。
	// ① Setpgid：子进程自成一组，超时能按组杀，不留 PPID=1 的孤儿
	//    （实测抓到 3 个孤儿 bash，最久 6.7 天；executor 包 import 了本包，
	//    不能反向复用它的 killProcessGroup，这里照抄同一口径）。
	// ② WaitDelay：bash 退出后若有后台子进程（setsid nohup ... &）还持有
	//    stdout/stderr 管道，Wait 会一直等管道 EOF——实测一条 native:bash
	//    跑了 13217 秒（cap 是 600 秒）。5 秒后强制返回。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 5 * time.Second
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	// ③ CommandContext 超时只杀 bash 本体，孙进程要按进程组补刀。
	if cctx.Err() == context.DeadlineExceeded {
		if cmd.Process != nil {
			killNativeGroup(cmd.Process.Pid)
		}
		msg := strings.TrimSpace(stderr.String())
		note := "bash: 超时 600s，已杀整个进程组（含 setsid 子进程）"
		if msg != "" {
			note += "\n" + msg
		}
		return stdout.String(), note, -1
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		// bash 本体已退出，只是有后台子进程还持着 stdout/stderr 管道、
		// WaitDelay 到点了。这不是失败：命令跑完了，输出也在。按本体退出码
		// 算，后台进程按设计保留（模型常需要它起个服务再 curl）。executor.runCmd
		// 对 WaitDelay 也是同一口径：直接返回、不杀组。
		code := 0
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		return stdout.String(), stderr.String(), code
	}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return stdout.String(), stderr.String(), exitErr.ExitCode()
		}
		return stdout.String(), fmt.Sprintf("bash: 启动失败: %v", err), 1
	}
	return stdout.String(), stderr.String(), 0
}

// killNativeGroup 杀整个进程组（负 pgid）：先 SIGTERM 给一次体面退出，
// 2 秒后 SIGKILL。与 executor.killProcessGroup 同一口径（那边因 import
// 方向不能直接复用）。pgid 已退出时 kill 返回 ESRCH，正常。
func killNativeGroup(pgid int) {
	if pgid <= 0 {
		return
	}
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	time.Sleep(2 * time.Second)
	if err := syscall.Kill(-pgid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
		fmt.Printf("nativetools: 杀进程组 %d 失败: %v\n", pgid, err)
	}
}

// ---------- write ----------

func toolWrite(args []string, dir string) (string, string, int) {
	if len(args) < 2 {
		return "", "write: 需要 [路径, 内容] 两个参数", 2
	}
	path := resolve(dir, args[0])
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Sprintf("write: 建目录失败: %v", err), 1
	}
	if err := os.WriteFile(path, []byte(args[1]), 0o644); err != nil {
		return "", fmt.Sprintf("write: 写失败: %v", err), 1
	}
	return fmt.Sprintf("已写 %s（%d 字节）", args[0], len(args[1])), "", 0
}

// ---------- edit ----------

func toolEdit(args []string, dir string) (string, string, int) {
	if len(args) < 3 {
		return "", "edit: 需要 [路径, 旧内容, 新内容] 三个参数", 2
	}
	path := resolve(dir, args[0])
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Sprintf("edit: 读失败: %v", err), 1
	}
	text := string(data)
	if !strings.Contains(text, args[1]) {
		return "", fmt.Sprintf("edit: 没找到要换的内容: %q", args[1]), 1
	}
	text = strings.Replace(text, args[1], args[2], 1)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return "", fmt.Sprintf("edit: 写失败: %v", err), 1
	}
	return fmt.Sprintf("已改 %s（只换第一处）", args[0]), "", 0
}

// ---------- find ----------
// 两种写法都认：
//  1. 老口径 [目录, 通配模式]
//  2. Unix 风格 [目录] -name 通配模式 [-type f|d] [-maxdepth N]（--help 看用法）
func toolFind(args []string, dir string) (string, string, int) {
	const usage = "find 用法：[目录, 通配模式] 或 [目录] -name 通配模式 [-type f|d] [-maxdepth N]"
	for _, a := range args {
		if a == "--help" || a == "-h" {
			return usage + "\n", "", 0
		}
	}
	root := "."
	pat := "*"
	typeFilter := ""
	maxDepth := -1
	if len(args) == 2 && !strings.HasPrefix(args[0], "-") && !strings.HasPrefix(args[1], "-") {
		// 老口径
		root = args[0]
		pat = args[1]
	} else {
		// Unix 风格：第一个不以 - 开头的参数是目录，其余是 flags
		i := 0
		if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			root = args[0]
			i = 1
		}
		for ; i < len(args); i++ {
			switch args[i] {
			case "-name":
				if i+1 >= len(args) {
					return "", "find: -name 后面要跟通配模式", 2
				}
				pat = args[i+1]
				i++
			case "-type":
				if i+1 >= len(args) || (args[i+1] != "f" && args[i+1] != "d") {
					return "", "find: -type 后面要是 f（文件）或 d（目录）", 2
				}
				typeFilter = args[i+1]
				i++
			case "-maxdepth":
				if i+1 >= len(args) {
					return "", "find: -maxdepth 后面要跟数字", 2
				}
				n, err := strconv.Atoi(args[i+1])
				if err != nil || n < 0 {
					return "", "find: -maxdepth 后面要跟数字", 2
				}
				maxDepth = n
				i++
			default:
				return "", "find: 不认的参数 " + args[i] + "。" + usage, 2
			}
		}
	}
	rootFull := resolve(dir, root)
	found := []string{}
	err := filepath.WalkDir(rootFull, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, rerr := filepath.Rel(rootFull, path)
		if rerr != nil {
			rel = path
		}
		depth := 0
		if rel != "." {
			depth = 1 + strings.Count(rel, string(os.PathSeparator))
		}
		if maxDepth >= 0 && depth > maxDepth {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			if typeFilter == "d" && rel != "." {
				if matched, _ := filepath.Match(pat, d.Name()); matched {
					found = append(found, rel)
				}
			}
			return nil
		}
		if typeFilter == "d" {
			return nil
		}
		matched, _ := filepath.Match(pat, d.Name())
		if matched {
			found = append(found, rel)
		}
		return nil
	})
	if err != nil {
		return "", fmt.Sprintf("find: 遍历失败: %v", err), 1
	}
	if len(found) > 200 {
		found = found[:200]
	}
	return strings.Join(found, "\n") + "\n", "", 0
}

// ---------- ls ----------

func toolLs(args []string, dir string) (string, string, int) {
	target := "."
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		target = args[0]
	}
	full := resolve(dir, target)
	entries, err := os.ReadDir(full)
	if err != nil {
		return "", fmt.Sprintf("ls: 读目录失败: %v", err), 1
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	var b strings.Builder
	for _, e := range entries {
		info, _ := e.Info()
		kind := "文件"
		size := int64(0)
		if info != nil {
			size = info.Size()
			if info.IsDir() {
				kind = "目录"
			}
		}
		fmt.Fprintf(&b, "%s\t%s\t%d 字节\n", kind, e.Name(), size)
	}
	return b.String(), "", 0
}

// ---------- grep ----------

const maxGrepMatches = 50

func toolGrep(args []string, dir string) (string, string, int) {
	if len(args) < 1 || strings.TrimSpace(args[0]) == "" {
		return "", "grep: 缺匹配模式", 2
	}
	pat := args[0]
	re, err := regexp.Compile(pat)
	if err != nil {
		// 不是合法正则就当普通子串找
		re = regexp.MustCompile(regexp.QuoteMeta(pat))
	}
	paths := []string{"."}
	if len(args) > 1 {
		paths = args[1:]
	}
	matches := []string{}
	for _, p := range paths {
		full := resolve(dir, p)
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		if info.IsDir() {
			_ = filepath.WalkDir(full, func(path string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					if d != nil && d.IsDir() && d.Name() == ".git" {
						return filepath.SkipDir
					}
					return nil
				}
				if !isText(path) {
					return nil
				}
				matches = append(matches, grepFile(path, full, re)...)
				return nil
			})
		} else {
			matches = append(matches, grepFile(full, filepath.Dir(full), re)...)
		}
		if len(matches) >= maxGrepMatches {
			break
		}
	}
	if len(matches) > maxGrepMatches {
		matches = matches[:maxGrepMatches]
	}
	var b strings.Builder
	for _, m := range matches {
		b.WriteString(m + "\n")
	}
	fmt.Fprintf(&b, "[原生 grep: %d 处匹配]\n", len(matches))
	return b.String(), "", 0
}

func grepFile(path, root string, re *regexp.Regexp) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	rel := path
	if r, err := filepath.Rel(root, path); err == nil {
		rel = r
	}
	out := []string{}
	for i, line := range strings.Split(string(data), "\n") {
		if re.MatchString(line) {
			out = append(out, fmt.Sprintf("%s:%d:%s", rel, i+1, line))
		}
	}
	return out
}
