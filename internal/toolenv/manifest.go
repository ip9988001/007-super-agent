// Package toolenv 负责 007 的运行环境自检（doctor）与便携运行时自动补装。
//
// 设计原则（阶段 17）：
//   - 自动安装只装到 007 自己的工具目录（<DataDir>\tools\<组件>\<版本>），
//     不改系统 PATH / 注册表、不需要管理员；
//   - 只认内置 allowlist 清单里的官方组件：固定版本、官方 URL、SHA-256、
//     体积上限；下载后先校验哈希再解压/安装，最后实跑 --version 验活；
//   - 同一组件并发补装只下载一份（single-flight），失败有冷却时间；
//   - 无法自动解决的（非 Windows、无网络/代理、企业策略）返回中文可执行提示；
//   - Master 级测试可用自定义 Components / HTTPClient 走本地 mock。
package toolenv

import "strings"

// Component 描述一个可自动补装的便携运行时。
type Component struct {
	ID          string   // 稳定 id：git-bash / python / node
	Title       string   // 展示名
	Version     string   // 固定版本（安装目录名也用这个）
	GOOS        string   // 适用系统（windows）
	GOARCH      string   // 适用架构（amd64）
	URLs        []string // 官方下载地址（按顺序回退）
	SHA256      string   // 固定 SHA-256（十六进制，大小写无关）
	SizeBytes   int64    // 预期体积（0=未知；用于超限保护提示）
	Archive     string   // zip | 7zexe | exe
	ExeArgs     []string // 7zexe/exe 静默参数，{DEST} 会替换为安装目录
	Bins        []string // 相对安装目录的候选路径；第一项是主可执行文件
	VerifyArgs  []string // 验活参数（如 --version）
	Note        string
}

// CoreComponentIDs 是首批自动补装的运行时（顺序即 doctor 展示顺序）。
var CoreComponentIDs = []string{"git-bash", "python", "node"}

// DefaultComponents 返回内置 allowlist（仅 Windows amd64 提供自动安装源）。
func DefaultComponents() []Component {
	return []Component{
		{
			ID: "git-bash", Title: "Git Bash (PortableGit)", Version: "2.56.1",
			GOOS: "windows", GOARCH: "amd64",
			URLs: []string{
				"https://github.com/git-for-windows/git/releases/download/v2.56.1.windows.1/PortableGit-2.56.1-64-bit.7z.exe",
			},
			SHA256:    "9DD04A608CEB5F6AB32A73709E0ECB159D211DA71B697C45FF81F6DD0C6B49C7",
			SizeBytes: 60125512,
			Archive:   "7zexe",
			ExeArgs:   []string{"-o{DEST}", "-y"},
			Bins:      []string{"bin/bash.exe", "cmd/git.exe"},
			VerifyArgs: []string{"--version"},
			Note:      "PortableGit 官方自解压包；提供 bash.exe 与 git.exe。",
		},
		{
			ID: "python", Title: "Python 3", Version: "3.11.2",
			GOOS: "windows", GOARCH: "amd64",
			URLs: []string{
				"https://www.python.org/ftp/python/3.11.2/python-3.11.2-embed-amd64.zip",
			},
			SHA256:    "8D7C49FFF390E626038458DAD32FAF2AD5F762D9966FB0B2383DCFC44DC6E403",
			SizeBytes: 10560465,
			Archive:   "zip",
			Bins:      []string{"python.exe"},
			VerifyArgs: []string{"--version"},
			Note:      "Python 官方 embeddable zip（纯解压、不写注册表/不受已装 Python 影响）；自动补 python3.exe 别名并启用 site-packages 目录。",
		},
		{
			ID: "node", Title: "Node.js", Version: "22.23.4",
			GOOS: "windows", GOARCH: "amd64",
			URLs: []string{
				"https://nodejs.org/dist/v22.23.4/node-v22.23.4-win-x64.zip",
			},
			SHA256:     "cbc74b5e0982c9dbb41525fd8fb5dcd32fbee237863f7829072f4639a1ce5f20",
			SizeBytes:  0,
			Archive:    "zip",
			Bins:       []string{"node.exe"},
			VerifyArgs: []string{"--version"},
			Note:       "Node 官方 win-x64.zip，含 npm/npx。",
		},
	}
}

func equalComponentID(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// DefaultComponent 返回清单里的组件定义（大小写不敏感）；找不到返回 nil。
func DefaultComponent(id string) *Component {
	for _, c := range DefaultComponents() {
		if equalComponentID(c.ID, id) {
			cc := c
			return &cc
		}
	}
	return nil
}
