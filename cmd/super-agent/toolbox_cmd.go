package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"007-super-agent/internal/config"
	"007-super-agent/internal/toolbox"
)

type toolboxFlags struct {
	jsonOut      bool
	allMissing   bool
	all          bool
	downloadOnly bool
	yes          bool
	dataDir      string
	envFile      string
	ids          []string
}

// parseToolboxFlags 手动解析参数：支持工具 id 与 flag 任意顺序混排
// （Go flag 包遇到第一个非 flag 参数就停止解析，会把后面的 --data-dir 当成 id）。
func parseToolboxFlags(rest []string, dataDirFlag string) toolboxFlags {
	opt := toolboxFlags{dataDir: dataDirFlag}
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case a == "--json" || a == "-json":
			opt.jsonOut = true
		case a == "--missing" || a == "-missing":
			opt.allMissing = true
		case a == "--all" || a == "-all":
			opt.all = true
		case a == "--download-only" || a == "-download-only":
			opt.downloadOnly = true
		case a == "--yes" || a == "-y" || a == "--yes=true":
			opt.yes = true
		case a == "--data-dir" || a == "-data-dir":
			if i+1 < len(rest) {
				opt.dataDir = rest[i+1]
				i++
			}
		case strings.HasPrefix(a, "--data-dir="):
			opt.dataDir = strings.TrimPrefix(a, "--data-dir=")
		case strings.HasPrefix(a, "-data-dir="):
			opt.dataDir = strings.TrimPrefix(a, "-data-dir=")
		case a == "--env-file" || a == "-env-file":
			if i+1 < len(rest) {
				opt.envFile = rest[i+1]
				i++
			}
		case strings.HasPrefix(a, "--env-file="):
			opt.envFile = strings.TrimPrefix(a, "--env-file=")
		case strings.HasPrefix(a, "-env-file="):
			opt.envFile = strings.TrimPrefix(a, "-env-file=")
		case strings.HasPrefix(a, "-"):
			fmt.Fprintf(os.Stderr, "toolbox: 未知参数 %s\n", a)
			os.Exit(2)
		default:
			opt.ids = append(opt.ids, a)
		}
	}
	return opt
}

// runToolboxCmd 是 `super-agent toolbox` 子命令（纯脚本功能，不经过模型）：
//
//	super-agent toolbox check [--json] [--data-dir DIR] [--env-file FILE]
//	super-agent toolbox install <id...> [--missing|--all] [--download-only] [--json]
//
// check：检测 Release 备份的 36 个推荐工具是否已部署/可调用；
// install：指定 id 安装；--missing 补齐缺失/损坏的便携与库类工具（不含安装器类）；
// --all 一键安装全部缺失/损坏/待安装的工具（含安装器类的静默安装，需要管理员权限）。
func runToolboxCmd(args []string, dataDirFlag string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "用法: super-agent toolbox check [--json] | install <id...> [--missing|--all] [--download-only] [--json]")
		os.Exit(2)
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]
	opt := parseToolboxFlags(rest, dataDirFlag)
	if opt.envFile != "" {
		config.ApplyEnvFile(opt.envFile)
	}
	_, dDir := loadCmdConfig(opt.dataDir)
	mgr := toolbox.NewManager(filepath.Join(dDir, "tools_recommended"))
	mgr.Activate()
	switch sub {
	case "check":
		rep := mgr.Check(context.Background())
		if opt.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(rep)
			return
		}
		fmt.Printf("工具配置箱检测：共 %d 项 · 可用 %d · 随套件 %d · 库/源码 %d · 已下载安装包 %d · 缺失 %d · 异常 %d\n",
			rep.Summary.Total, rep.Summary.OK, rep.Summary.Bundled, rep.Summary.Library,
			rep.Summary.Downloaded, rep.Summary.Missing, rep.Summary.Broken)
		for _, st := range rep.Items {
			line := fmt.Sprintf("[%-10s] %s · %s", st.Status, st.Category, st.Title)
			if st.Path != "" {
				line += " — " + st.Path
			}
			if st.Detail != "" {
				line += "（" + st.Detail + "）"
			}
			fmt.Println(line)
		}
	case "install":
		if len(opt.ids) == 0 && !opt.allMissing && !opt.all {
			fmt.Fprintln(os.Stderr, "toolbox install: 需要指定工具 id，或使用 --missing / --all")
			os.Exit(2)
		}
		if opt.all && !opt.downloadOnly && !toolbox.IsElevated() {
			fmt.Fprintln(os.Stderr, "toolbox install --all 需要管理员权限：请运行 007 安装目录下的 install-all-tools.bat（只需一次 UAC 授权），或以管理员身份运行；只装便携/库工具可用 --missing。")
			os.Exit(2)
		}
		res := mgr.Install(context.Background(), toolbox.InstallOptions{
			IDs:          opt.ids,
			AllMissing:   opt.allMissing,
			All:          opt.all,
			DownloadOnly: opt.downloadOnly,
			Progress: func(ev toolbox.Event) {
				if !opt.jsonOut && ev.Message != "" {
					fmt.Fprintf(os.Stderr, "[toolbox] %s\n", ev.Message)
				}
			},
		})
		if opt.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(res)
		} else {
			fmt.Printf("安装完成：尝试 %d · 成功 %d · 失败 %d · 跳过 %d\n", res.Attempted, res.Installed, res.Failed, res.Skipped)
			for _, e := range res.Errors {
				fmt.Fprintln(os.Stderr, "  失败："+e)
			}
		}
		if res.Failed > 0 {
			os.Exit(2)
		}
	default:
		fmt.Fprintf(os.Stderr, "toolbox: 未知子命令 %q（支持 check / install）\n", sub)
		os.Exit(2)
	}
}
