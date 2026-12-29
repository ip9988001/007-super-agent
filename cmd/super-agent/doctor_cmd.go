package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"007-super-agent/internal/sysenv"
	"007-super-agent/internal/toolenv"
)

// runDoctorCmd 是 `super-agent doctor [--fix] [--json]` 子命令：
// 做真实能力自检（PATH/子进程 echo/原生 ls/工作区/运行时组件），--fix 自动补装
// 缺失的可安装组件（只装到 007 自己的工具目录）。核心检查有 error 时退出码 2。
func runDoctorCmd(args []string, dataDirFlag string) {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	fix := fs.Bool("fix", false, "自动补装缺失的核心运行时（Git Bash/Python/Node）")
	jsonOut := fs.Bool("json", false, "以 JSON 输出检查报告")
	dataDir := fs.String("data-dir", dataDirFlag, "数据目录（覆盖配置）")
	_ = fs.Parse(args)

	cfg, dDir := loadCmdConfig(*dataDir)
	// 基础环境兜底（PATH 真缺失用系统默认；Windows USERPROFILE 可从 HOME 回退）。
	if sysenv.EnsureProcessBasics(runtime.GOOS) {
		fmt.Fprintln(os.Stderr, "[doctor] 检测到基础环境变量缺失，已用系统默认值兜底")
	}
	mgr := toolenv.NewManager(filepath.Join(dDir, "tools"))
	mgr.Activate()
	workDir := cfg.ResolveWorkspaceDir()
	rep := mgr.Doctor(context.Background(), toolenv.DoctorOptions{
		WorkDir: workDir,
		Fix:     *fix,
		Progress: func(ev toolenv.Event) {
			if !*jsonOut {
				fmt.Fprintf(os.Stderr, "[doctor] %s\n", ev.Message)
			}
		},
	})
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		for _, c := range rep.Checks {
			fmt.Printf("[%-7s] %s — %s\n", strings.ToUpper(c.Status), c.Title, c.Detail)
		}
		fmt.Printf("doctor: %s (ok=%v)\n", rep.Summary, rep.OK)
	}
	if !rep.OK {
		os.Exit(2)
	}
}
