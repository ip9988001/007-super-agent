package toolenv

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"007-super-agent/internal/nativetools"
	"007-super-agent/internal/sysenv"
)

// Check 是 doctor 的一条检查结果。
type Check struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"` // ok | fixed | missing | error
	Detail string `json:"detail"`
	Action string `json:"action,omitempty"` // auto_install | user_action
	Path   string `json:"path,omitempty"`
}

// Report 是一次环境自检结果。
type Report struct {
	Time    string         `json:"time"`
	GOOS    string         `json:"goos"`
	WorkDir string         `json:"work_dir,omitempty"`
	OK        bool `json:"ok"`
	Repairing bool `json:"repairing,omitempty"`
	Summary   string         `json:"summary"`
	Counts  map[string]int `json:"counts"`
	Checks  []Check        `json:"checks"`
	Missing []string       `json:"missing,omitempty"`
}

// DoctorOptions 控制 doctor 行为。
type DoctorOptions struct {
	WorkDir  string
	Fix      bool // true：自动补装缺失且可安装的组件
	Progress func(Event)
}

// Doctor 做真实能力探测（不是只看变量名）：
//   - env-path：PATH 是否存在（大小写不敏感；真缺失则用系统默认兜底）；
//   - exec-probe：用实际子进程环境启动 echo（能跑才算基础执行链正常）；
//   - native-probe：进程内原生工具 ls（不依赖 shell）；
//   - workspace：工作区可写；
//   - component:*：Git Bash / Python / Node 是否可用（缺失时可自动补装）。
func (m *Manager) Doctor(ctx context.Context, opts DoctorOptions) Report {
	if ctx == nil {
		ctx = context.Background()
	}
	workDir := strings.TrimSpace(opts.WorkDir)
	rep := Report{
		Time:    time.Now().UTC().Format(time.RFC3339),
		GOOS:    m.GOOS,
		WorkDir: workDir,
		Counts:  map[string]int{"ok": 0, "fixed": 0, "missing": 0, "error": 0},
	}
	add := func(c Check) {
		rep.Checks = append(rep.Checks, c)
		rep.Counts[c.Status]++
	}

	// 1) 环境变量 / PATH（大小写不敏感 + 真缺失兜底）。
	before := os.Environ()
	beforeVal, beforeKey, hadPath := sysenv.Lookup(before, "PATH")
	hadPath = hadPath && strings.TrimSpace(beforeVal) != ""
	hadProfile := sysenv.HasNonEmpty(before, "USERPROFILE")
	changed := sysenv.EnsureProcessBasics(m.GOOS)
	pathVal, pathKey, hasPath := sysenv.Lookup(os.Environ(), "PATH")
	hasPath = hasPath && strings.TrimSpace(pathVal) != ""
	profileOK := sysenv.HasNonEmpty(os.Environ(), "USERPROFILE")
	switch {
	case !hasPath:
		add(Check{ID: "env-path", Title: "基础环境变量 PATH", Status: "error",
			Detail: "PATH 缺失且系统默认兜底也失败", Action: "user_action"})
	case !hadPath:
		detail := "PATH 缺失，已用系统默认路径兜底"
		if m.GOOS == "windows" && !hadProfile && profileOK {
			detail += "；USERPROFILE 已由 HOME/HOMEDRIVE 兜底"
		}
		add(Check{ID: "env-path", Title: "基础环境变量 PATH", Status: "fixed", Detail: detail})
	case m.GOOS == "windows" && !hadProfile && profileOK:
		add(Check{ID: "env-path", Title: "基础环境变量 PATH", Status: "fixed",
			Detail: fmt.Sprintf("PATH 存在（键名 %s）；USERPROFILE 缺失，已由 HOME/HOMEDRIVE 兜底", beforeKey)})
	default:
		detail := fmt.Sprintf("PATH 存在（键名 %s，%d 个目录）", pathKey, len(sysenv.PathList(os.Environ(), m.GOOS)))
		if changed {
			detail = fmt.Sprintf("PATH 存在（键名 %s）；已做基础环境兜底", beforeKey)
		}
		add(Check{ID: "env-path", Title: "基础环境变量 PATH", Status: "ok", Detail: detail})
	}

	// 2) 真实子进程探测：cmd /c echo（Windows）或 sh -c echo（Unix）。
	probeEnv := sysenv.PrepareRuntimeEnv(os.Environ(), m.BinDirs(), m.GOOS)
	if err := probeExec(ctx, probeEnv, m.GOOS); err != nil {
		add(Check{ID: "exec-probe", Title: "子进程启动探测（echo）", Status: "error",
			Detail: "无法启动探测进程：" + err.Error(), Action: "user_action"})
	} else {
		add(Check{ID: "exec-probe", Title: "子进程启动探测（echo）", Status: "ok",
			Detail: "已实际启动子进程并拿到 echo 输出"})
	}

	// 3) 进程内原生工具探测（不依赖 shell；即使外部环境异常也应可用）。
	if workDir == "" {
		workDir = "."
	}
	if _, stderr, code := nativetools.Dispatch(ctx, "ls", []string{"."}, workDir); code != 0 {
		add(Check{ID: "native-probe", Title: "进程内原生工具（ls）", Status: "error",
			Detail: fmt.Sprintf("原生 ls 失败（exit %d）：%s", code, truncate(strings.TrimSpace(stderr), 160)), Action: "user_action"})
	} else {
		add(Check{ID: "native-probe", Title: "进程内原生工具（ls）", Status: "ok",
			Detail: "进程内 ls 正常（不依赖 shell/PATH）"})
	}

	// 4) 工作区可写。
	if strings.TrimSpace(opts.WorkDir) == "" {
		add(Check{ID: "workspace", Title: "工作区可写", Status: "ok", Detail: "未显式配置工作区，跳过写入检查"})
	} else {
		info, err := os.Stat(workDir)
		switch {
		case err != nil || !info.IsDir():
			add(Check{ID: "workspace", Title: "工作区可写", Status: "error",
				Detail: fmt.Sprintf("工作区目录不存在或不是目录：%s", workDir), Action: "user_action", Path: workDir})
		default:
			tmp := filepath.Join(workDir, fmt.Sprintf(".007-doctor-%d.tmp", os.Getpid()))
			werr := os.WriteFile(tmp, []byte("ok"), 0o600)
			if werr == nil {
				_ = os.Remove(tmp)
				add(Check{ID: "workspace", Title: "工作区可写", Status: "ok", Detail: "已实际写入并清理临时文件", Path: workDir})
			} else {
				add(Check{ID: "workspace", Title: "工作区可写", Status: "error",
					Detail: fmt.Sprintf("工作区不可写：%v", werr), Action: "user_action", Path: workDir})
			}
		}
	}

	// 5) 运行时组件（Git Bash / Python / Node）及按需自动补装。
	seen := map[string]bool{}
	ids := append([]string(nil), CoreComponentIDs...)
	for i := range m.Components {
		ids = append(ids, m.Components[i].ID)
	}
	for _, id := range ids {
		id = sysenv.NormalizeToolName(id)
		if seen[id] {
			continue
		}
		seen[id] = true
		spec := m.spec(id)
		if spec == nil {
			continue
		}
		title := "运行时：" + spec.Title
		checkID := "component:" + spec.ID
		if p, src, ok := m.Resolve(spec.ID); ok {
			from := "系统已安装"
			if src == "managed" {
				from = "007 工具目录"
			}
			add(Check{ID: checkID, Title: title, Status: "ok", Path: p,
				Detail: fmt.Sprintf("可用（%s，v%s）：%s", from, spec.Version, p)})
			continue
		}
		if opts.Fix && m.installable(spec) {
			p, installed, err := m.Ensure(ctx, spec.ID, opts.Progress)
			if err != nil {
				add(Check{ID: checkID, Title: title, Status: "error",
					Detail: err.Error(), Action: "user_action"})
				continue
			}
			st := "ok"
			detail := fmt.Sprintf("可用的系统/已有版本：%s", p)
			if installed {
				st = "fixed"
				detail = fmt.Sprintf("已自动补装到 007 工具目录：%s", p)
			}
			add(Check{ID: checkID, Title: title, Status: st, Path: p, Detail: detail})
			continue
		}
		missing := Check{ID: checkID, Title: title, Status: "missing"}
		if m.installable(spec) {
			missing.Action = "auto_install"
			missing.Detail = fmt.Sprintf("未找到 v%s；任务执行需要时会自动补装到 %s，也可点「自动修复」", spec.Version, m.installDir(spec))
		} else {
			missing.Action = "user_action"
			missing.Detail = fmt.Sprintf("未找到；当前系统（%s/%s）没有自动安装源，请用系统包管理器安装", m.GOOS, m.GOARCH)
		}
		rep.Missing = append(rep.Missing, spec.ID)
		add(missing)
	}

	rep.OK = rep.Counts["error"] == 0
	rep.Summary = fmt.Sprintf("正常 %d · 已修复 %d · 缺失 %d · 错误 %d",
		rep.Counts["ok"], rep.Counts["fixed"], rep.Counts["missing"], rep.Counts["error"])
	return rep
}

func probeExec(ctx context.Context, env []string, goos string) error {
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if goos == "windows" {
		cmd = exec.CommandContext(cctx, "cmd.exe", "/c", "echo 007-env-ok")
	} else {
		cmd = exec.CommandContext(cctx, "sh", "-c", "echo 007-env-ok")
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v（%s）", err, truncate(strings.TrimSpace(string(out)), 160))
	}
	if !strings.Contains(string(out), "007-env-ok") {
		return fmt.Errorf("输出异常：%q", truncate(strings.TrimSpace(string(out)), 120))
	}
	return nil
}
