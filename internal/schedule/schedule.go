// Package schedule 生成 Windows 计划任务（Task Scheduler）的定义：
// 任务名、触发器、cmd 包装脚本内容（schtasks 没有 WorkingDirectory，用
// `cd /d` 包装 + 日志重定向）与 schtasks.exe 的完整参数数组。
//
// 平台无关的纯函数：install/install-tasks.ps1 调 `super-agent.exe task-plan`
// 拿这份 JSON 再逐个执行 schtasks；单元测试在 Linux / Windows 上都能跑，
// 不会真改系统计划任务。
package schedule

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// 任务种类（同时用作任务名后缀与日志文件名）。
const (
	KindBackup       = "backup"
	KindRefine       = "refine"
	KindSelfEvolve   = "selfevolve"
	KindRegistrySync = "registry-sync"
	KindHeartbeat    = "heartbeat"
	KindWatchdog     = "watchdog"
)

// Options 是计划任务生成的输入（来自 install-tasks.ps1 / super-agent task-plan）。
type Options struct {
	Exe              string `json:"exe"`
	DataDir          string `json:"data_dir"`
	EnvFile          string `json:"env_file"`
	WrapperDir       string `json:"wrapper_dir"`
	WorkDir          string `json:"work_dir"`
	Prefix           string `json:"prefix"`
	RunAs            string `json:"run_as"`
	BackupTime       string `json:"backup_time"`
	RefineTime       string `json:"refine_time"`
	SelfEvolveTime   string `json:"selfevolve_time"`
	RegistrySyncTime string `json:"registry_sync_time"`
	HeartbeatMinutes int    `json:"heartbeat_minutes"`
	SkipRegistrySync bool   `json:"skip_registry_sync"`
}

// Task 是一个计划任务的完整定义。
type Task struct {
	Name           string   `json:"name"`
	Kind           string   `json:"kind"`
	Trigger        string   `json:"trigger"` // DAILY | MINUTE
	Time           string   `json:"time,omitempty"`
	EveryMinutes   int      `json:"every_minutes,omitempty"`
	Wrapper        string   `json:"wrapper"`
	WrapperContent string   `json:"wrapper_content"`
	Log            string   `json:"log"`
	SchtasksArgs   []string `json:"schtasks_args"`
}

// TaskPlan 是一组计划任务。
type TaskPlan struct {
	Tasks []Task `json:"tasks"`
}

var hhmmRe = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

// winPath 把路径统一成 Windows 反斜杠形式（纯字符串处理，不依赖宿主机 OS）。
func winPath(p string) string {
	return strings.ReplaceAll(strings.TrimSpace(p), "/", `\`)
}

// winJoin 用反斜杠拼接路径（不依赖宿主机 filepath 语义）。
func winJoin(parts ...string) string {
	var b []string
	for _, p := range parts {
		p = strings.Trim(winPath(p), `\`)
		if p == "" {
			continue
		}
		b = append(b, p)
	}
	return strings.Join(b, `\`)
}

// winDir 返回 Windows 路径的父目录。
func winDir(p string) string {
	p = strings.TrimRight(winPath(p), `\`)
	i := strings.LastIndex(p, `\`)
	if i <= 0 {
		return ""
	}
	return p[:i]
}

// quoteIfNeeded 在参数含空白时用双引号包起来（schtasks /TR 需要）。
func quoteIfNeeded(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

func cmdEcho(args []string) string {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t&|<>^\"") {
			parts = append(parts, `"`+a+`"`)
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}

// Plan 校验输入并生成 6 个（或跳过 registry-sync 时 5 个）计划任务定义。
func Plan(o Options) (TaskPlan, error) {
	var out TaskPlan
	o.Exe = winPath(o.Exe)
	o.DataDir = winPath(o.DataDir)
	o.EnvFile = winPath(o.EnvFile)
	o.WrapperDir = winPath(o.WrapperDir)
	o.WorkDir = winPath(o.WorkDir)
	if o.Exe == "" {
		return out, errors.New("schedule: exe is required")
	}
	if o.DataDir == "" {
		return out, errors.New("schedule: data_dir is required")
	}
	if o.EnvFile == "" {
		return out, errors.New("schedule: env_file is required")
	}
	if o.Prefix == "" {
		o.Prefix = "sa007"
	}
	if o.RunAs == "" {
		o.RunAs = "SYSTEM"
	}
	if o.WrapperDir == "" {
		o.WrapperDir = winJoin(winDir(winDir(o.Exe)), "tasks")
	}
	if o.WorkDir == "" {
		o.WorkDir = winDir(winDir(o.Exe))
	}
	if o.BackupTime == "" {
		o.BackupTime = "03:30"
	}
	if o.RefineTime == "" {
		o.RefineTime = "04:00"
	}
	if o.SelfEvolveTime == "" {
		o.SelfEvolveTime = "04:30"
	}
	if o.RegistrySyncTime == "" {
		o.RegistrySyncTime = "04:10"
	}
	if o.HeartbeatMinutes == 0 {
		o.HeartbeatMinutes = 5
	}
	if o.HeartbeatMinutes < 1 || o.HeartbeatMinutes > 1440 {
		return out, fmt.Errorf("schedule: heartbeat_minutes=%d out of range 1..1440", o.HeartbeatMinutes)
	}
	for name, t := range map[string]string{
		"backup_time":        o.BackupTime,
		"refine_time":        o.RefineTime,
		"selfevolve_time":    o.SelfEvolveTime,
		"registry_sync_time": o.RegistrySyncTime,
	} {
		if !hhmmRe.MatchString(t) {
			return out, fmt.Errorf("schedule: %s=%q is not HH:MM (00:00-23:59)", name, t)
		}
	}
	for _, bad := range []string{`"`, "\r", "\n"} {
		if strings.Contains(o.Exe+o.DataDir+o.EnvFile+o.WrapperDir+o.WorkDir+o.Prefix+o.RunAs, bad) {
			return out, errors.New("schedule: paths/names must not contain quotes or newlines")
		}
	}

	daily := func(kind, at string) Task {
		return Task{
			Name:    o.Prefix + "-" + kind,
			Kind:    kind,
			Trigger: "DAILY",
			Time:    at,
		}
	}
	minute := func(kind string) Task {
		return Task{
			Name:         o.Prefix + "-" + kind,
			Kind:         kind,
			Trigger:      "MINUTE",
			EveryMinutes: o.HeartbeatMinutes,
		}
	}

	tasks := []Task{
		daily(KindBackup, o.BackupTime),
		daily(KindRefine, o.RefineTime),
		daily(KindSelfEvolve, o.SelfEvolveTime),
	}
	if !o.SkipRegistrySync {
		tasks = append(tasks, daily(KindRegistrySync, o.RegistrySyncTime))
	}
	tasks = append(tasks, minute(KindHeartbeat), minute(KindWatchdog))

	for i := range tasks {
		t := &tasks[i]
		var cmdArgs []string
		switch t.Kind {
		case KindBackup:
			cmdArgs = []string{"ledger-backup", "--data-dir", o.DataDir}
		case KindRefine:
			cmdArgs = []string{"refine-run", "--data-dir", o.DataDir}
		case KindSelfEvolve:
			cmdArgs = []string{"selfevolve-run", "--data-dir", o.DataDir}
		case KindRegistrySync:
			// 全局 --data-dir 必须在子命令之前（flag 包在第一个非 flag 处停止解析）。
			cmdArgs = []string{"--data-dir", o.DataDir, "registry-sync", "--missing"}
		case KindHeartbeat:
			cmdArgs = []string{"heartbeat-run", "--data-dir", o.DataDir}
		case KindWatchdog:
			cmdArgs = []string{"watchdog-run", "--data-dir", o.DataDir}
		default:
			return out, fmt.Errorf("schedule: unknown kind %q", t.Kind)
		}
		t.Wrapper = winJoin(o.WrapperDir, t.Name+".cmd")
		t.Log = winJoin(o.DataDir, "logs", "task-"+t.Kind+".log")
		logsDir := winJoin(o.DataDir, "logs")

		var b strings.Builder
		b.WriteString("@echo off\r\n")
		b.WriteString("setlocal\r\n")
		fmt.Fprintf(&b, "cd /d \"%s\"\r\n", o.WorkDir)
		fmt.Fprintf(&b, "set \"SUPER_AGENT_ENV=%s\"\r\n", o.EnvFile)
		fmt.Fprintf(&b, "set \"SUPER_AGENT_ENV_FILE=%s\"\r\n", o.EnvFile)
		fmt.Fprintf(&b, "if not exist \"%s\" mkdir \"%s\"\r\n", logsDir, logsDir)
		fmt.Fprintf(&b, "\"%s\" %s >> \"%s\" 2>&1\r\n", o.Exe, cmdEcho(cmdArgs), t.Log)
		b.WriteString("exit /b %ERRORLEVEL%\r\n")
		t.WrapperContent = b.String()

		args := []string{"/Create", "/TN", t.Name, "/SC", t.Trigger}
		if t.Trigger == "DAILY" {
			args = append(args, "/ST", t.Time)
		} else {
			args = append(args, "/MO", fmt.Sprintf("%d", t.EveryMinutes))
		}
		args = append(args, "/TR", quoteIfNeeded(t.Wrapper), "/RU", o.RunAs, "/RL", "HIGHEST", "/F")
		t.SchtasksArgs = args
	}

	out.Tasks = tasks
	return out, nil
}
