package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"007-super-agent/internal/schedule"
)

// runTaskPlanCmd 是 `super-agent task-plan` 子命令：输出 Windows 计划任务定义 JSON
// （任务名 / 触发器 / cmd 包装脚本内容 / schtasks.exe 参数数组）。
// install/install-tasks.ps1 调它拿到计划再逐个执行 schtasks，参数生成逻辑
// 由 internal/schedule 的单元测试覆盖；本子命令只把 JSON 打到 stdout。
func runTaskPlanCmd(args []string) {
	fs := flag.NewFlagSet("task-plan", flag.ExitOnError)
	var o schedule.Options
	fs.StringVar(&o.Exe, "exe", "", "super-agent.exe 路径（必填）")
	fs.StringVar(&o.DataDir, "data-dir", "", "数据目录（必填）")
	fs.StringVar(&o.EnvFile, "env-file", "", ".env 路径（必填，写入包装脚本的 SUPER_AGENT_ENV）")
	fs.StringVar(&o.WrapperDir, "wrapper-dir", "", "cmd 包装脚本目录（默认 <exe 的上上级目录>\\tasks）")
	fs.StringVar(&o.WorkDir, "work-dir", "", "包装脚本 cd /d 的工作目录（默认 <exe 的上上级目录>）")
	fs.StringVar(&o.Prefix, "prefix", "sa007", "任务名前缀（任务名 = <prefix>-<kind>）")
	fs.StringVar(&o.RunAs, "run-as", "SYSTEM", "schtasks /RU 运行账户")
	fs.StringVar(&o.BackupTime, "backup-time", "03:30", "sa007-backup 每日触发时间 HH:MM")
	fs.StringVar(&o.RefineTime, "refine-time", "04:00", "sa007-refine 每日触发时间 HH:MM")
	fs.StringVar(&o.SelfEvolveTime, "selfevolve-time", "04:30", "sa007-selfevolve 每日触发时间 HH:MM")
	fs.StringVar(&o.RegistrySyncTime, "registry-sync-time", "04:10", "sa007-registry-sync 每日触发时间 HH:MM")
	fs.IntVar(&o.HeartbeatMinutes, "heartbeat-minutes", 5, "sa007-heartbeat / sa007-watchdog 重复间隔（分钟）")
	fs.BoolVar(&o.SkipRegistrySync, "skip-registry-sync", false, "不生成 sa007-registry-sync")
	_ = fs.Parse(args)

	plan, err := schedule.Plan(o)
	if err != nil {
		fmt.Fprintf(os.Stderr, "task-plan: %v\n", err)
		os.Exit(2)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(plan); err != nil {
		fmt.Fprintf(os.Stderr, "task-plan: %v\n", err)
		os.Exit(2)
	}
}
