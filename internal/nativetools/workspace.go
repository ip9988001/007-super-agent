// workspace.go 实现 007 的阶段 10「工作区」机制：把原生工具的默认目录收敛到
// WORKSPACE_DIR，并在严格模式（WORKSPACE_STRICT=1，默认开启）下把写/改操作
// 限制在工作区与 WORKSPACE_ALLOW 白名单 + 数据目录 data\workspace、
// data\artifacts 内。
//
// 边界（如实说明）：这是应用层的 best-effort 路径围栏，不是 OS 级沙箱。
//   - 写/改：对目标路径做 EvalSymlinks / 逐级符号链接解析后比较前缀，能拦住
//     `..` 逃逸、绝对路径越界、符号链接逃逸（含悬空符号链接）。
//   - 读：默认放开（旧行为），把 WORKSPACE_STRICT_READ=1 打开后同样按真实路径
//     比较前缀拦截；不打开时检测逻辑仍会计算真实路径但直接放行。
//   - bash：cmd.Dir 固定在工作区，并对命令串做 best-effort 词法检查——明显
//     越界的盘符绝对路径 / UNC / MSYS 绝对路径 / `..` 上跳 / `~` 会拒绝；
//     变量展开（$env:TEMP 等）、脚本内部计算出来的路径、子进程自己 chdir 都
//     检查不到。需要完全放开时设 WORKSPACE_STRICT=0。
package nativetools

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

var (
	wsMu         sync.RWMutex
	wsRootRaw    string   // 工作区原始绝对路径；"" = 未启用工作区（旧行为）
	wsRootReal   string   // 解析符号链接后的真实路径
	wsStrict     bool     // WORKSPACE_STRICT
	wsStrictRead bool     // WORKSPACE_STRICT_READ（可选更严模式）
	wsAllowRaw   []string // WORKSPACE_ALLOW 额外白名单（原样，检查时再解析）
	wsDataDir    string   // 数据目录；其下 workspace/artifacts 自动放行
)

// SetWorkspace 设置进程级工作区配置（由主程序在启动时调用一次；测试可注入）。
// root 为空字符串时关闭工作区机制，恢复旧行为（相对路径按 dir/进程 cwd 解析，
// 不做围栏）。strict=true 时写/改与 bash 命令受工作区围栏限制；allow 是额外
// 允许的目录（如用户其它项目目录）。多次调用会整体替换上一次配置。
func SetWorkspace(root string, strict bool, allow []string) {
	root = strings.TrimSpace(root)
	var raw, real string
	if root != "" {
		if abs, err := filepath.Abs(root); err == nil {
			root = abs
		} else {
			root = filepath.Clean(root)
		}
		raw = root
		real = resolveRealPath(root)
	}
	cp := make([]string, len(allow))
	copy(cp, allow)

	wsMu.Lock()
	wsRootRaw, wsRootReal = raw, real
	wsStrict = strict
	wsAllowRaw = cp
	wsMu.Unlock()
}

// SetWorkspaceReadStrict 设置「读也受围栏」的更严模式（WORKSPACE_STRICT_READ）。
// 默认 false：read/ls/find/grep 读工作区外路径按旧行为放行。
func SetWorkspaceReadStrict(v bool) {
	wsMu.Lock()
	wsStrictRead = v
	wsMu.Unlock()
}

// SetWorkspaceDataDir 设置数据目录；工作区启用时其下 workspace 与 artifacts
// 两个子目录自动进入允许写入的根列表（模型交付物要能落盘）。
func SetWorkspaceDataDir(dataDir string) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir != "" {
		if abs, err := filepath.Abs(dataDir); err == nil {
			dataDir = abs
		}
	}
	wsMu.Lock()
	wsDataDir = dataDir
	wsMu.Unlock()
}

// WorkspaceRoot 返回当前工作区根（"" 表示未启用）。供测试与日志使用。
func WorkspaceRoot() string {
	wsMu.RLock()
	defer wsMu.RUnlock()
	return wsRootRaw
}

// allowedRootsLocked 返回当前允许根的真实路径列表。调用方须持有读锁。
func allowedRootsLocked() []string {
	if wsRootRaw == "" {
		return nil
	}
	roots := []string{wsRootReal}
	add := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		real := resolveRealPath(p)
		for _, r := range roots {
			if samePath(r, real) {
				return
			}
		}
		roots = append(roots, real)
	}
	for _, a := range wsAllowRaw {
		add(a)
	}
	if wsDataDir != "" {
		add(filepath.Join(wsDataDir, "workspace"))
		add(filepath.Join(wsDataDir, "artifacts"))
	}
	return roots
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// within 判断 target 是否在 root 之内（含 root 本身）。两者都应是真实路径。
func within(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	r, t := root, target
	if runtime.GOOS == "windows" {
		r = strings.ToLower(filepath.Clean(r))
		t = strings.ToLower(filepath.Clean(t))
	}
	rel, err := filepath.Rel(r, t)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false
	}
	return !filepath.IsAbs(rel)
}

// resolveRealPath 把路径解析成「真实路径」：存在则 EvalSymlinks；不存在则逐级
// 向上解析父目录，最后把不存在的尾巴拼回去；悬空符号链接按链接目标继续解析。
// 这样即使目标文件还不存在（write 新建），也能拦住经由符号链接目录/悬空链接
// 逃出工作区的写入。
func resolveRealPath(p string) string {
	return resolveRealPathDepth(p, 0)
}

func resolveRealPathDepth(p string, depth int) string {
	if depth > 64 {
		return filepath.Clean(p)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		abs = filepath.Clean(p)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	if fi, err := os.Lstat(abs); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if target, err := os.Readlink(abs); err == nil {
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(abs), target)
			}
			return resolveRealPathDepth(target, depth+1)
		}
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return abs
	}
	base := filepath.Base(abs)
	return filepath.Join(resolveRealPathDepth(parent, depth+1), base)
}

// pathAllowed 判断真实路径是否落在允许根内。
func pathAllowed(roots []string, real string) bool {
	for _, r := range roots {
		if within(r, real) {
			return true
		}
	}
	return false
}

// checkWritePath 校验写入/修改目标是否允许：严格模式下必须落在工作区、白名单
// 或数据目录 workspace/artifacts 内（按真实路径比较，防 .. 与符号链接逃逸）。
func checkWritePath(path string) error {
	wsMu.RLock()
	root := wsRootRaw
	strict := wsStrict
	var roots []string
	if root != "" && strict {
		roots = allowedRootsLocked()
	}
	wsMu.RUnlock()
	if root == "" || !strict {
		return nil
	}
	real := resolveRealPath(path)
	if pathAllowed(roots, real) {
		return nil
	}
	return fmt.Errorf("workspace: 路径超出工作区（WORKSPACE_STRICT=1 仅允许写 %s 及 WORKSPACE_ALLOW）: %s；如需放宽请设 WORKSPACE_STRICT=0", root, path)
}

// checkReadPath 校验读取目标。默认（WORKSPACE_STRICT_READ 未开）直接放行；
// 打开更严模式后按真实路径比较前缀，拦截 symlink/.. 越界读。
func checkReadPath(path string) error {
	wsMu.RLock()
	root := wsRootRaw
	strictRead := wsStrictRead
	var roots []string
	if root != "" && strictRead {
		roots = allowedRootsLocked()
	}
	wsMu.RUnlock()
	if root == "" || !strictRead {
		return nil
	}
	real := resolveRealPath(path)
	if pathAllowed(roots, real) {
		return nil
	}
	return fmt.Errorf("workspace: 路径超出工作区（WORKSPACE_STRICT_READ=1 仅允许读 %s 及 WORKSPACE_ALLOW）: %s；如需放宽请去掉 WORKSPACE_STRICT_READ", root, path)
}

// effectiveDir 把工具收到的 dir 归一成「实际基准目录」：
//   - 工作区未启用：原样返回 dir（旧行为，dir 为空则继承进程 cwd）；
//   - 工作区启用且 dir 为空：返回工作区根；
//   - 严格模式且 dir 不在允许根内：回落到工作区根（防绕过）；
//   - 否则返回 dir（相对路径按工作区根解析）。
func effectiveDir(dir string) string {
	wsMu.RLock()
	root := wsRootRaw
	strict := wsStrict
	var roots []string
	if root != "" && strict {
		roots = allowedRootsLocked()
	}
	wsMu.RUnlock()
	if root == "" {
		return dir
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return root
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(root, dir)
	}
	if strict && !pathAllowed(roots, resolveRealPath(dir)) {
		return root
	}
	return dir
}

// ---------- bash best-effort 命令检查 ----------

var (
	driveAbsRe   = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
	msysAbsRe    = regexp.MustCompile(`^/([A-Za-z])(?:/(.*))?$`)
	bashTokenRe  = regexp.MustCompile(`"[^"]*"|'[^']*'|[^\s|;&()<>]+`)
	shellIdentRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// checkBashCommand 在严格模式下对命令串做 best-effort 越界检查：
// 拒绝明显的盘符绝对路径 / UNC / POSIX 绝对路径 / `..` 上跳 / `~`，除非其
// 真实路径落在允许根内。普通命令（echo、管道、循环、相对路径、URL、/dev/null）
// 不受影响。这只是词法级限制，不是 OS 级沙箱。
func checkBashCommand(cmdStr, cwd string) error {
	wsMu.RLock()
	root := wsRootRaw
	strict := wsStrict
	var roots []string
	if root != "" && strict {
		roots = allowedRootsLocked()
	}
	wsMu.RUnlock()
	if root == "" || !strict {
		return nil
	}
	for _, tok := range bashTokenRe.FindAllString(cmdStr, -1) {
		if err := checkBashToken(tok, cwd, root, roots); err != nil {
			return err
		}
	}
	return nil
}

func bashEscapeErr(root, tok string) error {
	return fmt.Errorf("workspace: 命令疑似越出工作区（WORKSPACE_STRICT=1 仅允许在工作区 %s 及 WORKSPACE_ALLOW 内操作）: %q；bash 围栏为 best-effort（非 OS 级沙箱），如需放宽请设 WORKSPACE_STRICT=0", root, tok)
}

// isSafeDeviceToken 是常见且无害的特殊文件/设备名，不参与绝对路径检查。
func isSafeDeviceToken(t string) bool {
	lt := strings.ToLower(strings.ReplaceAll(t, `\`, "/"))
	switch lt {
	case "/dev/null", "/dev/zero", "/dev/stdin", "/dev/stdout", "/dev/stderr", "nul", "con", "$null":
		return true
	}
	return strings.HasPrefix(lt, "/dev/fd/")
}

func checkBashToken(tok, cwd, root string, roots []string) error {
	t := strings.TrimSpace(tok)
	if len(t) >= 2 && ((t[0] == '"' && t[len(t)-1] == '"') || (t[0] == '\'' && t[len(t)-1] == '\'')) {
		t = t[1 : len(t)-1]
	} else {
		t = strings.Trim(t, `"'`+"`")
	}
	t = strings.TrimSpace(t)
	if t == "" {
		return nil
	}
	if strings.Contains(t, "://") || isSafeDeviceToken(t) {
		return nil
	}
	// 环境变量赋值 FOO=bar 或选项 --out=path：剥掉前缀继续检查值。
	if i := strings.IndexByte(t, '='); i > 0 {
		prefix := t[:i]
		if shellIdentRe.MatchString(prefix) || strings.HasPrefix(prefix, "-") {
			return checkBashToken(t[i+1:], cwd, root, roots)
		}
	}
	t = strings.TrimRight(t, `,`)
	switch {
	case strings.HasPrefix(t, `\\`):
		return bashEscapeErr(root, tok)
	case runtime.GOOS == "windows" && strings.HasPrefix(t, "//"):
		return bashEscapeErr(root, tok)
	case driveAbsRe.MatchString(t):
		if pathAllowed(roots, resolveRealPath(t)) {
			return nil
		}
		return bashEscapeErr(root, tok)
	case t == "/" || (strings.HasPrefix(t, "/") && len(t) > 1):
		if runtime.GOOS == "windows" {
			if m := msysAbsRe.FindStringSubmatch(t); m != nil && len(m) >= 2 {
				p := strings.ToUpper(m[1]) + `:\`
				if len(m) >= 3 && m[2] != "" {
					p += strings.ReplaceAll(m[2], "/", `\`)
				}
				if pathAllowed(roots, resolveRealPath(p)) {
					return nil
				}
				return bashEscapeErr(root, tok)
			}
		}
		if pathAllowed(roots, resolveRealPath(t)) {
			return nil
		}
		return bashEscapeErr(root, tok)
	case t == "~" || strings.HasPrefix(t, "~/") || strings.HasPrefix(t, `~\`):
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			p := filepath.Join(home, strings.TrimLeft(t[1:], `/\`))
			if pathAllowed(roots, resolveRealPath(p)) {
				return nil
			}
		}
		return bashEscapeErr(root, tok)
	}
	if hasDotDotSegment(t) {
		p := t
		if !filepath.IsAbs(p) {
			base := cwd
			if base == "" {
				base = root
			}
			p = filepath.Join(base, t)
		}
		if pathAllowed(roots, resolveRealPath(p)) {
			return nil
		}
		return bashEscapeErr(root, tok)
	}
	return nil
}

func hasDotDotSegment(t string) bool {
	t = strings.ReplaceAll(t, `\`, "/")
	for _, seg := range strings.Split(t, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}
