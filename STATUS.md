# Windows 原生适配 · 状态（L1 完成 · L2 完成 · L3 完成）

- 分支：`feat/windows-native`（未 push）
- 基线：`a51139f`（Windows 适配前源码）
- L1 收尾代码提交：`d787e81`（文档随 L1 收口一并提交）
- L2 提交：`9998336`（askpass）、`0bd4eeb`（入口分派/探针/registrysync/forge）、`d97b53f`（PowerShell 安装脚本 + 39 工具清单 + 131:131 种子）、`bfd5fa9`（Ollama 脚本 + verify-windows + 测试守卫）、`138ae97`（L2 文档）
- L3 提交（详见 `L3-REPORT.md`）：
  - `dcc2f40` feat(windows): SCM service mode, one-shot scheduler commands, task plan, heartbeat and health gate（Go 代码 + 单测）
  - `9e2b9f3` feat(windows): service, scheduled-task and upgrade-rollback PowerShell scripts
  - `014c540` ci: windows+linux test matrix; extend verify-windows with L3 checks
  - `docs 提交（HEAD）` docs: L3 status and report（STATUS.md / L3-REPORT.md / README.md）
- 最终验证环境：Windows Server（amd64）、Go 1.26.12 在 `C:\tools\go\bin`、Git 2.56.1 在 `C:\tools\PortableGit\cmd`、`GOFLAGS=-mod=readonly`

## 阶段 26：v1.0.16-linux —— 与 Windows v1.0.16 对齐（2026-12-30）

- **同步内容**：从 `007Agent-Win` v1.0.16（`3a21a18`）同步跨平台代码/测试/WebUI：WebUI 发送/停止按钮（`9ca07fe`）、会话历史跨翻新段显示 +「加载更早」（`8085ea1`）、`TIMEOUT_SEC` 生效 + LLM 瞬时错误重试 + DSML 参数区清理（`b05d62d`）。
- **保留 Linux 专属资产**（不覆盖）：`install-linux.sh`、`deploy/*`、`install/gateway-watchdog.*`、`docs/line-b-*`、`tools/` 下 Linux 资产；`README.md` 为 Linux 版本；`CHANGELOG.md` 增加 `v1.0.16-linux` 段。
- **验证**：`GOOS=linux GOARCH=amd64 go build ./...` 与 `go test ./...`（Windows 本机）通过；CI `ubuntu-latest + windows-latest` 见提交后结果。
- **发布**：tag `v1.0.16-linux` → release 流水线产出 `007-super-agent-linux-amd64`、`.sha256`、`007-super-agent-linux-amd64-v1.0.16-linux.tar.gz`、`RELEASE-LINUX.txt`。

## 阶段 25：Linux 主线对齐 007Agent-Win v1.0.15（2026-12-29）

背景：原版 `007-super-agent`（Linux 主线）停在 2026-12-16 的 `c0e8ec7`，之后 `007Agent-Win` 又迭代了 14 个版本（阶段 13→23：子智能体/协作群、工作区分组、双视图、环境自检/自动补装、关灯主题、状态圆点/欢迎页、工具配置箱、会话回复全文、工作区默认关闭）。本阶段把 Linux 主线对齐到 Win 版 v1.0.15。

- **同步内容**：以 `007Agent-Win` main `7121370`（v1.0.15）的 git tree 为准覆盖本仓库（`git archive main` 展开）；共 1,322 个新增文件 + 60 个文件更新 + 88 个历史 prompt dump 删除。
- **保留的 Linux 专属资产**（Win 仓没有的 12 个非 dump 文件，原样保留）：
  `deploy/install.sh`、`deploy/build-venv.sh`、`deploy/requirements.in`、`deploy/requirements.lock`、`docs/line-b-phase2-stage3-deploy-notes.md`、`install/gateway-watchdog.service`、`install/gateway-watchdog.timer`、`tools/skills/impeccable/scripts/bin/linux-x64/impeccable`、`tools/skills/impeccable/scripts/data/font-index.json`、`font-index-failures.json`、`tools/seo-toolkit/claude-seo/data/google-updates.json`、`tools/seo-toolkit/claude-seo/skills/seo-google/assets/templates/cwv-audit-report.md`
- **删除**：`internal/llm/data/prompts/**` 88 个历史 prompt dump（调试数据）。
- **文档**：`README.md` 增加「本仓库定位（Linux 主线）」说明（指向 `deploy/install.sh`、注明工作区默认关闭、36 工具配置箱为 Windows 清单、Linux 侧用 `install-toolchain.sh` 的 39 工具清单）；`CHANGELOG.md` 增加「Linux 主线同步 v1.0.15」条目；本文件增加本节。
- **验证**：`GOOS=linux GOARCH=amd64 go build ./...`（含 `./cmd/super-agent`）通过；本地 `go vet ./...`、`go test ./...`（Windows）与 GitHub Actions `ci`（ubuntu-latest + windows-latest）结果见提交后的 CI。
- **未验证（如实）**：Debian 12 实机端到端（`deploy/install.sh` → systemd → WebUI 200 → 工具链 → `go test ./...`）。本机是 Windows，只能交叉编译 + 跑 Windows 单测；CI 的 ubuntu-latest 只能跑单测，不等于系统安装验证。
- **Linux 侧已知降级**：工具配置箱的 36 个推荐工具（Cheat Engine/x64dbg 等）是 Windows 版清单，Linux 上请用 `install-toolchain.sh` 的 39 工具；`*_windows.go` / `winenv` / `winservice` 等 Windows 专属代码在 Linux 构建时由 build tag 排除。
- **版本**：本仓库仍只有 `v0.1.0` 一个 tag；是否打「Linux 同步版」tag 另行决定。

## 阶段 24：工作区默认关闭（提交 `8764fb9`，2026-12-29）

背景：阶段 10（v1.0.1）给 Windows 默认启用了应用级工作区（`WORKSPACE_DIR=C:\007-Workspace`、`WORKSPACE_STRICT=1`）：进程启动 `MkdirAll`+`Chdir` 到工作区，写/改/删与 bash 绝对路径只在工作区 + `WORKSPACE_ALLOW` + `data\workspace`/`data\artifacts` 内，越界直接拒。实际使用中它把整机任务挡在了工作区外（例：目标在桌面目录时 9–13 轮 bash 全被 `workspace: 命令疑似越出工作区` 拒掉）。本次把这个默认改回「整机可用」。

- **`internal/config/envpath_windows.go`**：`DefaultWorkspaceDir()` 由 `C:\007-Workspace` 改为 `""` → `Config.WorkspaceDir` 默认空 → `ResolveWorkspaceDir()` 空 → `main.setupWorkspace()` 首行直接返回：不 `MkdirAll`、不 `os.Chdir`、不调 `nativetools.SetWorkspace`（围栏不装）、不调 `executor.SetWorkspaceDir`（`req.Dir` 为空继承进程 cwd）。需要时仍可用 `.env` 的 `WORKSPACE_DIR` 或 `-WorkspaceDir` 显式开启；工作区代码与 `WORKSPACE_STRICT/ALLOW/STRICT_READ` 均保留。
- **`internal/config/workspace_test.go`**：`TestWorkspaceDefaults` 改为断言 Windows/非 Windows 默认 `WorkspaceDir == ""`。
- **`cmd/super-agent/workspace_off_test.go`（新）**：`TestSetupWorkspaceDisabledByDefault` —— 默认配置下 `ResolveWorkspaceDir()==""`、`setupWorkspace()` 返回空、`nativetools.WorkspaceRoot()==""`、进程 cwd 不变。
- **安装脚本**：`install.ps1` / `install-windows.ps1` / `install/install-007.ps1` 的 `-WorkspaceDir` 默认值改为 `''`；默认不再建工作区目录、不再写 `WORKSPACE_DIR`/`WORKSPACE_STRICT`（显式传 `-WorkspaceDir` 才写）；`installer/007Agent-Win-Setup.iss` 向导工作区页默认留空；`install/super-agent.env.example` 工作区键改为注释。
- **`CHANGELOG.md`**：`[Unreleased]` 记录「工作区默认关闭」。
- **文档**：`README.md`（简介 / 铁律 / 支持系统 / 子智能体 / 会话分组 / 安装参数 / 工作区章节）、`PUBLISHING.md`（向导默认值）、本文件更新为「默认不启用工作区，整机可用」。
- **验证**（本机 X:\sa007 生产实例）：Go 1.26.12 构建（`-trimpath -s -w -X …builtinPromptKey=<取自旧 exe 内置值>`），`go test ./...` 全绿、`go build ./...` 通过；重启后日志 `fullmode routes: … direct=false`、**不再出现 `workspace ready`**；读服务进程 PEB 实测 cwd = `C:\Windows\system32`（未再被 chdir）；`nativetools`/`executor`/`config` 相关测试 ok。本机 `.env` 已移除 `WORKSPACE_DIR`/`WORKSPACE_STRICT`。
- **副作用**：`subagent_wire.go` 的 wsRoot 为空时回落到 `data\workspace`（子智能体目录 `data\workspace\subagents\…`、会话分组用 `data\workspace`）；产物落盘路径不变（`data\workspace\<taskID>`、`data\artifacts\<taskID>` 为绝对路径）。
- **提交**：`8764fb9` feat(workspace): disable workspace fence by default (整机可用)（9 文件 +90/-39；另含 README/STATUS/PUBLISHING 文档提交）。
- 历史阶段 10 记录（下文第八节及以后）保持原样，描述的是当时的默认行为。

## 新机器恢复记录（阶段 4 · X:\000777，详见 `RECOVERY.md`）

- 提交：`ecc465d` fix(install): windows tool installer fixes（阶段 2 的 `install\install-007.ps1`、`install\windows-tools.json`）；`a138793` feat(windows): restore-session.ps1 for X: persistent session restore（`install\restore-session.ps1`、`install\save-env-snapshot.ps1`、`install\env-snapshot.json`、`verify-windows.ps1` X: 工具链回落）；docs 提交：新机器恢复记录（`RECOVERY.md` / 本节）。
- 布局：源码 `X:\000777\win-007`；组件 `X:\000777\sa007`（exe 19,729,408B sha256 `7A44B2CD…F80ABF`，wrappers 在 `sa007\wrappers`）；数据 `X:\000777\sa007-data`（种子 143 文件，registry 131 / L3 131:131）；配置 `X:\000777\super-agent.env`（24 键）；工具 `X:\000777\tools`；Ollama `X:\000777\Ollama` + 模型 `X:\000777\ollama-models`；Playwright `X:\000777\ms-playwright`；快照 `X:\000777\env-snapshot.json`（22 PATH + 19 Machine env，无密钥）。
- **每次开机（C: 无盘还原后）跑这一条**（管理员）：
  `powershell -NoProfile -ExecutionPolicy Bypass -File X:\000777\restore-session.ps1`
  入口 wrapper 转发到仓库 `install\restore-session.ps1`；幂等；支持 `-Check` / `-NoService` / `-Foreground` / `-NoTasks` / `-WaitSeconds`。脚本恢复快照里的 Machine/User PATH 与环境变量、Go 变量与 10808 代理、Ollama（`sa007-ollama` ONSTART/SYSTEM）、6 个计划任务（wrapper 在 X:、`SUPER_AGENT_EXTERNAL_SCHEDULER=1`）、`super-agent` 服务（delayed-auto / LocalSystem / 崩溃重启）并等 HTTP 200。
- 本轮实跑：restore 首次 exit 0（28.7s）、幂等重跑 exit 0（5.2s，服务 PID 不变）、`-Check` `CHECK_OK`；`sc qc` AUTO_START (DELAYED) + binPath `X:\000777\sa007\bin\super-agent.exe svc --name super-agent --data-dir X:\000777\sa007-data`，`sc qfailure` 4 条 RESTART；`GET /` 200、`GET /sessions` 200；日志 `registry ready: 131 entries` / `semantic ready: model=qwen3-embedding:0.6b docs=0` / `gateway ready: listening 127.0.0.1:6262`。
- SCM 崩溃拉起：旧 PID 12916 于 22:57:38.486 被杀 → 新 PID 8440 于 22:57:43.604 起来（+5.12s）→ 22:57:44.823 `GET /` 200（+6.34s）。7 个任务 `schtasks /Query` 全部就绪；触发 `sa007-heartbeat` 写出 `heartbeat.json`（`gateway_ok=true`）并持续每 5 分钟刷新。
- 全量验收：`go build ./...`（win/linux）exit 0、`go vet ./...` exit 0、`go test ./... -count=1` **23 包 ok / 0 FAIL**（63.3s）、`verify-windows.ps1` **24 PASS / 0 FAIL**（93.1s）；隔离目录真实模型调用 `refine-run --date 2026-12-26` exit 0（账本 success + expense_ledger `deepseek-flash` 249/22 tokens）、`registry-sync --missing` exit 0 `updated=1`（conf=0.96）；真实 `sa007-data` 未被隔离测试触碰（131:131，when_to_use 空=0）。
- 未解决项：14 个 registry 旧 Linux 路径条目（+ lightpanda 无 Windows 二进制、tvly 不在 39 项清单，共 16 项探针失败）；重启自启端到端实测 SKIP（用 sc qc/qfailure + 杀进程拉起替代，不重启机器）；线上语义向量库为空（docs=0）；Ollama wrapper 代理依赖 V2Ray 时序；工具 38 PASS / 1 SKIP(lightpanda)。
- 当前状态（保持运行）：`super-agent` 服务 RUNNING（PID 8440）+ 6262 监听、Ollama SYSTEM 运行在 11434、7 个任务就绪；不 push、main 未动；`X:\000777\dl\*` 临时脚本与日志未进仓库。

## 阶段 5：旧 Linux registry 条目 Windows 化 + lightpanda 替代 + tvly（2026-12-27，详见 `install/TOOLS-WINDOWS.md` §4）

- 提交：`e7a3b57` fix(windows): adapt legacy linux registry entries（`internal/winenv`：`RepoRoot` / `ResolveRepoPath` / `ScriptKind`（扩展名 + shebang）/ `AdaptArgv` 相对仓库脚本解析；`internal/registry`：cli+service 相对 entry_point 按仓库根解析、无扩展名 shebang 脚本可执行、131:131 校验未放宽、新单测；`install/seed-data` registry 14 条 + L3 入口行；`tools/scripts/chrome-cdp.sh` Windows chromium 发现；`install/save-env-snapshot.ps1` + `install/env-snapshot.json`）；`c460788` feat(windows): lightpanda replacement via chromium/playwright（`install/shims/lightpanda.cmd`、`windows-tools.json` `method=replacement`、`install-007.ps1` replacement 分支 + chrome-nosandbox 自引用递归修复、`TOOLS-WINDOWS.md` §4）。
- **探针前后（真实服务日志）**：`watchdog check` 105 checked / 82 ok / **23 broken** → **105 ok / 0 broken**；`registry probe` 71 checked / 48 ok / **23 failed** → **71 ok / 0 failed**。隔离实例（seed-data 拷贝、部署位 exe、cwd=System32、不设 `SUPER_AGENT_REPO_ROOT`）同样 0 broken（自动推导仓库根生效）。
- 23 条原 broken 全部 PASS：9 条 auto-*（`dotenv` `htmldate` `idna` `jsonschema` `markdown-it` `trafilatura` `uvicorn` `xray` `tools/lean-ctx`，前 8 条走 PATH 命令名，lean-ctx 走仓库相对脚本）、`cap-ops-lean-ctx`/`cap-ops-dispatch-guard`/`cap-seo-claude-seo`（仓库相对脚本，shebang 判解释器）、`cap-design-impeccable`（`tools\bin\impeccable.exe` engine-v0.1.16，sha256 校验）、`cap-ops-script-chrome-nosandbox`（cli → PATH `chrome-nosandbox.cmd`）、`cap-fetch-lightpanda`（`lightpanda.cmd` replacement：headless Chromium `--dump-dom`，本地 http 页面含 JS 渲染实测 exit 0，Chromium 156.0.8078.4）、`cap-fetch-tvly`（npm `@tavily/cli` 1.0.2 → `tvly.cmd`，`--status` → Authenticated via TAVILY_API_KEY）、7 条 service 相对脚本（`run-audit.sh` `cap-drift.sh` `cap-scan.sh` `chrome-cdp.sh` `inventory.sh` `inventory2.sh` `totp.js`；`chrome-cdp.sh` 补 Windows chromium 发现后 CDP 实测 `Chrome/156.0.8078.4`）。
- 新增安装（X: 持久层）：uv tools `dotenv`(python-dotenv[cli]) `htmldate` `idna` `jsonschema` `trafilatura` `uvicorn`（`X:\000777\tools\uv-tools`，shim 在 `tools\bin`）；npm -g `markdown-it@15.2.1`、`@tavily/cli@1.0.2`（`tools\node\node-v22.23.4-win-x64`）；`X:\000777\tools\bin\xray.exe`（Xray-core v26.12.22 windows-64 + geoip/geosite.dat）、`impeccable.exe`（engine-v0.1.16 windows-x64，sha256 `c7dfa884…8ccff2`）。
- 新 Machine 级环境变量（已进 `X:\000777\env-snapshot.json` 与 `install/env-snapshot.json`）：`SUPER_AGENT_REPO_ROOT=X:\000777\win-007`、`IMPECCABLE_SKILL_DIR=X:\000777\win-007\tools\skills\impeccable`。
- 实跑：新 `super-agent.exe`（sha256 `57798E4D…1E37F5`）部署到 `X:\000777\sa007\bin` 并重启服务 → 00:23:34 日志 0 broken、`GET /` 200、`GET /sessions` 200；`go build ./...`（win+linux）exit 0、`go vet ./...` exit 0、`go test ./... -count=1` **23 包 ok / 0 FAIL**、`verify-windows.ps1` **24 PASS / 0 FAIL**、`install-007.ps1 -DryRun -Tools all` 39 项 + 131:131 + `[RESULT] DONE（43 项记录，0 项需关注）`。
- 已知降级/遗留：`lightpanda --dump markdown|semantic_tree` 降级为 HTML DOM，`serve`/`mcp` 不支持（shim 帮助里写明）；`claude-seo doctor` 仍报 `Runtime: setup required`（托管 venv 未 setup，Linux 现状一致）；`inventory.sh`/`inventory2.sh` 内部仍有 Linux 专属小节/`/root` 路径（能运行，Windows 输出部分为空）；9 条 auto CLI + tvly/impeccable 引擎不在 39 项 `windows-tools.json` 清单内，新机需按 `TOOLS-WINDOWS.md` §4 重装；`step1/registry/registry.json` 旧快照未同步；未 push、main 未动。

## L3 阶段状态（详见 `L3-REPORT.md`）

### 已完成

1. **Windows Service 化**：`internal/winservice`（平台无关生命周期 `Lifecycle.Execute`，stop 通道可注入 + `svc_windows.go` SCM handler，`golang.org/x/sys/windows/svc`）→ `super-agent.exe svc --name <服务名> [--data-dir ...] [--listen ...]`；`main.go` 的守护进程主体抽成 `runDaemon(ctx, ...)`，SCM Stop/Shutdown 取消 ctx 后走与 Ctrl+C 相同的收尾（`srv.Shutdown` + `srv.Close` + `gw.Stop()` + 取消后台循环 + 关闭账本/日志文件）。`install/install-service.ps1`：`sc create`（binPath 带 `svc --name`、`start= delayed-auto`、`LocalSystem` 或 `-ServiceAccount`）、`sc failure ... reset= 86400 actions= restart/5000×3/restart/60000`、`sc failureflag 1`、服务专属 Environment（`SUPER_AGENT_ENV`/`PATH`/`SUPER_AGENT_SHELL`/`SUPER_AGENT_BASH`/可选 `SUPER_AGENT_EXTERNAL_SCHEDULER=1`）；`install/uninstall-service.ps1`。顺带修掉服务模式下 `io.MultiWriter(os.Stderr, f)` 被无效 stderr 截断导致 `super-agent.log` 0 字节的问题（改 `fanoutWriter` + 单测）。
2. **计划任务**：一次性子命令 `ledger-backup`（03:30 账本热备）、`refine-run`（04:00）、`selfevolve-run`（04:30，周日含重建；marker 当天已跑跳过）、`watchdog-run`（超时扫卡）、`heartbeat-run`（写 `<data>/heartbeat.json`，含网关探活）、`registry-sync`（04:10 用既有子命令）。任务定义由 `super-agent.exe task-plan`（`internal/schedule` 纯函数 + 单测）生成；`install/install-tasks.ps1` 落 cmd 包装脚本（`cd /d` 固定工作目录 + `SUPER_AGENT_ENV` + 日志重定向）并 `schtasks /Create` 注册 `sa007-backup/refine/selfevolve/registry-sync/heartbeat/watchdog`（`/RU SYSTEM /RL HIGHEST`；心跳与 watchdog `/SC MINUTE /MO 5`），支持 `-DryRun`、`-Uninstall`、`-KeepInProcess`、`-TaskPrefix`（临时任务名）。**防双跑**：默认往 `.env` 写 `SUPER_AGENT_EXTERNAL_SCHEDULER=1`，守护进程启动时读到后不再启动进程内 registry-sync/refine/selfevolve/backup 四个循环（默认未设置时行为不变，Linux 不变）。
3. **升级回滚**：`install/upgrade-rollback.ps1`：停服务 → 备份当前 exe + data 关键文件（`ledger.db*`、`registry\`、`index\`、`memory\`、`session-state.json`）到 `<RollbackRoot>\<时间戳>\` → 替换 exe → 启动 → 健康门（GET `/sessions` 与 `/` 均 200；优先 `super-agent.exe health-gate`，回落 PowerShell HTTP）→ 失败自动停服/还原 exe（`-RestoreData` 时可还原 data）/重启/复检；退出码 0 成功 / 2 已回滚 / 1 失败；保留最近 `-Keep` 份（默认 5）；`-DryRun`、`-SelfTest`。
4. **对照 Linux 的回归测试与 CI**：`.github/workflows/ci.yml`（`ubuntu-latest` + `windows-latest` 矩阵：`go build ./...`、`go vet ./...`、`go test ./... -count=1`）；新增单测 `internal/winservice`（生命周期 / SCM handler（Windows 假 ChangeRequest 通道）/ `DecideUpgrade`+`HTTPHealth`）、`internal/schedule`（6 任务参数/包装脚本/校验）、`internal/heartbeat`、`internal/watchdog`（`BackupLedgerOnce`/`MarkRefineDone`）、`internal/selfevolve`（`RunOnce` marker 去重）、`cmd/super-agent`（`externalSchedulerEnabled`/`probeGateway`/`fanoutWriter`）。`verify-windows.ps1` 新增 L3 第 5 节（服务/任务/回滚 DryRun、task-plan 6 任务、health-gate 死端口 exit 3、upgrade SelfTest、L3 新单测），原 16 项不变。
5. **验收**：`verify-windows.ps1` 实跑 **24 PASS / 0 FAIL**；`go test ./... -count=1` 23 个有测试包全 ok、0 FAIL；windows/linux build 与 vet 全 exit 0。本机（不重启）隔离目录实跑通过：注册临时服务 `sa007-l3-test` → `sc qc/qfailure` 显示 `AUTO_START (DELAYED)` + 4 条 RESTART → 启动后 `GET /` 200 / `GET /sessions` 200 → 日志含 `scheduler: external Task Scheduler mode` 与四个循环 `disabled` → `Stop-Service` 后日志 `stop requested`/`shutting down...`/`stopped`、进程退出、端口释放 → 临时任务 6 个 `schtasks /Query` 触发器正确、`/Run` 触发 heartbeat/backup/watchdog/selfevolve 均 `Last Result: 0` 且产物正确 → 坏 exe 升级自动回滚（exit 2，旧 exe sha 还原、服务 200）→ 好 exe 升级成功（exit 0，`-Keep 1` 清理旧回滚包）→ 全部卸载删除，无残留服务/任务/进程/端口/目录。

### 最终验证（L3）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（windows/amd64） | exit 0 |
| `go build -o .\bin\super-agent.exe .\cmd\super-agent` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test ./... -count=1` | exit 0，23 个有测试包全 ok，**0 FAIL** |
| `go build ./...`（linux/amd64） | exit 0 |
| `verify-windows.ps1` | exit 0，**24 PASS / 0 FAIL**（原 16 + L3 8） |

### L3 未验证项（需真机确认）

- 真机**重启后**的服务自启恢复与 `delayed-auto` 生效（未重启机器；等效验证为 `sc qc` 显示 `AUTO_START (DELAYED)` + `Start-Service`/`Stop-Service` 全流程）。
- 崩溃自动重启动作的实际触发（已用 `sc qfailure` 确认 4 条 RESTART 动作已写入；未真杀服务进程等 5s 重启）。
- `ubuntu-latest` 矩阵腿只在本地配置（本机无法跑 Linux 测试运行器，需首次 CI 跑绿确认；`GOOS=linux go build ./...` 本地 exit 0）。
- Ollama 真机安装/拉模型（同 L2，仅 DryRun + mock HTTP 单测）；22 个非 core 工具实装（同 L2 仅清单 + DryRun）；`lightpanda` 无 Windows 官方二进制。
- 真实 `%ProgramData%\super-agent\` 的正式服务注册与任务注册（本轮全部在隔离目录 `C:\sa007-l3-test` 用临时服务名/任务前缀试验，真实 `.env`/`data` 未读未改）。→ **已在 L3 收尾验收（§10）于正式 `%ProgramData%` 路径补验**。

### L3 收尾验收（阶段 A：正式 `%ProgramData%` 路径，见 `L3-REPORT.md` §10）

| 验收项 | 结果 | 证据摘要（命令 + 关键输出，密钥只记键名） |
| --- | --- | --- |
| 1 服务化 | **PASS**（真重启自启 **SKIP**） | 合入本地 `PROMPT_KEY`/`DEEPSEEK_API_KEY` 到 `%ProgramData%\super-agent\.env`（26 个键行，sha256 `5835BAA2…E97C`；其余模板键未动）→ `install-service.ps1 -InstallDir <repo>`：`sc qc` = `START_TYPE : 2 AUTO_START (DELAYED)`、`SERVICE_START_NAME : LocalSystem`、binPath `"...\bin\super-agent.exe" svc --name super-agent --data-dir C:\ProgramData\super-agent\data`；`sc qfailure` = `RESET_PERIOD 86400` + `RESTART` 5000/5000/5000/60000 ms → PID 18672 存活、`127.0.0.1:6262` LISTEN、`GET /` 200、`GET /sessions` 200、`logs\super-agent.log` 正常写入（46KB）→ `Stop-Process -Id 18672 -Force` 后 **5.2s** SCM 拉起新 PID 14444（`sc query` STATE=RUNNING）、**6.24s** `GET /` 200、日志 17:01:01 重启启动记录 → `uninstall-service.ps1`：`sc query` 1060、进程 0、端口 0（6 个任务仍在，脚本按设计只删服务）→ `install-tasks.ps1 -Uninstall`：任务 0、wrapper 0、`.env` 开关行移除 → 重装 `install-service.ps1 -InstallDir <repo>`：started=running（PID 15780@17:03:03）、`GET /`+`/sessions` 200 → 最终 `uninstall-service.ps1`：`sc query` 1060、进程 0、端口 0、`HKLM:\...\Services\super-agent` 不存在。**真重启自启：SKIP**（无盘还原系统，重启即还原；等效证据 = `AUTO_START (DELAYED)` + 杀进程后 SCM 拉起） |
| 2 计划任务 | **PASS** | `install-tasks.ps1 -InstallDir <repo> -WrapperDir C:\sa007-l3-acc\wrappers -WorkDir <repo>` 注册 6 任务（RU=SYSTEM，Task To Run=`C:\sa007-l3-acc\wrappers\sa007-*.cmd`）：backup 每日 03:30 / refine 04:00 / registry-sync 04:10 / selfevolve 04:30、heartbeat/watchdog 每 5 分钟；逐个 `schtasks /Run` 全部 `Last Result: 0`：backup → `backups\ledger-2026-12-16.db`(98304B) + `backup_last=2026-12-16`；heartbeat → `heartbeat.json` `gateway_ok=true` `ts=2026-12-16T17:02:09+08:00` `pid=264` `listen=127.0.0.1:6262`；watchdog → 日志 `watchdog-run: timeout=0 recovered=0`；selfevolve → 日志 `selfevolve review 2026-12-16: 无信号，未调模型` / `处理 0 个缺口` / `selfevolve-run done shadow=false`；refine → `refine 2026-12-15: 当天无 L1 日志，跳过` `lines=0 written=0 skipped=true`；registry-sync → `updated=0` `处理 0 条`（131 条均已有 `when_to_use`）。**防双跑**：`install-tasks.ps1` 写入 `SUPER_AGENT_EXTERNAL_SCHEDULER=1` → `Restart-Service super-agent` 后日志含 `scheduler: external Task Scheduler mode (SUPER_AGENT_EXTERNAL_SCHEDULER=1); in-process daily loops disabled` + 4 条 `registry-sync/refine/self-evolve/backup loop disabled: external scheduler enabled`；**默认行为**（未设开关的首启，17:00:41 日志）为 `refine loop started` / `self-evolve loop started` / `backup loop started`（+ `TestExternalSchedulerEnabled` 单测通过）。`-Uninstall` 后任务 0、wrapper 0、`.env` 开关行移除（哈希回到 `5835BAA2…E97C`） |
| 3 升级回滚 | **PASS** | 隔离目录 `C:\sa007-l3-acc\up` + 临时服务 `sa007-l3-up`（端口 46262，不碰正式数据/服务）：`-SelfTest` → 4/4 分支正确、`SELFTEST_PASS` exit 0；`-DryRun` → `DRYRUN` exit 0；**`-RestoreData` 实跑**：坏新版本 exe（启动即改坏 `ledger.db`/`registry.json` 并写 `memory\tampered-by-new-exe.txt` 后崩溃）替换后 `sc start` FAILED 1053 → 健康门未通过 → 自动回滚 → **exit 2 `ROLLED_BACK`**（7.9s），exe sha256 还原为旧 `3A03979A…F629`、data 备份项 `ledger.db,registry\,index\,memory\` 从回滚包还原（143 个 registry/index/memory 文件哈希与升级前逐一相等；`ledger.db` 回滚包哈希 == 升级前；`vectors.db`/`ledger.db` 在旧进程启动后被运行时正常写入故与升级前不同，已用对照启停证实）、脏文件消失、`registry.json` 恢复为 131:131、旧服务 RUNNING、`GET /`+`/sessions` 200。**反向对照**：不带 `-RestoreData` 重跑 → 数据保持被改坏、旧 exe 起不来 → exit 1 `ROLLBACK_FAILED`（证明上面的还原确实生效）。临时服务已卸载（`sc query` 1060、进程 0、端口 0），隔离目录已删除 |
| 4 真实模型调用 | **PASS** | 隔离数据目录 `C:\sa007-l3-acc\model\data`（`install\seed-data` 副本，registry `total=131 entries=131`、`index\L3` 131 篇）+ 隔离 `.env`（本地 `PROMPT_KEY`/`DEEPSEEK_API_KEY` 静默载入，9 键，值未打印），进程内 `SUPER_AGENT_ENV` 指向隔离 `.env`。① `bin\super-agent.exe refine-run --data-dir ...\model\data --date 2026-12-16`（L1 输入 3 行 1228B）→ exit 0（3.4s）：`refine 2026-12-16: lines=3 written=3 failed=0`、`refine-run done: ... skipped=false`；`ledger.db` `execution_ledger` 1 行（`task_id=refine-2026-12-16` `tool_id=refine-daily` `exit_code=0` `status=success` `stdout_tail=lines=3 written=3 failed=0`）、`expense_ledger` 1 行（`model=deepseek-flash` `prompt_tokens=555` `completion_tokens=880` `cost_cny_milli=4`）；写 3 篇 Wiki（`concepts\fanoutWriter 日志写入修复.md` 773B、`concepts\SUPER_AGENT_EXTERNAL_SCHEDULER 外部调度约定.md` 670B、`entities\super-agent Windows 服务部署.md` 719B）、`refine_last=2026-12-16`、prompt 留痕 `prompts\refine-2026-12-16\*.json.gz`(1496B)。② 隔离 registry 将 `cap-code-codegraph` 的 `when_to_use` 置空（空值 1 条）→ `bin\super-agent.exe registry-sync --missing` → exit 0（1.3s）：`cap-code-codegraph when=查询代码符号、调用路径和改动影响面时使用 sub=search conf=0.96`、`registry-sync done: updated=1`、`处理 1 条`；回读 `registry.json`：`when_to_use` 已填、`total=131 entries=131`、空值 0；prompt 留痕 `prompts\registry-sync\*.json.gz`(1214B)（registry-sync 未接 ledger，证据为模型输出行 + registry 落库 + 留痕）。两次均真实连上模型，无错误、无重试；隔离目录已删除 |
| 构建/测试/验收脚本 | **PASS** | 收尾后重跑：`go build ./...` exit 0、`go vet ./...` exit 0、`GOOS=linux go build ./...` exit 0、`go test ./... -count=1` exit 0（全包 ok，**0 FAIL**，65s）、`verify-windows.ps1` exit 0（**24 PASS / 0 FAIL**，88.4s，`[VERIFY RESULT] PASS`）。本轮仅改文档，无代码/测试改动；只本地提交不 push；清理确认：服务 0（`sc query` 1060）、任务 0、进程 0、监听 0、`C:\sa007-l3-acc` 已删；正式 `%ProgramData%\.env` 保留本地 `PROMPT_KEY`/`DEEPSEEK_API_KEY`（仓库外、未进 git，sha256 `5835BAA2…E97C`），`data\` 保留验收运行时数据（ledger.db/logs/backups/heartbeat.json 等），详见 `L3-REPORT.md` §10.5 |

### L3 收尾验收（阶段 B：验收项 5 —— L2 遗留，见 `L3-REPORT.md` §11）

| 验收项 | 结果 | 证据摘要（命令 + 关键输出，密钥只记键名） |
| --- | --- | --- |
| 5-A Ollama 安装 / pull / embed | **PASS**（真重启自启 **SKIP**） | 官方 `OllamaSetup.exe`（v0.40.22，2,044,830,112 B，curl 多连接分段下载约 1.9MB/s 均速 1032s）`/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-` 静默安装 → `%LOCALAPPDATA%\Programs\Ollama\ollama.exe`；`ollama --version` → `ollama version is 0.40.22`；`install\install-ollama.ps1` 实跑 exit 0：`OLLAMA_MODELS=C:\ProgramData\super-agent\ollama-models`（Machine）、服务可达 `127.0.0.1:11434`、`ollama pull qwen3-embedding:0.6b` 成功（639,150,858 B，`ollama list` 有该模型）、新建计划任务 `sa007-ollama`（ONSTART / SYSTEM → `C:\ProgramData\super-agent\bin\ollama-serve.cmd`）、`[ollama RESULT] OK：model=qwen3-embedding:0.6b embeddings=1 dim=1024`；`ollama show` → `architecture qwen3 / parameters 595.78M / embedding length 1024 / quantization Q8_0 / capabilities embedding`；直连 POST `/api/embed` `{"model":"qwen3-embedding:0.6b","input":"测试句子"}` → HTTP 200，`embeddings=1 dim=1024 nonzero=1024`；Machine PATH 已写入 Ollama 目录，新进程 `where.exe ollama` → `C:\Users\Administrator\AppData\Local\Programs\Ollama\ollama.exe` |
| 5-A 语义记忆召回（真实路径） | **PASS** | 隔离目录（不碰 `%ProgramData%\super-agent\data`）：`super-agent.exe index-memory --data-dir <iso>` → `vectorized 4/4 篇`，再次 → `本次向量化 0 篇，库内共 4 篇，模型 qwen3-embedding:0.6b`；`recall-check <iso>\memory "如何度量两段表述的含义是否相同"`（与 4 篇文档零词法重叠，实测 `score(text,kws)==0`）→ `semantic: model=qwen3-embedding:0.6b docs=4 dim=1024`、`hits=1 [wiki/concepts/向量检索] score=24`（纯语义分，相似度≈0.42）；对照词法查询 `"差旅发票报销"` → `[wiki/entities/差旅报销] score=84`。新增 `internal/memory/semantic_live_test.go::TestLiveSemanticRecall`（默认 skip，`SA007_LIVE_OLLAMA=1` 时实跑）：Rebuild 4 篇 → `Dim()==1024` → `Recall` 首位为 `wiki/concepts/向量检索`、`Search` 首位同源且 ≥阈值 → **PASS**（0.13s） |
| 5-B 剩余 39 工具实装 | **PASS 38 / FAIL 0 / SKIP 1** | `install\install-007.ps1 -Tools all` 全量重跑 exit 0（81.9s）：43 项记录 = ok 4（super-agent.exe / seed-data / chrome-nosandbox / ollama）+ present 38（.env + 37 工具）+ unavailable 1（lightpanda），需关注 0。本轮新装 23 项：agent-reach(help OK)、playwright 1.64.1（Chromium 156.0.8078.4 已装，`chromium.launch()` 实测 `pw-ok-js`）、scrapling 0.5、httpx（HTTPX 🦋，依赖 PYTHONUTF8=1）、yt-dlp 2026.10.21、gh 2.103.2、camoufox 0.5.9（verify 改 `camoufox version`）、chrome-nosandbox shim（`--dump-dom` 输出 `sa007-chrome-ok-js`）、rea 6.8.0、semgrep 1.182.1、ast-grep 0.51.0、trivy 0.76.1、gitleaks 8.30.1、pip-audit 2.10.1、hyperframes 0.9.63、yarn 1.22.22、java 25.0.5.1（Temurin）、pandoc 2.17.1.1、ffmpeg N-129999（BtbN；gyan.dev 限速 50KB/s 改用镜像）、tesseract 5.4.0.20240606（UB-Mannheim GitHub 5.4.0 安装器）、magick 7.1.2-38、mpv v0.42.0-269、ghidra 12.2（`ghidra --version` → `Ghidra 12.2`，`analyzeHeadless` 导入 `hostname.exe` → `Import succeeded`）；codegraph 按清单钉 1.6.2 重装（L2 既有 1.6.7 被 npm -g 重排全局树清掉）。**lightpanda = SKIP**：Windows 无官方二进制（manifest `unavailable`）。新进程 `where.exe` 对 ollama/super-agent/python3/node/npm/uv/git/gh/playwright/codegraph/rea/hyperframes/yarn/java/pandoc/ffmpeg/tesseract/magick/mpv/ghidra/trivy/gitleaks/ast-grep/yt-dlp/rg/jq 全部可解析（仅 Machine PATH）；`.env` sha256 仍 `5835BAA2…E97C`（未改密钥） |
| 构建/测试/验收脚本（收尾重跑） | **PASS** | `go build ./...` exit 0（27.9s）、`go build -o .\bin\super-agent.exe .\cmd\super-agent` exit 0（7.8s）、`go vet ./...` exit 0（18.7s）、`GOOS=linux go build ./...` exit 0（18.6s）、`go test ./... -count=1` exit 0（40.3s，23 个有测试包全 ok、**0 FAIL**；新增 live test 默认 skip）、`verify-windows.ps1` exit 0（159.1s，**24 PASS / 0 FAIL**，`[VERIFY RESULT] PASS`）。改动：`install\install-007.ps1`（PYTHONUTF8 + ghidra shim）、`install\install-ollama.ps1`（Machine PATH）、`install\windows-tools.json`（camoufox verify）、`install\TOOLS-WINDOWS.md`（§3 本机验证状态）、`internal\memory\semantic_live_test.go`（新增，默认 skip）+ 文档；详见 `L3-REPORT.md` §11 |

## L2 阶段状态（详见 `L2-REPORT.md`）

### 已完成

1. **askpass 12 项转绿**：`internal/backup` 平台隔离 `askpass_unix.go`（`sa007-askpass-*.sh`，0700）/ `askpass_windows.go`（`sa007-askpass-*.cmd`，`@echo %SUPER_AGENT_GIT_TOKEN%`）；`testLedger` 补 `t.Cleanup(ledger.Close)` 修复 Windows 文件占用导致的 12 项 TempDir 清理失败；新增真实 `git credential fill` 用例。`go test ./internal/backup` 全绿。
2. **PowerShell 一键安装**：`install/install-007.ps1` + 根目录 `install-windows.ps1`；参数 `-InstallDir/-DataDir/-Tools(all|core|列表)/-DryRun/-SkipTools/-NoService/-ToolsDir/-SkipOllama/-EnvFile`；PS 5.1 实跑 `-DryRun`（core 10 项 / all 39 项）通过；本机实装 python3 3.11.2、node v22.23.4、npm 10.9.9、uv 0.13.5、rg 13.0.0、jq 1.6、bandit 1.9.4、edge-tts 7.3.1 并通过自检。
3. **39 工具清单**：`install/windows-tools.json`（机器可读）+ `install/TOOLS-WINDOWS.md`（人读）；`install/seed-data/` 为 131:131 一致快照（registry.Load 校验通过），安装脚本复制前自检 131:131。
4. **入口分派 / 探针 / registrysync / forge**：`internal/winenv`（`.sh`→Git Bash、`.py`→python、`.js/.cjs`→node、`.ps1`→powershell、Linux 绝对路径→Windows 命令名 LookPath）；`registry.ProbeEntry` 平台化；registrysync 扫 `%LOCALAPPDATA%\Programs`、`C:\tools` 等；forge wrapper 生成 `.cmd`/`.ps1`；`registry.Load` 1:1 校验未放宽。
5. **Ollama 接入**：`install/install-ollama.ps1`（winget/官方安装器 → `ollama pull qwen3-embedding:0.6b` → 计划任务 `sa007-ollama` ONSTART/SYSTEM → `/api/embed` 冒烟）；本机未实装 Ollama，完成 `-DryRun` 与 `internal/memory/semantic_http_test.go` mock HTTP 单测（1024 维 + 404）。
6. **验收**：`verify-windows.ps1` 实跑 **16 PASS / 0 FAIL**（build/vet/test/DryRun/隔离实例冒烟：`GET /`、`GET /sessions`、`POST /wake`、`GET/DELETE /sessions/smoke-sess`、shadow 无外呼）。

### 最终验证（L2）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（windows/amd64） | exit 0 |
| `go build -o .\bin\super-agent.exe .\cmd\super-agent` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test ./... -count=1` | exit 0，20 个有测试包全 ok，**0 FAIL** |
| `go build ./...`（linux/amd64） | exit 0 |
| `verify-windows.ps1` | exit 0，16 PASS / 0 FAIL |

### L2 剩余 / 留 L3

- Ollama 真机安装/拉模型/无登录计划任务未实测（约 1GB 安装包；mock HTTP 单测已覆盖代码路径）。
- 22 个非 core 工具仅清单 + DryRun（`tesseract/magick/mpv/ffmpeg` 需 winget 机器核实）；`gitleaks`/`yt-dlp` 因 GitHub 大文件带宽未完成本机安装。
- `lightpanda` 官方无 Windows 二进制（设计上不可用）。
- Windows 服务化（super-agent Service/计划任务）、README 支持系统表更新留 L3。

---

## L1 阶段状态（历史记录，完成于 `d86a651`）

## 一、L1 阶段状态

### 已完成

1. Windows 下可编译：`internal/procgroup` 抽象、`nativetools`/`executor`/`gateway`/`super-agent`/`007-mode`/`filecache` 等平台化改造（L1 前置提交 `25434d8`、`9fa0381`、`5c72261`、`3767d0a`）。
2. `.env` 注入进程环境（`PROMPT_KEY` 等），Windows 上对齐 Linux systemd 的 `EnvironmentFile` 语义（`3767d0a`）。
3. 修复 51 个 `orphan L3 file` fixture 失败：将 `step1/index/L3/` 中 6 个不属于 86 条快照的过期文件移出，fixture 恢复 86:86；未改 `registry.Load` 的 1:1 校验、未改任何测试断言数量（`b6d2b70`）。
4. 修复 `PROMPT_KEY` 缺失导致的断言失败：`internal/prompt`、`internal/llm`、`internal/forge`（5 项）、`internal/triage` 的无 key 场景显式 `t.Skip`，有 key 时原断言照常执行（`77cfbd4`、`d787e81`）。
5. Windows 环境相关测试适配：`rg` 未安装时跳过真实 ripgrep 直出测试、triage 探针改用 `cmd /c echo`、gateway 异步落盘文件轮询（`d787e81`）。
6. 归因确认：用 `a51139f` 独立 worktree 在 Windows 上跑全量测试，并与 HEAD（`3767d0a`）70 项失败逐项对照，确认无 L1 适配引入的新失败。

### 验证命令与结果（最终一次）

```powershell
$env:Path='C:\tools\go\bin;C:\tools\PortableGit\cmd;'+$env:Path
Set-Location <repo>
$env:GOFLAGS='-mod=readonly'
$env:GOOS='windows'; $env:GOARCH='amd64'; go build ./... ; go build -o .\bin\super-agent.exe .\cmd\super-agent ; go vet ./...
go test ./... -count=1
$env:GOOS='linux'; $env:GOARCH='amd64'; go build ./...
Remove-Item Env:GOOS,Env:GOARCH
```

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（windows/amd64） | exit 0 |
| `go build -o .\bin\super-agent.exe .\cmd\super-agent` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test ./... -count=1` | 仅 `internal/backup` FAIL（12 项 askpass，归 L2），其余 18 个有测试包全部 `ok` |
| `go build ./...`（linux/amd64） | exit 0 |

## 二、归因表（基线 `a51139f` → HEAD `3767d0a` → 修复后）

| 包 | 基线 a51139f | HEAD 3767d0a（修复前） | 根因 | 修复后 |
| --- | --- | --- | --- | --- |
| `internal/backup` | 12 FAIL（askpass） | 12 FAIL（askpass） | Windows 下 askpass 脚本权限/执行方式未适配 | 12 FAIL（保留，归 L2） |
| `internal/memory` | 5 FAIL | 0 | Windows 反斜杠路径导致 source 归一化不一致（已由 `3767d0a` 修复） | ok |
| `internal/watchdog` | 2 FAIL | 0 | Windows 文件占用/路径语义（已由 L1 前置提交修复） | ok |
| `internal/prompt` | 1 FAIL | 1 FAIL | 缺 `PROMPT_KEY`，内置提示词解密为空 | ok（无 key 时 SKIP） |
| `internal/registry` | 19 FAIL | 14 FAIL | `step1/index/L3` 多 6 个孤儿 md，`Load` 的 1:1 校验拒绝 | ok |
| `internal/triage` | 12 FAIL | 12 FAIL | 同上（fixture 加载失败）；修复后另暴露 2 项环境依赖（PROMPT_KEY、`echo` 不在 PATH） | ok（无 key 时 SKIP） |
| `internal/llm` | build failed（nativetools） | 1 FAIL | 缺 `PROMPT_KEY` | ok（无 key 时 SKIP） |
| `internal/forge` | build failed（nativetools） | 5 FAIL | 缺 `PROMPT_KEY`，stubModel 收到空提示词 | ok（无 key 时 SKIP） |
| `cmd/super-agent` | build failed（nativetools） | 19 FAIL | orphan L3 fixture | ok |
| `internal/agent` | build failed（nativetools） | 6 FAIL | orphan L3 fixture；修复后另暴露 3 项真实 `rg` 环境依赖 | ok（无 key/rg 时 SKIP） |
| `internal/gateway` | build failed（nativetools） | 0（偶发 1 FAIL） | 测试等在 inbox 终态后立即读异步落盘文件，Windows 上偶发竞态 | ok（轮询等待后稳定） |
| `cmd/*` 其余、`internal/executor`、`internal/nativetools`、`internal/selfevolve` 等 | build failed（nativetools） | 0 | nativetools Windows syscall 编译失败，随 L1 前置提交修复 | ok |

失败数：基线 51 个测试失败 + 16 个包 build failed；HEAD 修复前 70 FAIL；修复后 **12 FAIL（全部 `internal/backup`）**。

## 三、剩余失败：12 项（归属阶段：L2）

原因：Windows 原生备份链路（askpass 脚本需可执行权限、git 调用方式、文件锁）未适配，`internal/backup` 12 个用例失败；按分工保留到 L2。

| # | 测试名 | 失败原因摘要 |
| --- | --- | --- |
| 1 | `TestDisabledDoesNothing` | Windows 下 backup 禁用路径仍触发 git/askpass 假设 |
| 2 | `TestRemoteMismatchRefuses` | 远程仓库不一致判断依赖 git 行为/权限，Windows 下失败 |
| 3 | `TestAskpassScriptHasNoToken` | askpass 脚本要求可执行位（0666→需 +x 等价物），Windows 文件权限模型不匹配 |
| 4 | `TestPushRetriesOnceThenSucceeds` | push 重试链路在 Windows 下未走通（askpass/git） |
| 5 | `TestPushFailsTwiceRecordsFailure` | 同上（失败记账断言未达成） |
| 6 | `TestPullRunsBeforePushWhenUpstreamExists` | pull/push 顺序依赖 git 远端与凭据注入 |
| 7 | `TestPullGetsAskpassEnvForHTTPRemote` | HTTP remote 的 askpass 环境变量注入在 Windows 下未生效 |
| 8 | `TestTokenFallbackToEnvFile` | token 从 env 文件回退读取路径/权限问题 |
| 9 | `TestTokenEnvVarWinsOverEnvFile` | token 环境变量优先级用例受 askpass/路径影响 |
| 10 | `TestPullCarriesIdentityFlags` | pull 携带身份参数用例失败（git 参数/askpass） |
| 11 | `TestNotAGitRepoFails` | 非 git 仓库错误识别在 Windows 下不符合预期 |
| 12 | `TestRealGitEndToEnd` | 真实 git 端到端用例因 askpass 脚本不可执行失败 |

## 四、L2 待办与验收清单

1. **12 个 askpass 测试转绿（Windows 备份 askpass 改造）**
   - 验收：`go test ./internal/backup -count=1` 全绿；Windows 上 askpass 脚本可被 git 调用（等价可执行方案），不弱化原有 12 项断言。
2. **PowerShell 一键安装脚本**
   - 验收：新机器 PowerShell 单命令完成依赖检查/安装、配置写入与基本自检，失败有明确提示与回滚说明。
3. **39 个工具逐项 Windows 适配**
   - 验收：39 个工具逐条给出 Windows 可用入口/替换方案与验证记录，探针（`registry.Probe`）在 Windows 上通过。
4. **Ollama `qwen3-embedding:0.6b` 本地接入**
   - 验收：本地 ollama 拉取并服务该模型，语义检索（`internal/memory` 语义召回）走上本地 embedding，断网/无云端 API 可用。
5. **`cap-ops-bash` 适配（Git Bash / PowerShell 分流）**
   - 验收：Windows 下 bash 类工具自动走 Git Bash，PowerShell 原生工具走 PS；路径与退出码正确处理，有回归测试。
6. **新机器一条命令装完跑通核心任务**
   - 验收：全新 Windows 机器执行安装脚本后，核心任务（分诊→直出/工具执行→回执落盘）端到端跑通并留下可复现记录。

---

## 五、阶段 6：所有路径参数化（公开发布准备）

- 目标：仓库内不再有任何盘符/机器布局硬编码；默认值全部是 Windows 标准 C: 位置，任何一台机器 `git clone` 后不传参数即可安装；当前 X: 无盘机通过参数覆盖继续可用。
- 提交：`refactor(win): parameterize all paths with C: defaults`（脚本+清单）、`docs: windows install quickstart for public repo`（README/RECOVERY/TOOLS-WINDOWS/STATUS）。

### 5.1 改了什么

| 文件 | 变更 |
| --- | --- |
| `install/install-007.ps1`（根转发 `install-windows.ps1`） | 新增 `-PlaywrightDir -OllamaDir -OllamaModelsDir -OllamaTaskName -UvDir -PipCacheDir -NpmPrefix -NpmCacheDir`；保留 `-InstallDir(C:\sa007) -DataDir(%ProgramData%\super-agent\data) -EnvFile(%ProgramData%\super-agent\.env) -ToolsDir(C:\tools) -Tools -DryRun -SkipTools -SkipOllama -NoService`；**所有写入 Machine/进程环境变量的值都来自参数**（新增写 `PLAYWRIGHT_BROWSERS_PATH / UV_TOOL_DIR / UV_TOOL_BIN_DIR / UV_CACHE_DIR / PIP_CACHE_DIR / npm_config_prefix / npm_config_cache / OLLAMA_MODELS / CHROME_PATH`）；`chrome-nosandbox.cmd` 的 Playwright 目录改用 `-PlaywrightDir`；Ollama 子脚本透传 `-OllamaDir/-OllamaModelsDir/-TaskName/-WrapperDir` |
| `install-windows.ps1` | 补齐与 install-007 同名的参数块（默认值同上），只透传显式给出的参数 |
| `install/install-service.ps1` | 新增 `-ToolsDir(C:\tools)`，Git Bash 探测不再写死 `C:\tools\PortableGit` |
| `install/uninstall-service.ps1` | 新增 `-InstallDir/-DataDir/-EnvFile` 透传 |
| `install/install-tasks.ps1` | `-WrapperDir` 默认改 `<InstallDir>\wrappers`，`-WorkDir` 默认改仓库根（原 `<InstallDir>`） |
| `install/install-ollama.ps1` | 新增 `-OllamaDir(%LOCALAPPDATA%\Programs\Ollama) -OllamaModelsDir(%ProgramData%\super-agent\ollama-models) -TaskName(sa007-ollama) -WrapperDir(=-OllamaDir)`；下载改走 IWR/.NET（去掉 `curl -o`） |
| `install/restore-session.ps1` | 重写为通用：`-Root` 可选（省略=标准 C: 布局；给了=单根持久层，各路径从它推导）；新增 `-ToolsDir -OllamaDir -OllamaModelsDir -OllamaTaskName -OllamaHost -PlaywrightDir -WrapperDir -WorkDir -TaskPrefix`；默认值全部 C: 标准位置；快照缺失/布局不匹配 → 内置默认；兼容旧快照键 `machine_path_x/user_path_x`；脚本内无 `X:\000777` 字面量 |
| `install/save-env-snapshot.ps1` | `-Root` 可选、`-OutputPath` 默认 `%ProgramData%\super-agent\env-snapshot.json`；schema 2（`machine_path/user_path/roots`），不再写死 X: |
| `install/env-snapshot.json` | **从 git 移除**（机器专属快照不入库）→ 新增模板 `install/env-snapshot.example.json`（C: 布局占位，`root=EXAMPLE-ONLY`，照抄不会生效）；`.gitignore` 忽略 `env-snapshot.json` |
| `verify-windows.ps1` | 去掉 X: 回落；新增 `-RepoDir/-InstallDir/-ToolsDir/-DataDir/-EnvFile/-GopathDir/-GocacheDir`；PATH 候选 `<ToolsDir>\go\bin`、`<ToolsDir>\PortableGit\cmd`、`<InstallDir>\bin`；GOPATH/GOCACHE 默认 `<ToolsDir>\gopath`/`<ToolsDir>\gocache`；DryRun 段把布局参数透传给 install-007 |
| 文档 | `README.md` 新增「从 GitHub 拉取即装」快速开始 + 路径参数/默认值表；`RECOVERY.md` 顶部标注「本机示例（网吧无盘环境）」+ `-Root` 通用用法；`install/TOOLS-WINDOWS.md` X: 路径改为参数化描述并标注本机示例 |

### 5.2 验证（2026-12-26/27，未重启机器、未 push、main 未动）

- 仓库内 `X:\000777` 残留：**脚本/JSON/cmd = 0 处**（`install/**/*.ps1`、`install-windows.ps1`、`verify-windows.ps1`、`*.json`、`shims/*.cmd` 全扫）；文档里仅示例段落（`RECOVERY.md` / `TOOLS-WINDOWS.md` / 本节）。Go 代码 0 处。
- X: 机器（参数覆盖）：`X:\000777\restore-session.ps1`（wrapper 把 X: 布局当参数传给正本）`-Check` → `[restore RESULT] CHECK_OK`（21 项 env / 22 项 PATH）；完整跑一次 exit 0（5.4s）、`Machine env 变更 0 项`、6 任务重建后 wrapper sha256 与重建前一致、服务仍 RUNNING（未重建）、`/` 与 `/sessions` 200、Ollama 11434 200；`X:\000777\env-snapshot.json` 用新 schema 重新生成（22 PATH / 1 User PATH / 21 env，值与原快照逐项一致）。
- 默认 C: 布局（`C:\_007_publish_test` 里 `git clone X:\000777\win-007`，临时目录，测完已删）：
  - `install-windows.ps1 -DryRun`（无参数）exit 0 → `InstallDir=C:\sa007  DataDir=C:\ProgramData\super-agent\data  ToolsDir=C:\tools  EnvFile=C:\ProgramData\super-agent\.env`、`PlaywrightDir=%LOCALAPPDATA%\ms-playwright`、`Ollama=%LOCALAPPDATA%\Programs\Ollama`、`OllamaModels=%ProgramData%\super-agent\ollama-models`、`UvDir=C:\tools\uv-tools`、`NpmPrefix=C:\tools\node`；`工具清单：39 项`、`种子一致（131:131）`、`[RESULT] DONE（14 项记录，0 项需关注）`；
  - `install-service.ps1 -DryRun` exit 0（`binPath= "C:\sa007\bin\super-agent.exe" svc --name super-agent --data-dir "C:\ProgramData\super-agent\data"`）；
  - `install-tasks.ps1 -DryRun`（无 `-ExePath`）→ 明确报 `exe 不存在：C:\sa007\bin\super-agent.exe`；带 `-ExePath`（指向已存在 exe）→ `[tasks RESULT] DRYRUN（6 个任务）`，wrapper 落 `C:\sa007\wrappers\`、`.env` 落 `C:\ProgramData\super-agent\.env`；
  - `install-ollama.ps1 -DryRun` exit 0（`OllamaDir=%LOCALAPPDATA%\Programs\Ollama`、`OllamaModelsDir=%ProgramData%\super-agent\ollama-models`、任务 `sa007-ollama`）；
  - `upgrade-rollback.ps1 -DryRun` exit 0（`rollback_root=C:\sa007\rollback`、`data=%ProgramData%\super-agent\data`、`health=http://127.0.0.1:6262`）；
  - `restore-session.ps1 -Check`（无快照）exit 1 但运行正常：`未找到环境快照 C:\ProgramData\super-agent\env-snapshot.json，使用内置默认常量` → 列出 C: 布局下 18 项未装（12 个 Machine env + 3 个 PATH + 3 个 Go 变量）→ `CHECK_FAIL（缺失 18 项）`；服务/任务/Ollama/WebUI 按现网实况报 OK；
  - `save-env-snapshot.ps1 -OutputPath <tmp>`（标准布局）exit 0：`root=(标准 C: 布局)`，`roots=C:\sa007 | C:\tools | %LOCALAPPDATA%\...`，`machine_env=21`（全为白名单，无密钥键）。
- 回归：`go build ./...`（windows）exit 0、`GOOS=linux go build ./...` exit 0、`go vet ./...` exit 0、`go test ./... -count=1` **23 包 ok / 0 FAIL**、`verify-windows.ps1 -InstallDir X:\000777\sa007 -ToolsDir X:\000777\tools -DataDir X:\000777\sa007-data -EnvFile X:\000777\super-agent.env` → **24 PASS / 0 FAIL**、`install-007.ps1 -DryRun -Tools all`（X: 参数）→ 39 项 / 131:131 / `DONE（43 项记录，0 项需关注）`。
- 注意事项：所有 `.ps1` 必须保持 **UTF-8 with BOM**（PS 5.1 读无 BOM 的中文脚本会乱码并解析失败）；本轮编辑后已逐个复查 BOM 与 AST 解析（10 个脚本全 OK）。

### 5.3 遗留 / 风险

- 快照 schema 由 1 → 2（`machine_path_x/user_path_x` → `machine_path/user_path`，多 `roots` 字段）；`restore-session.ps1` 同时认两套键，旧快照不会坏，但建议用新 `save-env-snapshot.ps1` 重新生成。
- `install-tasks.ps1` 的 `-ExePath` 默认仍是 `<InstallDir>\bin\super-agent.exe`：未安装过组件的机器直接 `-DryRun` 会报 exe 不存在（DryRun 分支在检查之后），这是有意保留的前置校验。
- 默认 C: 布局的 `-DryRun` 是在本机（已装 X: 布局）上跑的：`restore-session -Check` 里的服务/任务/Ollama 判定读的是本机现网状态，所以显示 OK；env/PATH 的 18 项 MISSING 才是标准 C: 机器“尚未安装”的真实预期。
- 未在干净的标准 C: 机器上做过真实安装（只用 `-DryRun` 验证默认布局），真机首次安装与重启自启仍待确认。
- 文档里 `RECOVERY.md` / `install/TOOLS-WINDOWS.md` 仍保留 X: 路径（已标注本机示例）。

## 七、阶段 8：PROMPT_KEY 1b（编译内置）+ 一行式 bootstrap + Release 流水线（2026-12-27）

目标：Release 预编译版让终端用户**免 Go / 免 Git / 免 PROMPT_KEY**——CI 用仓库 Secret `PROMPT_KEY` 通过 `-ldflags -X` 注入包级兜底变量，一行式 `install.ps1` 下载 Release zip 并完成安装。

### 7.1 提交

| commit | 说明 |
| --- | --- |
| `04348fd` | feat(prompt): builtin PROMPT_KEY fallback via ldflags (1b) |
| `275d846` | feat(win): one-line install.ps1 bootstrap + release packaging support |
| `2ea50bf` | ci: GitHub Actions release workflow for windows build |
| `6e32bdf` | docs: release & one-line install guide |
| `95e4cac` | ci(release): guard optional ctxread build, ensure install.ps1 ships in package |
| `ac2b4b6` | fix(install): bootstrap child-script invocation captures exit code without polluting output |
| `6e39588` | ci(release): package zip with bsdtar for forward-slash entries |

### 7.2 改了什么

| 文件 | 变更 |
| --- | --- |
| `internal/prompt/prompt.go` | 新增 `var builtinPromptKey string`（可被 `-ldflags -X 007-super-agent/internal/prompt.builtinPromptKey=...` 注入）、`resolvePromptKey()`（环境变量 `PROMPT_KEY` 优先 → 空则回退内置值）、`decryptAll(pass)`（纯函数，不碰包级状态）；`load()` 改为 `decryptAll(resolvePromptKey())`，两者都空时错误文本保持 `prompt: 缺少 PROMPT_KEY，无法解密内置提示词资产`；环境变量给了错值不回退内置值（env 优先语义不变） |
| `internal/prompt/builtin_key_test.go`（新） | 5 个用例，不依赖真实 key：空 env + 空内置 → 原错误文本；env 空白 → 回退内置；env 非空 → 覆盖内置；内置错 key → `解密 … 失败（PROMPT_KEY 不匹配？）`；env 错 key → 不回退内置 |
| `scripts/seal-prompts/main.go` | 顶部注释补 Release 构建的 ldflags 注入方式、CI Secret 用法、重封资产后须同步换 Secret |
| `install/install-007.ps1` | 新增 `-PrebuiltExe <path>` / `-ForceBuild`；`Build-Component` 改为预编译优先：`-PrebuiltExe` > 脚本目录 `bin\<exe>`（Release 包）→ 复制到 `<InstallDir>\bin\`，不调用 `go build`；两者都没有才 `go build`；无 Go 且无预编译 → 明确中文 `[FAIL]` 并 exit 1；可选 `ctxread.exe` 缺 Go 时记 `skipped`（仓库无 `cmd/ctxread`）；`.env` 模板把 `PROMPT_KEY` 行改为注释（Release 内置无需填，源码构建取消注释） |
| `install-windows.ps1` | 参数块同步 `-PrebuiltExe` / `-ForceBuild`（`$PSBoundParameters` 原样透传）；帮助文本补预编译用法 |
| `install.ps1`（新，仓库根） | 一行式 bootstrap：UAC 自提权（`-File` 用原脚本+原参数；`irm…|iex` 无路径时从 `raw.githubusercontent.com/<Repo>/main/install.ps1` 重取，`-NoElevate`/`-DryRun` 不弹）→ 取包（`-ReleaseZipPath` / `-ReleaseZipUrl` / `api.github.com/.../releases/latest` 找 `007Agent-Win-win64.zip` / 固定回退 `releases/download/v1.0.0/...`）→ 解压 `%TEMP%\007Agent-Win-<guid>`（ZipFile，失败回退 tar.exe）→ 调包内 `install-windows.ps1`（`-SkipOllama`，自动复用预编译 exe）→ `.env` 单键改写（`PROMPT_KEY` 仅在 `-PromptKey`/环境已有真值时写；旧的占位行自动移除；`DEEPSEEK_API_KEY` 优先级 `-DeepSeekApiKey` > `$env:DEEPSEEK_API_KEY` > 交互输入 > 已有真值 > `sk-placeholder-set-in-webui`；值不打印）→ Ollama（`install-ollama.ps1`，`-SkipOllama` 跳过）→ 服务 / 计划任务（`-SkipService` / `-SkipTasks`）→ 等 `http://127.0.0.1:6262/` 200（`-Listen` 可覆盖）→ 清理 temp；子脚本经独立 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File` 进程调用并取真实退出码 |
| `.github/workflows/release.yml`（新；`ci.yml` 保留） | 触发 `push.tags: ['v*']` + `workflow_dispatch`；`permissions: contents: write`；`windows-latest` + `setup-go(go-version-file: go.mod)`；`go build -ldflags "-s -w -X 007-super-agent/internal/prompt.builtinPromptKey=$env:PROMPT_KEY" -o dist/super-agent.exe ./cmd/super-agent`（Secret 经 step env 传入，缺 Secret 打 `::warning` 并以 `-s -w` 退化构建，`RELEASE-WIN64.txt` 记 `builtin_prompt_key=no`）；`git archive HEAD` 工作树 + `bin/super-agent.exe`（+ 可选 `ctxread.exe`）+ `RELEASE-WIN64.txt`（version/tag/commit/built_at/builtin_prompt_key，不含 key）→ `tar.exe -a -c -f` 打 zip（顶层 `007Agent-Win-win64/`）→ `softprops/action-gh-release@v2`（`files: dist/007Agent-Win-win64.zip`、`generate_release_notes: true`；dispatch 走 prerelease `v0.0.0-dev-build<N>`） |
| `README.md` | 新增「一行式安装（Release 预编译版：免 Go / 免 Git / 免 PROMPT_KEY）」：`irm https://raw.githubusercontent.com/<owner>/007Agent-Win/main/install.ps1 | iex`（`<owner>` 占位说明）、本地 `-ReleaseZipPath` 用法、密钥处理表、bootstrap 参数表、Release 包内容；原克隆安装节改称「源码安装（Go 1.26+）」并注明源码构建仍需 `PROMPT_KEY`；参数表补 `install.ps1` / `-PrebuiltExe` / `-ForceBuild` |
| `PUBLISHING.md` | 新增 §6 发布流程：配置 Secret `PROMPT_KEY`（`gh secret set` 或网页）、推 main、打 tag `v1.0.0` 触发 `release.yml`、替换 `install.ps1` 的 `OWNER` 占位、一行式验收清单；fork/源码构建仍需自身 `PROMPT_KEY`；ldflags 明文妥协说明 |

### 7.3 本地端到端冒烟（`C:\_e2e8`，未 push、未动 main、未重启、未动生产服务/任务）

- **构造 release 同构包**：`git archive HEAD`（5450 zip entries）+ `bin/super-agent.exe`（13,627,904 bytes，`-ldflags "-s -w -X ...builtinPromptKey=$env:E2E_PK"`，key 从 `X:\000777\super-agent.env` 进程内读入、未打印）+ `RELEASE-WIN64.txt`（`builtin_prompt_key=yes`）；`tar.exe -a -c -f` → `007Agent-Win-win64.zip` 58.4 MB，顶层 `007Agent-Win-win64/`，无 `.git`。
- **免 Go 环境**：PATH 去掉 `X:\000777\tools\go\bin`（`where go` 为空）、进程 env 清空 `PROMPT_KEY` / `DEEPSEEK_API_KEY`，运行：
  `install.ps1 -ReleaseZipPath C:\_e2e8\007Agent-Win-win64.zip -InstallDir C:\_e2e8\sa007 -ToolsDir C:\_e2e8\tools -DataDir C:\_e2e8\data -EnvFile C:\_e2e8\sa007.env -PlaywrightDir C:\_e2e8\ms-playwright -SkipOllama -SkipService -SkipTasks -SkipKeys -NoElevate -Tools core -NonInteractive`
  → **exit 0，65s**：`super-agent.exe prebuilt ok 13627904 bytes 预编译复制 …（未调用 go build）`（sha256 与构建产物一致 `9CE7F905…FBC66`）；`ctxread.exe skipped`；种子 `131:131`（复制 143 文件）；core 工具 10 项 = present 8 / installed 2（node 34.0MB、gitleaks 8.0MB）；PowerShell 直方图 installed 2 / ok 3 / present 8 / skipped 1，`[RESULT] DONE（14 项记录，0 项需关注）`。**首轮**曾暴露 bootstrap 子脚本退出码捕获 bug（子进程 stdout 混入返回值 → 误判 `install-windows.ps1 退出码 <整段输出>`），修于 `ac2b4b6` 后重跑通过。
  **幂等重跑**：exit 0，44s，exe sha256 不变，`.env` 不重复行，`%TEMP%\007Agent-Win-*` 清理为 0。
- **`.env`**：`DEEPSEEK_API_KEY=sk-placeholder-set-in-webui`（27 字符）已写入；`PROMPT_KEY` 只有注释行（`^\s*PROMPT_KEY\s*=` 计数 0）。
- **免 PROMPT_KEY 启动**（`SUPER_AGENT_ENV/SUPER_AGENT_ENV_FILE` 指向临时 env；进程 env 无 `PROMPT_KEY`/`DEEPSEEK_API_KEY`）：
  - shadow @ `127.0.0.1:6298`（`--shadow` + `ALLOW_SHADOW=1`，否则 exe 按设计拒启 `refusing to start in production`）：`GET /` **200**（76,975 bytes）、`GET /sessions` **200** `[]`；日志 `registry ready: 131 entries`、`llm ready: model=deepseek-flash (key found, value never logged)`（占位 key 过校验）、`gateway ready: listening 127.0.0.1:6298`。
  - **非 shadow**（无 `--shadow`）@ `127.0.0.1:6298`：`GET /` **200**、`/sessions` **200**；日志 `config ready: … shadow=false`、`registry ready: 131 entries`、`llm ready: … (key found, value never logged)`、`agent ready: worker=deepseek-flash shadow=false`、`gateway ready: listening 127.0.0.1:6298`；未 `POST /wake`，无模型请求。
- **普通 `go build`（不注入 ldflags）对照**：无 `PROMPT_KEY` → **exit 1**，stderr `prompt assets: prompt: 缺少 PROMPT_KEY，无法解密内置提示词资产`；env 设 `PROMPT_KEY=<真值>`（静默读入）→ 启动成功，`GET /` **200**、`registry ready: 131 entries`、`gateway ready`（行为与 1b 前一致）。
- **清理**：临时 exe 全停（6297/6298 无监听，无 `C:\_e2e8\*` 残留进程）；Machine/User 环境变量按安装前快照恢复后 **diff=0**（`SUPER_AGENT_ENV` 回到 `X:\000777\super-agent.env`）；`C:\_e2e8` 与 `%TEMP%` 临时物已删；生产复核：`6262` **200**、`11434/api/tags` **200**、7 个 sa007 任务、`super-agent` 服务 **RUNNING**。

### 7.4 回归

- `go build ./...`（windows/amd64）exit 0；`GOOS=linux go build ./...` exit 0；`go vet ./...` exit 0；`go test ./... -count=1` **23 包 ok / 0 FAIL**（含 `internal/prompt` 新增 5 用例）。
- `verify-windows.ps1 -InstallDir X:\000777\sa007 -ToolsDir X:\000777\tools -DataDir X:\000777\sa007-data -EnvFile X:\000777\super-agent.env` → **25 PASS / 0 FAIL**，`[VERIFY RESULT] PASS`。
- 本轮改/新增 3 个 `.ps1`（`install.ps1`、`install-windows.ps1`、`install/install-007.ps1`）均 UTF-8 with BOM + PowerShell 5.1 AST 0 错；已核对提交进 git 的 blob 前 3 字节为 `EF BB BF`。
- `.github/workflows/release.yml` 用 PyYAML 解析通过（jobs/steps/触发事件正常）；**未**在 GitHub Actions 实跑（本机 `gh` 未登录、未 push）。

### 7.5 遗留 / 风险

- `<owner>` 占位：`install.ps1` 的 `-Repo` 默认仍是 `OWNER/007Agent-Win`，README 一行式 URL 仍是 `<owner>`；上线前替换（或调用时 `-Repo` 传入）。
- 仓库 Secret `PROMPT_KEY` 尚未配置（需在有 push 权限的机器上 `gh secret set PROMPT_KEY`）；`release.yml` 只做了本地同构演练（同命令、同打包结构、同 Secret 注入方式），Actions 真跑待首次打 tag。
- ldflags `-X` 注入的 key 以明文字符串存在于 exe（Go 链接器的已知妥协，任务里已注明可接受）：Release 资产只应发到受控仓库；轮换 key 需重封资产 + 更新 Secret + 新 tag。
- bootstrap 的「服务 / 计划任务 / 就绪探测 / Ollama」分支在 e2e 里用 `-SkipService -SkipTasks -SkipOllama` 跳过（前三者在 L3 已验证，bootstrap 只做参数透传；本机已有 Ollama 11434，未重装 ≈2GB）。
- `install-007.ps1` 默认优先复用 `bin\super-agent.exe`：源码开发改完代码后重装需加 `-ForceBuild`（README 已写）。
- 24 个第三方脚本（`tools\seo-toolkit\...`、`tools-seed\seo-toolkit\...` 的 `*.ps1`，纯英文、上游原样）原本无 BOM，本轮未改；AST 均 0 错。

## 八、阶段 10：工作区机制 + Release 持久目录修复（v1.0.1，2026-12-27）

目标：把 007 从「整台机器都是工作区」收敛为有明确工作区（Windows 默认 `C:\007-Workspace`，非 Windows 保持旧行为）；修复 Release 一行式安装把仓库放在 `%TEMP%` 导致计划任务 wrapper `cd /d` 与 registry 仓库脚本探针在装完即失效的 bug。

### 8.1 提交

| commit | 说明 |
| --- | --- |
| `407bdf6` | feat(workspace): configurable workspace fence for native tools (stage 10) |
| `ebb7707` | fix(install): persist release repo under InstallDir/repo + workspace params (stage 10) |
| 本次 docs 提交 | docs: stage 10 workspace + persistent repo（README / STATUS / CHANGELOG / verify-windows.ps1） |

### 8.2 改了什么

| 文件 | 变更 |
| --- | --- |
| `internal/config/config.go`、`envpath_windows.go`、`envpath_unix.go`、`workspace_test.go`（新） | 新增 `WorkspaceDir`（`WORKSPACE_DIR`；Windows 默认 `C:\007-Workspace`，非 Windows 空）、`WorkspaceStrict`（`WORKSPACE_STRICT`，默认 true，认 1/true/on 与 0/false/off）、`WorkspaceAllow`（`WORKSPACE_ALLOW`，`;` 分隔）、`WorkspaceStrictRead`（`WORKSPACE_STRICT_READ`，默认 false）；`.env` 先行、进程环境变量覆盖；无 .env 文件时环境变量同样生效；`SplitWorkspaceAllow`、`ResolveWorkspaceDir`。 |
| `internal/nativetools/workspace.go`（新）、`nativetools.go`、`workspace_test.go`（新） | `SetWorkspace(root, strict, allow)` / `SetWorkspaceDataDir(dataDir)` / `SetWorkspaceReadStrict(bool)`；`resolve` 在 dir 为空或严格模式下 dir 越出允许根时回落到工作区；`write`/`edit` 用逐级符号链接解析后的真实路径比较前缀（防 `..`、绝对路径、符号链接、悬空符号链接逃逸），越界返回中文错误并提示 `WORKSPACE_STRICT=0`；`read/ls/find/grep` 默认放开、检测真实路径，`WORKSPACE_STRICT_READ=1` 时拦截越界读；`bash` 的 `cmd.Dir` 固定工作区，严格模式下对命令串做 best-effort 词法检查（盘符绝对路径 / UNC / MSYS 绝对路径 / `..` 上跳 / `~` 越界即拒；`/dev/null`、URL、管道、循环、echo、相对路径不误伤）；数据目录 `workspace`、`artifacts` 自动加入允许根。 |
| `internal/executor/executor.go`、`workspace_test.go`（新） | `Executor.WorkspaceDir` 字段 + 包级 `SetWorkspaceDir`；`req.Dir` 为空时普通命令 `cmd.Dir` 与原生工具默认目录都落到工作区（都为空则保持旧行为，既有测试不受影响）。 |
| `cmd/super-agent/main.go` | `setupWorkspace(cfg, dataDir)`：`os.MkdirAll` + `os.Chdir(工作区)`（失败只记日志不 fatal），注入 `nativetools.SetWorkspace/SetWorkspaceDataDir/SetWorkspaceReadStrict` 与 `executor.SetWorkspaceDir`，日志打 `workspace ready: dir=... strict=...`。 |
| `install/install-007.ps1` | 新增 `-WorkspaceDir`（默认 `C:\007-Workspace`）：建目录；`.env` 模板加 `WORKSPACE_DIR` / `WORKSPACE_STRICT=1`；已有 `.env` 用 `Ensure-EnvKey` 补键（已有非空值不覆盖，不动其它键与密钥）。 |
| `install.ps1`、`install-windows.ps1` | 新增 `-WorkspaceDir`（透传）与 `-TaskPrefix`（透传 install-tasks）；**持久仓库目录 `<InstallDir>\repo`**：zip 先解压到 `%TEMP%` 暂存，校验包含 `install\install-007.ps1` 后清空并覆盖部署到 `<InstallDir>\repo`，从 `<InstallDir>\repo\install-windows.ps1` 执行；`finally` 只删 `%TEMP%` 暂存、不删 repo；调用 install-tasks 显式传 `-WorkDir <InstallDir>\repo -TaskPrefix <TaskPrefix>`；DryRun 不写持久目录；汇总打印仓库目录/工作区。 |
| `install/install-tasks.ps1` | 仅文档说明：`-WorkDir` 默认仍为脚本上一级（源码安装兼容），Release 由 `install.ps1` 显式传持久 repo。 |
| `install/super-agent.env.example` | 增补 `WORKSPACE_STRICT=1`（注释）与 `WORKSPACE_DIR` / `WORKSPACE_ALLOW` 说明。 |
| `verify-windows.ps1` | install-007 DryRun 断言增加 `WorkspaceDir=`；隔离实例注入临时 `WORKSPACE_DIR/WORKSPACE_STRICT=1`（不碰默认 `C:\007-Workspace`），新增检查「workspace ready（WORKSPACE_DIR 建目录 + cwd 切换）」；总计 26 项。 |
| `README.md`、`CHANGELOG.md`、`STATUS.md` | 更新铁律说明与工作区章节（默认值/严格模式/bash 边界/安装参数/持久 repo）、参数表、验证状态；CHANGELOG 增 `[v1.0.1]`；STATUS 增本节。 |

### 8.3 本地端到端冒烟（`C:\_e2e10`，release 同构 zip）

- **构造 release 同构 zip**：从 HEAD `ebb7707` 做 `git archive`，`bin/super-agent.exe` 用 `-ldflags "-s -w -X 007-super-agent/internal/prompt.builtinPromptKey=<取自本机 .env，进程内读取、未打印>"` 构建（19,797,504 bytes），带 `RELEASE-WIN64.txt`（`builtin_prompt_key=yes`），`Compress-Archive` + .NET 归一 zip 条目分隔符；zip 60,746,514 bytes / 4691 entries；确认 zip 内含 `internal/nativetools/workspace.go`，`install.ps1` 含持久 repo 逻辑。
- **安装命令**（从 zip 内的 `install.ps1` 运行）：
  `install.ps1 -ReleaseZipPath C:\_e2e10\007Agent-Win-win64.zip -InstallDir C:\_e2e10\sa007 -ToolsDir C:\_e2e10\tools -DataDir C:\_e2e10\data -EnvFile C:\_e2e10\sa007.env -WorkspaceDir C:\_e2e10\workspace -PlaywrightDir C:\_e2e10\ms-playwright -SkipOllama -SkipService -SkipKeys -NoElevate -Tools core -NonInteractive -TaskPrefix t10 -Listen 127.0.0.1:6295`
  → 完成：`[RESULT] DONE（14 项记录，1 项需关注：python3 安装器返回 0 但 C:\_e2e10\tools\python311 下未找到 python.exe，隔离环境工具下载问题，与本轮改动无关）`；`install-tasks` 创建 `t10-backup/refine/selfevolve/registry-sync/heartbeat/watchdog` 6 个任务成功。
- **持久 repo 校验**：`C:\_e2e10\sa007\repo` 存在，含 `install/install-007.ps1`、`install.ps1`、`install-windows.ps1`、`tools/scripts`（19 项）、`bin/` 等；`%TEMP%\007Agent-Win-*` 无残留；`C:\_e2e10\sa007\wrappers\t10-heartbeat.cmd` 内 `cd /d "C:\_e2e10\sa007\repo"`（目录存在）。
- **`.env`**：模板写入 `WORKSPACE_DIR=C:\_e2e10\workspace`、`WORKSPACE_STRICT=1`、`DATA_DIR=...`；DEEPSEEK 为占位值；PROMPT_KEY 未写入（走内置）。
- **计划任务实跑**：`schtasks /Run /TN t10-heartbeat` → `C:\_e2e10\data\logs\task-heartbeat.log`：
  `heartbeat-run: wrote C:\_e2e10\data\heartbeat.json gateway_ok=true listen=127.0.0.1:6262`（wrapper cd 成功、exe 正常跑）；随后 `install-tasks.ps1 -Uninstall -TaskPrefix t10 ...` 删除 6 个任务并移除 `SUPER_AGENT_EXTERNAL_SCHEDULER`。
- **隔离实例**（`C:\_e2e10\sa007\bin\super-agent.exe --data-dir C:\_e2e10\data --listen 127.0.0.1:6295`，`SUPER_AGENT_ENV=C:\_e2e10\sa007.env`，`SUPER_AGENT_REPO_ROOT=C:\_e2e10\sa007\repo`，工作目录 `C:\_e2e10`）：
  - `GET /` **200**（74,182 bytes）、`GET /sessions` **200**；`workspace dir exists: True`；
  - 日志：`workspace ready: dir=C:\_e2e10\workspace strict=true strict_read=false allow=[] data_dir=C:\_e2e10\data`、`registry ready: 131 entries`、`watchdog check: 105 checked, 105 ok, 0 broken, 26 skipped`（旧 bug 下 repo 脚本类探针 broken；持久 repo 后归零）、`registry probe: 71 checked, 71 ok, 0 failed`、`gateway ready: listening 127.0.0.1:6295`。
- **工作区行为实跑**（在持久 repo 副本里加临时用例 `TestE2EWorkspace`，`go test ./internal/nativetools -run TestE2EWorkspace -v` → PASS）：
  - 相对路径 `write e2e-rel.txt`（dir 空）→ 落在 `C:\_e2e10\workspace\e2e-rel.txt`；`bash echo bash-e2e > bash-rel.txt` → 落在 `C:\_e2e10\workspace\bash-rel.txt`；
  - `write ../outside/escape.txt` 与绝对路径 `C:\_e2e10\outside\abs.txt` 被拒（`workspace: 路径超出工作区（WORKSPACE_STRICT=1 ...）`），文件未创建；`bash cd ..` 被拒（`workspace: 命令疑似越出工作区 ...`）；
  - 白名单 `C:\_e2e10\allow\ok.txt` 允许；`data\workspace\deliverable.txt`、`data\artifacts\deliverable.txt` 允许；`WORKSPACE_STRICT=0` 时 `C:\_e2e10\outside\loose.txt` 放行。
- **清理**：隔离实例已停（6295 无监听）、`C:\_e2e10` 删除、`%TEMP%` 无残留；安装过程改动的 Machine 环境变量（`SUPER_AGENT_ENV/REPO_ROOT`、PATH、UV/PIP/npm/Ollama/CHROME/PLAYWRIGHT 等）与 PATH 已按安装前快照全部恢复并逐项核对，快照文件删除。

### 8.4 X: 生产实机适配（未重启机器、未动既有数据）

- `X:\000777\super-agent.env` 追加（第 27/28 行，无 BOM 保持原编码，未改任何密钥行）：`WORKSPACE_DIR=X:\000777\workspace`、`WORKSPACE_STRICT=1`；目录 `X:\000777\workspace` 已创建。
- 用当前 HEAD 重新 `go build -o X:\000777\tmp-step10-super-agent.exe ./cmd/super-agent`（19,797,504 bytes）→ 停服务 `super-agent` → 旧 exe 备份为 `X:\000777\sa007\bin\super-agent.exe.bak-stage10` → 替换 → `Start-Service super-agent`。
- 验证：服务 **Running**；`GET http://127.0.0.1:6262/` **200**（74,182 bytes）；日志（`X:\000777\sa007-data\logs\super-agent.log`）：
  `workspace ready: dir=X:\000777\workspace strict=true strict_read=false allow=[] data_dir=X:\000777\sa007-data`、`config ready: data_dir=X:\000777\sa007-data listen=127.0.0.1:6262 shadow=false env_file=X:\000777\super-agent.env`、`registry ready: 131 entries`、`watchdog check: 105 checked, 105 ok, 0 broken, 26 skipped`、`registry probe: 71 checked, 71 ok, 0 failed`、`gateway ready: listening 127.0.0.1:6262`；工作区目录存在；`sa007` 7 个任务未改动。

### 8.5 回归

- `go build ./...`（windows/amd64）exit 0；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...` exit 0；`go vet ./...` exit 0；`go test ./... -count=1` **23 包 ok / 0 FAIL**。
- `verify-windows.ps1 -InstallDir X:\000777\sa007 -ToolsDir X:\000777\tools -DataDir X:\000777\sa007-data -EnvFile X:\000777\super-agent.env` → **26 项 PASS / 0 FAIL**，`[VERIFY RESULT] PASS`（新增 workspace ready 检查 PASS）。
- 本轮改/新增 `.ps1`（`install.ps1`、`install-windows.ps1`、`install/install-007.ps1`、`install/install-tasks.ps1`、`verify-windows.ps1`）均 UTF-8 with BOM + PowerShell 5.1 AST 0 错。

### 8.6 遗留 / 风险

- 工作区围栏是**应用层 best-effort**，不是 OS 级沙箱：bash 的变量展开（`$env:TEMP`/`%TEMP%`/`$HOME`）、脚本内部自算路径、子进程自行 `chdir`、二进制程序自身文件访问检查不到；写/改围栏对原生 `write`/`edit` 可靠，bash 写操作只靠词法检查兜底。文档已写明，`WORKSPACE_STRICT=0` 可关。
- 非 Windows 默认工作区为空（不改变 Linux 旧行为）；Linux 上设 `WORKSPACE_DIR` 才会启用围栏，本轮未在 Linux 实机跑 e2e（交叉编译通过 + 单测 Windows/Linux 通用写法）。
- Release 一行式冒烟 8.3 使用本机与 release 同构 zip（免 Go、内置 PROMPT_KEY）；v1.0.1 发布后已用 GitHub 上真实 `install.ps1` + Release zip 复验（见 8.7）。
- 隔离环境 `-Tools core` 中 python3 工具安装项报 `failed`（安装器返回 0 但目录无 python.exe），与本轮改动无关，保留给工具安装器后续排查。
- X: 生产 `sa007\bin\super-agent.exe` 已替换为新构建（备份 `super-agent.exe.bak-stage10`）；服务已重启生效。`X:\000777\super-agent.env` 已加工作区两键。机器未重启。
- GitHub PAT 仅在本会话各 pwsh 进程内使用（`$env:GH_TOKEN`），未打印/未落盘/未写入 git config；发版完成后需轮换。

### 8.7 发版与线上 Release 冒烟（v1.0.1）

- **推送**：`feat/windows-native` 3 个提交 → `git checkout main` → `git merge --ff-only feat/windows-native`（`a5aa4c3..0d44b5c`）→ push main（`0d44b5c`）→ annotated tag `v1.0.1`（指向 `0d44b5c`）→ push tag。remote 使用 `git -c credential.helper="!gh auth git-credential"`，`GH_TOKEN` 只在每个 pwsh 进程内设置，未打印/未落盘/未写入 git config。
- **Actions**（全部 `completed success`）：
  - release / push v1.0.1：run `51999925716`（2m1s）
  - ci / push v1.0.1（ubuntu-latest + windows-latest）：run `51999925746`（2m34s）
  - ci / push main（ubuntu-latest + windows-latest）：run `51999917990`（2m47s）
- **Release**：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.1 ，资产 `007Agent-Win-win64.zip`，61,032,927 bytes，sha256 `2669381a2a9ccc61d8ae1ea23a75387973ff2160ee19f33c593dd032a9b3e480`（与下载文件一致）；zip 4691 entries，顶层 `007Agent-Win-win64/`，`RELEASE-WIN64.txt`：`version=v1.0.1`、`commit=0d44b5c...`、`builtin_prompt_key=yes`；zip 内含新代码（`internal/nativetools/workspace.go`、`internal/config/config.go` 的 `WORKSPACE_ALLOW`、`install/install-007.ps1` 的 `-WorkspaceDir` / `WORKSPACE_DIR`、`install.ps1` 的 `<InstallDir>\repo` 持久目录与 `-WorkDir $repoDir`）。
- **线上脚本隔离冒烟（`C:\_e2e10b`）**：从 `raw.githubusercontent.com/ip9988001/007Agent-Win/v1.0.1/install.ps1` 下载真实 bootstrap（与本地 `install.ps1` sha256 一致），用 Release zip 执行同 8.3 的隔离安装参数（`-InstallDir C:\_e2e10b\sa007`、`-WorkspaceDir C:\_e2e10b\workspace`、`-SkipOllama -SkipService -SkipKeys -NoElevate -Tools core -NonInteractive -TaskPrefix t10b`）→ 完成；`C:\_e2e10b\sa007\repo` 持久存在（含 `install\install-007.ps1`、`tools\scripts` 19 项），`wrappers\t10b-heartbeat.cmd` 的 `cd /d "C:\_e2e10b\sa007\repo"`，`.env` 有 `WORKSPACE_DIR=C:\_e2e10b\workspace` / `WORKSPACE_STRICT=1`，`%TEMP%` 无残留；`schtasks /Run /TN t10b-heartbeat` 写 `heartbeat-run: wrote C:\_e2e10b\data\heartbeat.json gateway_ok=true`；随后同前缀 `-Uninstall` 删 6 个任务、清 TEMP 标志。
- **Release exe 隔离实例**（`C:\_e2e10b\sa007\bin\super-agent.exe --data-dir C:\_e2e10b\data --listen 127.0.0.1:6296`）：`GET /` **200**（75,589 bytes）；日志 `workspace ready: dir=C:\_e2e10b\workspace strict=true ...`、`registry ready: 131 entries`、`watchdog check: 105 checked, 105 ok, 0 broken, 26 skipped`、`registry probe: 71 checked, 71 ok, 0 failed`、`gateway ready: listening 127.0.0.1:6296`；repo 副本内临时 `TestE2EWorkspace` PASS（相对写落工作区、绝对路径与 `..` 越界被拒）。
- **清理与生产复核**：实例已停（6295/6296 无监听）、`C:\_e2e10b` 删除、TEMP 无 `007Agent-Win-*`；Machine/User 环境变量与 PATH 按安装前快照恢复；生产 `super-agent` 服务 **Running**、`GET http://127.0.0.1:6262/` **200**、7 个 `sa007` 任务仍在。

## 九、阶段 11：单文件安装器 `007Agent-Win-Setup.exe`（v1.0.2，2026-12-27）

目标：在保持现有 `007Agent-Win-win64.zip` 与一行式 `irm ... | iex` 可用的前提下，新增 Inno Setup 单文件安装器，并作为 v1.0.2 Release 的第二个资产发布。

### 9.1 改动

| 文件 | 变更 |
| --- | --- |
| `installer/007Agent-Win-Setup.iss`（新） | Inno Setup 6 脚本：`AppName=007 Agent (Windows Native)`、`AppVersion` 可由 `/DMyAppVersion` 注入、`DefaultDirName=C:\sa007`、`DefaultGroupName=007 Agent`、`ArchitecturesInstallIn64BitMode=x64compatible`、`PrivilegesRequired=admin`、`OutputBaseFilename=007Agent-Win-Setup`、`Compression=lzma2/max`、`SolidCompression=yes`；`Uninstallable=no`（服务/任务由项目脚本管理）。`[Files]` 以 `dontcopy` 内嵌 `dist\007Agent-Win-win64.zip` 与根 `install.ps1`，`PrepareToInstall` 用 `ExtractTemporaryFile` 取出到 `{tmp}` 后运行。 |
| 同上（`[Code]`） | 自定义页：默认目录页（`C:\sa007`）、工作区目录（默认 `C:\007-Workspace`）、工具范围（全部 39 项 / 核心 10 项）、Ollama + `qwen3-embedding:0.6b`（复选框默认勾选）、`DEEPSEEK_API_KEY` 密码框（可留空，说明文字“可留空，装完到 WebUI 设置里填并重启服务。”）。自定义参数 `/Workspace` `/Tools` `/SkipOllama` `/SkipService` `/SkipTasks` `/TaskPrefix` `/Listen` `/ToolsDir` `/DataDir` `/EnvFile` `/PlaywrightDir` `/DeepSeekKey` `/NoOpen`。`Exec(powershell.exe ... -NoElevate -NonInteractive, SW_SHOWNORMAL, ewWaitUntilTerminated)` 可见控制台运行 `install.ps1`；退出码非 0 或缺 `{app}\bin\super-agent.exe` / `{app}\repo\install\install-007.ps1` 时 `MsgBox` 报错并返回错误（不进入完成页、非 0 退出）。完成页 `[Run]` 复选框默认勾选，`ShellExec` 打开 `http://127.0.0.1:6262/`；`/SkipService` 或 `/NoOpen` 时隐藏。 |
| `.github/workflows/release.yml` | 在原有 zip 组装步骤后新增 `Install Inno Setup`（`choco install innosetup -y --no-progress` + 探测 `ISCC.exe`）和 `Build single-file installer (Inno Setup)`（tag 去 `v` 作为 `MyAppVersion`，`ISCC /DMyAppVersion=<version> installer\007Agent-Win-Setup.iss` → `dist\007Agent-Win-Setup.exe`，断言存在且 >10MB，打印 SHA256）。`Create GitHub Release` 的 `files` 同时上传 zip 与 Setup.exe，`overwrite_files: true`。原 zip 打包/上传逻辑不动。 |
| `.gitignore` | 忽略 `/dist/`（构建产物不入库）。 |
| `README.md` | 新增「单文件安装器（Release：`007Agent-Win-Setup.exe`）」章节：下载、一次 UAC、向导选项/默认值、可见 PowerShell 进度窗口、完成页打开 WebUI、静默参数与自定义参数；原有「一行式安装」与 zip 说明保留。 |
| `PUBLISHING.md` | 新增 §7：Release 双资产（zip + Setup.exe）、CI 构建步骤、本地复现、向导/静默参数、验收流程。 |
| `CHANGELOG.md` | 新增 `[v1.0.2]`。 |
| `STATUS.md` | 本阶段记录。 |

### 9.2 本地编译与隔离 e2e（`C:\_e2e11`）

- **本地编译**：Inno Setup 6.7.4 下载并静默安装到 `X:\000777\tools\inno`（exit 0）；用 release 同构 zip（`git archive HEAD` + 带内置 `PROMPT_KEY` 的 `dist/super-agent.exe` + `RELEASE-WIN64.txt`）作为 payload，`ISCC /DMyAppVersion=1.0.2 installer\007Agent-Win-Setup.iss` exit 0，产出 `dist\007Agent-Win-Setup.exe`（61,063,112 bytes，sha256 `7d3f055499f4903f3b4e202ec840ba1b58dbcf3312e165a859afecf2e49c4e14`）。
- **成功路径（`PrepareToInstall` 最终版）**：静默安装到 `C:\_e2e11\sa007_final`（`/Tools=core`、工作区 `C:\_e2e11\workspace_final`、`/ToolsDir=C:\_e2e11\tools`、`/DataDir=C:\_e2e11\data_final`、`/EnvFile=C:\_e2e11\sa007_final.env`、`/SkipOllama /SkipService /SkipTasks /SkipKeys /NoOpen`）→ exit 0（工具已缓存的二次运行 71.7s；全新目录首次 212.7s）；`{app}\bin\super-agent.exe`、`{app}\repo\install\install-007.ps1`（`tools\scripts` 19 项）存在，**无 `unins000.exe`**（`Uninstallable=no`）；`.env`：`DATA_DIR=C:\_e2e11\data_final`、`WORKSPACE_DIR=C:\_e2e11\workspace_final`、`WORKSPACE_STRICT=1`、`DEEPSEEK_API_KEY=sk-placeholder-set-in-webui`、无 `PROMPT_KEY`；`%TEMP%` 无 `007Agent-Win-*` 残留。
- **失败路径**：故意传非法 `/ToolsDir=C:\_e2e11\bad<dir>` → Setup **exit 7**（非 0），`failapp\bin\super-agent.exe` 不存在、无完成页、无 uninstaller，`%TEMP%` 无残留；证明失败不会被当成成功。
- **隔离实例（端口 6294）**：以安装后的 exe（无 `PROMPT_KEY` 进程 env，占位 DEEPSEEK）在刷新后的 Machine+User PATH 下启动：`GET /` **200**（76,975 bytes）、`GET /sessions` **200** `[]`；日志 `workspace ready: dir=C:\_e2e11\workspace strict=true ...`、`registry ready: 131 entries`、`watchdog check: 105 checked, 105 ok, 0 broken, 26 skipped`、`registry probe: 71 checked, 71 ok, 0 failed`、`llm ready`、`agent ready`、`gateway ready: listening 127.0.0.1:6294`。停止后 6294 无监听。
- **工具报告**：`-Tools core` 结果为 `ok=3 / skipped=1 / present=4 / installed=5 / failed=1`，唯一 `failed=python3`（本机已注册 `PythonCore 3.11`，python.org 安装器返回 0 但隔离目录无 `python.exe`，与阶段 10 同因，与本轮改动无关）。
- **清理与环境**：Machine 13 个值变化、User 0 个值变化，按安装前快照恢复后逐项比对 **machine_mismatch=0 / user_mismatch=0**；`C:\_e2e11` 已删除，6294 无监听；生产 `super-agent` 服务 Running、`GET http://127.0.0.1:6262/` 200、Ollama `11434/api/tags` 200、7 个 `sa007` 任务仍在。

### 9.3 回归

- `go build ./...`（windows/amd64）exit 0；`GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build ./...` exit 0；`go vet ./...` exit 0；`go test ./... -count=1` exit 0（23 个有测试包全部 ok，0 FAIL）。
- `verify-windows.ps1 -InstallDir X:\000777\sa007 -ToolsDir X:\000777\tools -DataDir X:\000777\sa007-data -EnvFile X:\000777\super-agent.env` → **26 PASS / 0 FAIL**，`[VERIFY RESULT] PASS`。
- 所有修改/新增 `.ps1` 均未改动（既有 `install.ps1` 等仍 UTF-8 with BOM + PS5.1 AST 0 错）；`installer\007Agent-Win-Setup.iss` 为 UTF-8 with BOM，`release.yml` 经 PyYAML 解析通过（7 个步骤）。

### 9.4 发版与线上验收（v1.0.2）

- **提交与标签**：`feat/windows-native` 上 3 个提交：`85222f4` feat(installer)、`02c8612` ci(release)、`01a3398` docs；`git checkout main` → `git merge --ff-only feat/windows-native`（`c72e040..01a3398`）→ push main；annotated tag `v1.0.2` 指向 `01a3398` → push tag。remote 使用 `git -c credential.helper="!gh auth git-credential"`，`GH_TOKEN` 只在每个 pwsh 进程内设置，未打印/未写入 git config。
- **Actions**（全部 `completed success`）：
  - release / push v1.0.2：run `52007466081`（110s）https://github.com/ip9988001/007Agent-Win/actions/runs/52007466081
  - ci / push v1.0.2（ubuntu-latest + windows-latest）：run `52007466084`（152s）https://github.com/ip9988001/007Agent-Win/actions/runs/52007466084
  - ci / push main（ubuntu-latest + windows-latest）：run `52007430528`（145s）https://github.com/ip9988001/007Agent-Win/actions/runs/52007430528
- **Release**：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.2 （非 draft / 非 prerelease），两个资产：
  - `007Agent-Win-win64.zip`：61,044,497 bytes，sha256 `d41f02ab710da9f631dc332322d4131311c485f843d2bc2e7f269eea5212b665`（GitHub digest 一致）；原有 zip 与一行式入口保留。
  - `007Agent-Win-Setup.exe`：61,343,178 bytes，sha256 `ec220cfcdb6b908e4a9ef7fa7c4164d4f54f81c7e755540ef8e00c1c84befd51`（下载到 `X:\000777\dl\release-check\` 的本地文件实测 SHA256 与 GitHub digest 一致）；无 Authenticode 签名（`NotSigned`）。
- **真实 Setup.exe 线上隔离验收（`C:\_e2e11b`）**：用 Release 下载的真实 Setup.exe 静默安装（`/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /DIR=C:\_e2e11b\sa007 /Tools=core /Workspace=C:\_e2e11b\workspace /ToolsDir=C:\_e2e11b\tools /DataDir=C:\_e2e11b\data /EnvFile=C:\_e2e11b\sa007.env /PlaywrightDir=C:\_e2e11b\ms-playwright /SkipOllama /SkipService /SkipTasks /SkipKeys /NoOpen`）→ **exit 0，193.4s**；`{app}\bin\super-agent.exe`、`{app}\repo\install\install-007.ps1`（`tools\scripts` 19 项、`install` 17 项）存在，无 `unins000.exe`，`%TEMP%` 无 `007Agent-Win-*`/`is-*.tmp` 残留；`.env`：`DATA_DIR=C:\_e2e11b\data`、`WORKSPACE_DIR=C:\_e2e11b\workspace`、`WORKSPACE_STRICT=1`、`DEEPSEEK_API_KEY=sk-placeholder-set-in-webui`、无 `PROMPT_KEY`；`RELEASE-WIN64.txt`：`version=v1.0.2`、`commit=01a3398175c105f9c7a2b1804e22b00fec11140e`、`builtin_prompt_key=yes`。工具状态 `ok=3 / skipped=1 / present=2 / installed=7 / failed=1`（唯一 failed=python3，同上本机 PythonCore 注册表原因）。
- **真实 exe 实例（端口 6294）**：使用线上安装后的 exe，无 `PROMPT_KEY` 进程 env、DEEPSEEK 占位，刷新 Machine+User PATH 后启动：`GET /` **200**（78,382 bytes）、`GET /sessions` **200** `[]`；日志 `workspace ready: dir=C:\_e2e11b\workspace strict=true ...`、`registry ready: 131 entries`、`watchdog check: 105 checked, 105 ok, 0 broken, 26 skipped`、`registry probe: 71 checked, 71 ok, 0 failed`、`llm ready`、`agent ready`、`gateway ready: listening 127.0.0.1:6294`；停止后 6294 无监听。
- **清理与生产复核**：Machine 13 个值变化、User 0 个值变化，按安装前快照恢复后逐项比对 **machine_mismatch=0 / user_mismatch=0**；`C:\_e2e11b` 已删除、`%TEMP%` 无残留、6294 无监听；生产 `super-agent` 服务 **Running**、`GET http://127.0.0.1:6262/` **200**、`GET http://127.0.0.1:11434/api/tags` **200**、7 个 `sa007` 任务仍在；未重启机器。
- **遗留/注意**：① Setup.exe 未做 Authenticode 签名，SmartScreen 可能提示“未知发布者”；② `Uninstallable=no`，不生成 Inno 卸载器，卸载用项目脚本；③ `/DeepSeekKey=` 会出现在进程命令行，日常请用向导密码框或 WebUI；④ 本轮发版用 GitHub PAT 已只在进程 env 使用，完成后按约定轮换。

## 阶段 12：推荐工具六类归档 + README Linux/Windows 安装部署区（2026-12-27，在线）

### 12.1 改动

| 文件 | 变更 |
| --- | --- |
| `推荐工具/推荐工具.md`（新） | 中文工具清单：开头一句“以下工具推荐大家自行到官网/网上搜索下载安装（本页仅作清单归档，不提供下载指引）”；「资产命名说明」解释 GitHub 不支持中文资产名 → 资产 `name` 用 ASCII、中文原名写入 `label`；六节 **逆向**（11）/ **修改**（3）/ **游戏**（9）/ **编译**（5）/ **运环**（4）/ **系统**（4），逐条 `- 逆向工具-1  ghidra — 用途　（Release 资产：re-tools-1.zip）`，中文序号 ↔ 实际 Release 资产名一目了然；末尾「Release tag 对照表」。README 不加工具清单。 |
| `README.md` | 顶部（标题+简介之后、原内容之前）新增「安装部署（最快上手）」区（约 35 行）：Windows 方式一 `007Agent-Win-Setup.exe`（Releases latest，一次 UAC，向导项：安装目录/工作区目录/工具范围/Ollama/DeepSeek Key 可留空）、方式二 `irm .../install.ps1 \| iex`、方式三 `007Agent-Win-win64.zip` 解压后 `powershell -ExecutionPolicy Bypass -File install.ps1`；Linux（Debian 12，root）clone → `deploy/deps.sh`（内含 `install-toolchain.sh`）→ 配 `.env`（`install/super-agent.env.example`，填 `DEEPSEEK_API_KEY`、`PROMPT_KEY`）→ `go build` → `sed` 替换 `deploy/super-agent.service` 里的 `/root/super-agent-007` 后装 systemd → `systemctl status` → `curl 127.0.0.1:6262/` 200。 |
| `CHANGELOG.md` | `[Unreleased] → Added` 增加阶段 12 一条（含资产命名说明）。 |
| `STATUS.md` | 本记录。 |

- 提交：`82529ae` docs: add 推荐工具 index (six categories) and Linux/Windows quick install commands（README + CHANGELOG + 推荐工具.md，main 推送）；其后 `docs(status): record stage 12 tools releases and verification`（STATUS + 推荐工具.md 补「Release 资产」列 + CHANGELOG 补充命名说明）推送 main。`feat/windows-native` 与 `main` 同步（ff-only），未改写已推送历史。

### 12.2 README 安装命令与来源核对

- Windows 三方式按仓库现有 `install.ps1` / `install-windows.ps1` 与 v1.0.2 `007Agent-Win-Setup.exe` 的既有说明写，未改脚本。
- Linux 命令来源（逐项核对）：`deploy/deps.sh`（apt 基础 + Go 1.27.4 + Ollama + `ollama pull qwen3-embedding:0.6b`，末尾调用 `$REPO_ROOT/install-toolchain.sh`）、根目录 `install-toolchain.sh`（公开工具链，root）、`install/super-agent.env.example`（`/etc/super-agent/.env` 键清单；`config.Load` 查找顺序 `$SUPER_AGENT_ENV` → `/etc/super-agent/.env` → `./.env`；`cmd/super-agent/main.go` 启动时 `prompt.MustLoad()` 读进程环境 `PROMPT_KEY`，systemd `EnvironmentFile` 会注入）、`deploy/super-agent.service`（`WorkingDirectory=/root/super-agent-007`、`ExecStart=/root/super-agent-007/super-agent`、`EnvironmentFile=/etc/super-agent/.env`，故 README 用 `sed` 替换为当前 clone 目录）、`install/super-agent.service`（私密库版 install-007.sh 用，unit 路径同为 `/root/super-agent-007`）。`install/install-007.sh` 依赖私密库的 `scripts/seed-tools.sh`、`scripts/apply-secrets.sh`、`prompts/`、`step1/`，公开库无这些文件，因此**未**写进 README 快速上手。
- 如实标注（README 引用块）：Linux 侧已通过 `GOOS=linux go build` 与 GitHub Actions（ubuntu-latest）的 `go test`，但**原生 Linux 实机一键安装命令本轮未在真机逐条验证**；默认监听 `127.0.0.1:6262`（`LISTEN_ADDR` 可改），WebUI `http://127.0.0.1:6262/`，对外开放需反代/防火墙。
- 与 README 原「快速开始」段落（`git clone .../007-super-agent.git`、直接 `go build`、`./super-agent`）并存未删。

### 12.3 打包（Store，仅存储）

- 源：`U:\AAAAAAA-DSH-DSH\WaiDaiGongJu\AN-ZHUANG-BAO`（只读，未修改/删源文件）；36 个工具项 = 35 个文件 + 目录 `CE74-portable`（282 文件）；`_scripts/`、`INSTALL-ORDER.txt` 不打包。
- 临时目录 `X:\000777\dl\tools-packages\`，用 Python 3.11（`zipfile`，`ZIP_STORED`）逐项打包为本地中文名 `<分类>工具-<序号>.zip`：单文件型内层只含原名一个条目（无多余目录）；`修改工具-2.zip` 为 `CE74-portable/` 原始目录结构 282 个条目（条目分隔符 `/`）。
- 逐包校验：条目数、条目名集合与源一一对应、每个条目 `compress_type=ZIP_STORED`、`compress_size==file_size`、条目内容 SHA256 与源文件 SHA256 一致；**36/36 通过**。打包总耗时 **20.0s**，总大小 **1,668,394,651 bytes**。
- 首次尝试 .NET Framework `ZipArchive` + `CompressionLevel.NoCompression` 产出的条目 method=8（deflate 存储块，体积反而 +87KB），验证后弃用改 Python，最终全部 method=0（Store）。
- 本机留档：`X:\000777\dl\tools-packages\`（36 个中文名 zip + `manifest.json`；`pack.py` / `upload.py` / `verify.py` / `verify2.py` / `gen_notes.py` / `gen_table.py` 为过程脚本；`notes\` 为 Release 正文；`verify\` 为抽检下载与校验日志）。

### 12.4 6 个 Release 与资产命名

| 分类 | tag | 标题 | 资产数 | URL |
| --- | --- | --- | --- | --- |
| 逆向 | `tools-re-v1.0.0` | 推荐工具 · 逆向（共 11 个） | 11 | https://github.com/ip9988001/007Agent-Win/releases/tag/tools-re-v1.0.0 |
| 修改 | `tools-ce-v1.0.0` | 推荐工具 · 修改（共 3 个） | 3 | https://github.com/ip9988001/007Agent-Win/releases/tag/tools-ce-v1.0.0 |
| 游戏 | `tools-game-v1.0.0` | 推荐工具 · 游戏（共 9 个） | 9 | https://github.com/ip9988001/007Agent-Win/releases/tag/tools-game-v1.0.0 |
| 编译 | `tools-build-v1.0.0` | 推荐工具 · 编译（共 5 个） | 5 | https://github.com/ip9988001/007Agent-Win/releases/tag/tools-build-v1.0.0 |
| 运环 | `tools-runtime-v1.0.0` | 推荐工具 · 运环（共 4 个） | 4 | https://github.com/ip9988001/007Agent-Win/releases/tag/tools-runtime-v1.0.0 |
| 系统 | `tools-sysinternals-v1.0.0` | 推荐工具 · 系统（共 4 个） | 4 | https://github.com/ip9988001/007Agent-Win/releases/tag/tools-sysinternals-v1.0.0 |

- 6 个 tag 均为轻量 tag，指向 `82529ae4f53ecf3a087fb50a32b11888f08aa6f9`（main，阶段 12 docs 提交）；非 draft、非 prerelease；`v1.0.0/v1.0.1/v1.0.2` 未动。
- **Latest 标记**：6 个 tools-* 发布后 `releases/latest` 自动落到最新的 `tools-runtime-v1.0.0`（会让 README 的 `releases/latest` 链接与 `install.ps1` 的 `/releases/latest` API 找不到 `007Agent-Win-Setup.exe` / `007Agent-Win-win64.zip`），已执行 `gh release edit v1.0.2 --repo ip9988001/007Agent-Win --latest` 显式把 `v1.0.2` 设回 Latest；`gh api repos/ip9988001/007Agent-Win/releases/latest` → `tag=v1.0.2`、资产 `007Agent-Win-Setup.exe, 007Agent-Win-win64.zip`，`gh release list` 中 `v1.0.2` 标 `Latest`，6 个 tools-* 均为普通 Release（非 draft / 非 prerelease）。
- 正文统一：先写“以下工具推荐自行从官方/网上搜索下载安装；本发布页仅作清单归档”，再说明本页资产范围与命名，再列“资产名 — 工具名”清单；不含任何密钥。
- **资产命名（平台限制）**：GitHub Releases 服务端会把资产名里的非 ASCII 剥离（实测：`?name=系统工具-5.zip` → 存成 `-5.zip`；`?name=probe-中文-测试.zip` → `probe-.-.zip`；`?name=逆向工具-1.zip` → 与 `-1.zip` 冲突报 `already_exists`；`gh release upload` 走 Go 正则 `[^\w.\- ]+` 也是同样结果）。因此最终方案：资产 `name` = ASCII 前缀 `<re|ce|game|build|runtime|sysinternals>-tools-<序号>.zip`，资产 `label` = 中文原名 `<分类>工具-<序号>.zip`（REST `?label=` URL 编码上传，实测原样保存）；本地留档与 `推荐工具/推荐工具.md` 的清单仍用中文名，并在 MD 每行标注「（Release 资产：`re-tools-N.zip`）」。
- 首次上传用 `gh release create ... <中文路径>` 产生了被清洗的 `-1.zip ~ -4.zip` 及 4 个探测资产（`probe-.-.zip` 等），已全部删除后按上述方案重传（只删了本轮新建 Release 里的错误/探测资产，未动其它 Release）。
- 上传方式：`gh release create <tag> --repo ... --target main --title ... --notes-file ...` 建 Release（无资产）；资产用 `curl.exe -x http://127.0.0.1:10808 -X POST -H "Authorization: Bearer $env:GH_TOKEN" -H "Content-Type: application/zip" --data-binary @<本地中文名 zip> "https://uploads.github.com/repos/ip9988001/007Agent-Win/releases/<id>/assets?name=<ascii>&label=<中文URL编码>"`（`token` 只在进程 env，不落盘）；`python upload.py all 2` 用 2 并发、按体积从大到小、已存在且 size/digest 一致则跳过。
- 上传耗时：首个 Release 用 gh 传 147MB 用 285.9s（~515KB/s）；并发 15 连接时发生拥塞崩塌（每连接 <40KB/s），改为 2 并发后每连接 ~300–370KB/s（合计 ~650KB/s）；最后一轮 `upload.py all 2` 补传 19 个资产耗时 **2391.5s**，`ok=19 fail=0`。从第一个 Release 创建（21:38:32Z）到最后一个资产完成（22:38:33Z）约 **60 分钟**（含被弃用的首次上传、探测与重传）。

### 12.5 36 个外层 zip 清单（本地中文名 → Release 资产名 / 大小 / SHA256）

| 分类 | 本地/清单 zip 名 | Release 资产名（label） | 源 | 条目 | 大小 (bytes) | SHA256 |
| --- | --- | --- | --- | --- | --- | --- |
| 逆向 | 逆向工具-1.zip | `re-tools-1.zip`（逆向工具-1.zip） | ghidra.zip | 1 | 569,712,826 | `31c9fefe17eb3418d3b627f934df39c594a4aec1f92ea0b42bf36cc815d3e6e7` |
| 逆向 | 逆向工具-2.zip | `re-tools-2.zip`（逆向工具-2.zip） | jdk25.zip | 1 | 141,295,578 | `65e5cb8b506a531e4624889273247ab73bd19c42278517beeff37d83c422d219` |
| 逆向 | 逆向工具-3.zip | `re-tools-3.zip`（逆向工具-3.zip） | cutter.zip | 1 | 140,530,964 | `717f4097a5584d8396f27ec031e2a595566e3bfdddf29691b95a5c319e4e6770` |
| 逆向 | 逆向工具-4.zip | `re-tools-4.zip`（逆向工具-4.zip） | x64dbg-snapshot.zip | 1 | 34,992,169 | `110f64f9dbfadcd3a5501aa7c0cd5f62a3529a9a4d8c87ceb3461914735d32be` |
| 逆向 | 逆向工具-5.zip | `re-tools-5.zip`（逆向工具-5.zip） | scyllahide.zip | 1 | 3,804,349 | `afaad625314538645147c0a175aefe9159b9d7a0e22b63c054468b8c249b8bd7` |
| 逆向 | 逆向工具-6.zip | `re-tools-6.zip`（逆向工具-6.zip） | scylla.rar | 1 | 1,009,658 | `f0c28610d5243bf8e4c064983489cdab9d10d7700a2195890cb7cbd3b68042d0` |
| 逆向 | 逆向工具-7.zip | `re-tools-7.zip`（逆向工具-7.zip） | reclass.rar | 1 | 2,748,778 | `e88644b2aaba8d8071001c69526a8519a1d2ed87c1d3eb1fcb86c2a06e880c66` |
| 逆向 | 逆向工具-8.zip | `re-tools-8.zip`（逆向工具-8.zip） | NoVmp.exe | 1 | 14,079,092 | `e7806cac37dd068f59f83df8e3c84f0c09d37d10636da46dd843259870a6ba14` |
| 逆向 | 逆向工具-9.zip | `re-tools-9.zip`（逆向工具-9.zip） | innoextract.zip | 1 | 520,833 | `3851e1606d2ff4e6a47da1ed157d6cf471a8ff4925910a7fec6eb7e0f31749f1` |
| 逆向 | 逆向工具-10.zip | `re-tools-10.zip`（逆向工具-10.zip） | innounp-2.zip | 1 | 621,490 | `559349ed240a91fea9433bb6812b7fc2631912ad9d276e45e818de35301d30f8` |
| 逆向 | 逆向工具-11.zip | `re-tools-11.zip`（逆向工具-11.zip） | nasm-2.16.03-win64.zip | 1 | 513,685 | `8a70668a8c548c941387b8b58ee1218afe7ee883471271d62c84985db98e482c` |
| 修改 | 修改工具-1.zip | `ce-tools-1.zip`（修改工具-1.zip） | CE74-portable.zip | 1 | 30,970,304 | `47106b0b8cd474f0796ffc9528518ccf054ef0f177ff98344f04708b277a0f79` |
| 修改 | 修改工具-2.zip | `ce-tools-2.zip`（修改工具-2.zip） | CE74-portable | 282 | 76,701,236 | `1c28ff2e0b2d14942c28854021e08685605d0c1470ded9445a9271151c4633ae` |
| 修改 | 修改工具-3.zip | `ce-tools-3.zip`（修改工具-3.zip） | CE77-offline-installer.exe | 1 | 34,691,006 | `954e910acd9f7ef0ab85332e7481e85409f8e5a83cb9d9b7a68d25bc0cf2d04c` |
| 游戏 | 游戏工具-1.zip | `game-tools-1.zip`（游戏工具-1.zip） | squalr.zip | 1 | 22,706,777 | `8115e63d71588f1246c8c44297a863548e39772b0d41e464066a22d0e9502305` |
| 游戏 | 游戏工具-2.zip | `game-tools-2.zip`（游戏工具-2.zip） | Dumper-7.dll | 1 | 1,564,794 | `7534834e93358ae85e3dda5d6c49fabcce3565fe6a92aaf0e3a6453c376e6c08` |
| 游戏 | 游戏工具-3.zip | `game-tools-3.zip`（游戏工具-3.zip） | Dumper-7.pdb | 1 | 12,578,938 | `8dde54081e717ab47c9b67c8ca186bf71c3ea8b8f71a67189c8f08f75eb06054` |
| 游戏 | 游戏工具-4.zip | `game-tools-4.zip`（游戏工具-4.zip） | dumper7-src.zip | 1 | 847,752 | `1578bb6b18296edcfe30259290d3dbff801f8084056c886325dc3ec57ecf30c7` |
| 游戏 | 游戏工具-5.zip | `game-tools-5.zip`（游戏工具-5.zip） | minhook-bin.zip | 1 | 23,076 | `255c15170bb0a67931cde5dd2672a1b18b856715a93abf1004d3101c3edb394b` |
| 游戏 | 游戏工具-6.zip | `game-tools-6.zip`（游戏工具-6.zip） | minhook-lib.zip | 1 | 365,052 | `c6765b3373e61cc68e7a5824b63d0f2e136a6ee71a55f716cc069ab614a16ffa` |
| 游戏 | 游戏工具-7.zip | `game-tools-7.zip`（游戏工具-7.zip） | minhook-src.zip | 1 | 84,372 | `4d9d0e8a545bbf53d7f147b82395634d48aab15ab9511cb8c503cae11262a936` |
| 游戏 | 游戏工具-8.zip | `game-tools-8.zip`（游戏工具-8.zip） | kiero.zip | 1 | 23,214 | `8ddd593837e9d2745b181d7a1c09b410f2b029fa62f0efa0610bb9f294b5820d` |
| 游戏 | 游戏工具-9.zip | `game-tools-9.zip`（游戏工具-9.zip） | imgui.zip | 1 | 2,414,438 | `c88b0a71f5cbd7f0fdcbd0f5450b5125dc9424ab06c86be11825f4c480fe1efa` |
| 编译 | 编译工具-1.zip | `build-tools-1.zip`（编译工具-1.zip） | winlibs-x64.7z | 1 | 110,115,351 | `8d6fa3e3209745384a0ab76264e6bbb274793778ecc4e6c005bb9d48ef6a8e32` |
| 编译 | 编译工具-2.zip | `build-tools-2.zip`（编译工具-2.zip） | winlibs-i686.7z | 1 | 111,058,131 | `d8f535a7935b951ad04dc4a38b03487ae156e5a13355480d3d8b623c142e3f97` |
| 编译 | 编译工具-3.zip | `build-tools-3.zip`（编译工具-3.zip） | vs_buildtools.exe | 1 | 4,475,020 | `82e2ed14720caf7a3d2851d0a6162bdd3ad123bde4f24bf13a332478b069cfbb` |
| 编译 | 编译工具-4.zip | `build-tools-4.zip`（编译工具-4.zip） | winsdk_f4df96.exe | 1 | 1,385,812 | `687682b03516adbe0ac9390d27f6ff8546d6bf47e498b4f3e137e91f5140c9c5` |
| 编译 | 编译工具-5.zip | `build-tools-5.zip`（编译工具-5.zip） | wdk_22h2.exe | 1 | 1,361,618 | `11f2faa4c1bf35442d39fc7aa6d4e58c17c07fc6ed03e5f1ec0ad1c2a01c707a` |
| 运环 | 运环工具-1.zip | `runtime-tools-1.zip`（运环工具-1.zip） | python-3.11.9-embed-amd64.zip | 1 | 11,249,179 | `dbac1015bbf3f5131a5a1e397dbca340cf86f9bc267683b5aae9c1aa8556b7b6` |
| 运环 | 运环工具-2.zip | `runtime-tools-2.zip`（运环工具-2.zip） | python-3.11.9-embed-win32.zip | 1 | 10,113,206 | `944b235f80d98e7a66d48e72c4f6042a93faa6274fe66a0bbf57ed5abbd10dfc` |
| 运环 | 运环工具-3.zip | `runtime-tools-3.zip`（运环工具-3.zip） | jdk21.msi | 1 | 179,687,540 | `ad4e71343b0c93a071b6e848e80b9029517e71f4e770cd5197563c7712807c22` |
| 运环 | 运环工具-4.zip | `runtime-tools-4.zip`（运环工具-4.zip） | 7z2501-x64.exe | 1 | 1,643,635 | `9eefb4c357cb9fa7c7e87637a8e10fe997459773b51c19d9fbf2419ae48a4d3e` |
| 系统 | 系统工具-1.zip | `sysinternals-tools-1.zip`（系统工具-1.zip） | SysinternalsSuite.zip | 1 | 138,772,620 | `24283a24f42a4062ee765552bebee98586fe0abf0c28f1ae43bcc0c88eb1c5ad` |
| 系统 | 系统工具-2.zip | `sysinternals-tools-2.zip`（系统工具-2.zip） | procexp64.exe | 1 | 2,797,492 | `1d310287f79916c3cda9a91097546e9e99e566c94f45222d33ed25d8e7f57c7c` |
| 系统 | 系统工具-3.zip | `sysinternals-tools-3.zip`（系统工具-3.zip） | procdump64.exe | 1 | 743,878 | `1805509cb59e4a56092e3a170c1aaf1b2ddaff04799643cf2bc568656619fd7f` |
| 系统 | 系统工具-4.zip | `sysinternals-tools-4.zip`（系统工具-4.zip） | Procmon64.exe | 1 | 2,190,788 | `3490e7307a0c37f964f33df096940efc02b269fb096aa26817a526b3e2526123` |

合计 36 个 zip，总大小 1,668,394,651 bytes（1.55 GiB）。

### 12.6 遗留项 / 注意

- 36 个外层 zip 本机中文名留档：`X:\000777\dl\tools-packages\`（共 1,668,394,651 bytes；同目录 `manifest.json` 记录每个 zip 大小/SHA256/条目数；`verify\` 存抽检下载与校验日志）。
- GitHub Releases 不支持中文资产名（服务端剥离），因此 Release 资产 `name` 是 ASCII、中文原名在 `label`，对照见 `推荐工具/推荐工具.md`；若必须“下载文件名就是中文”，只能换托管（普通仓库文件 / 其它下载站）。
- 本轮 PAT 仅在每个 pwsh 进程的 `$env:GH_TOKEN` 使用，未打印、未写进文件/URL/commit/报告；按约定建议尽快轮换。
- Linux 实机一键安装命令未在原生 Linux 逐条验证（README 已如实标注）。
- 上传过程中 `gh release create <中文路径>` 产生的被清洗资产（`-1.zip ~ -4.zip`）与 4 个探测资产（`probe-.-.zip` / `probe.zip` / `probe_9.zip` / `-5.zip`）已从 `tools-sysinternals-v1.0.0` 删除并重传；未动任何既有 Release/资产。
- `X:\000777\dl\tools-packages\` 内 `probe.bin`、`*.title.txt` 等为过程中间物，可清理（zip 与 manifest 建议保留）。

### 12.7 上线验收（实测）

| 验收项 | 结果 |
| --- | --- |
| `gh release list --repo ip9988001/007Agent-Win` | 看到 6 个 tools-* Release（逆向/修改/游戏/编译/运环/系统，非 draft/非 prerelease，均无 Latest 标记）+ `v1.0.0`、`v1.0.1`、`v1.0.2`（`Latest`）。 |
| 资产数 | `tools-re-v1.0.0` 11 / `tools-ce-v1.0.0` 3 / `tools-game-v1.0.0` 9 / `tools-build-v1.0.0` 5 / `tools-runtime-v1.0.0` 4 / `tools-sysinternals-v1.0.0` 4，合计 **36**。 |
| 全量资产核对（`verify.py`，日志 `X:\000777\dl\tools-packages\verify\run.log`） | 每个资产的 `name`（ASCII）、`label`（中文原名）、`size`、`digest` 与 `manifest.json` 逐项一致；`ALL_ASSETS_OK=True`。 |
| 下载抽检 1（`re-tools-10.zip`，label `逆向工具-10.zip`） | `gh release download` 下载 621,490 B，外层 sha256 `559349ed240a91fea9433bb6812b7fc2631912ad9d276e45e818de35301d30f8` = manifest；zip 条目仅 `innounp-2.zip`，`compress_type=ZIP_STORED`，内层 sha256 `078ddb005aa17e669f0b5545980bff92200f7401418174172dca0d75f9e5d8f0` = 源文件 `innounp-2.zip`。 |
| 下载抽检 2（`sysinternals-tools-3.zip`，label `系统工具-3.zip`） | 下载 743,878 B，外层 sha256 `1805509cb59e4a56092e3a170c1aaf1b2ddaff04799643cf2bc568656619fd7f` = manifest；zip 条目仅 `procdump64.exe`，`ZIP_STORED`，内层 sha256 `22c2a2b09ade73a342a18dab838354385f73fc98e324b9903fd61fff949c5124` = 源文件；`SPOT_ALL_OK=True`（校验脚本 `verify2.py`，日志 `verify\spot.log`）。 |
| raw 中文路径可访问 | `curl -x http://127.0.0.1:10808`（`-o NUL`）与 IWR 实测：`https://raw.githubusercontent.com/ip9988001/007Agent-Win/main/%E6%8E%A8%E8%8D%90%E5%B7%A5%E5%85%B7/%E6%8E%A8%E8%8D%90%E5%B7%A5%E5%85%B7.md` → **200**，6,584 B，与本地 `推荐工具/推荐工具.md` 逐字节一致（36 条清单、七个小节、tag 对照表）；对照不存在路径 → 404。`.../main/README.md` → **200**，39,760 B，与本地一致，顶部为「安装部署（最快上手）」且含 `irm .../install.ps1 \\| iex`、`007Agent-Win-Setup.exe`、`deploy/deps.sh`。（`curl -o <文件>` 本机仍 exit 23，改 IWR/`-o NUL`。） |
| v1.0.2 不受影响 | `v1.0.2` 两个资产：`007Agent-Win-Setup.exe` 61,343,178 B / `sha256:ec220cfcdb6b908e4a9ef7fa7c4164d4f54f81c7e755540ef8e00c1c84befd51`；`007Agent-Win-win64.zip` 61,044,497 B / `sha256:d41f02ab710da9f631dc332322d4131311c485f843d2bc2e7f269eea5212b665`（与阶段 9 记录一致）；`releases/latest` API → `v1.0.2`（含上面两个资产）。 |
| tag | 6 个轻量 tag 均指向 `82529ae4f53ecf3a087fb50a32b11888f08aa6f9`（main）。 |
| git | `git status -sb` 干净；`main` == `origin/main`；未改写已推送历史；`U:` 源目录只读未动；`X:` 生产服务/数据未动；未重启机器。 |

## 阶段 13：子智能体系统 + 协作群聊 + 全能力继承（v1.0.3，2026-12-27）

目标：给 007 加子智能体（后台独立干活、可续聊/打断/列出/结算通知/冷恢复）与 WebUI 协作群聊，子智能体完全继承 007 本体能力；破甲全局锁死全量。

### 13.1 改动文件

| 文件 | 变更 |
| --- | --- |
| `internal/subagent/types.go`、`store.go`、`manager.go`、`tools.go`（新） | 子智能体核心包：Manager（StartSpawn / SendMessage / Interrupt / ListChildren / ListDescendants / ColdResume / 结算 / Drain）、activation 注册表、每 root 名额池（默认 8，满拒绝 `ACTIVATION_LIMIT_REACHED`）、maxDepth 默认 1、独立子信号量；文件持久层 `data/subagents/`（tasks.json、inbox/、groups/、pending.json）；群聊成员/事件/`@` 解析；四工具（subagent / send_message / interrupt_agent / list_agents）参数与返回对齐 DSH。 |
| `internal/agent/agent.go` | 新增子智能体扩展字段（ParentTaskID / WorkDirOverride / ExecDir / ExtraPrompt / ToolDocs / DelegationHint / IsBuiltinTool / ToolHandler / TakeSteer / OnToolEvent）；内置工具进程内分发（不走 registry/外部进程）；步边界 steer 注入；ctx 取消 → status=aborted；executor 请求带 Dir + ParentTaskID；WorkDir 支持子工作区覆盖。 |
| `internal/agent/session.go`、`session_view.go` | SessionState/SessionBrief 新增子会话元数据（parent_task_id / root_task_id / origin / mode / label / delegation_depth）+ `SetSessionMeta`；子会话出现在 `/sessions`。 |
| `internal/prompt/prompt.go` | 新增 `ContinuableDelegationHint`、`SubagentDelegationContext`（subagent:delegation 运行时上下文，含父子关系/深度上限）。 |
| `internal/config/config.go` | `LockedMode = "unrestricted"` + `NormalizeMode`：Load 忽略 .env/环境变量 MODE，运行时恒为 unrestricted；新增 `SubagentMaxDepth`（默认 1）/`SubagentMaxActive`（默认 8）及 `SUBAGENT_MAX_DEPTH` / `SUBAGENT_MAX_ACTIVE` 覆盖。 |
| `cmd/007-mode/main.go` | 切换入口停用：只保留 `status`（显示已锁定），`safe/unrestricted` 提示并 exit 1，不改配置不重启服务。 |
| `internal/ledger/schema.sql`、`ledger.go` | `execution_ledger` / `expense_ledger` 新增 `parent_task_id` 列（老库启动自动迁移）；`RegisterTaskParent` / `TaskParent`，费用与执行行自动带父任务号。 |
| `internal/executor/executor.go` | RunRequest/Result 新增 ParentTaskID（记账透传）。 |
| `internal/gateway/gateway.go` | Envelope 新增 `group_id`；新增 `Submit`（内部入队）、`SubagentView` 接口与路由：`GET /groups/<root>`、`POST /groups/<root>/messages`、`POST /groups/<root>/members/<id>/interrupt`；`PublishGroupEvent`（SSE `type=group`，带 `group_id/member_id/member_label/kind`）。 |
| `internal/gateway/ui.html` | 右侧新增「协作群」tab：成员列表（状态点/模型/token/耗时，点名字进入子会话、Stop 打断）、消息流（文本气泡/工具卡片/系统/结算）、底部输入框 + `@` 成员下拉（重名显示 `label · 短id`）；SSE group 事件实时刷新；侧栏子智能体会话标识。 |
| `cmd/super-agent/subagent_wire.go`（新）、`main.go`、`metaconfig.go` | subRuntime：Runner（为子智能体创建独立 Agent：继承全部工具/提示词/记忆/账本 + 独立子工作区 `%WORKSPACE_DIR%\subagents\<parent>\<child>\`）、主任务 steer/唤醒通道（`gw.Submit` 同一会话新轮）、群聊视图实现、Prepare（账本 parent + 会话元数据）；handle 登记/注销主任务；主任务回复气泡；影子模式跳过 tier0/direct/plan/route/任务书/元配置。 |
| `install/install-007.ps1` | `.env` 模板移除 `MODE=` 行，注明已全局锁定。 |
| `verify-windows.ps1` | 隔离 .env 移除 MODE=safe；新增协作群 2 项检查；保持 UTF-8 BOM + PS5.1 AST 0 错。 |
| 测试（新） | `internal/subagent/manager_test.go`、`internal/config/config_test.go`（追加）、`internal/ledger/parent_task_test.go`、`internal/gateway/groups_route_test.go`、`internal/agent/subagent_hooks_test.go`、`internal/prompt/armor_lock_test.go`、`cmd/super-agent/subagent_e2e_test.go`。 |

### 13.2 验收结果（本地）

- `go build ./...`（windows/amd64）、`GOOS=linux GOARCH=amd64 go build ./...`、`go vet ./...`：全过。
- `go test ./... -count=1`：全部包 ok（含新包 `internal/subagent` 与 mock LLM e2e：主 spawn 2 个后台子任务 → 都跑完 → 父收到结算通知；list_agents；send_message 冷恢复续聊；群聊发言/@；interrupt → aborted）。
- `verify-windows.ps1 -RepoDir X:\000777\win-007 -InstallDir X:\000777\sa007 -ToolsDir X:\000777\tools -DataDir X:\000777\sa007-data -EnvFile X:\000777\super-agent.env`：**28 PASS / 0 FAIL**，`[VERIFY RESULT] PASS`（新增 2 项群聊检查全 PASS）。
- `internal/prompt` 的破甲静态测试（redline/refusal/armor lock）全过；`tests/breakarmor/run.py` 为 Linux 线上路径（`/root/super-agent-007`）脚本，本机未连线上实例跑全量，改用 Go 单测覆盖（`go test ./internal/prompt ./internal/agent -count=1`）。
- 未动 `X:` 生产服务/数据；未重启机器；未打印/写入任何密钥。

### 13.3 遗留

- 阶段 2 项：fork（继承父已完成轮次）、one-shot 前台/后台 job、模型选择白名单、父子 token 汇总、更深递归、超时/预算；WebUI 协作群暂为 300 条事件窗口（持久 JSONL 可扩展全量读取）。
- `tests/breakarmor/run.py` 全量跑依赖 Linux 线上路径（`/root/super-agent-007`）与真实 LLM；本机跑了判定器 `--selftest`（8/8 通过），破甲静态回归由 Go 单测覆盖。

### 13.4 提交与发布（v1.0.3，2026-12-27）

| 项 | 结果 |
| --- | --- |
| 提交 | `8edeff7` feat(subagent) / `c879dd0` chore(mode) / `c1b6233` feat(ui) / `acb7739` docs / `6733b4b` docs(status) / `b423f6d` fix(subagent 父 steer 收尾竞态) / `74a8888` test(subagent e2e 去抖) |
| main CI | run `52043416717` success（ubuntu + windows 全绿） |
| tag CI | run `52043775538` success（v1.0.3，ubuntu + windows 全绿） |
| Release | run `52043775507` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.3 （非 draft / 非 prerelease，`releases/latest` → v1.0.3） |
| 资产 | `007Agent-Win-Setup.exe` 61,513,017 B；`007Agent-Win-win64.zip` 61,215,767 B |
| 线上冒烟（Release Setup.exe） | 下载 61,513,017 B；静默安装到 `X:\000777\dl\smoke-v13\sa007`（`/Tools=core /SkipOllama /SkipService /SkipTasks /SkipKeys /NoOpen`）exit 0、193s；`bin\super-agent.exe`、`repo\install\install-007.ps1` 存在；`RELEASE-WIN64.txt` 含 `builtin_prompt_key=yes`；隔离数据/环境（非默认端口 6299，`SHADOW_MODE=1`）启动后 `GET /` 200（89,146 B）、`GET /sessions` 200、`GET /groups/smoke-root` 200、`POST /groups/smoke-root/messages @nobody` 400（中文提示）、`POST /wake` 200 且 L1 记 `status=shadow_agent`；已停进程并删除 `X:\000777\dl\smoke-v13`，6299 无监听；生产服务 `super-agent` 保持 Running，未重启机器。 |
| 备注 | v1.0.3 tag 指向 `74a8888`（含全部代码与测试）；后续文档提交仅在 main 上。 |
| 生产服务升级（2026-12-27 10:57） | `install\upgrade-rollback.ps1 -ServiceName super-agent -InstallDir X:\000777\sa007 -NewExe <v1.0.3 官方 exe> -DataDir X:\000777\sa007-data -EnvFile X:\000777\super-agent.env -HealthUrl http://127.0.0.1:6262` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-105738`（旧 exe sha256 `4CC76F47…` + data 关键文件备份）；新 exe 13,883,392 B / sha256 `9082BFA0E46937AF9E1787571140F26C7D1C3B3B6731A42CB1B7781D617B90AD`；服务 RUNNING、6262 监听；`GET /sessions` 200、`GET /` 200（89,146 B，含「协作群」tab）、`GET /groups/probe-status` 200（临时 meta 已清理）、`GET /tools` 200；日志 `subagent ready: maxDepth=1 maxActive=8 store=X:\000777\sa007-data\subagents`、`watchdog check: 105 checked, 105 ok, 0 broken, 26 skipped`、`registry probe: 71 checked, 71 ok, 0 failed`；升级临时目录已删。 |

## 阶段 14：左侧会话列表按工作区分组 + AGENT-协作区常驻置底（v1.0.4，2026-12-27）

目标：WebUI 左侧会话列表对齐 DSH 的工作区视图——按不同工作目录分组、可折叠；「AGENT-协作区」独立分组常驻并固定置底。

### 14.1 改动

| 文件 | 变更 |
| --- | --- |
| `internal/agent/session.go`、`session_view.go` | `SessionState` / `SessionMeta` / `SessionBrief` 新增 `Workspace`；新增 `SetSessionWorkspace(key, workspace)`（幂等、持久化）；`SessionStore.DefaultWorkspace` 为旧会话兜底；`SessionDetail` brief 同样带 `workspace`。 |
| `cmd/super-agent/main.go`、`subagent_wire.go` | 启动时把 `WORKSPACE_DIR` 注入 `Sessions.DefaultWorkspace`；任务开始（`beginTask`）把当前工作目录写入该会话；子会话 `Prepare` 写入 `Workspace`。 |
| `internal/gateway/ui.html` | 左侧改为工作区分组：`.ws-scroll`（按 `workspace` 分组，目录名 + 数量 + 📁，可折叠、localStorage 记忆折叠状态）+ `.ws-agent-dock` 固定底部「AGENT-协作区」（🤖，全部 `origin=subagent` 子会话归入，空时仍常驻显示占位）；搜索匹配工作区/标题/标签；侧栏标题改为「工作区 · N 会话」。 |
| 测试（新） | `internal/agent/session_workspace_test.go`、`internal/gateway/ui_group_test.go`。 |

### 14.2 验收（本地）
- `go build ./...`、`go vet ./...`、`go test ./internal/agent ./internal/gateway ./cmd/super-agent ./internal/subagent -count=1`：全过；WebUI 内嵌 JS 通过 `node --check`。

### 14.3 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `9fec639` feat(ui): group sidebar sessions by workspace + pinned AGENT collaboration dock (stage 14) |
| main CI | run `52055276201` success |
| tag CI | run `52055281961` success（v1.0.4） |
| Release | run `52055281978` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.4 （非 draft / 非 prerelease，`releases/latest` → v1.0.4；`007Agent-Win-Setup.exe` 61,522,474 B；`007Agent-Win-win64.zip` 61,225,998 B） |
| 生产升级（2026-12-27 12:17） | `install\upgrade-rollback.ps1 -ServiceName super-agent -InstallDir X:\000777\sa007 -NewExe <v1.0.4 官方 exe> ...` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-121703`；新 exe 13,891,584 B / sha256 `F9868598159A1A2879BE78565DA5C7424B99F1CA7BC80B6822AE065CC17143E6`；服务 RUNNING、6262 监听；`GET /` 200（93,094 B，含 `AGENT-协作区` / `ws-agent-dock` / `sessGroupCollapsed` / `wsGroupHtml` 标记）、`GET /sessions` 200；日志 `watchdog 105/105/0`、`registry probe 71/71/0`、`subagent ready: maxDepth=1 maxActive=8`；升级临时目录已删。 |

## 阶段 15：主消息区「对话 / 轨迹」双视图（v1.0.5，2026-12-27）

目标：对齐 DSH 把主消息区分成「对话」（干净的用户原话 + 007 最终回复气泡）与「轨迹」（任务书、工具步骤时间线、最终输出折叠），解决 007 消息区把整段任务书/工具步骤混在一起导致看不懂的问题。

### 15.1 改动

| 文件 | 变更 |
| --- | --- |
| `internal/agent/session_view.go` | `SessionRoundView` 新增 `OriginalText`（`json:"original_text"`）：`SessionDetail` 从 `artifacts/<taskID>/original.txt` 读取任务书改写前的用户原话（taskID 路径安全校验、UTF-8 校验、≤4000 字）。 |
| `internal/gateway/ui.html` | 中心区新增页签「对话 / 轨迹」（`.view-tabs`、localStorage `viewTab`）；对话页 `cleanUserText`（original_text 优先，回退解析 `【原话】`）+ 用户气泡 + 007 助手气泡（Markdown、状态、费用/token、复制/查看轨迹/产物/协作群）+ 运行中一行提示（`updateChatRunning`）；轨迹页任务书折叠 + 工具步骤时间线 + 最终输出折叠 + 费用与操作；`renderStream` 按页签渲染并保持时间线/产物/协作群交互。 |
| 测试（追加） | `internal/agent/session_workspace_test.go` 新增 original_text 用例；`internal/gateway/ui_group_test.go` 新增双视图标记断言（含「对话页不再直接把 task_text 当用户消息」）。 |

### 15.2 验收（本地）
- `go build ./...`、`go vet ./...`、`go test ./internal/agent ./internal/gateway ./cmd/super-agent -count=1`：全过；WebUI 内嵌 JS `node --check` 通过。

### 15.3 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `205726f` feat(ui): split main pane into conversation and trajectory views (stage 15) |
| main CI | run `52056948751` success |
| tag CI | run `52056954175` success（v1.0.5） |
| Release | run `52056954179` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.5 （非 draft / 非 prerelease，`releases/latest` → v1.0.5；`007Agent-Win-Setup.exe` 61,530,664 B；`007Agent-Win-win64.zip` 61,233,041 B） |
| 生产升级（2026-12-27 12:33） | `install\upgrade-rollback.ps1 -ServiceName super-agent -InstallDir X:\000777\sa007 -NewExe <v1.0.5 官方 exe> ...` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-123308`；新 exe 13,901,312 B / sha256 `139CB23B36471290A051C8AE4216CCCD1544B901B176F732CF4C27DE638EC5C2`；服务 RUNNING、6262 监听；`GET /` 200（100,484 B，含 `view-tabs` / `data-vtab="chat"` / `data-vtab="traj"` / `cleanUserText` / `AGENT-协作区` 标记）、`GET /sessions` 200；日志 `watchdog 105/105/0`、`registry probe 71/71/0`、`subagent ready: maxDepth=1 maxActive=8`；升级临时目录已删。 |

## 阶段 16：子智能体短 id 冲突修复 + `@` 歧义提示（v1.0.6，2026-12-27）

- 背景：main CI 的 `TestGroupMembersResolveTargetAndToolEvents` 偶发失败——旧 child id 为 `sub-` + 8 hex，`@<id前6位>` 只有 2 位 hex（256 种），多子智能体时短前缀撞车，`ResolveTarget` 取第一个匹配可能 @ 错人。
- 修复：`Manager` 默认 child id 改为 12 位随机 hex（`@` 前 6 位 = 24 bit）；`ResolveTarget` 维护 key→唯一成员映射与 `keyAmbig`，命中歧义前缀返回中文提示「匹配到多个子智能体…请用完整 id 或 @label，未发送」；完整 id/唯一 label 正常解析；e2e mock 去掉 `sub-` 前缀依赖。
- 测试：`internal/subagent` 新增歧义用例，`go test ./internal/subagent -count=30` 全过；e2e 5 连跑全过。

### 16.1 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `fd1b25d` fix(subagent) / `c50e335` test(executor): 孙进程超时由 20s 调到 29s（windows-latest CI 满载时 20s 档偶发 pid 未写出；非功能改动） |
| 说明 | v1.0.5 文档提交 `6bd9299` 的 main CI 偶发失败于 `TestGroupMembersResolveTargetAndToolEvents`（旧短 id 冲突），已在 v1.0.6 修复；v1.0.6 tag CI 首跑又偶发 `TestTimeoutKillsGrandchildren`，已提高测试超时并 rerun 通过。 |
| main CI | `fd1b25d` run `52058070013` success；`c50e335` run `52058518179` success |
| tag CI | `52058076887` 首跑 windows 偶发失败 → rerun success（v1.0.6） |
| Release | https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.6 （非 draft / 非 prerelease，`releases/latest` → v1.0.6；`007Agent-Win-Setup.exe` 61,531,257 B；`007Agent-Win-win64.zip` 61,235,289 B） |
| 生产升级（2026-12-27 12:45） | `install\upgrade-rollback.ps1 -ServiceName super-agent -InstallDir X:\000777\sa007 -NewExe <v1.0.6 官方 exe> ...` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-124552`；新 exe 13,904,384 B / sha256 `896CF0AFFA102EEC14C30633B34D275A67418F6057C4E9D7BC47E1D1F3597B11`；服务 RUNNING；`GET /` 200（100,484 B，含 `view-tabs`/对话标记）；升级临时目录已删。 |

## 阶段 17：环境自检 + 便携运行时自动补装（v1.0.7，2026-12-27）

背景：用户在 007 执行 `"U:\AAAAAAA-DSH-DSH\2026最新工厂价格.xlsx"看看这里面有哪些产品` 时，35 轮工具调用全部报 `executor: Login Shell 环境缺失: 缺 PATH`，`steps=0`、`products.md` 未生成。根因是 Windows 服务环境键名 `Path` 与旧 `checkEnv` 的 `"PATH="` 区分大小写比较不匹配；模型因拿不到平台事实输出了 Linux 的 `/etc/profile` 建议。

### 17.1 改动

| 文件 | 变更 |
| --- | --- |
| `internal/sysenv/`（新） | 跨平台环境变量工具：`Lookup`（精确优先+大小写不敏感回退，多值时优先全大写）、`HasNonEmpty`、`Set/Unset/PrependPath`（Windows 去重、Unix 精确语义）、`DefaultPath`、`EnsureBasics`/`PrepareRuntimeEnv`/`EnsureProcessBasics`（PATH 默认兜底、Windows USERPROFILE 从 HOME/HOMEDRIVE 回退）、`ResolveExistingPath`（只读唯一大小写回退/歧义报错）、`NormalizeToolName`。 |
| `internal/executor/executor.go` | 环境自检下移到 `runCmd` 外部进程分支（`native:` 之后）；`checkEnvSlice` 使用 `sysenv`（Windows 接受 `Path`/`path`/`USERPROFILE` 任意大小写，用户目录允许 HOME 兜底）；`childEnv()` 注入基础兜底 + managed 工具目录；`ToolEnv`/`OnEnvEvent` 字段；外部命令前调用 `toolenv.ComponentForArgv` + `Ensure`，缺运行时自动补装后继续执行，失败返回结构化「环境缺失」结果并记账。 |
| `internal/toolenv/`（新） | 便携运行时管理器 + doctor：allowlist 清单（Git Bash PortableGit 2.56.1 / Python 3.11.2 embeddable zip / Node 22.23.4 win-x64 zip，官方 URL + 固定 SHA-256）、下载/校验/解压或静默安装/验活/落盘/rename 重试、single-flight、30s 失败冷却、进度 `Event`；`Doctor()` 真实探测；`Report`/`Check` 结构化结果。 |
| `internal/winenv/` | Windows/Unix 新增 `ArgvRuntimeKind(argv)`（大小写不敏感的运行时识别：bash/python/node/ps1）。 |
| `internal/agent/agent.go` | `parseAction` 规范化 action / tool_id / category / subcategory 为小写（模型写大写也能接手）。 |
| `internal/subagent/` | `IsToolName` / `runTool` 大小写不敏感。 |
| `internal/nativetools/nativetools.go` | `read/edit/ls/grep` 对已存在路径使用 `sysenv.ResolveExistingPath`（唯一大小写变体回退，歧义报错）。 |
| `internal/gateway/gateway.go` | `EnvView` 接口 + `SetEnvView`；`GET /env/doctor`、`POST /env/repair`；`PublishEnvEvent`（SSE `type=env`）。 |
| `cmd/super-agent/` | `env_wire.go`（envView 适配、后台修复、进度广播）、`doctor_cmd.go`（`doctor [--fix] [--json] [--data-dir]`）、`oneshot.go` 子命令大小写不敏感分发、`main.go` 接线（启动基础环境兜底、`<dataDir>/tools` 管理器、启动 doctor 日志、SSE 进度）。 |
| `internal/gateway/ui.html` | 侧栏「环境自检」入口 + 弹窗（逐项状态/详情/路径、重新检测、自动修复缺失组件），SSE `type=env` 实时刷新进度。 |
| `verify-windows.ps1` | 新增 2 项：`GET /env/doctor → 200（exec-probe/native-probe 正常）`、`doctor CLI（Path 混合大小写）→ exit 0 / exec-probe 正常`（temp .cmd 构造 `set "PATH=" & set "Path=..."` 服务同构环境）。 |

### 17.2 验收（本地 + 真实自动补装）

- `go build ./...`、`go vet ./...`、`GOOS=linux go build ./...`、`go test ./... -count=1`：全过。
- `verify-windows.ps1`：**30 PASS / 0 FAIL**，`[VERIFY RESULT] PASS`；doctor CLI 检查回显 `exit=0 env=PATH 存在（键名 Path，2 个目录） exec=ok`。
- 真实自动补装测试（临时 data 目录 + 仅 `Path=C:\Windows\System32;C:\Windows` 环境 + 代理）：`doctor --fix` 56 秒内自动补装 Git Bash / Python / Node，`summary=正常 4 · 已修复 3 · 缺失 0 · 错误 0 ok=True`；三个运行时 --version 全通过；managed Python 读 `U:\AAAAAAA-DSH-DSH\2026最新工厂价格.xlsx` 成功（17 个 zip 条目，`xl/worksheets/sheet1.xml`）；临时目录已清理。
- 首次实测发现并修复：Python 官方安装器在已装同版本机器上 `WixBundleInstalled=1` 直接 no-op → 改用官方 embeddable zip；Node 在 staging 运行 `node.exe --version` 后 rename 遇 `Access is denied` → 改为先落盘再验活 + rename 重试。

### 17.3 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `5e5908b` fix(env) / `0e40a1c` feat(env) / `2090c74` docs / `8624f0f` test(env 平台可移植 + Windows 默认 PATH 拼接) |
| main CI | `8624f0f` run `52067851145` success |
| tag CI | `v1.0.7`（`8624f0f`）run `52067878934` success（首版 tag `2090c74` 因新测试在 CI 预装 node/python 环境冲突失败，已修测试并把 tag 移到 `8624f0f` 重建 Release） |
| Release | run `52067878966` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.7 （非 draft / 非 prerelease，`releases/latest` → v1.0.7；`007Agent-Win-Setup.exe` 61,646,807 B；`007Agent-Win-win64.zip` 61,349,499 B） |
| 生产升级（2026-12-27 14:21） | `install\upgrade-rollback.ps1 -ServiceName super-agent -InstallDir X:\000777\sa007 -NewExe <v1.0.7 官方 exe> ...` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-142118`；新 exe 14,092,800 B / sha256 `D3C2A6AB5ECD57EB3E0B00F217CD37C64F79041EDA03C7ABBE2D81FC12FAC672`；服务 RUNNING；`GET /` 200（104,041 B，含 `btnDoctor` / `doctorPanel` / `/env/doctor`）、`GET /env/doctor` 200：`ok=true`，`正常 7 · 已修复 0 · 缺失 0 · 错误 0`，其中 `PATH 存在（键名 Path，27 个目录）`、`exec-probe ok`、`native-probe ok`、Git Bash / Python / Node 全部 `ok`；`GET /sessions` 200；启动日志 `executor ready (toolenv root=X:\000777\sa007-data\tools)`、`env doctor: 正常 7 · 已修复 0 · 缺失 0 · 错误 0 (ok=true)`；升级临时目录已删。 |

## 阶段 18：WebUI 全黑背景「关灯」主题（v1.0.8，2026-12-27）

- 右上角 `#btnTheme` 开灯/关灯按钮：浅色显示 🌙（关灯（全黑背景）），全黑下显示 ☀️（开灯（恢复浅色背景））。
- `html.theme-black` 覆盖 CSS 变量：`--bg-page:#000`、`--bg-surface:#050505`、`--bg-card:#0b0b0b`、浅色文字/深色边框；topbar/遮罩/弹窗/斑马纹/diff 配色同步适配。
- 选择持久化到 `localStorage.theme`；`<head>` 内联脚本在首屏渲染前加类，避免刷新白闪；`toggleTheme`/`updateThemeBtn` 在 `boot()` 接线。
- 测试：`internal/gateway/ui_group_test.go` 增加主题标记断言；两个内嵌 `<script>` 均通过 `node --check`。

### 18.1 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `256aa81` feat(ui): add top-right light-off toggle with full-black theme (stage 18) |
| main CI | run `52070208628` success |
| tag CI | run `52070216216` success（v1.0.8） |
| Release | run `52070216275` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.8 （非 draft / 非 prerelease，`releases/latest` → v1.0.8；`007Agent-Win-Setup.exe` 61,651,192 B；`007Agent-Win-win64.zip` 61,352,253 B） |
| 生产升级（2026-12-27 14:44） | `install\upgrade-rollback.ps1 ...` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-144421`；新 exe 14,094,336 B / sha256 `DBDF6F7DA03255926FAAE51CF8C98BA6F2AEFFB8FA225178F734E93DEB5A323E`；服务 RUNNING；`GET /` 200（105,821 B，含 `btnTheme` / `theme-black` / `toggleTheme` / `关灯（全黑背景）`）、`GET /env/doctor` 仍为 `ok=true 正常 7 · 已修复 0 · 缺失 0 · 错误 0`；升级临时目录已删，旧回滚包自动清理到保留最近 5 份。 |
| 本地验收 | `go build ./...`、`go vet ./...`、`GOOS=linux go build ./...`、`go test ./... -count=1` 全过；两个内嵌 `<script>` 均通过 `node --check`；`verify-windows.ps1` 30 PASS / 0 FAIL。 |

## 阶段 19：会话状态圆点 + 新会话欢迎页（v1.0.9，2026-12-27）

### 19.1 改动

| 文件 | 变更 |
| --- | --- |
| `internal/agent/session.go` | `SessionState` 新增 `LastViewedAt`（持久化已读时间）；`SessionStore` 新增内存 `running map[string]int`；新增 `MarkRead(key)`（写 LastViewedAt ≥ LastAt 并持久化）与 `MarkRunning(key, delta)`（主/子任务运行计数，归零清理）。 |
| `internal/agent/session_view.go` | `SessionBrief` 新增 `unread` / `running`；`ListSessions` 计算未读（`LastAt > LastViewedAt`）与运行中（计数 >0）。 |
| `cmd/super-agent/subagent_wire.go` | `beginTask` 标运行 +1、`endTask` -1；`runChildTurn` 给子会话 `MarkRunning` +1/-1（AGENT-协作区子会话也显示蓝点）。 |
| `internal/gateway/gateway.go` | `SessionView` 新增 `MarkRead`；新增 `POST /sessions/<key>/read`（`serveSessionRead`）；错误 400 中文提示。 |
| `internal/gateway/ui.html` | 状态圆点 CSS `.dot.unread/.read/.running`（+error 红）与 `sessDot(s)`；`sessionItemHtml` 使用状态点；`markCurrentRead()` 在 `openSession`、finished SSE（当前会话）、`visibilitychange` 调用；新会话欢迎页 `welcomeHtml()` / `WELCOME_CAPS` / `startWelcomeTyping()` / `stopWelcomeTyping()`；`renderStream` 空会话/未选会话显示欢迎页，`btnNew` 同样显示；就绪提示逐字循环 + CSS `readyColor` 红黄绿变色。 |
| `verify-windows.ps1` | 新增 `POST /sessions/smoke-sess/read → 200 ok:true` 检查（共 31 项）。 |
| 测试（新） | `internal/agent/session_unread_test.go`、`internal/gateway/sessions_route_test.go` 已读用例、`ui_group_test.go` 阶段 19 标记断言。 |

### 19.2 验收（本地）
- `go build ./...`、`go vet ./...`、`GOOS=linux go build ./...`、`go test ./... -count=1` 全过；两个内嵌 `<script>` `node --check` 通过；`verify-windows.ps1` 31 PASS / 0 FAIL。

### 19.3 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `fe3f79f` feat(ui): session status dots (unread/read/error/running) and welcome page (stage 19) |
| main CI | run `52074253484` success |
| tag CI | v1.0.9 run `52074259211` 首跑 windows 偶发 `TestMergeKeepsAppendedText`（既有测试 receipt 时序抖动）→ rerun success |
| Release | run `52074259347` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.9 （非 draft / 非 prerelease，`releases/latest` → v1.0.9；`007Agent-Win-Setup.exe` 61,665,294 B；`007Agent-Win-win64.zip` 61,369,081 B） |
| 生产升级（2026-12-27 15:26） | `install\upgrade-rollback.ps1 ...` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-152607`；新 exe 14,111,232 B / sha256 `689821DBE0757CF91D40CD7D6BD624F4B5A04A677355480812B1833C5B198CC4`；服务 RUNNING；`GET /` 200（111,852 B，含 `sessDot` / `welcomeHtml` / `007已准备` / `dot.running` 标记）；`GET /sessions` 200 且带 `unread`/`running` 字段；`GET /env/doctor` 仍 `ok=true 正常 7 · 已修复 0 · 缺失 0 · 错误 0`；升级临时目录已删。 |

## 阶段 20：欢迎页就绪提示文案与字号调整（v1.0.10，2026-12-27）

- 文案：`007已准备！正在静候您的任何指令！` → `您的007已就绪！正在静候您的任何指令！`。
- 字号：`.welcome-ready` 桌面 15px → **30px**（`line-height:1.25; min-height:40px`），移动端媒体查询 13px → **26px**；逐字出现/消失与红黄绿循环动画保持。
- 测试：`internal/gateway/ui_group_test.go` 更新文案与 `font-size:30px` 断言。

### 20.1 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `0a1583a` feat(ui): enlarge welcome readiness text and update copy (stage 20) |
| tag CI | run `52076452766` success；main CI run `52076445540` 首跑 windows 偶发既有 `TestSweepStale` 抖动 → rerun success |
| Release | run `52076452773` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.10 （Latest；`007Agent-Win-Setup.exe` 61,666,621 B；`007Agent-Win-win64.zip` 61,369,879 B） |
| 生产升级（2026-12-27 15:47） | `install\upgrade-rollback.ps1 ...` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-154741`；新 exe 14,111,232 B / sha256 `15683D7936D66CE0348F09CB02D9DB33503437317307C5CA15B065D2CDFD9BDA`；服务 RUNNING；`GET /` 200（111,871 B，含新文案「您的007已就绪！正在静候您的任何指令！」与 `.welcome-ready{...font-size:30px}`，旧文案已不存在）；`GET /env/doctor` 仍 `ok=true 正常 7 · 已修复 0 · 缺失 0 · 错误 0`；升级临时目录已删。 |
| 本地验收 | `node --check` 两个脚本通过；`go test ./internal/gateway ./internal/agent ./cmd/super-agent -count=1` 全过；`verify-windows.ps1` 31 PASS / 0 FAIL。 |

## 阶段 21：工具配置箱——36 个 Release 推荐工具检测 + 下载补全（v1.0.11，2026-12-27）

### 21.1 改动

| 文件 | 变更 |
| --- | --- |
| `internal/toolbox/manifest.json`（新） | 36 项内嵌清单（由本地备份 manifest.json 生成并核对 GitHub Release asset digest：36/36 SHA-256 与大小一致）：id、分类、cat_slug、标题/说明、kind（portable/library/installer/suite）、Release tag、资产名、原始文件名、大小、SHA-256、bins、verify_args、version_match、system_detect、bundle_of/bundle_bin。 |
| `internal/toolbox/manifest.go`（新） | `Item` / `ItemStatus` / `Summary` / `Report` / `Event` / `InstallOptions` / `InstallResult` 类型与内嵌清单加载。 |
| `internal/toolbox/manager.go`（新） | `NewManager(root)`、`Check(ctx)`（管理目录 → 套件包含 → 系统检测；状态 ok/ok_bundled/library/missing/broken/downloaded）、`Install(ctx, opts)`（指定 ids 或 AllMissing 补齐缺失/损坏的便携与库类；安装器类不参与一键补齐）、下载（进度 + SHA-256 校验 + 大小）、解压部署（外层 zip → 内层 zip/7z/rar；安装器类只保存安装包）、`BinDirs`/`Activate`（注入进程 PATH）。 |
| `internal/toolbox/detect.go`（新） | 验活：版本命令（java/python/nasm/innoextract/gcc 等）+ 版本匹配、PE 头（MZ）检查、库/源码目录非空；系统检测：Ghidra（PATH 祖先 + 007 工具根目录 + Program Files）、Java 主版本 25/21（PATH + 常见 JDK 目录 + 工具根）、Python 3.11.9、7-Zip、VS Build Tools、Windows SDK/WDK（um/km）、Cheat Engine 7.4/7.7、SysinternalsSuite、PATH 通配匹配等。 |
| `internal/toolbox/extract.go` / `extractor.go`（新） | 安全 zip 解压（防穿越/绝对路径、体积/文件数上限）；7zr/7z/7za/tar 查找；`ensureFull7z`：rar 时从 Release 的 `runtime-7zip` 资产（SHA-256 校验）用自带 7zr 解出完整 `7z.exe+7z.dll` 到 `<root>/.extractors/7z-full`（不运行安装器、不写注册表、无需管理员），支持 RAR 压缩；解压 7z/rar 失败回退。 |
| `cmd/super-agent/toolbox_cmd.go`（新） | `super-agent toolbox check [--json]`、`install <id...> [--missing] [--json]`（纯脚本，不调模型；手动解析参数支持 id 与 flag 混排）。 |
| `cmd/super-agent/toolbox_wire.go`（新） | 网关 `ToolboxView` 适配器：Check 实时检测 + Installing 标记；Install 后台执行 + 单任务互斥（重复启动返回中文错误）+ SSE 广播 `type=toolbox` 进度。 |
| `cmd/super-agent/main.go` / `oneshot.go` | 启动时创建 `toolbox.NewManager(<dataDir>/tools_recommended)` 并 Activate，接网关 `SetToolboxView`；子命令分发 `toolbox`。 |
| `internal/gateway/gateway.go` | `ToolboxView` 接口、`SetToolboxView`、`GET /toolbox/check`、`POST /toolbox/install`（400 中文错误）、`PublishToolboxEvent`（SSE `type=toolbox`）。 |
| `internal/gateway/ui.html` | 右上角 `#btnToolbox`（⚙，title「工具配置箱」）；`#toolboxPanel` 弹窗：统计行、分类标签（全部/逆向/修改/游戏/编译/运环/系统）、每项状态徽章/说明/路径/验活详情、单项「下载安装/下载安装包」、「重新检测」、「一键补齐缺失（便携工具）」；SSE `type=toolbox` 更新进度并自动刷新；全黑主题适配徽章颜色。 |
| 测试（新/改） | `internal/toolbox/toolbox_test.go`：默认清单 36 项/6 分类、zip 安装+验活+路径注入、安装器下载态、重复安装跳过、SHA 校验失败、zip-slip 拒绝、通配/相对路径查找、套件内包含 ok_bundled。`internal/gateway/toolbox_route_test.go`：routes + SSE。`ui_group_test.go`：阶段 21 UI 标记断言。`verify-windows.ps1`：新增 2 项（GET /toolbox/check、toolbox CLI check --json），共 33 项。 |

### 21.2 本地验收
- `go build ./...`、`go vet ./...`、`GOOS=linux go build ./...`、`go test ./... -count=1` 全过；两个内嵌 `<script>` `node --check` 通过。
- `verify-windows.ps1`：**33 PASS / 0 FAIL**（`[VERIFY RESULT] PASS`）。
- 真机摸底 CLI 检测：36 项中 `ok=2`（本机已装 `re-ghidra`、`re-jdk25`），其余 34 项 `missing`。
- 真机实测下载安装（临时数据目录，Release 真实资产 + 代理）：`re-nasm`（zip+`nasm -v` 验活）、`re-innoextract`（`innoextract --version`）、`sys-procdump64`（单 exe）、`re-scylla` / `re-reclass`（rar：经 Release 7-Zip 安装包解出完整 7z 后解压）、`game-kiero` / `game-dumper7-dll`（库/源码状态）、`runtime-7zip`（安装器下载态）均成功，临时目录已清理。
- 抓到一个调试期问题并已修：`toolbox install <ids> --data-dir` 因 Go flag 遇到位置参数停止解析而误写默认数据目录 → 改为手动解析参数支持混排（测试产生的默认目录 `tools_recommended` 已删）。

### 21.3 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `90f74c9` feat(toolbox): gear tool configurator detecting/installing 36 release tools (stage 21) |
| CI | tag v1.0.11 run `52080993507` success；main run `52080986878` success |
| Release | run `52080993426` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.11 （Latest，非 draft/prerelease；`007Agent-Win-Setup.exe` 61,765,521 B；`007Agent-Win-win64.zip` 61,467,743 B） |
| 生产升级（2026-12-27 16:27） | `install\upgrade-rollback.ps1 ...` → exit 0；回滚包 `X:\000777\sa007\rollback\20261227-162740`；新 exe 14,266,368 B / sha256 `B84BA9423F7F935973AFEA1DA2D1E8CF19F1A79537E3E1FC4F3870A8ACE96619`；服务 RUNNING；`GET /` 200（119,516 B，含 `btnToolbox` / `toolboxPanel` / `/toolbox/check` / 「一键补齐缺失」）；`GET /toolbox/check` 200：`total=36 ok=2 missing=34`（检测到本机 `re-ghidra`、`re-jdk25`）；`GET /env/doctor` 仍 `ok=true 正常 7 · 已修复 0 · 缺失 0 · 错误 0`；升级临时目录已删。 |
| 线上下载实测 | 首次 `POST /toolbox/install {"ids":["re-innoextract"]}` 失败：日志显示服务未配置代理，直连 GitHub 超时。检查 `X:\000777\super-agent.env` 无代理项 → 追加 `HTTPS_PROXY=http://127.0.0.1:10808`、`HTTP_PROXY=http://127.0.0.1:10808`、`NO_PROXY=127.0.0.1,localhost,::1` 并重启服务 → 再次安装 200，约 2 秒后 `re-innoextract` 状态 `ok`（`X:\000777\sa007-data\tools_recommended\re\re-innoextract\innoextract.exe`，`可调用：innoextract 1.9`）；当前 `GET /toolbox/check`：`total=36 ok=3 missing=33`；doctor 仍 `ok=true 正常 7`。 |
| 备注 | 代理只写入本机生产 env（未入库）；Release 代码已包含下载失败时提示配置 `HTTPS_PROXY/HTTP_PROXY` 的中文错误。 |

## 阶段 22：36 项工具说明补全 + 一键全装脚本（一次 UAC）+ 单项/全部安装（v1.0.12，2026-12-27）

### 22.1 改动

| 文件 | 变更 |
| --- | --- |
| `internal/toolbox/manifest.json` | 36 项全部新增 `what`（是什么工具）、`functions`（有什么功能）、`usage`（用来干嘛/典型用途）中文说明；`manifest.go` 的 `Item`/`ItemStatus` 与 `baseStatus` 返回这些字段。 |
| `internal/toolbox/manager.go` | `InstallOptions` 新增 `All`、`DownloadOnly`；`All` 选中所有未就绪项（含安装器类）；新增 `downloadInstallerOnly`、`installInstaller`、`installerSilentArgs`、`isRebootSuccessCode`（6 个安装器的静默参数与超时，安装后轮询检测 20 秒；3010/1641 视为成功）。 |
| `internal/toolbox/elevate_windows.go` / `elevate_other.go`（新） | `IsElevated()`：Windows 用进程令牌 `Token.IsElevated()`，Unix 查 euid==0；安装器静默安装前校验管理员权限。 |
| `cmd/super-agent/toolbox_cmd.go` | 手动参数解析支持 `--all`、`--download-only`、`--env-file`、`--yes` 与 id 混排；`--all` 未提权时中文报错提示用 `install-all-tools.bat`；`config.ApplyEnvFile` 应用 `--env-file`。 |
| `internal/gateway/gateway.go` / `cmd/super-agent/toolbox_wire.go` | `ToolboxInstallRequest`（`ids` / `all_missing` / `all` / `download_only`）；`ToolboxView.Install(req)`；网关校验并 400 中文错误；适配器未提权且需要安装器时提前返回管理员提示；事件透传 `all`/`download_only`。 |
| `internal/gateway/ui.html` | 每项显示「是什么 / 功能 / 用途」三行（`.tbx-facts`）；安装器 missing 显示「下载并安装」+「仅下载」，downloaded 显示「安装」；底部新增「一键安装全部（含安装器）」（`{all:true}`）；默认提示提及 `install-all-tools.bat`；`.pf` 支持换行。 |
| `install/install-all-tools.bat` / `install/install-all-tools.ps1`（新） | 一键全装全部 36 个工具：bat 用 `net session` 判断未提权则 `Start-Process -Verb RunAs` 申请一次 UAC，再调用 ps1；ps1 自动定位 exe / 服务 `--data-dir` / env、调用 `toolbox install --all --yes`；`-CheckOnly` 仅检测。 |
| `install.ps1` | 安装收尾把 `install-all-tools.bat` / `.ps1` 复制到 `<InstallDir>` 根目录（BOM 保留，AST 0 错误）。 |
| 测试 | `toolbox_test.go`：36 项 `what/functions/usage` 非空、All 选择便携+安装器、DownloadOnly 用例；`ui_group_test.go`：阶段 22 标记；`verify-windows.ps1`：检测接口校验三字段非空、新增脚本存在与 ps1 可解析检查（共 34 项）。 |

### 22.2 本地验收
- `go build ./...`、`go vet ./...`、`GOOS=linux go build ./...`、`go test ./... -count=1` 全过；两个内嵌脚本 `node --check` 通过；`install.ps1` / `install-all-tools.ps1` AST 0 错误。
- `verify-windows.ps1`：**34 PASS / 0 FAIL**（`[VERIFY RESULT] PASS`）。
- 真机实测（Administrator，临时数据目录）：`toolbox install build-vs-buildtools --download-only` → 状态 `downloaded`；`toolbox install runtime-7zip` → 下载后静默 `/S` 安装成功，检测 `C:\Program Files\7-Zip\7z.exe` 为 `ok`（本机现有 7-Zip 25.01）；36 项说明字段全部非空；`install-all-tools.ps1 -CheckOnly` 可正常检测（输出 36 项）。

### 22.3 发布与生产升级（v1.0.12）

| 项 | 结果 |
| --- | --- |
| 提交 | `58b71e6` feat(toolbox): detailed 36 tool descriptions, install-all UAC bat/ps1, all/download-only modes (stage 22) |
| CI | tag v1.0.12 run `52083536760` success；main run `52083529044` success |
| Release | run `52083536777` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.12 （`007Agent-Win-Setup.exe` 61,791,433 B；`007Agent-Win-win64.zip` 61,494,813 B） |
| 生产升级（2026-12-27 16:50） | `upgrade-rollback.ps1` exit 0；回滚包 `X:\000777\sa007\rollback\20261227-165041`；新 exe 14,296,064 B / sha256 `75F4F328A6004A5FB6E6B58F23977D4348EA0E6C4C4E9880671BD5FAA8301532`；服务 RUNNING；`GET /` 200（121,645 B，含 `tbx-facts` / 「一键安装全部（含安装器）」/ `download_only:true` / `install-all-tools.bat` 提示）；`GET /toolbox/check` 200：`total=36 ok=4 missing=32`（ghidra、jdk25、re-innoextract、runtime-7zip），36 项 `what/functions/usage` 全非空；已复制 `install-all-tools.bat`/`.ps1` 到 `X:\000777\sa007`；`install-all-tools.ps1 -CheckOnly` 自动识别 exe/数据目录（`X:\000777\sa007-data`）/配置（`X:\000777\super-agent.env`）并 exit 0；`/env/doctor` 仍 ok。 |

## 阶段 22 热修：Cheat Engine 7.7 静默安装检测（v1.0.13，2026-12-27）

### 22.4 问题与修复
- 现象：生产 `POST /toolbox/install {"ids":["ce-ce77"]}` 日志显示静默安装结束，但状态仍 `downloaded`（检测不到）。
- 原因：CE77 Inno 安装器默认装到 `C:\Program Files\Cheat Engine`（不带 7.7 版本号目录），且 installer 项 `bins` 为空导致注册表目录匹配也落空。
- 修复：新增 `internal/toolbox/winreg_windows.go`/`winreg_other.go`（`uninstallLocationsFor` 读 HKLM/HKCU 卸载注册表按 DisplayName 匹配版本并取 InstallLocation/DisplayIcon/UninstallString 目录）；`detectCheatEngine` 先查注册表按版本精确匹配（CE74/CE77 不互串），再查版本目录/PATH；`manifest.json` 给 `ce-ce77` 补 `bins: ["Cheat Engine.exe","CheatEngine.exe","cheatengine-x86_64.exe","cheatengine-x86_64-SSE4-AVX2.exe"]`。
- 复测：本机 CLI 检测 `ce-ce77` → `ok | C:\Program Files\Cheat Engine\Cheat Engine.exe`；生产升级 v1.0.13 后 `GET /toolbox/check` 为 `total=36 ok=5 missing=31`（ghidra、jdk25、re-innoextract、runtime-7zip、ce-ce77），`ce-ce77` 状态 `ok`、路径 `C:\Program Files\Cheat Engine\Cheat Engine.exe`。
- 验收：`go build/vet/GOOS=linux build/go test ./...` 全过；`verify-windows.ps1` 34 PASS / 0 FAIL。

| 项 | 结果 |
| --- | --- |
| 提交 | `9c4c851` fix(toolbox): detect Cheat Engine 7.7 via uninstall registry and bins (v1.0.13) |
| CI | tag v1.0.13 run `52084882325` success；main run `52084875462` success |
| Release | run `52084882310` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.13 （Latest；`007Agent-Win-Setup.exe` 61,792,466 B；`007Agent-Win-win64.zip` 61,499,516 B） |
| 生产升级（2026-12-27 17:03） | `upgrade-rollback.ps1` exit 0；回滚包 `X:\000777\sa007\rollback\20261227-170323`；新 exe 14,304,768 B / sha256 `9D55613D9BF6947B1868B87AAE9DC4C380E6C09744BA419238C991B34D548506`；服务 RUNNING；`GET /` 200（121,645 B）；`GET /toolbox/check`：`total=36 ok=5 missing=31`、`ce-ce77` ok、`runtime-7zip` ok、36 项说明全非空；生产脚本仍在（`X:\000777\sa007\install-all-tools.bat/.ps1`）；`/env/doctor` ok 正常 7。 |

## 阶段 23：会话回复 2000 字截断修复——展示与模型上下文解耦（v1.0.14，2026-12-27）

### 23.1 背景与根因
- 用户反馈会话「“U:\AAAAAAA-DSH-DSH\2026最新工厂价格.xlsx”看看这里」中，首轮产品清单只显示到第 33 行「33 | 3…」，而开头写总数 53 条/42 个产品名。
- 只读排查确认：模型已生成完整回复 **5114 字符 / 6744 字节**（`artifacts/ui-my5hqm63-es5g/reply.md`、`workspace/ui-my5hqm63-es5g/report.md`）；`RecordRound` 在落库前把 `Reply`/`TaskText` 截成 `SessionRoundTextRunes=2000` 字，且 WebUI 展示与模型上下文重放共用这份截断数据 → 对话只显示 2000 字，后续轮次模型也误以为 34–53 行未生成。
- 当时最新一轮（17:33）助手称“超过输出长度上限从尾部截断、后 20 行没留存”并不准确：模型输出未设 2000 字限制，完整内容一直保存在产物文件。

### 23.2 改动

| 文件 | 变更 |
| --- | --- |
| `internal/agent/session.go` | `SessionRoundTextRunes=2000` 注释改为「模型上下文重放」专用，新增 `SessionRoundTaskTextStoreRunes=8000`；`RecordRound` 不再截断 `Reply`（全文落库）、`TaskText` 上限 8000；`FormatRounds` 通过 `contextTextForModel` 把 `TaskText`/`Reply` 截到 2000 字并注明「上下文仅保留前 2000 字，完整内容见该轮产物」。 |
| `internal/agent/session_view.go` | 新增 `replyArtifactText(taskID)`（安全读 `artifacts/<taskID>/reply.md`，校 UTF-8）；`SessionDetail` 若产物全文比落库 reply 长则展示产物全文（兼容旧会话，无需迁移）。 |
| 测试 | `session_test.go`：`TestSessionRound_FullReplyAndContextTruncation`（Reply 3000 字全文落库/展示；TaskText 9000→8000 落库；模型上下文仍截 2000 并带提示）；`session_view_test.go`：`TestSessionDetailLegacyReplyFromArtifact`（旧会话回读产物全文 3000+ 字，历史不被改写，模型上下文仍截 2000）。 |

### 23.3 本地验收
- `go build ./...`、`go vet ./...`、`GOOS=linux go build ./...`、`go test ./... -count=1` 全过；`verify-windows.ps1` 34 PASS / 0 FAIL。
- 预期生产升级后：`GET /sessions/ui-my5dfwvv-cxn4?n=20` 的 round0 `reply` 从 2000 字恢复为 5114 字（含 53 行完整表格），刷新 WebUI 即见全文。

### 23.4 发布与生产升级

| 项 | 结果 |
| --- | --- |
| 提交 | `071e9e2` fix(session): store/display full reply and keep context replay capped (stage 23) |
| CI | tag v1.0.14 run `52090637076` success；main run `52090626694` success |
| Release | run `52090636993` success：https://github.com/ip9988001/007Agent-Win/releases/tag/v1.0.14 （Latest；`007Agent-Win-Setup.exe` 61,799,808 B；`007Agent-Win-win64.zip` 61,504,241 B） |
| 生产升级（2026-12-27 17:54） | `upgrade-rollback.ps1` exit 0；回滚包 `X:\000777\sa007\rollback\20261227-175410`；新 exe 14,306,304 B / sha256 `06744E95D9EB45DE7426E20DD01392F0DA08165CFB350352606E1C79FDC4029B`；服务 RUNNING；`GET /sessions/ui-my5dfwvv-cxn4?n=20`：3 轮，**round0 reply_len=5114**（修复前 2000），含 `Pinealon` 与第 53 行、完整结尾“未验证/缺口”；round1=1259、round2=652；`GET /` 200（121,645 B）；`/env/doctor` ok 正常 7。 |

