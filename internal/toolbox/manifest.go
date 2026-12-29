// Package toolbox 是「工具配置箱」：对 Release 备份的 36 个推荐工具做
// 纯确定性（不经过模型）的检测、部署、验活与按需下载补装。
//
// 设计（阶段 21）：
//   - 清单内嵌 manifest.json：36 项（逆向 11 / 修改 3 / 游戏 9 / 编译 5 /
//     运环 4 / 系统 4），每项含 Release tag、资产名、原始文件名、大小、
//     SHA-256、类型、检测规则与验活参数；
//   - 部署目录固定为 <root>/<cat_slug>/<id>/（root=<DataDir>/tools_recommended），
//     不改系统 PATH / 注册表、不需要管理员（安装器类只下载保存，需用户手动安装）；
//   - 检测顺序：007 管理目录 → 已知系统位置 / PATH → 套件包含（Sysinternals）；
//   - 验活：能跑的跑版本命令（java/python/nasm/innoextract/gcc 等），
//     其余按 PE 头/文件存在校验；库/源码要求部署目录非空。
package toolbox

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed manifest.json
var manifestJSON []byte

// Item 是清单里的一项推荐工具。
type Item struct {
	ID           string   `json:"id"`
	Category     string   `json:"category"`
	CatSlug      string   `json:"cat_slug"`
	Name         string   `json:"name"`
	Title        string   `json:"title"`
	Desc         string   `json:"desc"`
	What         string   `json:"what"`      // 是什么工具（一句话定位）
	Functions    string   `json:"functions"` // 有什么功能
	Usage        string   `json:"usage"`     // 用来干嘛 / 典型用途
	Kind         string   `json:"kind"`      // portable | library | installer | suite
	ReleaseTag   string   `json:"release_tag"`
	Asset        string   `json:"asset"`
	Original     string   `json:"original"`
	Size         int64    `json:"size"`
	SHA256       string   `json:"sha256"`
	Bins         []string `json:"bins"`
	VerifyArgs   []string `json:"verify_args"`
	VersionMatch string   `json:"version_match"`
	SystemDetect string   `json:"system_detect"`
	BundleOf     string   `json:"bundle_of,omitempty"`
	BundleBin    string   `json:"bundle_bin,omitempty"`
}

// ItemStatus 是单项检测结果。
type ItemStatus struct {
	ID         string `json:"id"`
	Category   string `json:"category"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Desc       string `json:"desc"`
	What       string `json:"what"`
	Functions  string `json:"functions"`
	Usage      string `json:"usage"`
	Kind       string `json:"kind"`
	ReleaseTag string `json:"release_tag"`
	Asset      string `json:"asset"`
	Size       int64  `json:"size"`
	SHA256     string `json:"sha256"`
	// Status: ok（已部署且可调用）/ ok_bundled（随套件包含）/
	// library（库或源码已部署）/ missing / broken / downloaded（安装包已下载待安装）
	Status     string `json:"status"`
	Source     string `json:"source,omitempty"` // managed | system | bundled
	Path       string `json:"path,omitempty"`
	Detail     string `json:"detail"`
	CanInstall bool   `json:"can_install"`
	NeedsAdmin bool   `json:"needs_admin,omitempty"`
}

// Summary 是各状态计数。
type Summary struct {
	Total      int `json:"total"`
	OK         int `json:"ok"`
	Bundled    int `json:"ok_bundled"`
	Library    int `json:"library"`
	Missing    int `json:"missing"`
	Broken     int `json:"broken"`
	Downloaded int `json:"downloaded"`
}

// Report 是一次检测报告（GET /toolbox/check）。
type Report struct {
	Time       string       `json:"time"`
	Root       string       `json:"root"`
	Categories []string     `json:"categories"`
	Summary    Summary      `json:"summary"`
	Items      []ItemStatus `json:"items"`
	Installing bool         `json:"installing,omitempty"`
}

// Event 是下载/部署进度事件（SSE type=toolbox）。
type Event struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Stage   string `json:"stage"` // start|download|extract|verify|done|fail|skip|complete
	Message string `json:"message"`
	Percent int    `json:"percent,omitempty"`
	OK      bool   `json:"ok,omitempty"`
}

// InstallOptions 控制一次安装任务。
type InstallOptions struct {
	IDs        []string
	AllMissing bool // 补齐所有缺失/损坏的便携与库工具（不含安装器类）
	All        bool // 一键安装全部缺失/损坏/待安装的工具（含安装器类的静默安装；需要管理员）
	// DownloadOnly 只下载安装包（针对安装器类；非安装器类仍正常部署）。
	DownloadOnly bool
	Progress     func(Event)
}

// InstallResult 汇总一次安装任务。
type InstallResult struct {
	Attempted int      `json:"attempted"`
	Installed int      `json:"installed"`
	Failed    int      `json:"failed"`
	Skipped   int      `json:"skipped"`
	Errors    []string `json:"errors,omitempty"`
}

// loadDefaultItems 解析内嵌清单。
func loadDefaultItems() ([]Item, error) {
	var items []Item
	if err := json.Unmarshal(manifestJSON, &items); err != nil {
		return nil, fmt.Errorf("toolbox manifest: %w", err)
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("toolbox manifest: empty")
	}
	return items, nil
}
