// Package config 是 007 超级 Agent 的环境配置加载（env.loader）。
//
// 设计依据（《超级Agent-全新设计方案》v1.5，第 7 轮）：
//   - 配置项 WORKER_MODEL，缺失给默认值并记一条
//     日志，绝不因缺配置拒绝启动。
//   - 配置文件只读路径、不读内容进日志：日志里只许出现键名，绝不出现值
//     （密钥、Token 只认键名，值永远不进日志、不进账本）。
//   - 查找顺序：$SUPER_AGENT_ENV → /etc/super-agent/.env → ./.env。
package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config 是全部环境配置。Defaults() 给出默认值；Load() 用 .env 覆盖。
type Config struct {
	WorkerModel string
	DataDir     string
	ListenAddr  string
	// MergeWindow：同 task_id 的信在这个窗口内合并（旧 waker 60 秒）。
	MergeWindow time.Duration
	// ForcedWake：首封等超过此时长强制处理，防饿死（旧 waker 180 秒）。
	ForcedWake time.Duration
	// Debounce：首封防抖（第 14 步 B-01）：无合并追加的孤信等满此时长
	// 即处理，不再干等 60 秒合并窗口；同 task_id 有追加信时仍等合并窗口。
	Debounce time.Duration
	// MaxPending：待处理队列上限，满了返回 503 并写水位告警。
	MaxPending int
	// Shadow：影子模式——收信、分诊照常走，执行只记“影子会跑什么”
	// 进 execution_ledger（状态 shadow），不真跑命令。由 SHADOW_MODE
	//（.env 或环境变量）或 --shadow 旗标打开。
	Shadow bool
	// EnvFile 是实际读到的配置文件路径（没读到为空）。
	EnvFile string
	// Missing 是走默认值补齐的键名（只有键名，没有值）。
	Missing []string
	// Warnings 是非致命提醒（只有键名/路径，没有值），如 .env 权限过松。
	Warnings []string
	// BackupEnabled：记忆自动备份开关（第 15 步），默认关；
	// 只在私密部署上显式打开（BACKUP_ENABLED=1）。
	BackupEnabled bool
	// BackupRepo：期望的私密仓库名 "owner/repo"，默认 DefaultRepo。
	BackupRepo string
	// BackupServerID：本机在 memories/ 下的子目录名；为空时取 hostname。
	BackupServerID string
	// BackupTokenKey：读 GitHub Token 的环境变量键名（只存键名）；
	// 默认 "GITHUB_API_TOKEN"，值在 .env（600 权限）里。
	BackupTokenKey string
	// BackupRepoDir：git 工作区（部署目录）；为空时取 DataDir 的父目录。
	BackupRepoDir string
	// ForgeDailyBudgetMilli：锻造当日预算上限（毫分；规格 §10 默认
	// 500 毫分 = ¥0.50/天）。由 .env 的 FORGE_DAILY_BUDGET_MILLI 或同名
	// 环境变量覆盖（与 SHADOW_MODE 同口径：文件先行，环境变量再覆盖）。
	// 2026-11-19 用户授权放开当日上限跑第 23 步验收：测试机 .env 临时
	// 设 3000（¥3.00），验收完删掉该行并重启，恢复默认 500。
	ForgeDailyBudgetMilli int64
	// Mode 是运行档位。运行时全局锁定为 unrestricted（全量破甲）：
	// Load 会忽略 .env / 进程环境里的 MODE 值并强制归一化为 unrestricted，
	// 不存在 safe 运行态；prompt/agent 里的 safe 分支仅供单元测试直接构造使用。
	Mode string
	// SubagentMaxDepth 是子智能体最大嵌套深度（默认 1：主智能体只能创建一层）。
	SubagentMaxDepth int
	// SubagentMaxActive 是每个 root 任务树共享的并发活跃子智能体上限（默认 8，
	// 满了直接拒绝，不排队）。由 SUBAGENT_MAX_DEPTH / SUBAGENT_MAX_ACTIVE 覆盖。
	SubagentMaxActive int
	// Rewrite 是入口改写档位：off / auto（默认，三级自动升级）/ on（全部调模型）。
	Rewrite string
	// RewriteModel 控制 auto 档第 3 级是否允许调模型（默认 true）。
	RewriteModel bool
	// Tier0 是确定性前缀直出开关（默认 on）：前缀唯一命中时直接裸跑工具、
	// 不调模型（0 token）。只在 MODE=unrestricted 下生效；safe 档一律关。
	// .env 写 TIER0=off 可关。
	Tier0 bool
	// Tier0Audit 控制 /audit 是否走前缀直出（默认 on）。/audit 在本机是
	// 降级跑（本地规则快照缺失时回落外网 semgrep registry），需要单独关的
	// 时候写 TIER0_AUDIT=off。
	Tier0Audit bool
	// Route 是本地优先路由开关（默认 on）：自然语言别名归一成前缀、
	// 需要判断的前缀加「指名能力」外壳。只在 MODE=unrestricted 下生效。
	// .env 写 ROUTE=off 可关。
	Route bool
	// Direct 是「直接答」近路开关（默认 on）：闲聊/短问走 slim 前缀，
	// 不装工具清单与宪法。只在 MODE=unrestricted 下生效；safe 档一律关。
	// .env 写 DIRECT=off 可关。
	Direct bool
	// WorkspaceDir 是 007 的工作区目录（阶段 10）。Windows 默认 C:\007-Workspace；
	// 非 Windows 默认空（旧行为：不切目录、不做路径围栏）。由 WORKSPACE_DIR 配置。
	WorkspaceDir string
	// WorkspaceStrict 为 true（默认）时 nativetools 的写/改/删和 bash 命令被限制在
	// 工作区与 WORKSPACE_ALLOW 白名单内；WORKSPACE_STRICT=0 关闭围栏（仍保留工作区
	// 作为相对路径/默认 cwd）。读默认放开，见 WorkspaceStrictRead。
	WorkspaceStrict bool
	// WorkspaceAllow 是额外允许读写的目录白名单（WORKSPACE_ALLOW，';' 分隔）。
	// 数据目录下的 data\workspace、data\artifacts 由 nativetools 自动放行。
	WorkspaceAllow []string
	// WorkspaceStrictRead 是更严模式（WORKSPACE_STRICT_READ=1，默认 false）：
	// 读（read/ls/find/grep）也不许越出工作区与白名单。
	WorkspaceStrictRead bool
}

// LockedMode 是运行时唯一生效的档位：全局锁死全量破甲。
const LockedMode = "unrestricted"

// NormalizeMode 把任意输入归一化为运行时唯一档位 unrestricted。
// 保留该函数是为了让「运行时没有 safe 档」这件事只有一个出口。
func NormalizeMode(string) string { return LockedMode }

// Defaults 返回带默认值的配置。
func Defaults() *Config {
	return &Config{
		WorkerModel:           "deepseek-flash",
		DataDir:               DefaultDataDir(),
		WorkspaceDir:          DefaultWorkspaceDir(),
		WorkspaceStrict:       true,
		ListenAddr:            "127.0.0.1:6262",
		MergeWindow:           60 * time.Second,
		ForcedWake:            180 * time.Second,
		Debounce:              3 * time.Second,
		MaxPending:            100,
		ForgeDailyBudgetMilli: 500,
		Mode:                  LockedMode,
		SubagentMaxDepth:      1,
		SubagentMaxActive:     8,
		Rewrite:               "auto",
		RewriteModel:          true,
		Tier0:                 true,
		Direct:                true,
		Tier0Audit:            true,
		Route:                 true,
		Shadow:                false,
		BackupEnabled:         false,
		BackupRepo:            "ip9988001/super-agent-007",
		BackupTokenKey:        "GITHUB_API_TOKEN",
	}
}

// Load 按查找顺序读 .env，用文件里的值覆盖默认值。
// 缺失的键走默认值并记进 Missing（只记键名）；.env 权限不是 0600 时记一条 Warning。
func Load() (*Config, error) {
	cfg := Defaults()
	path := ""
	cands := append([]string{os.Getenv("SUPER_AGENT_ENV")}, DefaultEnvCandidates()...)
	for _, cand := range cands {
		if cand == "" {
			continue
		}
		if _, err := os.Stat(cand); err == nil {
			path = cand
			break
		}
	}
	if path == "" {
		cfg.Missing = []string{"WORKER_MODEL", "DATA_DIR", "LISTEN_ADDR"}
		// 没有 .env 文件时，进程环境变量里的 WORKSPACE_* / SUBAGENT_* 仍要生效。
		applyWorkspaceEnvOverrides(cfg)
		applySubagentEnvOverrides(cfg)
		cfg.Mode = LockedMode
		return cfg, nil
	}
	cfg.EnvFile = path
	if st, err := os.Stat(path); err == nil && EnvPermTooOpen(st) {
		cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("env file %s permissions too open (%04o), expected 0600", path, st.Mode().Perm()))
	}
	kv, err := parseEnvFile(path)
	if err != nil {
		return nil, fmt.Errorf("config read %s: %w", path, err)
	}
	set := func(key string, dst *string) {
		if v, ok := kv[key]; ok {
			*dst = v
		} else {
			cfg.Missing = append(cfg.Missing, key)
		}
	}
	set("WORKER_MODEL", &cfg.WorkerModel)
	set("DATA_DIR", &cfg.DataDir)
	set("LISTEN_ADDR", &cfg.ListenAddr)
	// MODE 全局锁定：.env 里即使写着 MODE=safe（旧模板/旧配置）也一律忽略，
	// 归一化为 unrestricted。运行时不存在 safe/未破甲模式。
	cfg.Mode = NormalizeMode(kv["MODE"])
	// 子智能体上限（可选，默认 1 / 8）：非法值忽略走默认。
	if v, ok := kv["SUBAGENT_MAX_DEPTH"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 && n <= 16 {
			cfg.SubagentMaxDepth = n
		}
	}
	if v, ok := kv["SUBAGENT_MAX_ACTIVE"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 1 && n <= 128 {
			cfg.SubagentMaxActive = n
		}
	}
	if v, ok := kv["REWRITE"]; ok && strings.TrimSpace(v) != "" {
		cfg.Rewrite = strings.ToLower(strings.TrimSpace(v))
	}
	if v, ok := kv["REWRITE_MODEL"]; ok {
		cfg.RewriteModel = strings.ToLower(strings.TrimSpace(v)) != "off"
	}
	// TIER0 / DIRECT 两个开关：不写走默认 on，写 off 才关。
	// 与 MODE 的正交关系：开关开着但 MODE=safe 时仍然不生效（见 main.handleInner）。
	if v, ok := kv["TIER0"]; ok {
		cfg.Tier0 = strings.ToLower(strings.TrimSpace(v)) != "off"
	}
	if v, ok := kv["DIRECT"]; ok {
		cfg.Direct = strings.ToLower(strings.TrimSpace(v)) != "off"
	}
	if v, ok := kv["TIER0_AUDIT"]; ok {
		cfg.Tier0Audit = strings.ToLower(strings.TrimSpace(v)) != "off"
	}
	if v, ok := kv["ROUTE"]; ok {
		cfg.Route = strings.ToLower(strings.TrimSpace(v)) != "off"
	}
	if v, ok := kv["MERGE_WINDOW_S"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MergeWindow = time.Duration(n) * time.Second
		}
	}
	if v, ok := kv["FORCED_WAKE_S"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.ForcedWake = time.Duration(n) * time.Second
		}
	}
	if v, ok := kv["DEBOUNCE_S"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.Debounce = time.Duration(n) * time.Second
		}
	}
	if v, ok := kv["MAX_PENDING"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.MaxPending = n
		}
	}
	// 锻造当日预算上限（规格 §10，默认 500 毫分 = ¥0.50/天）：
	// .env 的 FORGE_DAILY_BUDGET_MILLI 先行，环境变量再覆盖。
	if v, ok := kv["FORGE_DAILY_BUDGET_MILLI"]; ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.ForgeDailyBudgetMilli = int64(n)
		}
	}
	if v := os.Getenv("FORGE_DAILY_BUDGET_MILLI"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.ForgeDailyBudgetMilli = int64(n)
		}
	}
	// SHADOW_MODE：.env 里的值先行，环境变量再覆盖（部署时不用改文件就能开影子）。
	if v, ok := kv["SHADOW_MODE"]; ok {
		if b, ok := parseBoolFlag(v); ok {
			cfg.Shadow = b
		}
	}
	if v := os.Getenv("SHADOW_MODE"); v != "" {
		if b, ok := parseBoolFlag(v); ok {
			cfg.Shadow = b
		}
	}
	// 记忆自动备份（第 15 步）：只读开关与仓库名、服务器 id、Token 键名、
	// 工作区路径；Token 值本身只在 backup 包里读环境变量，永不进日志。
	if v, ok := kv["BACKUP_ENABLED"]; ok {
		if b, ok := parseBoolFlag(v); ok {
			cfg.BackupEnabled = b
		}
	}
	if v := os.Getenv("BACKUP_ENABLED"); v != "" {
		if b, ok := parseBoolFlag(v); ok {
			cfg.BackupEnabled = b
		}
	}
	if v, ok := kv["BACKUP_REPO"]; ok && strings.TrimSpace(v) != "" {
		cfg.BackupRepo = strings.TrimSpace(v)
	}
	if v, ok := kv["BACKUP_SERVER_ID"]; ok {
		cfg.BackupServerID = strings.TrimSpace(v)
	}
	if v, ok := kv["BACKUP_TOKEN_KEY"]; ok && strings.TrimSpace(v) != "" {
		cfg.BackupTokenKey = strings.TrimSpace(v)
	}
	if v, ok := kv["BACKUP_REPO_DIR"]; ok {
		cfg.BackupRepoDir = strings.TrimSpace(v)
	}
	// 工作区（阶段 10）：.env 先行，进程环境变量再覆盖（与 SHADOW_MODE 同口径）。
	// 空值不覆盖默认（Windows 仍是 C:\007-Workspace；非 Windows 仍是空=旧行为）。
	if v, ok := kv["WORKSPACE_DIR"]; ok && strings.TrimSpace(v) != "" {
		cfg.WorkspaceDir = strings.TrimSpace(v)
	}
	if v, ok := kv["WORKSPACE_STRICT"]; ok {
		if b, ok := parseBoolFlag(v); ok {
			cfg.WorkspaceStrict = b
		}
	}
	if v, ok := kv["WORKSPACE_ALLOW"]; ok && strings.TrimSpace(v) != "" {
		cfg.WorkspaceAllow = SplitWorkspaceAllow(v)
	}
	if v, ok := kv["WORKSPACE_STRICT_READ"]; ok {
		if b, ok := parseBoolFlag(v); ok {
			cfg.WorkspaceStrictRead = b
		}
	}
	applyWorkspaceEnvOverrides(cfg)
	applySubagentEnvOverrides(cfg)
	// 最后一道锁：无论前面读到什么，运行时档位都固定为 unrestricted。
	cfg.Mode = LockedMode
	return cfg, nil
}

// applySubagentEnvOverrides 用进程环境变量覆盖子智能体配置（.env 先行、环境变量再覆盖）。
func applySubagentEnvOverrides(cfg *Config) {
	if v := strings.TrimSpace(os.Getenv("SUBAGENT_MAX_DEPTH")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 && n <= 16 {
			cfg.SubagentMaxDepth = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("SUBAGENT_MAX_ACTIVE")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 128 {
			cfg.SubagentMaxActive = n
		}
	}
}

// applyWorkspaceEnvOverrides 用进程环境变量覆盖工作区配置（.env 先行、环境变量再覆盖）。
func applyWorkspaceEnvOverrides(cfg *Config) {
	if v := strings.TrimSpace(os.Getenv("WORKSPACE_DIR")); v != "" {
		cfg.WorkspaceDir = v
	}
	if v := os.Getenv("WORKSPACE_STRICT"); v != "" {
		if b, ok := parseBoolFlag(v); ok {
			cfg.WorkspaceStrict = b
		}
	}
	if v := os.Getenv("WORKSPACE_ALLOW"); strings.TrimSpace(v) != "" {
		cfg.WorkspaceAllow = SplitWorkspaceAllow(v)
	}
	if v := os.Getenv("WORKSPACE_STRICT_READ"); v != "" {
		if b, ok := parseBoolFlag(v); ok {
			cfg.WorkspaceStrictRead = b
		}
	}
}

// SplitWorkspaceAllow 把 WORKSPACE_ALLOW 的 ';' 分隔值拆成目录列表：
// 去空白、去成对引号、丢空项。不做路径绝对化（由 nativetools.SetWorkspace 做）。
func SplitWorkspaceAllow(v string) []string {
	parts := strings.Split(v, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if len(p) >= 2 && p[0] == p[len(p)-1] && (p[0] == '"' || p[0] == '\'') {
			p = p[1 : len(p)-1]
		}
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseBoolFlag 认 1/true/yes/on 为真，0/false/no/off 为假，其余忽略（走默认值）。
func parseBoolFlag(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	}
	return false, false
}

// parseEnvFile 读 KEY=VALUE 文件，跳过空行与 # 注释，值两侧引号剥掉。
// 只返回键值映射，调用方只许把键名写进日志。
func parseEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if len(v) >= 2 && v[0] == v[len(v)-1] && (v[0] == '"' || v[0] == '\'') {
			v = v[1 : len(v)-1]
		}
		if k != "" {
			out[k] = v
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// ResolveWorkspaceDir 返回绝对化后的工作区目录；空串表示未启用工作区（旧行为）。
func (c *Config) ResolveWorkspaceDir() string {
	d := strings.TrimSpace(c.WorkspaceDir)
	if d == "" {
		return ""
	}
	if filepath.IsAbs(d) {
		return filepath.Clean(d)
	}
	abs, err := filepath.Abs(d)
	if err != nil {
		return d
	}
	return abs
}

// ResolveDataDir 返回绝对化后的数据目录（不存在不创建，由调用方建）。
func (c *Config) ResolveDataDir() string {
	if filepath.IsAbs(c.DataDir) {
		return c.DataDir
	}
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return c.DataDir
	}
	return abs
}
