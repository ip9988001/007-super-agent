package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"007-super-agent/internal/config"
	"007-super-agent/internal/executor"
	"007-super-agent/internal/gateway"
	"007-super-agent/internal/heartbeat"
	"007-super-agent/internal/ledger"
	"007-super-agent/internal/llm"
	"007-super-agent/internal/memory"
	"007-super-agent/internal/registry"
	"007-super-agent/internal/selfevolve"
	"007-super-agent/internal/watchdog"
	"007-super-agent/internal/winservice"
)

// dispatchOneShot 分发 L3 的一次性子命令（计划任务 / 健康门 / 任务计划生成）。
// 返回 true 表示已识别并执行（调用方直接 return）。
func dispatchOneShot(cmd string, args []string, dataDirFlag string) bool {
	switch strings.ToLower(strings.TrimSpace(cmd)) {
	case "doctor":
		runDoctorCmd(args, dataDirFlag)
	case "toolbox":
		runToolboxCmd(args, dataDirFlag)
	case "ledger-backup":
		runLedgerBackupCmd(args, dataDirFlag)
	case "refine-run":
		runRefineCmd(args, dataDirFlag)
	case "selfevolve-run":
		runSelfEvolveCmd(args, dataDirFlag)
	case "watchdog-run":
		runWatchdogCmd(args, dataDirFlag)
	case "heartbeat-run":
		runHeartbeatCmd(args, dataDirFlag)
	case "health-gate":
		runHealthGateCmd(args)
	case "task-plan":
		runTaskPlanCmd(args)
	default:
		return false
	}
	return true
}

// externalSchedulerEnabled 报告是否由外部计划任务（Windows Task Scheduler）
// 接管每日定时任务：SUPER_AGENT_EXTERNAL_SCHEDULER=1/true/yes/on（.env 或进程环境）。
// 为 true 时守护进程内的 registry-sync / refine / selfevolve / backup 循环全部不启动，
// 一次性子命令是唯一执行者，避免双跑竞态；默认（未设置）保持原有的进程内循环。
func externalSchedulerEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SUPER_AGENT_EXTERNAL_SCHEDULER"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// loadCmdConfig 是 oneshot 子命令共用的配置加载：Load → 可选的 --data-dir 覆盖 →
// ApplyEnvFile（Windows 把 .env 键注入进程环境，Unix no-op）。
func loadCmdConfig(dataDir string) (*config.Config, string) {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if dataDir != "" {
		cfg.DataDir = dataDir
	}
	config.ApplyEnvFile(cfg.EnvFile)
	dDir := cfg.ResolveDataDir()
	if err := os.MkdirAll(dDir, 0o700); err != nil {
		log.Fatalf("mkdir data dir %s: %v", dDir, err)
	}
	return cfg, dDir
}

// runLedgerBackupCmd 是 `super-agent ledger-backup` 子命令（计划任务 sa007-backup，
// 每日 03:30）：一次性热备 ledger.db 到 <data>/backups/ledger-YYYYMMDD.db，留 7 天，
// 成功后写 backup_last 标记（与进程内 BackupLoop 同口径）。跑完退出。
func runLedgerBackupCmd(args []string, dataDirFlag string) {
	fs := flag.NewFlagSet("ledger-backup", flag.ExitOnError)
	dataDir := fs.String("data-dir", dataDirFlag, "数据目录（覆盖配置）")
	_ = fs.Parse(args)
	_, dDir := loadCmdConfig(*dataDir)
	dbPath := filepath.Join(dDir, "ledger.db")
	led, err := ledger.Open(dbPath)
	if err != nil {
		log.Fatalf("ledger open %s: %v", dbPath, err)
	}
	defer ledger.Close(led)
	wd := watchdog.New(led, dbPath, nil)
	path, err := wd.BackupLedgerOnce(context.Background(), dDir)
	if err != nil {
		log.Fatalf("ledger-backup: %v", err)
	}
	log.Printf("ledger-backup done: %s", path)
}

// runRefineCmd 是 `super-agent refine-run` 子命令（计划任务 sa007-refine，每日 04:00）：
// 一次性精炼前一天的 L1 日志进 Wiki（与 RefineLoop 调同一个 RefineDaily）。
// 影子模式拒绝执行（精炼会真写 Wiki）；缺模型密钥直接报错退出。
func runRefineCmd(args []string, dataDirFlag string) {
	fs := flag.NewFlagSet("refine-run", flag.ExitOnError)
	dataDir := fs.String("data-dir", dataDirFlag, "数据目录（覆盖配置）")
	date := fs.String("date", "", "精炼的 L1 日期 YYYY-MM-DD（默认北京时间昨天）")
	_ = fs.Parse(args)
	cfg, dDir := loadCmdConfig(*dataDir)
	if cfg.Shadow {
		log.Fatalf("refine-run: 影子模式不精炼（精炼会真写 Wiki）")
	}
	apiKey, hasKey := llm.ResolveAPIKey()
	if !hasKey {
		log.Fatalf("refine-run: 缺 DEEPSEEK_API_KEY（环境变量或 .env）")
	}
	day := *date
	if day == "" {
		loc, lerr := time.LoadLocation("Asia/Shanghai")
		if lerr != nil {
			loc = time.FixedZone("CST", 8*3600)
		}
		day = time.Now().In(loc).AddDate(0, 0, -1).Format("2006-01-02")
	}
	dbPath := filepath.Join(dDir, "ledger.db")
	led, err := ledger.Open(dbPath)
	if err != nil {
		log.Fatalf("ledger open %s: %v", dbPath, err)
	}
	defer ledger.Close(led)
	mem, err := memory.Open(filepath.Join(dDir, "memory"))
	if err != nil {
		log.Fatalf("memory open: %v", err)
	}
	sessionID := newSessionID()
	lc := llm.New(cfg.WorkerModel, apiKey)
	lc.Ledger = led
	lc.SessionID = sessionID
	lc.DataDir = dDir
	wd := watchdog.New(led, dbPath, nil)
	res, err := wd.RefineDaily(context.Background(), mem, day, lc.RefineL1)
	if err != nil {
		log.Fatalf("refine-run: %v", err)
	}
	if err := watchdog.MarkRefineDone(dDir); err != nil {
		log.Printf("refine-run: 写标记文件失败: %v", err)
	}
	log.Printf("refine-run done: date=%s lines=%d written=%d failed=%d skipped=%v",
		res.Date, res.Lines, res.Written, res.Failed, res.Skipped)
}

// runSelfEvolveCmd 是 `super-agent selfevolve-run` 子命令（计划任务 sa007-selfevolve，
// 每日 04:30）：一次性自查 + 锻造（有模型时）+ 周日每周重建。日期 marker 当天已跑过
// 的项自动跳过（与进程内循环同一套 marker，不会双跑）。
func runSelfEvolveCmd(args []string, dataDirFlag string) {
	fs := flag.NewFlagSet("selfevolve-run", flag.ExitOnError)
	dataDir := fs.String("data-dir", dataDirFlag, "数据目录（覆盖配置）")
	date := fs.String("date", "", "自查日期 YYYY-MM-DD（默认北京时间今天）")
	shadowFlag := fs.Bool("shadow", false, "影子模式：只记本应跑，不执行")
	_ = fs.Parse(args)
	cfg, dDir := loadCmdConfig(*dataDir)
	shadow := cfg.Shadow || *shadowFlag
	if shadow && os.Getenv("ALLOW_SHADOW") != "1" {
		log.Fatalf("selfevolve-run: shadow mode enabled, refusing to run in production (set ALLOW_SHADOW=1 to allow)")
	}
	dbPath := filepath.Join(dDir, "ledger.db")
	led, err := ledger.Open(dbPath)
	if err != nil {
		log.Fatalf("ledger open %s: %v", dbPath, err)
	}
	defer ledger.Close(led)
	reg, err := registry.Load(dDir)
	if err != nil {
		log.Fatalf("registry load: %v", err)
	}
	mem, err := memory.Open(filepath.Join(dDir, "memory"))
	if err != nil {
		log.Fatalf("memory open: %v", err)
	}
	sessionID := newSessionID()
	var lc *llm.Client
	var reviewFn selfevolve.ReviewFunc
	if apiKey, hasKey := llm.ResolveAPIKey(); hasKey {
		lc = llm.New(cfg.WorkerModel, apiKey)
		lc.Ledger = led
		lc.SessionID = sessionID
		lc.DataDir = dDir
		reviewFn = lc.ReviewSelfEvolve
	} else if !shadow {
		log.Fatalf("selfevolve-run: 缺 DEEPSEEK_API_KEY（环境变量或 .env）")
	}
	se := selfevolve.New(led, reg, mem, dDir, sessionID, reviewFn, shadow)
	if !shadow && lc != nil {
		ex := &executor.Executor{Ledger: led}
		se.Forge = newForgePipeline(dDir, reg, led, ex, lc, sessionID, cfg.ForgeDailyBudgetMilli)
	}
	now := time.Now()
	if d := strings.TrimSpace(*date); d != "" {
		loc, lerr := time.LoadLocation("Asia/Shanghai")
		if lerr != nil {
			loc = time.FixedZone("CST", 8*3600)
		}
		parsed, perr := time.ParseInLocation("2006-01-02", d, loc)
		if perr != nil {
			log.Fatalf("selfevolve-run: --date %q 不是 YYYY-MM-DD: %v", d, perr)
		}
		now = parsed.Add(12 * time.Hour)
	}
	if err := se.RunOnce(context.Background(), now); err != nil {
		log.Fatalf("selfevolve-run: %v", err)
	}
	log.Printf("selfevolve-run done: date=%s shadow=%v", now.Format("2006-01-02"), shadow)
}

// runWatchdogCmd 是 `super-agent watchdog-run` 子命令（计划任务 sa007-watchdog，
// 每 5 分钟）：一次性扫 ledger.db，把超期未终态的 RUNNING 行置 TIMEOUT 并补失败回执
// （与 cmd/gateway-watchdog 调同一个 gateway.WatchdogSweep）。
func runWatchdogCmd(args []string, dataDirFlag string) {
	fs := flag.NewFlagSet("watchdog-run", flag.ExitOnError)
	dataDir := fs.String("data-dir", dataDirFlag, "数据目录（覆盖配置）")
	_ = fs.Parse(args)
	_, dDir := loadCmdConfig(*dataDir)
	abs, err := filepath.Abs(dDir)
	if err != nil {
		log.Fatalf("watchdog-run: 数据目录解析失败: %v", err)
	}
	led, err := ledger.Open(filepath.Join(abs, "ledger.db"))
	if err != nil {
		log.Fatalf("watchdog-run: 打开账本失败: %v", err)
	}
	defer ledger.Close(led)
	timedOut, recovered, err := gateway.WatchdogSweep(led, abs, time.Now())
	if err != nil {
		log.Fatalf("watchdog-run: 扫卡失败: %v", err)
	}
	log.Printf("watchdog-run: timeout=%d recovered=%d", timedOut, recovered)
}

// probeGateway 探一次网关是不是活的：GET http://<listen>/sessions 返回 200。
// listen 里是 0.0.0.0 / :: / 空主机时改连 127.0.0.1。
func probeGateway(listen string) bool {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return false
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	url := "http://" + net.JoinHostPort(host, port) + "/sessions"
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// runHeartbeatCmd 是 `super-agent heartbeat-run` 子命令（计划任务 sa007-heartbeat，
// 每 5 分钟）：写 <data>/heartbeat.json（时间戳 + 版本 + PID + 网关探活结果）。
// 网关探活失败也照常写文件（gateway_ok=false），只记日志，退出码 0。
func runHeartbeatCmd(args []string, dataDirFlag string) {
	fs := flag.NewFlagSet("heartbeat-run", flag.ExitOnError)
	dataDir := fs.String("data-dir", dataDirFlag, "数据目录（覆盖配置）")
	listen := fs.String("listen", "", "网关监听地址（覆盖配置，用于探活）")
	noProbe := fs.Bool("no-probe", false, "只写心跳文件，不探网关")
	_ = fs.Parse(args)
	cfg, dDir := loadCmdConfig(*dataDir)
	if *listen != "" {
		cfg.ListenAddr = *listen
	}
	ok := false
	if !*noProbe {
		ok = probeGateway(cfg.ListenAddr)
	}
	rec := heartbeat.NewRecord(Version, cfg.ListenAddr, ok)
	path, err := heartbeat.Write(dDir, rec)
	if err != nil {
		log.Fatalf("heartbeat-run: %v", err)
	}
	log.Printf("heartbeat-run: wrote %s gateway_ok=%v listen=%s", path, ok, cfg.ListenAddr)
}

// runHealthGateCmd 是 `super-agent health-gate` 子命令（升级回滚脚本用）：
// 在 --timeout 秒内轮询网关健康（GET /sessions 与 GET / 均 200）。
// 退出码：0 健康（commit）；3 不健康（rollback）；2 参数错误。
func runHealthGateCmd(args []string) {
	fs := flag.NewFlagSet("health-gate", flag.ExitOnError)
	url := fs.String("url", "http://127.0.0.1:6262", "网关地址，如 http://127.0.0.1:6262")
	timeout := fs.Int("timeout", 30, "健康等待秒数")
	interval := fs.Duration("interval", time.Second, "探测间隔")
	_ = fs.Parse(args)
	client := &http.Client{Timeout: 5 * time.Second}
	d, err := winservice.DecideUpgrade(context.Background(),
		time.Duration(*timeout)*time.Second, *interval,
		winservice.HTTPHealth(*url, client))
	if d == winservice.DecisionCommit {
		fmt.Printf("health-gate: OK %s (GET /sessions + / = 200)\n", *url)
		return
	}
	fmt.Fprintf(os.Stderr, "health-gate: UNHEALTHY %s: %v\n", *url, err)
	os.Exit(3)
}
