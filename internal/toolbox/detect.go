package toolbox

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"007-super-agent/internal/sysenv"
)

// verifyItem 校验一个已找到的候选路径是否真的可用。
//   - 库/源码（Bins 为空）：要求部署目录非空；
//   - 有 VerifyArgs：实际执行版本命令并校验输出/版本匹配；
//   - 无 VerifyArgs：检查文件存在；.exe/.dll 要求 MZ 头（有效 PE）。
func (m *Manager) verifyItem(ctx context.Context, it Item, path, dest string) (bool, string) {
	if len(it.Bins) == 0 {
		if dest != "" && dirHasFiles(dest) {
			return true, "已部署（库 / 源码，无需执行）"
		}
		return false, "目录为空或不完整"
	}
	if strings.TrimSpace(path) == "" || !isFile(path) {
		return false, "未找到可执行文件"
	}
	if len(it.VerifyArgs) > 0 {
		cctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		cmd := exec.CommandContext(cctx, path, it.VerifyArgs...)
		cmd.Env = sysenv.PrepareRuntimeEnv(os.Environ(), nil, runtime.GOOS)
		out, err := cmd.CombinedOutput()
		text := strings.TrimSpace(string(out))
		if err != nil {
			return false, fmt.Sprintf("验活失败：%v（%s）", err, truncate(firstLine(text), 140))
		}
		if it.VersionMatch != "" && !strings.Contains(strings.ToLower(text), strings.ToLower(it.VersionMatch)) {
			return false, fmt.Sprintf("版本不匹配（期望含 %s）：%s", it.VersionMatch, truncate(firstLine(text), 140))
		}
		line := firstLine(text)
		if line == "" {
			line = "exit 0"
		}
		return true, "可调用：" + truncate(line, 120) + " · " + path
	}
	low := strings.ToLower(path)
	if strings.HasSuffix(low, ".exe") || strings.HasSuffix(low, ".dll") {
		if !peHeaderOK(path) {
			return false, "不是有效的 PE 文件"
		}
	}
	return true, "文件就绪：" + path
}

func peHeaderOK(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 2)
	if _, err := f.Read(buf); err != nil {
		return false
	}
	return buf[0] == 'M' && buf[1] == 'Z'
}

// detectSystem 按每项声明的检测规则查找系统里已安装的位置。
func (m *Manager) detectSystem(ctx context.Context, it Item) (string, bool) {
	switch it.SystemDetect {
	case "ghidra":
		if p := detectGhidra(); p != "" {
			return p, true
		}
	case "java_version":
		if p, ok := detectJavaMajor(ctx, it.VersionMatch); ok {
			return p, true
		}
	case "python3119":
		if p, ok := detectPythonVersion(ctx, it.VersionMatch); ok {
			return p, true
		}
	case "sevenzip":
		if p := detect7Zip(); p != "" {
			return p, true
		}
	case "vs":
		if p := detectVS(); p != "" {
			return p, true
		}
	case "winsdk":
		if p := detectWindowsKits("um"); p != "" {
			return p, true
		}
	case "wdk":
		if p := detectWindowsKits("km"); p != "" {
			return p, true
		}
	case "ce74":
		if p := detectCheatEngine("7.4", it); p != "" {
			return p, true
		}
	case "ce77":
		if p := detectCheatEngine("7.7", it); p != "" {
			return p, true
		}
	case "sysinternals_suite":
		if p := detectSysinternalsSuite(it); p != "" {
			return p, true
		}
	case "path_bins":
		if p := detectPathBins(it); p != "" {
			return p, true
		}
	case "managed_only", "":
		return "", false
	default:
		if p := detectPathBins(it); p != "" {
			return p, true
		}
	}
	return "", false
}

func pathDirs() []string {
	return sysenv.PathList(os.Environ(), runtime.GOOS)
}

func envDir(key, def string) string {
	v, _, ok := sysenv.Lookup(os.Environ(), key)
	v = strings.TrimSpace(v)
	if !ok || v == "" {
		return def
	}
	return v
}

func programFiles() string    { return envDir("ProgramFiles", `C:\Program Files`) }
func programFilesX86() string { return envDir("ProgramFiles(x86)", `C:\Program Files (x86)`) }

// searchPathForBins 在 PATH 目录里按 basename 通配匹配可执行文件。
func searchPathForBins(bins []string) string {
	dirs := pathDirs()
	for _, b := range bins {
		base := strings.ToLower(filepath.Base(strings.ReplaceAll(b, "\\", "/")))
		if base == "" {
			continue
		}
		for _, d := range dirs {
			entries, err := os.ReadDir(d)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				if ok, _ := filepath.Match(base, strings.ToLower(e.Name())); ok {
					return filepath.Join(d, e.Name())
				}
			}
		}
	}
	return ""
}

func detectPathBins(it Item) string {
	if p := searchPathForBins(it.Bins); p != "" {
		return p
	}
	// 少量常见安装目录补充（不扫全盘）。
	var dirs []string
	switch it.ID {
	case "re-cutter":
		dirs = []string{filepath.Join(programFiles(), "Cutter"), filepath.Join(programFilesX86(), "Cutter")}
	case "re-x64dbg":
		dirs = []string{`C:\x64dbg`, `C:\Tools\x64dbg`, filepath.Join(programFiles(), "x64dbg"), filepath.Join(programFilesX86(), "x64dbg")}
	case "sys-procexp64", "sys-procdump64", "sys-procmon64":
		dirs = sysinternalsCommonDirs()
	}
	for _, d := range dirs {
		if p := findPrimary(d, it.Bins); p != "" {
			return p
		}
	}
	return ""
}

// knownToolRoots 返回常见的 007 工具根目录（不依赖当前进程 PATH）：
// C:\tools、SUPER_AGENT_TOOLS_DIR、可执行文件附近的 tools 目录（含释放布局的兄弟 tools）。
func knownToolRoots() []string {
	var roots []string
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		for _, e := range roots {
			if strings.EqualFold(filepath.Clean(d), filepath.Clean(e)) {
				return
			}
		}
		roots = append(roots, filepath.Clean(d))
	}
	add(`C:\tools`)
	if v := strings.TrimSpace(os.Getenv("SUPER_AGENT_TOOLS_DIR")); v != "" {
		add(v)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		add(filepath.Join(dir, "tools"))
		add(filepath.Join(filepath.Dir(dir), "tools"))
		add(filepath.Join(filepath.Dir(filepath.Dir(dir)), "tools"))
	}
	return roots
}

func detectGhidra() string {
	// PATH 目录及其上 3 层父目录里找 ghidraRun.bat（X:\...\ghidra\ghidra_12.2_PUBLIC\support → 上一级）。
	for _, d := range pathDirs() {
		cur := filepath.Clean(d)
		for i := 0; i < 4; i++ {
			p := filepath.Join(cur, "ghidraRun.bat")
			if isFile(p) {
				return p
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	// 007 工具根目录：<tools>\ghidra\ghidraRun.bat 或 <tools>\ghidra\ghidra_*\ghidraRun.bat。
	for _, root := range knownToolRoots() {
		cands := []string{
			filepath.Join(root, "ghidra", "ghidraRun.bat"),
			filepath.Join(root, "Ghidra", "ghidraRun.bat"),
		}
		if m, _ := filepath.Glob(filepath.Join(root, "ghidra", "ghidra_*", "ghidraRun.bat")); len(m) > 0 {
			cands = append(cands, m...)
		}
		if m, _ := filepath.Glob(filepath.Join(root, "Ghidra", "ghidra_*", "ghidraRun.bat")); len(m) > 0 {
			cands = append(cands, m...)
		}
		sort.Strings(cands)
		for _, p := range cands {
			if isFile(p) {
				return p
			}
		}
	}
	roots := []string{programFiles(), programFilesX86()}
	for _, root := range roots {
		matches, _ := filepath.Glob(filepath.Join(root, "*[Gg]hidra*"))
		for _, dir := range matches {
			if p := findPrimary(dir, []string{"ghidraRun.bat"}); p != "" {
				return p
			}
		}
	}
	return ""
}

var javaMajorRe = regexp.MustCompile(`(?i)version "(\d+)`)

// detectJavaMajor 查找指定主版本的 Java（25 / 21）。
func detectJavaMajor(ctx context.Context, targetMajor string) (string, bool) {
	if targetMajor == "" {
		return "", false
	}
	var cands []string
	add := func(p string) {
		if p == "" || !isFile(p) {
			return
		}
		for _, c := range cands {
			if strings.EqualFold(c, p) {
				return
			}
		}
		cands = append(cands, p)
	}
	if p, err := exec.LookPath("java"); err == nil && p != "" {
		add(p)
	}
	// PATH 里的 java.exe / javac.exe
	for _, d := range pathDirs() {
		for _, n := range []string{"java.exe", "java"} {
			p := filepath.Join(d, n)
			if isFile(p) {
				add(p)
			}
		}
	}
	roots := []string{programFiles(), programFilesX86()}
	patterns := []string{
		"Java/jdk-%s*/bin/java.exe",
		"Java/jdk1.%s*/bin/java.exe",
		"Eclipse Adoptium/jdk-%s*/bin/java.exe",
		"Microsoft/jdk-%s*/bin/java.exe",
		"Zulu/zulu-%s*/bin/java.exe",
		"Amazon Corretto/jdk%s*/bin/java.exe",
	}
	for _, root := range roots {
		for _, pat := range patterns {
			matches, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(fmt.Sprintf(pat, targetMajor))))
			sort.Strings(matches)
			for _, m := range matches {
				add(m)
			}
		}
	}
	// 007 工具根目录下的 jdk（<tools>\jdk25\*\bin\java.exe 等）。
	for _, root := range knownToolRoots() {
		matches, _ := filepath.Glob(filepath.Join(root, "jdk*", "*", "bin", "java.exe"))
		sort.Strings(matches)
		for _, m := range matches {
			add(m)
		}
	}
	for _, p := range cands {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		cmd := exec.CommandContext(cctx, p, "-version")
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			continue
		}
		text := string(out)
		if mm := javaMajorRe.FindStringSubmatch(text); len(mm) == 2 && mm[1] == targetMajor {
			return p, true
		}
	}
	return "", false
}

// detectPythonVersion 查找指定版本（如 3.11.9）的 python。
func detectPythonVersion(ctx context.Context, version string) (string, bool) {
	var cands []string
	add := func(p string) {
		if p == "" || !isFile(p) {
			return
		}
		for _, c := range cands {
			if strings.EqualFold(c, p) {
				return
			}
		}
		cands = append(cands, p)
	}
	for _, n := range []string{"python.exe", "python3.exe", "python", "python3"} {
		if p, err := exec.LookPath(n); err == nil && p != "" {
			add(p)
		}
	}
	for _, d := range pathDirs() {
		for _, n := range []string{"python.exe", "python3.exe"} {
			p := filepath.Join(d, n)
			if isFile(p) {
				add(p)
			}
		}
	}
	for _, p := range cands {
		cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		cmd := exec.CommandContext(cctx, p, "--version")
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			continue
		}
		if strings.Contains(string(out), version) {
			return p, true
		}
	}
	return "", false
}

func detect7Zip() string {
	for _, n := range []string{"7z.exe", "7za.exe", "7z", "7za"} {
		if p, err := exec.LookPath(n); err == nil && p != "" {
			return p
		}
	}
	for _, p := range []string{
		filepath.Join(programFiles(), "7-Zip", "7z.exe"),
		filepath.Join(programFilesX86(), "7-Zip", "7z.exe"),
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	} {
		if isFile(p) {
			return p
		}
	}
	return ""
}

func detectVS() string {
	roots := []string{programFilesX86(), programFiles()}
	years := []string{"2022", "2019", "2017"}
	eds := []string{"BuildTools", "Community", "Professional", "Enterprise"}
	for _, root := range roots {
		for _, y := range years {
			for _, ed := range eds {
				for _, rel := range []string{
					filepath.Join("MSBuild", "Current", "Bin", "MSBuild.exe"),
					filepath.Join("Common7", "Tools", "VsDevCmd.bat"),
				} {
					p := filepath.Join(root, "Microsoft Visual Studio", y, ed, rel)
					if isFile(p) {
						return p
					}
				}
			}
		}
	}
	return ""
}

// detectWindowsKits 检测 Windows Kits 10 是否装了 SDK（um）或 WDK（km）。
func detectWindowsKits(want string) string {
	roots := []string{programFilesX86(), programFiles()}
	for _, root := range roots {
		include := filepath.Join(root, "Windows Kits", "10", "Include")
		entries, err := os.ReadDir(include)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if want == "um" {
				p := filepath.Join(include, e.Name(), "um", "windows.h")
				if isFile(p) {
					return p
				}
			} else {
				km := filepath.Join(include, e.Name(), "km")
				if isDir(km) {
					return km
				}
			}
		}
	}
	return ""
}

func detectCheatEngine(ver string, it Item) string {
	// 1) 卸载注册表：按 DisplayName 里的版本号定位安装目录（例如 CE77 默认装到
	//    "C:\Program Files\Cheat Engine" 而不是带版本号的目录）。
	for _, loc := range uninstallLocationsFor("cheat engine " + ver) {
		if p := findPrimary(loc, it.Bins); p != "" {
			return p
		}
	}
	dirs := []string{
		filepath.Join(programFiles(), "Cheat Engine "+ver),
		filepath.Join(programFilesX86(), "Cheat Engine "+ver),
		filepath.Join(programFiles(), "Cheat Engine "+ver+" portable"),
	}
	for _, d := range dirs {
		if p := findPrimary(d, it.Bins); p != "" {
			return p
		}
	}
	if p := searchPathForBins(it.Bins); p != "" {
		return p
	}
	return ""
}

func sysinternalsCommonDirs() []string {
	return []string{
		`C:\SysinternalsSuite`,
		`C:\Tools\SysinternalsSuite`,
		filepath.Join(programFiles(), "SysinternalsSuite"),
		filepath.Join(programFilesX86(), "SysinternalsSuite"),
	}
}

func detectSysinternalsSuite(it Item) string {
	for _, d := range sysinternalsCommonDirs() {
		if p := findPrimary(d, it.Bins); p != "" {
			return p
		}
	}
	return ""
}

// truncate / firstLine 小工具。
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}
