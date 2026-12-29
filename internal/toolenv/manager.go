package toolenv

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"007-super-agent/internal/sysenv"
	"007-super-agent/internal/winenv"
)

// Event 是一次自动补装过程中的进度事件（可经 SSE 推给 WebUI）。
type Event struct {
	TaskID    string `json:"task_id,omitempty"`
	Component string `json:"component"`
	Stage     string `json:"stage"` // start | download | extract | verify | done | fail
	Message   string `json:"message"`
	Percent   int    `json:"percent,omitempty"`
}

// ComponentStatus 供 doctor / WebUI 展示。
type ComponentStatus struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Version     string `json:"version"`
	Status      string `json:"status"` // ok | missing
	Source      string `json:"source,omitempty"`
	Path        string `json:"path,omitempty"`
	AutoInstall bool   `json:"auto_install"`
	Detail      string `json:"detail"`
}

// Manager 管理 007 自带工具目录里的便携运行时。
type Manager struct {
	Root        string
	GOOS        string
	GOARCH      string
	HTTPClient  *http.Client
	Components  []Component
	MaxDownloadBytes int64
	EnsureTimeout    time.Duration
	Cooldown         time.Duration
	Now              func() time.Time

	mu        sync.Mutex
	calls     map[string]*installCall
	failures  map[string]failureInfo
	dirsCache []string
	dirsValid bool
}

type installCall struct {
	done      chan struct{}
	path      string
	installed bool
	err       error
}

type failureInfo struct {
	at  time.Time
	err error
}

// NewManager 创建管理器；root 通常是 <DataDir>/tools。
func NewManager(root string) *Manager {
	root = strings.TrimSpace(root)
	if root == "" {
		root = filepath.Join(os.TempDir(), "007-tools")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyFromEnvironment
	return &Manager{
		Root:             root,
		GOOS:             runtime.GOOS,
		GOARCH:           runtime.GOARCH,
		HTTPClient:       &http.Client{Transport: tr},
		Components:       DefaultComponents(),
		MaxDownloadBytes: 300 << 20, // 300MB
		EnsureTimeout:    4 * time.Minute,
		Cooldown:         30 * time.Second,
		Now:              time.Now,
		calls:            map[string]*installCall{},
		failures:         map[string]failureInfo{},
	}
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) client() *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	return http.DefaultClient
}

func (m *Manager) spec(id string) *Component {
	id = sysenv.NormalizeToolName(id)
	for i := range m.Components {
		if strings.EqualFold(strings.TrimSpace(m.Components[i].ID), id) {
			c := m.Components[i]
			return &c
		}
	}
	return nil
}

func (m *Manager) installable(spec *Component) bool {
	return spec != nil && spec.GOOS == m.GOOS && spec.GOARCH == m.GOARCH
}

// InstallDir 返回组件安装目录（<root>/<id>/<version>），也用于错误提示。
func (m *Manager) InstallDir(id string) string {
	spec := m.spec(id)
	if spec == nil {
		return filepath.Join(m.Root, sysenv.NormalizeToolName(id))
	}
	return filepath.Join(m.Root, spec.ID, spec.Version)
}

func (m *Manager) managedBinary(spec *Component) string {
	if spec == nil {
		return ""
	}
	dest := m.installDir(spec)
	if !isDir(dest) {
		return ""
	}
	return findBinary(dest, spec.Bins)
}

func (m *Manager) installDir(spec *Component) string {
	return filepath.Join(m.Root, spec.ID, spec.Version)
}

// systemResolve 找系统里已有的运行时（managed 目录之外的 PATH 查找）。
func (m *Manager) systemResolve(id string) string {
	id = sysenv.NormalizeToolName(id)
	switch id {
	case "git-bash":
		if m.GOOS == "windows" {
			return winenv.GitBash()
		}
		for _, n := range []string{"bash", "sh"} {
			if p, err := exec.LookPath(n); err == nil && p != "" {
				return p
			}
		}
	case "python":
		if m.GOOS == "windows" {
			return winenv.Python()
		}
		for _, n := range []string{"python3", "python"} {
			if p, err := exec.LookPath(n); err == nil && p != "" {
				return p
			}
		}
	case "node":
		if m.GOOS == "windows" {
			return winenv.Node()
		}
		if p, err := exec.LookPath("node"); err == nil && p != "" {
			return p
		}
	}
	return ""
}

// Resolve 返回组件可执行文件路径与来源（managed / system）。
func (m *Manager) Resolve(id string) (path, source string, ok bool) {
	spec := m.spec(id)
	if m.installable(spec) {
		if p := m.managedBinary(spec); p != "" {
			return p, "managed", true
		}
	}
	if p := m.systemResolve(id); p != "" {
		return p, "system", true
	}
	return "", "", false
}

// BinDirs 返回需要注入 PATH 的目录（已安装的 managed 组件）。结果缓存，安装后失效。
func (m *Manager) BinDirs() []string {
	m.mu.Lock()
	if m.dirsValid {
		out := append([]string(nil), m.dirsCache...)
		m.mu.Unlock()
		return out
	}
	m.mu.Unlock()

	dirs := make([]string, 0, 8)
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" || !isDir(d) {
			return
		}
		for _, e := range dirs {
			if samePathEntry(e, d, m.GOOS) {
				return
			}
		}
		dirs = append(dirs, d)
	}
	for i := range m.Components {
		spec := &m.Components[i]
		if spec.GOOS != m.GOOS {
			continue
		}
		dest := m.installDir(spec)
		if !isDir(dest) {
			continue
		}
		add(dest)
		add(filepath.Join(dest, "bin"))
		add(filepath.Join(dest, "cmd"))
		if p := findBinary(dest, spec.Bins); p != "" {
			add(filepath.Dir(p))
		}
	}
	m.mu.Lock()
	m.dirsCache = dirs
	m.dirsValid = true
	out := append([]string(nil), dirs...)
	m.mu.Unlock()
	return out
}

func (m *Manager) invalidateDirs() {
	m.mu.Lock()
	m.dirsValid = false
	m.dirsCache = nil
	m.mu.Unlock()
}

// Activate 把已安装的 managed 工具目录插进当前进程 PATH 最前（幂等）。
// 这样 winenv / exec.LookPath / 子进程都能找到新装的便携运行时，且不改系统环境。
func (m *Manager) Activate() {
	dirs := m.BinDirs()
	if len(dirs) == 0 {
		return
	}
	env := sysenv.PrependPath(os.Environ(), dirs, m.GOOS)
	if v, _, ok := sysenv.Lookup(env, "PATH"); ok && v != "" {
		if err := os.Setenv("PATH", v); err != nil {
			log.Printf("toolenv: 更新进程 PATH 失败: %v", err)
		}
	}
}

// Status 返回全部核心组件的当前状态。
func (m *Manager) Status() []ComponentStatus {
	out := make([]ComponentStatus, 0, len(m.Components))
	seen := map[string]bool{}
	for _, id := range CoreComponentIDs {
		spec := m.spec(id)
		if spec == nil {
			continue
		}
		seen[spec.ID] = true
		st := ComponentStatus{ID: spec.ID, Title: spec.Title, Version: spec.Version, AutoInstall: m.installable(spec)}
		if p, src, ok := m.Resolve(spec.ID); ok {
			st.Status, st.Source, st.Path = "ok", src, p
			if src == "managed" {
				st.Detail = "已安装到 007 工具目录"
			} else {
				st.Detail = "使用系统已安装版本"
			}
		} else {
			st.Status = "missing"
			if st.AutoInstall {
				st.Detail = "未找到；需要时会自动补装到 007 工具目录"
			} else {
				st.Detail = "未找到；当前系统没有自动安装源，请用系统包管理器安装"
			}
		}
		out = append(out, st)
	}
	// 测试注入的自定义组件（不在 CoreComponentIDs 里的）也展示出来。
	for i := range m.Components {
		spec := &m.Components[i]
		if seen[spec.ID] {
			continue
		}
		st := ComponentStatus{ID: spec.ID, Title: spec.Title, Version: spec.Version, AutoInstall: m.installable(spec)}
		if p, src, ok := m.Resolve(spec.ID); ok {
			st.Status, st.Source, st.Path = "ok", src, p
			st.Detail = "已安装"
		} else {
			st.Status, st.Detail = "missing", "未找到"
		}
		out = append(out, st)
	}
	return out
}

// Ensure 确保组件可用：已存在（managed 或系统）直接返回；缺失则自动下载安装。
// installed 表示本次是否真的执行了安装。同一组件并发调用只下一次（single-flight）。
func (m *Manager) Ensure(ctx context.Context, id string, progress func(Event)) (path string, installed bool, err error) {
	id = sysenv.NormalizeToolName(id)
	if progress == nil {
		progress = func(Event) {}
	}
	if p, _, ok := m.Resolve(id); ok {
		return p, false, nil
	}
	m.mu.Lock()
	if c, ok := m.calls[id]; ok {
		m.mu.Unlock()
		select {
		case <-c.done:
			return c.path, c.installed, c.err
		case <-ctx.Done():
			return "", false, ctx.Err()
		}
	}
	if f, ok := m.failures[id]; ok && m.Cooldown > 0 && m.now().Sub(f.at) < m.Cooldown {
		m.mu.Unlock()
		return "", false, fmt.Errorf("%w（刚刚失败，%s 内不重复下载）", f.err, m.Cooldown)
	}
	c := &installCall{done: make(chan struct{})}
	m.calls[id] = c
	m.mu.Unlock()

	path, installed, err = m.ensureOnce(ctx, id, progress)
	if err != nil {
		if spec := m.spec(id); spec != nil {
			err = wrapInstallErr(spec, m.Root, err)
		}
	}

	m.mu.Lock()
	c.path, c.installed, c.err = path, installed, err
	if err != nil {
		m.failures[id] = failureInfo{at: m.now(), err: err}
	} else {
		delete(m.failures, id)
	}
	delete(m.calls, id)
	close(c.done)
	m.mu.Unlock()
	return path, installed, err
}

func (m *Manager) ensureOnce(parent context.Context, id string, progress func(Event)) (string, bool, error) {
	spec := m.spec(id)
	if spec == nil {
		return "", false, fmt.Errorf("未知组件 %q（不在自动安装 allowlist 里）", id)
	}
	if !m.installable(spec) {
		return "", false, fmt.Errorf("%s 在当前系统/架构（%s/%s）没有预置自动安装源，请用系统包管理器安装", spec.Title, m.GOOS, m.GOARCH)
	}
	ctx, cancel := context.WithTimeout(parent, m.EnsureTimeout)
	defer cancel()

	progress(Event{Component: spec.ID, Stage: "start", Message: fmt.Sprintf("缺少 %s，开始自动补装 v%s 到 007 工具目录", spec.Title, spec.Version)})
	if err := os.MkdirAll(filepath.Join(m.Root, ".cache"), 0o755); err != nil {
		return "", false, fmt.Errorf("创建工具缓存目录失败：%v", err)
	}
	dlPath, err := m.download(ctx, spec, progress)
	if err != nil {
		progress(Event{Component: spec.ID, Stage: "fail", Message: err.Error()})
		return "", false, err
	}
	defer os.Remove(dlPath)

	stagingRoot := filepath.Join(m.Root, ".staging", fmt.Sprintf("%s-%d", spec.ID, m.now().UnixNano()))
	treeDir := filepath.Join(stagingRoot, "tree")
	defer os.RemoveAll(stagingRoot)
	if err := os.MkdirAll(treeDir, 0o755); err != nil {
		return "", false, fmt.Errorf("创建临时解压目录失败：%v", err)
	}

	progress(Event{Component: spec.ID, Stage: "extract", Message: fmt.Sprintf("正在解压/安装 %s…", spec.Title)})
	switch spec.Archive {
	case "zip":
		if err := extractZip(dlPath, treeDir); err != nil {
			progress(Event{Component: spec.ID, Stage: "fail", Message: err.Error()})
			return "", false, err
		}
	case "7zexe", "exe":
		if err := runInstaller(ctx, dlPath, treeDir, spec.ExeArgs); err != nil {
			progress(Event{Component: spec.ID, Stage: "fail", Message: err.Error()})
			return "", false, err
		}
	default:
		return "", false, fmt.Errorf("不支持的归档类型 %q", spec.Archive)
	}
	if err := postInstall(spec, treeDir); err != nil {
		return "", false, err
	}
	primary := findBinary(treeDir, spec.Bins)
	if primary == "" {
		return "", false, fmt.Errorf("安装包解压后没找到可执行文件（期望 %v）", spec.Bins)
	}

	// 先落盘到最终目录再验活：避免在 staging 里运行可执行文件导致 Windows
	// 文件锁/杀软扫描阻碍随后 rename（实测 node.exe 曾在 staging 运行后 rename
	// 报 Access is denied）。
	dest := m.installDir(spec)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", false, fmt.Errorf("创建组件目录失败：%v", err)
	}
	_ = os.RemoveAll(dest)
	if err := renameWithRetry(treeDir, dest); err != nil {
		return "", false, fmt.Errorf("落盘组件目录失败：%v", err)
	}
	installedPrimary := findBinary(dest, spec.Bins)
	if installedPrimary == "" {
		_ = os.RemoveAll(dest)
		return "", false, fmt.Errorf("组件落盘后未找到可执行文件")
	}

	progress(Event{Component: spec.ID, Stage: "verify", Message: fmt.Sprintf("正在验证 %s 可用…", spec.Title)})
	if len(spec.VerifyArgs) > 0 {
		vctx, vcancel := context.WithTimeout(ctx, 25*time.Second)
		err := runVerify(vctx, installedPrimary, spec.VerifyArgs)
		vcancel()
		if err != nil {
			_ = os.RemoveAll(dest)
			progress(Event{Component: spec.ID, Stage: "fail", Message: err.Error()})
			return "", false, fmt.Errorf("新装的 %s 验活失败：%w", spec.Title, err)
		}
	}

	// 写安装标记（记录版本与哈希，便于排查；不参与执行逻辑）。
	marker, _ := json.Marshal(map[string]any{
		"id": spec.ID, "version": spec.Version, "sha256": spec.SHA256,
		"installed_at": m.now().UTC().Format(time.RFC3339), "primary": filepath.Base(installedPrimary),
	})
	_ = os.WriteFile(filepath.Join(dest, ".007-component.json"), marker, 0o644)

	m.invalidateDirs()
	m.Activate()
	progress(Event{Component: spec.ID, Stage: "done", Message: fmt.Sprintf("%s 已补装完成：%s", spec.Title, installedPrimary), Percent: 100})
	return installedPrimary, true, nil
}

// renameWithRetry 重试目录改名：Windows 上杀软/索引器短暂持有句柄会返回
// Access is denied，稍等重试即可（多次仍失败才报错）。
func renameWithRetry(src, dst string) error {
	var err error
	for i := 0; i < 6; i++ {
		if err = os.Rename(src, dst); err == nil {
			return nil
		}
		time.Sleep(time.Duration(150*(i+1)) * time.Millisecond)
	}
	return err
}

// Ensure 的对外错误包装：补装失败时给出可操作提示（代理 / 手动放置目录）。
func wrapInstallErr(spec *Component, root string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("自动安装 %s 已取消", spec.Title)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("自动安装 %s 超时（网络过慢或被拦截）；若需要代理请在 .env 配置 HTTPS_PROXY/HTTP_PROXY 后重启", spec.Title)
	}
	return fmt.Errorf("%w；若需代理请在 .env 配置 HTTPS_PROXY/HTTP_PROXY 后重启，或将便携版手动放到 %s", err, filepath.Join(root, spec.ID, spec.Version))
}

func (m *Manager) download(ctx context.Context, spec *Component, progress func(Event)) (string, error) {
	ext := ".bin"
	switch spec.Archive {
	case "zip":
		ext = ".zip"
	case "7zexe", "exe":
		ext = ".exe"
	}
	dest := filepath.Join(m.Root, ".cache", fmt.Sprintf("dl-%s-%d%s", spec.ID, m.now().UnixNano(), ext))
	var errs []string
	for i, u := range spec.URLs {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		progress(Event{Component: spec.ID, Stage: "download", Message: fmt.Sprintf("正在下载 %s（源 %d/%d）…", spec.Title, i+1, len(spec.URLs))})
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		req.Header.Set("User-Agent", "007-super-agent/toolenv")
		resp, err := m.client().Do(req)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		if resp.StatusCode != http.StatusOK {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			errs = append(errs, fmt.Sprintf("HTTP %d (%s)", resp.StatusCode, u))
			continue
		}
		total := resp.ContentLength
		if total <= 0 && spec.SizeBytes > 0 {
			total = spec.SizeBytes
		}
		limit := m.MaxDownloadBytes
		if limit <= 0 {
			limit = 300 << 20
		}
		if spec.SizeBytes > 0 && limit < spec.SizeBytes+4<<20 {
			limit = spec.SizeBytes + 4<<20
		}
		f, err := os.Create(dest)
		if err != nil {
			resp.Body.Close()
			return "", fmt.Errorf("创建下载文件失败：%v", err)
		}
		h := sha256.New()
		buf := make([]byte, 64*1024)
		var written int64
		lastPct := -10
		var rerr error
		for {
			n, er := resp.Body.Read(buf)
			if n > 0 {
				written += int64(n)
				if written > limit {
					rerr = fmt.Errorf("下载内容超过上限（%d 字节）", limit)
					break
				}
				if _, werr := f.Write(buf[:n]); werr != nil {
					rerr = werr
					break
				}
				_, _ = h.Write(buf[:n])
				if total > 0 {
					pct := int(written * 100 / total)
					if pct >= lastPct+10 {
						lastPct = pct
						progress(Event{Component: spec.ID, Stage: "download", Message: fmt.Sprintf("正在下载 %s %d%%", spec.Title, pct), Percent: pct})
					}
				}
			}
			if er == io.EOF {
				break
			}
			if er != nil {
				rerr = er
				break
			}
		}
		resp.Body.Close()
		cerr := f.Close()
		if rerr == nil {
			rerr = cerr
		}
		if rerr != nil {
			_ = os.Remove(dest)
			errs = append(errs, rerr.Error())
			// 上下文取消/超时直接返回，不再尝试下一个源。
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			continue
		}
		if len(strings.TrimSpace(spec.SHA256)) == 0 {
			_ = os.Remove(dest)
			return "", fmt.Errorf("组件清单缺少 SHA-256，拒绝安装未校验的下载文件")
		}
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, strings.TrimSpace(spec.SHA256)) {
			_ = os.Remove(dest)
			errs = append(errs, fmt.Sprintf("SHA-256 不匹配（期望 %s…，实际 %s…）", truncate(spec.SHA256, 12), truncate(got, 12)))
			continue
		}
		return dest, nil
	}
	if len(errs) == 0 {
		errs = append(errs, "清单里没有下载地址")
	}
	return "", fmt.Errorf("下载失败：%s", strings.Join(errs, "；"))
}

func extractZip(zipPath, destDir string) error {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开 zip 失败：%v", err)
	}
	defer r.Close()
	const maxExtracted = int64(800 << 20)
	const maxFiles = 50000
	var total int64
	count := 0
	cleanDest := filepath.Clean(destDir)
	for _, f := range r.File {
		count++
		if count > maxFiles {
			return fmt.Errorf("zip 内文件数量过多（>%d）", maxFiles)
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if strings.HasPrefix(name, "/") || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
			return fmt.Errorf("zip 包含非法绝对路径：%q", f.Name)
		}
		clean := filepath.Clean(filepath.FromSlash(name))
		if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("zip 包含路径穿越：%q", f.Name)
		}
		target := filepath.Join(cleanDest, clean)
		rel, rerr := filepath.Rel(cleanDest, target)
		if rerr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("zip 条目越出目标目录：%q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		mode := f.Mode()
		if mode.Perm() == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm())
		if err != nil {
			rc.Close()
			return err
		}
		n, cerr := io.Copy(out, io.LimitReader(rc, maxExtracted-total+1))
		total += n
		rc.Close()
		out.Close()
		if cerr != nil {
			return cerr
		}
		if total > maxExtracted {
			return fmt.Errorf("解压后体积超过上限（%d 字节）", maxExtracted)
		}
	}
	return nil
}

func runInstaller(ctx context.Context, exePath, destDir string, args []string) error {
	expanded := make([]string, 0, len(args))
	for _, a := range args {
		expanded = append(expanded, strings.ReplaceAll(a, "{DEST}", destDir))
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, exePath, expanded...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("安装器执行失败：%v（输出：%s）", err, truncate(strings.TrimSpace(string(out)), 240))
	}
	return nil
}

func runVerify(ctx context.Context, bin string, args []string) error {
	env := sysenv.PrepareRuntimeEnv(os.Environ(), []string{filepath.Dir(bin)}, runtime.GOOS)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v（输出：%s）", err, truncate(strings.TrimSpace(string(out)), 200))
	}
	return nil
}

func postInstall(spec *Component, treeDir string) error {
	if spec.ID == "python" {
		py := filepath.Join(treeDir, "python.exe")
		if isFile(py) {
			py3 := filepath.Join(treeDir, "python3.exe")
			if !isFile(py3) {
				if err := os.Link(py, py3); err != nil {
					if cerr := copyFile(py, py3); cerr != nil {
						return fmt.Errorf("创建 python3.exe 别名失败：%v", cerr)
					}
				}
			}
			// embeddable 包：启用 site-packages 目录（方便之后 pip/第三方包安装）。
			_ = os.MkdirAll(filepath.Join(treeDir, "Lib", "site-packages"), 0o755)
			if pths, _ := filepath.Glob(filepath.Join(treeDir, "python*._pth")); len(pths) > 0 {
				for _, pth := range pths {
					b, err := os.ReadFile(pth)
					if err != nil {
						continue
					}
					lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
					var out []string
					hasSite, hasSitePkgs := false, false
					for _, ln := range lines {
						t := strings.TrimSpace(ln)
						if t == "#import site" || t == "import site" {
							if !hasSite {
								out = append(out, "import site")
								hasSite = true
							}
							continue
						}
						out = append(out, ln)
						if strings.EqualFold(t, "lib\\site-packages") || strings.EqualFold(t, "lib/site-packages") {
							hasSitePkgs = true
						}
						if t == "." && !hasSitePkgs {
							out = append(out, `Lib\site-packages`)
							hasSitePkgs = true
						}
					}
					if !hasSitePkgs {
						out = append(out, `Lib\site-packages`)
					}
					if !hasSite {
						out = append(out, "import site")
					}
					_ = os.WriteFile(pth, []byte(strings.Join(out, "\n")), 0o644)
				}
			}
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, st.Mode().Perm())
	if err != nil {
		return err
	}
	_, cerr := io.Copy(out, in)
	fcerr := out.Close()
	if cerr != nil {
		return cerr
	}
	return fcerr
}

func findBinary(dest string, bins []string) string {
	for _, rel := range bins {
		p := filepath.Join(dest, filepath.FromSlash(rel))
		if isFile(p) {
			return p
		}
	}
	if len(bins) == 0 {
		return ""
	}
	want := strings.ToLower(filepath.Base(bins[0]))
	var found []string
	_ = filepath.WalkDir(dest, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			rel, rerr := filepath.Rel(dest, path)
			if rerr == nil && rel != "." && strings.Count(rel, string(os.PathSeparator)) > 6 {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.ToLower(d.Name()) == want {
			found = append(found, path)
		}
		return nil
	})
	if len(found) == 0 {
		return ""
	}
	sort.Slice(found, func(i, j int) bool {
		if len(found[i]) != len(found[j]) {
			return len(found[i]) < len(found[j])
		}
		return found[i] < found[j]
	})
	return found[0]
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func samePathEntry(a, b, goos string) bool {
	a = strings.TrimRight(filepath.Clean(a), `/\`)
	b = strings.TrimRight(filepath.Clean(b), `/\`)
	if a == b {
		return true
	}
	if goos == "windows" {
		return strings.EqualFold(a, b)
	}
	return false
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ComponentForArgv 根据命令/脚本判断需要自动补装的运行时：
// .sh / bash → git-bash；.py / python → python；.js / node → node。
func ComponentForArgv(argv []string) string {
	switch winenv.ArgvRuntimeKind(argv) {
	case "bash":
		return "git-bash"
	case "python":
		return "python"
	case "node":
		return "node"
	}
	return ""
}
