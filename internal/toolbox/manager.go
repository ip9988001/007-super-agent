package toolbox

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"007-super-agent/internal/sysenv"
)

// Manager 管理 <root>（默认 <DataDir>/tools_recommended）下的 36 个推荐工具。
type Manager struct {
	Root       string
	Items      []Item
	HTTPClient *http.Client
	// BaseURL 默认拼 GitHub Release 下载地址；测试可注入 httptest 地址。
	BaseURL func(tag, asset string) string
}

// NewManager 创建管理器并加载内嵌 36 项清单。
func NewManager(root string) *Manager {
	root = strings.TrimSpace(root)
	if root == "" {
		root = filepath.Join(os.TempDir(), "007-tools_recommended")
	}
	items, err := loadDefaultItems()
	if err != nil {
		// 清单是内嵌静态文件，解析失败属于编译产物损坏；返回空清单让 Check 给出 0 项。
		items = nil
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = http.ProxyFromEnvironment
	return &Manager{
		Root:       root,
		Items:      items,
		HTTPClient: &http.Client{Transport: tr},
	}
}

func (m *Manager) client() *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	return http.DefaultClient
}

func (m *Manager) assetURL(it Item) string {
	if m.BaseURL != nil {
		return m.BaseURL(it.ReleaseTag, it.Asset)
	}
	return "https://github.com/ip9988001/007Agent-Win/releases/download/" + it.ReleaseTag + "/" + it.Asset
}

func (m *Manager) itemByID(id string) *Item {
	id = strings.ToLower(strings.TrimSpace(id))
	for i := range m.Items {
		if strings.ToLower(m.Items[i].ID) == id {
			it := m.Items[i]
			return &it
		}
	}
	return nil
}

func (m *Manager) destDir(it Item) string {
	return filepath.Join(m.Root, it.CatSlug, it.ID)
}

// Item 按 id 返回清单项（不区分大小写）。
func (m *Manager) Item(id string) *Item { return m.itemByID(id) }

// Check 对 36 项逐一做部署检测与可用性验证。
func (m *Manager) Check(ctx context.Context) Report {
	if ctx == nil {
		ctx = context.Background()
	}
	rep := Report{
		Time:       time.Now().UTC().Format(time.RFC3339),
		Root:       m.Root,
		Categories: []string{"逆向", "修改", "游戏", "编译", "运环", "系统"},
	}
	for _, it := range m.Items {
		st := m.statusOf(ctx, it)
		rep.Items = append(rep.Items, st)
		rep.Summary.Total++
		switch st.Status {
		case "ok":
			rep.Summary.OK++
		case "ok_bundled":
			rep.Summary.Bundled++
		case "library":
			rep.Summary.Library++
		case "downloaded":
			rep.Summary.Downloaded++
		case "broken":
			rep.Summary.Broken++
		default:
			rep.Summary.Missing++
		}
	}
	return rep
}

func statusForKind(kind string) string {
	if kind == "library" {
		return "library"
	}
	return "ok"
}

func (m *Manager) baseStatus(it Item) ItemStatus {
	return ItemStatus{
		ID: it.ID, Category: it.Category, Name: it.Name, Title: it.Title,
		Desc: it.Desc, What: it.What, Functions: it.Functions, Usage: it.Usage,
		Kind: it.Kind, ReleaseTag: it.ReleaseTag, Asset: it.Asset,
		Size: it.Size, SHA256: it.SHA256, NeedsAdmin: it.Kind == "installer",
	}
}

func (m *Manager) statusOf(ctx context.Context, it Item) ItemStatus {
	st := m.baseStatus(it)
	dest := m.destDir(it)

	// 安装器类：先看系统是否已安装，再看安装包是否已下载。
	if it.Kind == "installer" {
		if p, ok := m.detectSystem(ctx, it); ok {
			st.Status, st.Source, st.Path = "ok", "system", p
			st.Detail = "已安装：" + p
			return st
		}
		if f := findInstallerFile(dest, it.Original); f != "" {
			st.Status, st.Source, st.Path = "downloaded", "managed", f
			st.Detail = "安装包已下载，需管理员 / 手动运行安装"
			return st
		}
		st.Status = "missing"
		st.Detail = "未安装（安装器类：下载后需手动安装）"
		st.CanInstall = true
		return st
	}

	// 1) 007 管理目录优先。
	if isDir(dest) {
		if len(it.Bins) == 0 {
			if dirHasFiles(dest) {
				st.Status, st.Source, st.Path = statusForKind(it.Kind), "managed", dest
				st.Detail = "已部署（库 / 源码，无需执行）"
				return st
			}
			st.Status, st.Source, st.Path = "broken", "managed", dest
			st.Detail = "目录为空或不完整"
			st.CanInstall = true
			return st
		}
		if p := findPrimary(dest, it.Bins); p != "" {
			if ok, detail := m.verifyItem(ctx, it, p, dest); ok {
				st.Status, st.Source, st.Path, st.Detail = statusForKind(it.Kind), "managed", p, detail
				return st
			} else {
				st.Status, st.Source, st.Path, st.Detail = "broken", "managed", p, detail
				st.CanInstall = true
				return st
			}
		}
		st.Status, st.Source, st.Path = "broken", "managed", dest
		st.Detail = "目录存在但未找到预期文件（" + strings.Join(it.Bins, ", ") + "）"
		st.CanInstall = true
		return st
	}

	// 2) 套件包含（如 SysinternalsSuite 内已有 procexp/procdump/Procmon）。
	if it.BundleOf != "" {
		if suite := m.itemByID(it.BundleOf); suite != nil {
			stS := m.statusOf(ctx, *suite)
			if stS.Status == "ok" {
				root := ""
				if stS.Source == "managed" {
					root = m.destDir(*suite)
				} else if stS.Path != "" {
					if isDir(stS.Path) {
						root = stS.Path
					} else {
						root = filepath.Dir(stS.Path)
					}
				}
				if root != "" {
					if p := findPrimary(root, []string{it.BundleBin}); p != "" {
						st.Status, st.Source, st.Path = "ok_bundled", "bundled", p
						st.Detail = "随 " + suite.Name + " 已安装"
						return st
					}
				}
			}
		}
	}

	// 3) 系统已安装位置 / PATH。
	if p, ok := m.detectSystem(ctx, it); ok {
		if it.Kind == "portable" || it.Kind == "suite" {
			if okv, detail := m.verifyItem(ctx, it, p, ""); okv {
				st.Status, st.Source, st.Path, st.Detail = "ok", "system", p, detail
				return st
			} else {
				st.Status, st.Source, st.Path = "broken", "system", p
				st.Detail = "检测到但无法正常调用：" + detail
				st.CanInstall = true
				return st
			}
		}
		st.Status, st.Source, st.Path, st.Detail = statusForKind(it.Kind), "system", p, p
		return st
	}

	st.Status = "missing"
	st.Detail = "未安装 / 未部署"
	st.CanInstall = true
	return st
}

// Install 执行安装任务：IDs 指定项目；AllMissing 自动选所有缺失/损坏的便携与库类
// （不含安装器类，安装器需单项点击下载）。逐项串行执行，失败继续其他项。
func (m *Manager) Install(ctx context.Context, opts InstallOptions) InstallResult {
	if ctx == nil {
		ctx = context.Background()
	}
	progress := opts.Progress
	if progress == nil {
		progress = func(Event) {}
	}
	var res InstallResult
	rep := m.Check(ctx)
	byID := map[string]ItemStatus{}
	for _, st := range rep.Items {
		byID[st.ID] = st
	}
	var targets []Item
	if opts.All {
		// 一键安装全部：所有未就绪的项（含安装器类；下载态安装器也会执行静默安装）。
		for _, it := range m.Items {
			st := byID[it.ID]
			if st.Status == "ok" || st.Status == "ok_bundled" || st.Status == "library" {
				continue
			}
			targets = append(targets, it)
		}
	} else if opts.AllMissing {
		for _, it := range m.Items {
			if it.Kind == "installer" {
				continue
			}
			st := byID[it.ID]
			if st.Status == "missing" || st.Status == "broken" {
				targets = append(targets, it)
			}
		}
	} else {
		seen := map[string]bool{}
		for _, id := range opts.IDs {
			it := m.itemByID(id)
			if it == nil || seen[it.ID] {
				continue
			}
			seen[it.ID] = true
			targets = append(targets, *it)
		}
	}
	if len(targets) == 0 {
		progress(Event{Stage: "complete", Message: "没有需要安装的工具", OK: true})
		return res
	}
	res.Attempted = len(targets)
	for _, it := range targets {
		st := m.statusOf(ctx, it)
		if st.Status == "ok" || st.Status == "ok_bundled" || st.Status == "library" {
			res.Skipped++
			progress(Event{ID: it.ID, Name: it.Title, Stage: "skip", Message: "已可用，跳过", OK: true})
			continue
		}
		progress(Event{ID: it.ID, Name: it.Title, Stage: "start", Message: "开始处理：" + it.Title})
		isInstallerDownload := it.Kind == "installer" && opts.DownloadOnly
		var ierr error
		if it.Kind == "installer" {
			if opts.DownloadOnly {
				ierr = m.downloadInstallerOnly(ctx, it, progress)
			} else {
				ierr = m.installInstaller(ctx, it, progress)
			}
		} else {
			ierr = m.installOne(ctx, it, progress)
		}
		if ierr != nil {
			res.Failed++
			res.Errors = append(res.Errors, it.Name+": "+ierr.Error())
			progress(Event{ID: it.ID, Name: it.Title, Stage: "fail", Message: ierr.Error()})
			continue
		}
		st2 := m.statusOf(ctx, it)
		if isInstallerDownload {
			if st2.Status == "downloaded" {
				res.Installed++
				progress(Event{ID: it.ID, Name: it.Title, Stage: "done", Message: "安装包已下载：" + st2.Path, OK: true})
				continue
			}
			msg := "安装包下载后状态异常：" + st2.Detail
			res.Failed++
			res.Errors = append(res.Errors, it.Name+": "+msg)
			progress(Event{ID: it.ID, Name: it.Title, Stage: "fail", Message: msg})
			continue
		}
		if st2.Status == "missing" || st2.Status == "broken" {
			msg := "部署后校验失败：" + st2.Detail
			res.Failed++
			res.Errors = append(res.Errors, it.Name+": "+msg)
			progress(Event{ID: it.ID, Name: it.Title, Stage: "fail", Message: msg})
			continue
		}
		res.Installed++
		msg := "已部署：" + st2.Path
		if st2.Status == "downloaded" {
			msg = "安装包已下载：" + st2.Path
		}
		progress(Event{ID: it.ID, Name: it.Title, Stage: "done", Message: msg, OK: true})
	}
	m.Activate()
	msg := fmt.Sprintf("安装完成：成功 %d，失败 %d，跳过 %d", res.Installed, res.Failed, res.Skipped)
	progress(Event{Stage: "complete", Message: msg, OK: res.Failed == 0})
	return res
}

// downloadInstallerOnly 只把安装器类工具的安装包下载并保存到管理目录（不需要管理员）。
func (m *Manager) downloadInstallerOnly(ctx context.Context, it Item, progress func(Event)) error {
	if f := findInstallerFile(m.destDir(it), it.Original); f != "" {
		return nil
	}
	return m.installOne(ctx, it, progress)
}

// installerSilentArgs 返回安装器类工具的静默安装参数与超时时间。
func installerSilentArgs(it Item, installer string) ([]string, time.Duration) {
	switch it.ID {
	case "runtime-7zip":
		return []string{"/S"}, 5 * time.Minute
	case "runtime-jdk21":
		return []string{"/i", installer, "/qn", "/norestart"}, 15 * time.Minute
	case "ce-ce77":
		// Cheat Engine 7.7 安装包为 Inno Setup 6.4：使用 Inno 的静默参数。
		return []string{"/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART"}, 10 * time.Minute
	case "build-vs-buildtools":
		return []string{"--quiet", "--wait", "--norestart", "--nocache",
			"--add", "Microsoft.VisualStudio.Workload.VCTools", "--includeRecommended"}, 60 * time.Minute
	case "build-winsdk":
		return []string{"/quiet", "/norestart", "/features", "OptionId.WindowsDesktopSoftwareDevelopmentKit"}, 30 * time.Minute
	case "build-wdk":
		return []string{"/quiet", "/norestart"}, 30 * time.Minute
	}
	return nil, 0
}

func isRebootSuccessCode(code int) bool {
	return code == 3010 || code == 1641
}

// installInstaller 下载（或复用已下载）安装包，并在管理员权限下执行静默安装。
// 安装完成后轮询检测结果（最长 20 秒），必须能被系统检测规则识别为已安装才算成功。
func (m *Manager) installInstaller(ctx context.Context, it Item, progress func(Event)) error {
	if !IsElevated() {
		return fmt.Errorf("安装器类需要管理员权限：请运行 007 安装目录下的 install-all-tools.bat（只需一次 UAC 授权），或以管理员身份运行")
	}
	dest := m.destDir(it)
	installer := findInstallerFile(dest, it.Original)
	if installer == "" {
		if err := m.installOne(ctx, it, progress); err != nil {
			return err
		}
		installer = findInstallerFile(dest, it.Original)
	}
	if installer == "" {
		return fmt.Errorf("安装包文件缺失：%s", it.Original)
	}
	args, timeout := installerSilentArgs(it, installer)
	if len(args) == 0 || timeout <= 0 {
		return fmt.Errorf("暂未配置该安装器的静默安装参数")
	}
	progress(Event{ID: it.ID, Name: it.Title, Stage: "install", Message: "正在静默安装 " + it.Name + "（可能需要几分钟到几十分钟）…"})
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	bin := installer
	if it.ID == "runtime-jdk21" {
		bin = "msiexec.exe"
	}
	cmd := exec.CommandContext(cctx, bin, args...)
	cmd.Env = sysenv.PrepareRuntimeEnv(os.Environ(), nil, runtime.GOOS)
	out, err := cmd.CombinedOutput()
	if err != nil {
		code := -1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		if cctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("静默安装超时（%s）", timeout)
		}
		if !isRebootSuccessCode(code) {
			return fmt.Errorf("静默安装失败（exit %d）：%s", code, truncate(strings.TrimSpace(string(out)), 240))
		}
	}
	// 安装器退出后给系统一点时间落盘/写注册表，再轮询检测。
	deadline := time.Now().Add(20 * time.Second)
	var last ItemStatus
	for {
		last = m.statusOf(ctx, it)
		if last.Status == "ok" {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("静默安装已结束但未检测到安装结果：%s", last.Detail)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(1 * time.Second):
		}
	}
}

func (m *Manager) installOne(ctx context.Context, it Item, progress func(Event)) error {
	if err := os.MkdirAll(filepath.Join(m.Root, ".cache"), 0o755); err != nil {
		return fmt.Errorf("创建缓存目录失败：%v", err)
	}
	dl := filepath.Join(m.Root, ".cache", fmt.Sprintf("%s-%d.zip", it.ID, time.Now().UnixNano()))
	defer os.Remove(dl)
	if err := m.downloadFile(ctx, it, dl, progress); err != nil {
		return err
	}

	staging := filepath.Join(m.Root, ".staging", fmt.Sprintf("%s-%d", it.ID, time.Now().UnixNano()))
	defer os.RemoveAll(staging)
	outer := filepath.Join(staging, "outer")
	progress(Event{ID: it.ID, Name: it.Title, Stage: "extract", Message: "正在解压：" + it.Name})
	if err := extractZipTo(dl, outer); err != nil {
		return fmt.Errorf("解压外层 zip 失败：%v", err)
	}
	files := listRegularFiles(outer)
	var tree string
	if len(files) == 1 {
		f := filepath.Join(outer, files[0])
		switch strings.ToLower(filepath.Ext(f)) {
		case ".zip":
			tree = filepath.Join(staging, "tree")
			if err := extractZipTo(f, tree); err != nil {
				return fmt.Errorf("解压内层 zip 失败：%v", err)
			}
		case ".7z":
			tree = filepath.Join(staging, "tree")
			if err := m.extract7zArchive(ctx, f, tree); err != nil {
				return err
			}
		case ".rar":
			tree = filepath.Join(staging, "tree")
			if err := m.extractRarArchive(ctx, f, tree); err != nil {
				return err
			}
		default:
			tree = outer
		}
	} else {
		tree = outer
	}

	progress(Event{ID: it.ID, Name: it.Title, Stage: "verify", Message: "正在校验：" + it.Name})
	if it.Kind == "installer" {
		if len(listRegularFiles(tree)) == 0 {
			return fmt.Errorf("安装包解压后为空")
		}
	} else if len(it.Bins) == 0 {
		if !dirHasFiles(tree) {
			return fmt.Errorf("解压后目录为空")
		}
	} else {
		p := findPrimary(tree, it.Bins)
		if p == "" {
			return fmt.Errorf("解压后未找到预期文件（%s）", strings.Join(it.Bins, ", "))
		}
		if ok, detail := m.verifyItem(ctx, it, p, tree); !ok {
			return fmt.Errorf("部署前验活失败：%s", detail)
		}
	}

	dest := m.destDir(it)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return fmt.Errorf("创建部署目录失败：%v", err)
	}
	_ = os.RemoveAll(dest)
	if err := renameWithRetry(tree, dest); err != nil {
		return fmt.Errorf("落盘部署目录失败：%v", err)
	}
	return nil
}

func (m *Manager) downloadFile(ctx context.Context, it Item, dest string, progress func(Event)) error {
	url := m.assetURL(it)
	progress(Event{ID: it.ID, Name: it.Title, Stage: "download", Message: fmt.Sprintf("正在下载 %s（%s）…", it.Name, humanSize(it.Size))})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("下载地址无效：%v", err)
	}
	req.Header.Set("User-Agent", "007-super-agent/toolbox")
	resp, err := m.client().Do(req)
	if err != nil {
		return fmt.Errorf("下载失败：%v；若需代理请在 .env 配置 HTTPS_PROXY/HTTP_PROXY 后重启", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("下载失败：HTTP %d（%s）", resp.StatusCode, url)
	}
	total := resp.ContentLength
	if total <= 0 {
		total = it.Size
	}
	f, err := os.Create(dest)
	if err != nil {
		return fmt.Errorf("创建下载文件失败：%v", err)
	}
	h := sha256.New()
	buf := make([]byte, 128*1024)
	var written int64
	lastPct := -10
	var copyErr error
	for {
		n, er := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if _, werr := f.Write(buf[:n]); werr != nil {
				copyErr = werr
				break
			}
			_, _ = h.Write(buf[:n])
			if total > 0 {
				pct := int(written * 100 / total)
				if pct >= lastPct+5 {
					lastPct = pct
					progress(Event{ID: it.ID, Name: it.Title, Stage: "download", Percent: pct,
						Message: fmt.Sprintf("正在下载 %s %d%%（%s / %s）", it.Name, pct, humanSize(written), humanSize(total))})
				}
			}
		}
		if er == io.EOF {
			break
		}
		if er != nil {
			copyErr = er
			break
		}
	}
	cerr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("下载中断：%v", copyErr)
	}
	if cerr != nil {
		return fmt.Errorf("写下载文件失败：%v", cerr)
	}
	got := strings.ToLower(hex.EncodeToString(h.Sum(nil)))
	if !strings.EqualFold(got, it.SHA256) {
		return fmt.Errorf("SHA-256 校验失败（期望 %s… 实际 %s…）", truncate(it.SHA256, 12), truncate(got, 12))
	}
	progress(Event{ID: it.ID, Name: it.Title, Stage: "download", Percent: 100, Message: "下载完成，SHA-256 校验通过"})
	return nil
}

// BinDirs 返回需要注入 PATH 的目录（已部署的便携工具主程序所在目录）。
func (m *Manager) BinDirs() []string {
	var dirs []string
	seen := map[string]bool{}
	for _, it := range m.Items {
		if it.Kind == "installer" || it.Kind == "library" || len(it.Bins) == 0 {
			continue
		}
		dest := m.destDir(it)
		if !isDir(dest) {
			continue
		}
		p := findPrimary(dest, it.Bins)
		if p == "" {
			continue
		}
		d := filepath.Dir(p)
		key := strings.ToLower(filepath.Clean(d))
		if !seen[key] {
			seen[key] = true
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// Activate 把已部署工具目录插到当前进程 PATH 最前（子进程/Shell 可直接调用）。
func (m *Manager) Activate() {
	dirs := m.BinDirs()
	if len(dirs) == 0 {
		return
	}
	env := sysenv.PrependPath(os.Environ(), dirs, runtime.GOOS)
	if v, _, ok := sysenv.Lookup(env, "PATH"); ok && v != "" {
		_ = os.Setenv("PATH", v)
	}
}

func (m *Manager) downloadURLForTest(it Item) string { return m.assetURL(it) }

// ---------- 通用文件/匹配工具 ----------

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func dirHasFiles(dir string) bool {
	if !isDir(dir) {
		return false
	}
	found := false
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			found = true
			return io.EOF
		}
		return nil
	})
	return found
}

func listRegularFiles(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(dir, path)
		if rerr == nil {
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func matchBinPatterns(patterns []string, name string) bool {
	low := strings.ToLower(name)
	for _, p := range patterns {
		if ok, _ := filepath.Match(p, low); ok {
			return true
		}
	}
	return false
}

// findPrimary 在 dir 下找预期文件：先相对路径精确匹配，再直接子项，最后递归（≤7 层）。
func findPrimary(dir string, bins []string) string {
	if strings.TrimSpace(dir) == "" || !isDir(dir) || len(bins) == 0 {
		return ""
	}
	var patterns []string
	for _, b := range bins {
		b = strings.ReplaceAll(strings.TrimSpace(b), "\\", "/")
		if b == "" {
			continue
		}
		if strings.Contains(b, "/") && !strings.ContainsAny(b, "*?") {
			p := filepath.Join(dir, filepath.FromSlash(b))
			if isFile(p) {
				return p
			}
		}
		base := filepath.Base(b)
		if base != "" && base != "." {
			patterns = append(patterns, strings.ToLower(base))
		}
	}
	if len(patterns) == 0 {
		return ""
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if matchBinPatterns(patterns, e.Name()) {
				p := filepath.Join(dir, e.Name())
				if isFile(p) {
					return p
				}
			}
		}
	}
	var found []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			rel, rerr := filepath.Rel(dir, path)
			if rerr == nil && rel != "." && strings.Count(rel, string(os.PathSeparator)) > 7 {
				return filepath.SkipDir
			}
			return nil
		}
		if matchBinPatterns(patterns, d.Name()) {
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

func findInstallerFile(dest, original string) string {
	if !isDir(dest) {
		return ""
	}
	if original != "" {
		p := filepath.Join(dest, original)
		if isFile(p) {
			return p
		}
	}
	if original == "" {
		return ""
	}
	var found string
	_ = filepath.WalkDir(dest, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.EqualFold(d.Name(), original) {
			found = path
			return io.EOF
		}
		return nil
	})
	return found
}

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

func humanSize(n int64) string {
	if n <= 0 {
		return "大小未知"
	}
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
