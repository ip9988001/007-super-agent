# L3 报告：Windows Service 化 / 计划任务 / 升级回滚 / 对照 Linux 回归

分支：`feat/windows-native`（未 push，未改 `main`）；基线：`138ae97`（L2 收尾，工作区干净）。

```
dcc2f40 feat(windows): SCM service mode, one-shot scheduler commands, task plan, heartbeat and health gate
9e2b9f3 feat(windows): service, scheduled-task and upgrade-rollback PowerShell scripts
014c540 ci: windows+linux test matrix; extend verify-windows with L3 checks
`docs 提交（HEAD）` docs: L3 status and report (STATUS.md, L3-REPORT.md, README.md)
```

> 仓库根已有 tracked `report.md`，Windows 文件系统大小写不敏感，本报告命名为 `L3-REPORT.md`（同 L1/L2）。

---

## 1. 结论一览（对照 L3 验收任务书）

| L3 验收项 | 结果 |
| --- | --- |
| Windows Service 化（SCM handler；Stop/Shutdown 走现有优雅关停） | ✅ `internal/winservice` + `super-agent.exe svc --name <服务名>`；`main.go` 抽 `runDaemon(ctx,...)`，SCM Stop 取消 ctx → `srv.Shutdown`(5s)+`srv.Close`+`gw.Stop()`+取消后台循环+关闭账本/日志。**本机注册临时服务 `sa007-l3-test` 实跑**：启动 → WebUI `/` 200、`/sessions` 200 → Stop 后日志 `stop requested` / `shutting down...` / `stopped`、进程退出、端口释放 → 删除 |
| 安装/卸载脚本（`sc create` 带 `svc`、`sc failure` 崩溃重启、`delayed-auto`、LocalSystem/可配账户、服务 Environment） | ✅ `install/install-service.ps1`（`-DryRun`/`-Uninstall`/`-ServiceAccount`/`-ExternalScheduler`/`-NoStart`）+ `install/uninstall-service.ps1`。实跑 `sc qc`：`START_TYPE : 2 AUTO_START (DELAYED)`、`SERVICE_START_NAME : LocalSystem`、binPath=`"...\super-agent.exe svc --name sa007-l3-test --data-dir ... --listen 127.0.0.1:51041`；`sc qfailure`：`RESET_PERIOD 86400` + 4 条 `RESTART`（5000/5000/5000/60000 ms） |
| 计划任务（backup 03:30 / refine 04:00 / selfevolve 04:30 / 心跳与 watchdog） | ✅ 一次性子命令 `ledger-backup`/`refine-run`/`selfevolve-run`/`watchdog-run`/`heartbeat-run`（+既有 `registry-sync`）；`super-agent task-plan`（`internal/schedule` 纯函数 + 单测）生成任务定义；`install/install-tasks.ps1` 注册 6 任务。**实跑临时任务 `sa007-l3-test-*`**：`schtasks /Query /V` 显示 backup 每日 03:30（Next 2026/12/17 3:30）、heartbeat 每 5 分钟；`/Run` 触发 heartbeat/backup/watchdog/selfevolve 全部 `Last Result: 0`，产物见 §3.4 |
| 双跑竞态开关 | ✅ `SUPER_AGENT_EXTERNAL_SCHEDULER=1`：守护进程读到此开关后**不启动** registry-sync / refine / selfevolve / backup 四个进程内循环，一次性任务成为唯一执行者；默认未设置时行为不变（Linux 不变）。`install-tasks.ps1` 默认写入该键（`-KeepInProcess` 可保留进程内循环）。实跑服务日志 4 行 `... loop disabled: external scheduler enabled` |
| 心跳 | ✅ `internal/heartbeat`：`<data>/heartbeat.json`（`ts`/`unix`/`pid`/`version`/`gateway_ok`/`listen`，临时文件 + rename 原子写）；`heartbeat-run` 同时探 `GET <listen>/sessions`。实跑产出 `{"ts":"2026-12-16T16:17:03.9621294+08:00","unix":1797409023,"pid":19252,"version":"v0.1.0","gateway_ok":true,"listen":"127.0.0.1:51041"}` |
| 升级回滚 | ✅ `install/upgrade-rollback.ps1`：停服→备份 exe+data 关键文件→替换→启动→健康门（优先 `health-gate`，回落 PS HTTP）→失败自动回滚。**实跑**：坏 exe（文本文件）升级 → `sc start` 报 error 216 → 自动回滚 → 旧 exe sha256 还原、服务 Running、HTTP 200、exit 2（5.4s）；好 exe 升级 → exit 0、`-Keep 1` 清理旧回滚包 |
| 对照 Linux 回归测试 | ✅ `.github/workflows/ci.yml`：`ubuntu-latest` + `windows-latest` 矩阵跑 `go build ./...` / `go vet ./...` / `go test ./... -count=1`；平台无关单测：`internal/winservice`（生命周期/回滚决策/HTTP 健康）、`internal/schedule`（任务参数）、`internal/heartbeat`、`internal/watchdog`、`internal/selfevolve`、`cmd/super-agent`；Windows 专属单测 `svc_windows_test.go`（假 `svc.ChangeRequest` 通道驱动 handler）、`paths_windows_test.go`（`fanoutWriter`） |
| 验收：`verify-windows.ps1` | ✅ 24 项 PASS / 0 FAIL（原 16 项不变 + L3 8 项）；`go test ./... -count=1` **23 个有测试包全 ok，0 FAIL**；windows/linux build、vet 全 exit 0 |
| 文档 | ✅ `README.md`（支持系统表删“原生编不过/请用 WSL2”，改为原生安装/服务化/任务/升级/验收指引）、`STATUS.md`（L3 段）、本报告 |

---

## 2. Windows Service 化

### 2.1 代码结构

- **`internal/winservice/lifecycle.go`（平台无关）**：`Lifecycle{Run func(ctx), Grace, Logf}.Execute(stop <-chan struct{}, notify func(State)) error`
  - `stop` 收到信号（SCM Stop/Shutdown 或测试注入）→ `notify(StateStopPending)` → `cancel()` → 等 `Run` 收尾（默认宽限 30s）→ `notify(StateStopped)`，返回 nil；
  - `Run` 在 stop 之前返回 → `ErrRunExited`（panic 也会被 recover 记日志后按 `ErrRunExited` 返回）；宽限超时 → `ErrStopTimeout`；`stop=nil` 表示永不停止。
  - 单测 `lifecycle_test.go`：正常停止状态序列 `starting→running→stop-pending→stopped`、主体提前退出、panic、宽限超时、已关闭 stop、nil Run、`State.String()`。
- **`internal/winservice/svc_windows.go`（`//go:build windows`）**：`Run(name, lc)` 调 `svc.Run(name, &handler{lc})`；`handler.Execute` 把 `svc.Stop/svc.Shutdown` 关掉 stop 通道、`svc.Interrogate` 回报 `c.CurrentStatus`、状态回调映射到 `svc.Status{Running, Accepts: Stop|Shutdown}` / `StopPending{CheckPoint:1, WaitHint:30000}`；主体退出时返回 `(false, 1)`（非零退出码触发 SCM 恢复动作），正常停止返回 `(false, 0)`。`svc_other.go` 非 Windows 返回 `ErrUnsupported`。
- **`cmd/super-agent/service.go`**：`runServiceCmd`（`svc --name <服务名> [--data-dir] [--listen] [--shadow]`），把 `runDaemon` 包进 `Lifecycle.Run`，SCM 的 `--name` 必须与 `sc create` 注册名一致。
- **`cmd/super-agent/main.go`**：原 `main()` 里从 `config.Load()` 到关闭的整段守护进程主体抽成 `runDaemon(ctx, shadowFlag, dataDirFlag, listenFlag)`；交互式 `main` 传 `context.Background()`（行为不变，Ctrl+C / Unix SIGINT/SIGTERM/SIGHUP 逻辑原样保留在 `select` 里）；信号等待改为 `select { case <-ctx.Done(): ... case sig := <-stop: ... }`。
- **收尾对齐**（`runDaemon` 尾部）：`stop requested` 日志 → `srv.Shutdown(5s)` → `srv.Close()` → `gw.Stop()` → `stopped` → defer 链：`refineCancel()`（`refineCtx` 现在派生自 `ctx`，一并停掉 refine/selfevolve/registry watcher/backup 循环）→ `sem.Close()` → `ledger.Close()` → `closeLog()`。
- **日志**：`setupLogging(dataDir)` 改为返回 `close func()`（Unix no-op），`defer closeLog()`。**实跑发现的 bug**：服务（SCM 启动，stderr 无效）下原 `io.MultiWriter(os.Stderr, f)` 在写 stderr 失败时短路，`super-agent.log` 为 0 字节；改为 `fanoutWriter`（先写 stderr 忽略错误、再写文件，文件写失败才报错），并加 `paths_windows_test.go` 3 个用例。
- 普通 `super-agent.exe` 行为：未加 `svc` 子命令时路径完全不变；新子命令在 `main()` 里 `dispatchOneShot` 分发。

### 2.2 安装脚本（`install/install-service.ps1`）

```powershell
# DryRun 打印的完整计划（实跑）
sc.exe create super-agent binPath= "C:\sa007\bin\super-agent.exe" svc --name super-agent --data-dir "C:\ProgramData\super-agent\data" start= delayed-auto DisplayName= 007 super-agent obj= LocalSystem
sc.exe failure super-agent reset= 86400 actions= restart/5000/restart/5000/restart/5000/restart/60000
sc.exe failureflag super-agent 1
# 服务专属 Environment（HKLM\SYSTEM\CurrentControlSet\Services\<name>\Environment, REG_MULTI_SZ）：
#   SUPER_AGENT_ENV=<EnvFile>; SUPER_AGENT_ENV_FILE=<EnvFile>; PATH=<机器级 PATH + System32>
#   SUPER_AGENT_SHELL/SUPER_AGENT_BASH=<探测到的 Git Bash bash.exe>；-ExternalScheduler 时 SUPER_AGENT_EXTERNAL_SCHEDULER=1
```

- 幂等：服务已存在 → 停 → `sc delete` → 等注册表键消失 → 重建；`-NoStart` 可只注册；`-ServiceAccount LocalSystem|LocalService|NetworkService|<账户>`（自定义账户配 `-ServicePassword`）。
- 卸载：`install/uninstall-service.ps1 -ServiceName <名> [-DryRun]` → 转调 `install-service.ps1 -Uninstall`（stop → 等 STOPPED → delete → 等 `sc query` 返回 1060）。
- LocalSystem 的 PATH 说明：服务 Environment 写入 `Machine PATH`（缺 `C:\Windows\System32`/`C:\Windows` 时自动补前缀），并把探测到的 Git Bash 写进 `SUPER_AGENT_SHELL`/`SUPER_AGENT_BASH`，绕开“服务不读用户 PATH”的坑。

### 2.3 本机实跑（隔离目录 `C:\sa007-l3-test`，临时服务名 `sa007-l3-test`，未重启机器）

> 隔离方式与 L2 `verify-windows.ps1` 相同：在 `C:\sa007-l3-test\src` 建**源码隔离副本**，仅副本里把 `prompt.MustLoad()` 的 `log.Fatalf` 降级为 `log.Printf`（本机无 `PROMPT_KEY`，真实 `.env` 未读）；用 `install/seed-data`（131:131）做隔离数据；隔离 `.env`：`SHADOW_MODE=1`、`ALLOW_SHADOW=1`、假 `DEEPSEEK_API_KEY`、`MODE=safe`、`LISTEN_ADDR=127.0.0.1:51041`。仓库源码与真实 `%ProgramData%\super-agent\{.env,data}` 零改动。

`install-service.ps1 -ServiceName sa007-l3-test -InstallDir C:\sa007-l3-test\inst -DataDir C:\sa007-l3-test\data -EnvFile C:\sa007-l3-test\super-agent.env -Listen 127.0.0.1:51041 -ExternalScheduler` 实跑摘录：

```
[service OK] sc create sa007-l3-test OK（start= delayed-auto, obj= LocalSystem）
[service OK] 崩溃恢复动作已设置：reset=86400s actions=restart/5000/restart/5000/restart/5000/restart/60000
[service OK] 服务 Environment 已写入（6 项；PATH 长度 336；GitBash=C:\tools\PortableGit\bin\bash.exe）
[service OK] 服务已启动：sa007-l3-test
[SC] QueryServiceConfig SUCCESS
        START_TYPE         : 2   AUTO_START  (DELAYED)
        BINARY_PATH_NAME   : C:\sa007-l3-test\inst\bin\super-agent.exe svc --name sa007-l3-test --data-dir C:\sa007-l3-test\data --listen 127.0.0.1:51041
        SERVICE_START_NAME : LocalSystem
[SC] QueryServiceConfig2 SUCCESS
        RESET_PERIOD (in seconds)    : 86400
        FAILURE_ACTIONS              : RESTART -- Delay = 5000 milliseconds.
                                       RESTART -- Delay = 5000 milliseconds.
                                       RESTART -- Delay = 5000 milliseconds.
                                       RESTART -- Delay = 60000 milliseconds.
[service RESULT] OK（started=running）
```

服务运行验证（SCM 启动，LocalSystem）：

```
ready=True  GET /sessions=200  GET /=200
Win32_Service: State=Running  ProcessId=13208
# C:\sa007-l3-test\data\logs\super-agent.log（实跑修复后 10508 字节）：
2026/12/16 16:16:20 config ready: data_dir=C:\sa007-l3-test\data listen=127.0.0.1:51041 shadow=true env_file=C:\sa007-l3-test\super-agent.env
2026/12/16 16:16:20 scheduler: external Task Scheduler mode (SUPER_AGENT_EXTERNAL_SCHEDULER=1); in-process daily loops disabled
2026/12/16 16:16:20 registry ready: 131 entries
2026/12/16 16:16:20 registry-sync loop disabled: external scheduler enabled (task sa007-registry-sync runs `registry-sync --missing`)
2026/12/16 16:16:20 refine loop disabled: external scheduler enabled (task sa007-refine runs `refine-run`)
2026/12/16 16:16:20 self-evolve loop disabled: external scheduler enabled (task sa007-selfevolve runs `selfevolve-run`)
2026/12/16 16:16:20 backup loop disabled: external scheduler enabled (task sa007-backup runs `ledger-backup`)
2026/12/16 16:16:20 gateway ready: listening 127.0.0.1:51041 (POST /wake), session=sa-20261216T081620Z-0460b0
```

`Stop-Service -Name sa007-l3-test` 后（SCM Stop → ctx 取消 → 优雅关停）：

```
after Stop-Service: State=Stopped oldPid=13208 oldAlive=False
leftover sa007-l3-test processes: 0
listening on 51041: 0
2026/12/16 16:16:35 stop requested (service control / context canceled)
2026/12/16 16:16:35 shutting down...
2026/12/16 16:16:35 stopped
```

> 首次实跑时 `super-agent.log` 为 0 字节：服务进程 stderr 无效导致 `io.MultiWriter` 在写文件前短路。已改为 `fanoutWriter` + 单测，重建后日志正常写入（上面的 10508 字节即修复后输出）。

---

## 3. 计划任务

### 3.1 双跑竞态：明确采用“外部调度开关”模式

- **默认（未设置 `SUPER_AGENT_EXTERNAL_SCHEDULER`）**：保持原有进程内循环（`registry-sync` 04:10、`refine` 04:00、`selfevolve` 04:30、`backup` 03:30），Linux systemd 行为零变化。
- **外部计划任务模式（`SUPER_AGENT_EXTERNAL_SCHEDULER=1/true/yes/on`，可在 `.env` 或进程/服务 Environment）**：`runDaemon` 启动时**不启动**上述 4 个进程内循环，只打印 4 行 `... loop disabled: external scheduler enabled`；计划任务的一次性命令是唯一执行者。
- `install/install-tasks.ps1` 默认把 `SUPER_AGENT_EXTERNAL_SCHEDULER=1` 写进 `-EnvFile`（有旧值则改写为 1），**重启服务后生效**；`-Uninstall` 移除该行；`-KeepInProcess` 不写开关（保留进程内循环，任务仅作兜底；两边都共用日期 marker 去重，但相邻窗口极端并发仍可能各跑一次，不推荐，脚本会 WARN）。
- 一次性命令自身也遵守 marker 去重：`selfevolve.Loop.RunOnce` 对 review/forge/rebuild 当天已跑过的项跳过；`BackupLedgerOnce`/`MarkRefineDone` 与循环同口径写 `backup_last`/`refine_last`。

### 3.2 新增一次性子命令（`cmd/super-agent/oneshot.go` / `taskplan.go`）

| 子命令 | 作用 | 复用的既有逻辑 |
| --- | --- | --- |
| `ledger-backup --data-dir <d>` | 热备 `ledger.db` → `<d>/backups/ledger-YYYYMMDD.db`，留 7 天，写 `backup_last` | `watchdog.BackupLedger` + 新增 `BackupLedgerOnce` |
| `refine-run --data-dir <d> [--date]` | 精炼前一天 L1 进 Wiki；影子模式/无 key 拒绝；成功写 `refine_last` | `watchdog.RefineDaily(…, lc.RefineL1)` + 新增 `MarkRefineDone` |
| `selfevolve-run --data-dir <d> [--date] [--shadow]` | 自查 + 锻造（有模型时）+ 周日重建；marker 当天已跑跳过；影子只记日志 | `selfevolve.Loop.RunOnce`（新增）→ `ReviewDaily` / `runForge` / `RebuildWeekly` |
| `watchdog-run --data-dir <d>` | 超时未终态 RUNNING → TIMEOUT + 补失败回执 | `gateway.WatchdogSweep`（与 `cmd/gateway-watchdog` 同一实现） |
| `heartbeat-run --data-dir <d> [--listen] [--no-probe]` | 写 `<d>/heartbeat.json`（时间戳 + 版本 + PID + 网关探活 `gateway_ok`） | 新增 `internal/heartbeat`；`probeGateway` 探 `GET <listen>/sessions` |
| `health-gate --url <u> --timeout <s> [--interval]` | 升级健康门：`GET /sessions` 与 `/` 均 200；exit 0 健康 / 3 不健康 / 2 参数错 | 新增 `winservice.DecideUpgrade` + `HTTPHealth` |
| `task-plan --exe … --data-dir … --env-file …` | 输出计划任务定义 JSON（stdout） | 新增 `internal/schedule.Plan` |

### 3.3 `install/install-tasks.ps1` 与任务定义

- 调 `super-agent.exe task-plan` 拿 JSON（`tasks[].{name,trigger,time,every_minutes,wrapper,wrapper_content,log,schtasks_args}`），落盘 cmd 包装脚本并逐个 `schtasks.exe @args`。
- 包装脚本（以 backup 为例，`cd /d <WorkDir>` + 固定 `SUPER_AGENT_ENV` + 追加日志）：

```bat
@echo off
setlocal
cd /d "C:\sa007"
set "SUPER_AGENT_ENV=C:\ProgramData\super-agent\.env"
set "SUPER_AGENT_ENV_FILE=C:\ProgramData\super-agent\.env"
if not exist "C:\ProgramData\super-agent\data\logs" mkdir "C:\ProgramData\super-agent\data\logs"
"C:\sa007\bin\super-agent.exe" ledger-backup --data-dir C:\ProgramData\super-agent\data >> "C:\ProgramData\super-agent\data\logs\task-backup.log" 2>&1
exit /b %ERRORLEVEL%
```

| 任务名（前缀默认 `sa007`） | 触发器 | 命令参数 | 包装脚本 / 日志 |
| --- | --- | --- | --- |
| `sa007-backup` | 每日 03:30 | `ledger-backup --data-dir <d>` | `<tasks>/sa007-backup.cmd` → `logs/task-backup.log` |
| `sa007-refine` | 每日 04:00 | `refine-run --data-dir <d>` | `…/sa007-refine.cmd` → `logs/task-refine.log` |
| `sa007-selfevolve` | 每日 04:30 | `selfevolve-run --data-dir <d>` | `…/sa007-selfevolve.cmd` → `logs/task-selfevolve.log` |
| `sa007-registry-sync` | 每日 04:10 | `--data-dir <d> registry-sync --missing`（全局 flag 在子命令前） | `…/sa007-registry-sync.cmd` → `logs/task-registry-sync.log` |
| `sa007-heartbeat` | 每 5 分钟（`/SC MINUTE /MO 5`） | `heartbeat-run --data-dir <d>` | `…/sa007-heartbeat.cmd` → `logs/task-heartbeat.log` |
| `sa007-watchdog` | 每 5 分钟 | `watchdog-run --data-dir <d>` | `…/sa007-watchdog.cmd` → `logs/task-watchdog.log` |

`schtasks` 参数示例：`/Create /TN sa007-backup /SC DAILY /ST 03:30 /TR <wrapper> /RU SYSTEM /RL HIGHEST /F`。可选参数：`-TaskPrefix`（临时名，如 `sa007-l3-test`）、`-BackupTime/-RefineTime/-SelfEvolveTime/-RegistrySyncTime`、`-HeartbeatMinutes`、`-RunAs`、`-SkipRegistrySync`、`-KeepInProcess`、`-DryRun`、`-Uninstall`。

### 3.4 本机实跑（临时前缀 `sa007-l3-test`，隔离 data/env，SYSTEM 账户）

`install-tasks.ps1 -TaskPrefix sa007-l3-test -ExePath C:\sa007-l3-test\inst\bin\super-agent.exe -DataDir C:\sa007-l3-test\data -EnvFile C:\sa007-l3-test\super-agent.env -WrapperDir C:\sa007-l3-test\tasks -WorkDir C:\sa007-l3-test`：

```
[tasks OK] 已创建任务 sa007-l3-test-backup（每日 03:30，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-l3-test-refine（每日 04:00，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-l3-test-selfevolve（每日 04:30，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-l3-test-registry-sync（每日 04:10，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-l3-test-heartbeat（每 5 分钟，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-l3-test-watchdog（每 5 分钟，RU=SYSTEM）
[tasks OK] 已在 C:\sa007-l3-test\super-agent.env 写入 SUPER_AGENT_EXTERNAL_SCHEDULER=1（重启 super-agent 服务后进程内每日循环关闭）
[tasks RESULT] OK（6 个任务）
```

`schtasks /Query /TN … /V /FO LIST` 实跑（节选）：

```
TaskName:            \sa007-l3-test-backup
Next Run Time:       2026/12/17 3:30:00
Status:              Ready
Task To Run:         C:\sa007-l3-test\tasks\sa007-l3-test-backup.cmd
Run As User:         SYSTEM
Schedule Type:       Daily
Start Time:          3:30:00

TaskName:            \sa007-l3-test-heartbeat
Next Run Time:       2026/12/16 16:21:00
Status:              Ready
Task To Run:         C:\sa007-l3-test\tasks\sa007-l3-test-heartbeat.cmd
Run As User:         SYSTEM
Schedule Type:       One Time Only, Minute
Start Time:          16:16:00
Repeat: Every:       0 Hour(s), 5 Minute(s)
```

`schtasks /Run` 触发 4 个任务（此时服务在运行）→ 12 秒后检查：**4 个任务 `Last Result: 0`**，产物：

```
heartbeat.json:
{ "ts": "2026-12-16T16:17:03.9621294+08:00", "unix": 1797409023, "pid": 19252,
  "version": "v0.1.0", "gateway_ok": true, "listen": "127.0.0.1:51041" }

data\backups\ledger-2026-12-16.db   98304 bytes   2026/12/16 16:17:04
data\backup_last = 2026-12-16

task-heartbeat.log:  heartbeat-run: wrote C:\sa007-l3-test\data\heartbeat.json gateway_ok=true listen=127.0.0.1:51041
task-backup.log:     backup ledger: C:\sa007-l3-test\data\backups\ledger-2026-12-16.db (pruned 0 old)
                     ledger-backup done: C:\sa007-l3-test\data\backups\ledger-2026-12-16.db
task-watchdog.log:   watchdog-run: timeout=0 recovered=0
task-selfevolve.log: self-evolve shadow: 本应跑review（2026-12-16），影子模式不执行、不写账本
                     selfevolve-run done: date=2026-12-16 shadow=true

schtasks /Query 汇总：heartbeat LastResult=0 NextRun=2026/12/16 16:21:00；backup LastResult=0 NextRun=2026/12/17 3:30:00；
                      watchdog LastResult=0 NextRun=2026/12/16 16:21:00；selfevolve LastResult=0 NextRun=2026/12/17 4:30:00
```

> `refine-run` / `registry-sync` 任务已注册并核对触发器，但**未触发**（它们需要真实模型 Key；隔离环境用假 Key，会外呼失败；一次性命令的代码路径由 `Task-plan` 单测 + `RefineDaily` 既有单测 + `selfevolve.RunOnce` 单测覆盖）。

卸载实跑（`install-tasks.ps1 -Uninstall -TaskPrefix sa007-l3-test …`）：

```
[tasks OK] 已删除任务 sa007-l3-test-backup / -refine / -selfevolve / -registry-sync / -heartbeat / -watchdog
[tasks OK] 已从 C:\sa007-l3-test\super-agent.env 移除 SUPER_AGENT_EXTERNAL_SCHEDULER
[tasks RESULT] UNINSTALLED
remaining sa007-l3-test tasks: 0 ; wrapper files left: 0 ; SUPER_AGENT_EXTERNAL_SCHEDULER lines in env: 0
```

---

## 4. 升级回滚

### 4.1 `install/upgrade-rollback.ps1` 流程

1. `sc stop <ServiceName>` 等 `STOPPED`（30s；失败则不做任何替换直接 exit 1）。
2. 建回滚包 `<RollbackRoot>\<yyyyMMdd-HHmmss>\`（同名追加 `-2`）：`exe\super-agent.exe`（当前 exe）、`data\{ledger.db,ledger.db-wal,ledger.db-shm,session-state.json,registry\,index\,memory\}`、`meta.json`（`exe_before`/`exe_new` sha256、`env_sha256`、`data_backed`、`restore_data`）。
3. `Copy-Item -NewExe → ExePath`。
4. `sc start` → 健康门：`GET <HealthUrl>/sessions` 与 `GET <HealthUrl>/` 均 200（优先 `<ExePath> health-gate --url … --timeout …`，退出码 0=健康/3=不健康/其他或无法启动 → 回落 PowerShell HTTP 轮询；服务进入 STOPPED 立即判不健康）。
5. 健康 → **commit**：清理旧回滚包至 `-Keep`（默认 5），`[upgrade RESULT] OK`，exit 0。
6. 不健康 → **rollback**：停服务 → 还原 `exe\super-agent.exe`（`-RestoreData` 时还原 data 关键文件）→ 启服务 → 再健康门 → `[upgrade RESULT] ROLLED_BACK` exit 2 / `ROLLBACK_FAILED` exit 1。
7. 决策纯函数 `Resolve-UpgradeStep`：`new+健康→commit`、`new+不健康→rollback`、`rollback+健康→rolled-back`、`rollback+不健康→rollback-failed`；`-SelfTest` 自检 4 个分支。
8. **回滚边界**：SQLite 迁移只做幂等 `ALTER TABLE ADD COLUMN`（L1/L2 已确认），旧 exe 能读新库，因此默认只回滚 exe、不回滚 data；需要整文件还原 data 时显式 `-RestoreData`。`.env` 不入回滚包、升级不改 `.env`（只记 sha256）。

### 4.2 本机实跑

**(a) 坏 exe 升级 → 自动回滚**（`-NewExe C:\sa007-l3-test\bad\super-agent.exe`，内容为文本，非法 PE；`-HealthTimeoutSec 10`）：

```
[upgrade] 1) 停服务 sa007-l3-test ...
[upgrade] 2) 备份当前 exe 与 data 关键文件 ...
[upgrade OK] 回滚包：C:\sa007-l3-test\rollback\20261216-161735（exe sha256=927FD0924EB59546B6553983C90E468C024466FB9AAF51B840CE6EB1F90A8E3F，data 备份项=…）
[upgrade] 3) 替换 exe：C:\sa007-l3-test\bad\super-agent.exe → C:\sa007-l3-test\inst\bin\super-agent.exe
[upgrade] 4) 启服务并健康门（≤10s）...
[upgrade WARN] 服务未进入 RUNNING（当前 STOPPED）：[SC] StartService FAILED with error 216.
[upgrade WARN] 新版本健康门未通过（startOk=False healthOk=False），开始自动回滚 ...
[upgrade OK] 回滚成功：旧版本 exe 已还原并在运行（http://127.0.0.1:51041；exe sha256=927FD0924EB59546B6553983C90E468C024466FB9AAF51B840CE6EB1F90A8E3F；data 是否还原=False）
[upgrade RESULT] ROLLED_BACK（rollback_pkg=C:\sa007-l3-test\rollback\20261216-161735）
upgrade(bad) exit=2 elapsed=5.4s
POST service State=Running http=200 exe sha256=927FD0924EB59546B6553983C90E468C024466FB9AAF51B840CE6EB1F90A8E3F restored=True
回滚包内容：20261216-161735/{data\{index,memory,registry,ledger.db}, exe\super-agent.exe, meta.json}
```

**(b) 好 exe 升级 → commit + 保留策略（`-Keep 1`）**：

```
[upgrade OK] 回滚包：C:\sa007-l3-test\rollback\20261216-161759（exe sha256=927FD092…E3F，data 备份项=ledger.db,registry\,index\,memory\）
[upgrade OK] 升级成功：新版本健康（http://127.0.0.1:51041；exe sha256=287143F9…5280）
[upgrade] 已清理旧回滚包 20261216-161735
[upgrade RESULT] OK（rollback_pkg=C:\sa007-l3-test\rollback\20261216-161759）
upgrade(good) exit=0
POST service State=Running http=200 ; rollback dirs after -Keep 1: 1
```

**健康门 CLI 实跑**：`super-agent.exe health-gate --url http://127.0.0.1:51041 --timeout 5` → `health-gate: OK ... exit=0`；`--url http://127.0.0.1:1 --timeout 2 --interval 500ms` → `exit=3`。

---

## 5. 对照 Linux 的回归测试 / CI

### 5.1 CI（`.github/workflows/ci.yml`，仓库原先没有 `.github/`）

```yaml
jobs:
  build-test:
    strategy: { fail-fast: false, matrix: { os: [ubuntu-latest, windows-latest] } }
    env: { GOFLAGS: -mod=readonly }
    steps: checkout@v4 → setup-go@v5 (go-version-file: go.mod, cache: false)
           → go build ./... → go vet ./... → go test ./... -count=1
```

### 5.2 新增单测（均不真改系统）

| 包 | 文件 | 覆盖 |
| --- | --- | --- |
| `internal/winservice` | `lifecycle_test.go`、`upgrade_test.go`（平台无关）；`svc_windows_test.go`（windows） | 生命周期（注入 stop 通道：状态序列/提前退出/panic/宽限超时/已关闭 stop/nil Run）；`DecideUpgrade`（首次成功、重试后成功、始终失败→rollback、ctx 取消→rollback、nil health）+ `HTTPHealth` httptest mock（/sessions 与 / 均 200 才健康）；Windows handler 用假 `chan svc.ChangeRequest` 驱动 Stop/Interrogate（不依赖 SCM） |
| `internal/schedule` | `schedule_test.go` | 6 任务名/顺序、触发器（03:30/04:00/04:30/04:10、心跳与 watchdog `MINUTE/MO 5`）、`schtasks_args`、包装脚本内容（`cd /d`、`SUPER_AGENT_ENV`、exe 参数、registry-sync 全局 flag 顺序、日志重定向、exit code 透传）、前缀/跳过/间隔/时间覆盖、含空格路径 `/TR` 加引号、校验错误（时间/间隔/引号） |
| `internal/heartbeat` | `heartbeat_test.go` | `heartbeat.json` 字段齐全、RFC3339Nano 可解析、覆盖写、无 `.tmp` 残留、空目录报错 |
| `internal/watchdog` | `watchdog_test.go`（追加） | `BackupLedgerOnce`（备份 + `backup_last` 当天标记；ctx 取消不备份不写标记）、`MarkRefineDone` 标记内容 |
| `internal/selfevolve` | `selfevolve_test.go`（追加） | `RunOnce`：窗口外也跑、写 `selfevolve_last`/`selfevolve_rebuild_last`、重复触发当天跳过不双跑、影子模式不写 marker |
| `cmd/super-agent` | `oneshot_test.go`、`paths_windows_test.go`（windows） | `externalSchedulerEnabled`（1/true/yes/on/大小写/默认 false）、`probeGateway`（200 true、503 false、非法地址 false）；`fanoutWriter`（stderr 失败不阻断文件、双写、文件错误上报） |

### 5.3 `verify-windows.ps1` 扩展（原 16 项不变 + L3 8 项 = 24 项）

- 第 2 节关键单测列表追加：`internal/winservice`、`internal/schedule`、`internal/heartbeat`、`internal/selfevolve`、`internal/watchdog`、`cmd/super-agent`（仍是 1 个检查项）。
- 新增第 5 节（全部只读 / 隔离临时路径，不注册服务/任务、不碰真实 `.env`）：
  1. `install-service.ps1 -DryRun`（含 `delayed-auto`、`sc.exe failure`）
  2. `uninstall-service.ps1 -DryRun`（含 `sc.exe delete`）
  3. `task-plan` → 6 任务定义（名称/触发器时间/命令/`/SC MINUTE /MO 5`）
  4. `health-gate` 死端口 → exit 3
  5. `install-tasks.ps1 -DryRun`（6 任务 + `SUPER_AGENT_EXTERNAL_SCHEDULER=1`）
  6. `upgrade-rollback.ps1 -DryRun`
  7. `upgrade-rollback.ps1 -SelfTest`（健康失败→rollback 等 4 分支）
  8. `go test -count=1 ./internal/winservice ./internal/schedule ./internal/heartbeat ./internal/selfevolve ./internal/watchdog ./cmd/super-agent`

**实跑输出（`powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\verify-windows.ps1` 汇总段）**：

```
总计 24 项，PASS 24，FAIL 0
[VERIFY RESULT] PASS   (exit 0)
```

其中第 5 节逐项：

```
[PASS] install-service.ps1 -DryRun (sc create/failure/delayed-auto)
[PASS] uninstall-service.ps1 -DryRun (sc stop/delete)
[PASS] task-plan → 6 任务定义（backup/refine/selfevolve/registry-sync/heartbeat/watchdog） — tasks=6 [sa007-backup,sa007-refine,sa007-selfevolve,sa007-registry-sync,sa007-heartbeat,sa007-watchdog]
[PASS] health-gate 不可达 → exit 3（回滚判定不健康） — exit=3
[PASS] install-tasks.ps1 -DryRun (6 任务 + 外部调度开关)
[PASS] upgrade-rollback.ps1 -DryRun (停服/备份/替换/健康门/回滚)
[PASS] upgrade-rollback.ps1 -SelfTest（健康失败→rollback 决策） — … → rollback / → commit / → rolled-back / → rollback-failed … SELFTEST_PASS
[PASS] go test L3 新单测 -count=1 (winservice/schedule/heartbeat/selfevolve/watchdog/cmd)
```

原第 1–4 节 16 项保持全 PASS（build windows/linux、vet、关键单测、install-007.ps1 -DryRun 39 项/131:131、隔离实例冒烟 GET //sessions/wake/删除会话/404/shadow 分支）。

---

## 6. 最终硬性验证（输出）

```powershell
$env:Path='C:\tools\go\bin;C:\tools\PortableGit\cmd;'+$env:Path
Set-Location <repo>
$env:GOFLAGS='-mod=readonly'
$env:GOOS='windows'; $env:GOARCH='amd64'; go build ./... ; go build -o .\bin\super-agent.exe .\cmd\super-agent ; go vet ./...
go test ./... -count=1
$env:GOOS='linux'; $env:GOARCH='amd64'; go build ./...
Remove-Item Env:GOOS,Env:GOARCH
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\verify-windows.ps1
```

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（windows/amd64） | exit 0 |
| `go build -o .\bin\super-agent.exe .\cmd\super-agent` | exit 0 |
| `go vet ./...` | exit 0 |
| `go test ./... -count=1` | **exit 0，23 个有测试包全部 ok，0 FAIL** |
| `go build ./...`（linux/amd64） | exit 0 |
| `verify-windows.ps1` | exit 0，**24 PASS / 0 FAIL** |

`go test ./... -count=1` 包级输出（2026-12-16 16:22 实跑，节选 ok 行）：

```
ok  	007-super-agent/cmd/super-agent	0.918s
ok  	007-super-agent/internal/account	0.179s
ok  	007-super-agent/internal/agent	4.090s
ok  	007-super-agent/internal/backup	25.112s
ok  	007-super-agent/internal/config	0.179s
ok  	007-super-agent/internal/executor	10.221s
ok  	007-super-agent/internal/forge	0.424s
ok  	007-super-agent/internal/gateway	22.592s
ok  	007-super-agent/internal/heartbeat	0.667s
ok  	007-super-agent/internal/ledger	0.669s
ok  	007-super-agent/internal/llm	0.669s
ok  	007-super-agent/internal/memory	0.676s
ok  	007-super-agent/internal/nativetools	6.837s
ok  	007-super-agent/internal/prompt	0.558s
ok  	007-super-agent/internal/registry	2.158s
ok  	007-super-agent/internal/retrieval	0.466s
ok  	007-super-agent/internal/sanitize	0.455s
ok  	007-super-agent/internal/schedule	0.455s
ok  	007-super-agent/internal/selfevolve	1.119s
ok  	007-super-agent/internal/triage	1.247s
ok  	007-super-agent/internal/watchdog	1.024s
ok  	007-super-agent/internal/winenv	0.171s
ok  	007-super-agent/internal/winservice	0.330s
```

---

## 7. 改动 / 新增文件清单

### 提交 `dcc2f40`（Go：服务化 + 一次性子命令 + 心跳 + 健康门 + 单测）

- 新增：`internal/winservice/lifecycle.go`、`lifecycle_test.go`、`upgrade.go`、`upgrade_test.go`、`svc_windows.go`、`svc_windows_test.go`、`svc_other.go`
- 新增：`internal/schedule/schedule.go`、`schedule_test.go`
- 新增：`internal/heartbeat/heartbeat.go`、`heartbeat_test.go`
- 新增：`cmd/super-agent/service.go`、`oneshot.go`、`oneshot_test.go`、`taskplan.go`、`paths_windows_test.go`
- 修改：`cmd/super-agent/main.go`（抽 `runDaemon(ctx,…)`、`svc`/oneshot 分发、SCM 兼容关停、`refineCtx` 派生自 ctx、`externalSched` 四个循环门控）、`cmd/super-agent/paths_windows.go`（`setupLogging` 返回 close + `fanoutWriter`）、`cmd/super-agent/paths_unix.go`（返回 no-op close）
- 修改：`internal/watchdog/backup.go`（`BackupLedgerOnce`）、`internal/watchdog/refine.go`（`MarkRefineDone`）、`internal/watchdog/watchdog_test.go`（+2 测试）、`internal/selfevolve/selfevolve.go`（`Loop.RunOnce`）、`internal/selfevolve/selfevolve_test.go`（+1 测试）

### 提交 `9e2b9f3`（PowerShell 脚本）

- 新增：`install/install-service.ps1`、`install/uninstall-service.ps1`、`install/install-tasks.ps1`、`install/upgrade-rollback.ps1`（均 UTF-8 BOM，PS 5.1 解析通过）

### 提交 `014c540`（CI + 验收脚本）

- 新增：`.github/workflows/ci.yml`
- 修改：`verify-windows.ps1`（标题/说明、关键包列表、第 5 节 L3 8 项）

### 文档提交（HEAD）

- 修改：`STATUS.md`、`README.md`（支持系统表 Windows 行改为原生可用、新增“Windows 原生部署（管理员 PowerShell）”一节、验证状态补 Windows 行）
- 新增：`L3-REPORT.md`

### 未改动（红线确认）

- 未 push、未改 `main`；未读/未改真实 `.env`、`%ProgramData%\super-agent\data`、`credentials/`、`memories/`、`secrets/`；未重启/关机；未改 `registry.Load` 1:1 校验；`data/`、`step1/`、`install/seed-data/` 未改；三步既有功能与既有子命令未改语义；未改 `install/install-007.ps1` / `install/install-ollama.ps1` / `verify-windows.ps1` 原有 16 项断言。

---

## 8. 本机临时服务/任务实跑后的清理确认

```
uninstall-service（sa007-l3-test）: [service OK] 服务 sa007-l3-test 已删除 → sc query 返回 1060（服务不存在）
leftover processes (C:\sa007-l3-test\*): 0
listening on 51041: 0
sa007-l3-test tasks remaining: 0（schtasks /Query 全量扫描）
wrapper files left: 0
C:\sa007-l3-test exists: False（隔离目录、回滚包、临时 .env、隔离 data 已整体删除）
%TEMP%\sa007-l3-dry 已删除
```

---

## 9. 遗留未验证项（需真机确认）

1. **真机重启后的服务自启恢复**：本轮不重启机器。等效验证到：`sc qc` 显示 `START_TYPE : 2 AUTO_START (DELAYED)`、`Start-Service`/`Stop-Service`/`Restart` 全流程通过、服务进程由 SCM 以 LocalSystem 拉起并访问 WebUI 200。重启后是否按 `delayed-auto` 自动拉起需真机确认。
2. **崩溃自动重启实际触发**：`sc qfailure` 已确认 `RESET_PERIOD 86400` + 4 条 RESTART（5000/5000/5000/60000 ms）动作写入；未真杀服务进程等待 SCM 拉起（`Execute` 异常退出返回 `(false, 1)`，配合 `sc failureflag 1` 触发恢复动作）。
3. **`ubuntu-latest` CI 腿**：本地只有 Windows 运行环境，无法实际跑 Linux 测试运行器；已确认 `GOOS=linux GOARCH=amd64 go build ./...` exit 0，Linux 侧新代码均为平台无关包 + `svc_other.go`/`paths_unix.go` 桩；首次 CI 跑绿待确认。
4. `refine-run` / `registry-sync` 计划任务的**真实模型调用**未在本机触发（隔离环境无真实 Key）；代码路径由既有 `RefineDaily`/`registrysync.Run` 单测与 `RunOnce` 单测覆盖。
5. `-RestoreData` 的 data 还原分支未在实跑中触发（仅代码路径 + DryRun 提示；默认回滚边界为只回滚 exe，SQLite 迁移 `ALTER TABLE ADD COLUMN` 兼容旧 exe）。
6. L2 遗留未变：Ollama 真机安装/拉模型（仅 DryRun + mock HTTP 单测）；22 个非 core 工具实装（仅清单 + DryRun）；`lightpanda` 无 Windows 官方二进制。
7. 正式 `%ProgramData%\super-agent\` 的服务/任务注册未做（本轮全部隔离目录 + 临时名，真实 `.env`/`data` 未读未改）；正式部署时按 README“Windows 原生部署”四步执行，并先填好 `.env` 的 `PROMPT_KEY`（否则服务启动 fatal，SCM 会按恢复动作重启刷日志——与 Linux systemd `Restart=always` 行为一致）。

---

## 10. L3 收尾验收（阶段 A：验收项 1–4）

> 环境：Windows Server（amd64）管理员会话；`PATH` 前置 `C:\tools\go\bin;C:\tools\PortableGit\cmd`、`GOFLAGS=-mod=readonly`；仓库 `<repo>` = `C:\Users\Administrator\Desktop\POJIA\ip9988001-super-agent-007-4e0276a8ad30150dba0b3c54e6878826d79729ad`；分支 `feat/windows-native`，起点 HEAD `c724dab`。
> 红线遵守：未 push、未动 `main`、未重启机器；**密钥值全程未打印/未提交**（只引用键名，`.env` 只输出键名与长度）；仓库内文件未改（文档除外）。
> 先重新构建：`go build -o .\bin\super-agent.exe .\cmd\super-agent` → exit 0（`bin\super-agent.exe` 19731456 B，2026/12/16 17:00:12）。

### 10.1 验收项 1：服务化真实验收（正式 `%ProgramData%` 路径）— **PASS**；真重启自启 **SKIP**

#### 1) 脚本参数与行为（读 `install/install-service.ps1` / `uninstall-service.ps1`）

- `install-service.ps1` 参数：`-ServiceName`（默认 `super-agent`）、`-InstallDir`（默认 `C:\sa007`）、`-ExePath`（默认 `<InstallDir>\bin\super-agent.exe`）、`-DataDir`（默认 `%ProgramData%\super-agent\data`）、`-EnvFile`（默认 `%ProgramData%\super-agent\.env`）、`-Listen`、`-ServiceAccount`（默认 `LocalSystem`）、`-ServicePassword`、`-ExternalScheduler`、`-NoStart`、`-FailureResetSeconds`(86400)、`-FailureActions`、`-DryRun`、`-Uninstall`。
- 行为：`sc create <name> binPath= "\"<exe>\" svc --name <name> --data-dir \"<data>\" [--listen ...]" start= delayed-auto DisplayName= "007 super-agent" obj= LocalSystem` → `sc failure ... reset= 86400 actions= restart/5000/restart/5000/restart/5000/restart/60000` → `sc failureflag 1` → 写服务专属 `Environment`（`SUPER_AGENT_ENV` / `SUPER_AGENT_ENV_FILE` / `PATH`（机器级 + System32）/ `SUPER_AGENT_SHELL` / `SUPER_AGENT_BASH`，`-ExternalScheduler` 时追加 `SUPER_AGENT_EXTERNAL_SCHEDULER=1`）→ `sc start` 并轮询 `STATE=RUNNING`（30s）→ 打印 `sc qc` / `sc qfailure`。已存在则停→删→等注册表键消失→重建（幂等）。`-Uninstall`：停（等 STOPPED 30s）→ `sc delete` → 等 `sc query` 返回 1060。
- `uninstall-service.ps1` 只转调 `install-service.ps1 -ServiceName <名> -Uninstall`，**不删计划任务、不删 exe/data/.env**（脚本注释明示，任务用 `install-tasks.ps1 -Uninstall` 清）。

#### 2) 正式 `.env` 合入本地密钥（只记键名，不打印值）

- 原位：`%ProgramData%\super-agent\.env`（L2 安装器生成的模板，缺 `PROMPT_KEY`、`DEEPSEEK_API_KEY` 为占位值）。原模板备份到 `C:\sa007-l3-acc\progdata-env.template.bak`（仅占位值，收尾已删）。
- 用脚本把仓库根 `.env` 的 `PROMPT_KEY`(len 64)、`DEEPSEEK_API_KEY`(len 35) 静默写入 ProgramData `.env` 对应行/追加行；**其它 24 个模板键未改**（`WORKER_MODEL=deepseek-flash`、`DATA_DIR=C:\ProgramData\super-agent\data`、`LISTEN_ADDR=127.0.0.1:6262`、`MODE=unrestricted`、`SHADOW_MODE=0`、`BACKUP_ENABLED=0`、`ADVISOR_MODE=off` 等保持模板值）。
- 合入后：26 个键行；sha256 `5835BAA2214BA66A684BEF411D14C8B321CEB3833396953ED1E4EA471762E97C`。`%ProgramData%` 不在仓库内，git 不跟踪。

```text
repo keys loaded: DEEPSEEK_API_KEY,PROMPT_KEY lens: DEEPSEEK_API_KEY=35 PROMPT_KEY=64
merged. key lines now:
PROMPT_KEY=<len 64>
DEEPSEEK_API_KEY=<len 35>
5835BAA2214BA66A684BEF411D14C8B321CEB3833396953ED1E4EA471762E97C
```

- **配置选择与副作用说明**：保持模板的 `MODE=unrestricted`、`SHADOW_MODE=0`（未开影子：`refine-run` 在影子模式下直接 fatal 拒绝精炼，且服务需真实可用）——`LISTEN_ADDR=127.0.0.1:6262` 仅回环监听、验收过程**没有发任何 `/wake`**，启动路径不调模型（日志 `llm ready: model=deepseek-flash (key found, value never logged)` 后无外呼）；`BACKUP_ENABLED=0`（日志 `memory backup disabled (default off)`）；注册计划任务后 `.env` 写入 `SUPER_AGENT_EXTERNAL_SCHEDULER=1`，进程内 4 个每日循环全部关闭，仅每日 03:30/04:00/04:10/04:30 才可能外呼。因此服务常驻期间无模型调用、无线上业务副作用。

#### 3) DryRun + 正式注册启动

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-service.ps1 -InstallDir <repo> -DryRun
# [service] DryRun: sc.exe create super-agent binPath= "...\bin\super-agent.exe" svc --name super-agent --data-dir "C:\ProgramData\super-agent\data" start= delayed-auto DisplayName= 007 super-agent obj= LocalSystem
# [service] DryRun: sc.exe failure super-agent reset= 86400 actions= restart/5000/restart/5000/restart/5000/restart/60000
# [service RESULT] DRYRUN   (exit 0)

powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-service.ps1 -InstallDir <repo>
# [service OK] sc create super-agent OK（start= delayed-auto, obj= LocalSystem）
# [service OK] 崩溃恢复动作已设置：reset=86400s actions=restart/5000/restart/5000/restart/5000/restart/60000
# [service OK] 服务 Environment 已写入（5 项；PATH 长度 336；GitBash=C:\tools\PortableGit\bin\bash.exe）
# [service OK] 服务已启动：super-agent
# [service] --- sc qc super-agent ---
#         START_TYPE         : 2   AUTO_START  (DELAYED)
#         BINARY_PATH_NAME   : ...\bin\super-agent.exe svc --name super-agent --data-dir C:\ProgramData\super-agent\data
#         SERVICE_START_NAME : LocalSystem
# [service] --- sc qfailure super-agent ---
#         RESET_PERIOD (in seconds)    : 86400
#         FAILURE_ACTIONS              : RESTART -- Delay = 5000 milliseconds. ×3
#                                        RESTART -- Delay = 60000 milliseconds.
# [service RESULT] OK（started=running）   (exit 0)
```

运行态核对（17:00:40 首启）：

```text
sc.exe query super-agent → STATE : 4 RUNNING
Get-Process super-agent → Id 18672, StartTime 17:00:40, Path ...\bin\super-agent.exe
Get-NetTCPConnection -LocalPort 6262 -State Listen → 127.0.0.1:6262 OwningProcess 18672
curl.exe -sS -o NUL -w "%{http_code}" http://127.0.0.1:6262/          → 200
curl.exe -sS -o NUL -w "%{http_code}" http://127.0.0.1:6262/sessions  → 200
```

`C:\ProgramData\super-agent\data\logs\super-agent.log`（L3 收尾结束 46244 B）关键行：

```text
2026/12/16 17:00:40 config ready: data_dir=C:\ProgramData\super-agent\data listen=127.0.0.1:6262 shadow=false env_file=C:\ProgramData\super-agent\.env
2026/12/16 17:00:40 ledger ready: C:\ProgramData\super-agent\data\ledger.db
2026/12/16 17:00:40 registry ready: 131 entries
2026/12/16 17:00:41 llm ready: model=deepseek-flash (key found, value never logged)
2026/12/16 17:00:41 gateway ready: listening 127.0.0.1:6262 (POST /wake), session=sa-20261216T090041Z-04a513
```

> `config: N keys from ... applied to process env` 行未出现在 17:00:40 这次启动（`ApplyEnvFile` 只补进程环境里尚不存在的键；服务 `Environment` 已由 SCM 提供 `SUPER_AGENT_ENV`/`SUPER_AGENT_ENV_FILE`/`PATH`/`SUPER_AGENT_SHELL`/`SUPER_AGENT_BASH`，`.env` 里其余键由 `config.Load()` 读取、`PROMPT_KEY`/`DEEPSEEK_API_KEY` 由 `ApplyEnvFile` 补入）。服务模式下日志 fanout 正常（不再 0 字节）。

#### 4) 杀进程测 SCM 自动拉起（`sc failure` 恢复动作）

```powershell
$old = Get-Process super-agent | Select-Object -First 1          # old pid=18672 start=17:00:40.583
$t0 = Get-Date; Stop-Process -Id $old.Id -Force                  # 模拟崩溃（非 Stop-Service）
# 轮询新 PID / HTTP 200
```

```text
old pid=18672 start=17:00:40.583
restarted pid=14444 elapsed_to_process=5.2s start=17:01:01.250
http_200_elapsed=6.24s code=200
sc.exe query super-agent → STATE : 4 RUNNING
Get-NetTCPConnection -LocalPort 6262 -State Listen → 127.0.0.1:6262 OwningProcess 14444
日志（重启后的启动记录）：
2026/12/16 17:01:01 config ready: data_dir=C:\ProgramData\super-agent\data listen=127.0.0.1:6262 shadow=false env_file=C:\ProgramData\super-agent\.env
2026/12/16 17:01:01 registry ready: 131 entries
2026/12/16 17:01:01 gateway ready: listening 127.0.0.1:6262 (POST /wake), session=sa-20261216T090101Z-bf89d2
2026/12/16 17:01:01 007-super-agent v0.1.0 starting... (native direct mode, no sandbox) shadow=false
```

> 结论：`Stop-Process -Force` 后 SCM 按 `restart/5000` 在 **5.2s** 拉起新进程（服务 `STATE=RUNNING`，非 `Start-Service`），**6.24s** WebUI 恢复 200，日志有重启后的完整启动记录。

#### 5) 卸载 → 重装 → 最终卸载干净

（6 个计划任务在验收项 2 注册，随后按顺序清理）

```text
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\uninstall-service.ps1
# [service OK] 服务 super-agent 已删除 / [service RESULT] UNINSTALLED   (exit 0)
sc.exe query super-agent → OpenService FAILED 1060（服务不存在）
processes: 0；listen 6262: 0；tasks still present: 6   ← uninstall-service 按设计不删任务

powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-tasks.ps1 -WrapperDir C:\sa007-l3-acc\wrappers -Uninstall
# [tasks OK] 已删除任务 sa007-backup/refine/selfevolve/registry-sync/heartbeat/watchdog
# [tasks OK] 已从 C:\ProgramData\super-agent\.env 移除 SUPER_AGENT_EXTERNAL_SCHEDULER
# [tasks RESULT] UNINSTALLED   (exit 0)
tasks remaining: 0；wrappers remaining: 0；scheduler line in .env: 0；env key lines: PROMPT_KEY,DEEPSEEK_API_KEY
→ ProgramData .env sha256 回到 5835BAA2…E97C（与合入后一致，说明开关行增删无残留）

# 重装一次并确认启动正常（此时无 SUPER_AGENT_EXTERNAL_SCHEDULER → 进程内循环按默认启动）
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-service.ps1 -InstallDir <repo>
# [service RESULT] OK（started=running） / START_TYPE : 2 AUTO_START (DELAYED)
process: 15780@17:03:03
GET / -> 200；GET /sessions -> 200
日志：2026/12/16 17:03:03 gateway ready: listening 127.0.0.1:6262 (POST /wake), session=sa-20261216T090303Z-d5be6c
      2026/12/16 17:03:03 007-super-agent v0.1.0 starting... (native direct mode, no sandbox) shadow=false

# 最终卸载（验收完清理）
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\uninstall-service.ps1
# [service OK] 服务 super-agent 已删除 / [service RESULT] UNINSTALLED   (exit 0)
sc.exe query super-agent → OpenService FAILED 1060
processes: 0；listen 6262: 0；tasks: 0；svc reg key exists: False
```

#### 6) 真重启自启 — **SKIP**

- 原因：本机 C: 为无盘还原系统，重启会还原整机（仓库与验收环境丢失），按任务书一律标 SKIP，未做真机重启。
- 等效证据：`sc qc` 的 `START_TYPE : 2 AUTO_START (DELAYED)` + 第 4 步杀进程后 SCM 按 `sc failure` 于 5.2s 拉起新 PID（同一套 SCM 恢复机制 / `LocalSystem` 账户 / `svc --name` 入口 / binPath 带 `--data-dir`，不依赖交互式登录会话）。
- 残留风险：`delayed-auto` 在真实重启后是否需要登录/延迟窗口才进入 RUNNING，需持久化 Windows VM 或实机复核。

### 10.2 验收项 2：计划任务真实验收 — **PASS**

#### 1) 脚本参数（读 `install/install-tasks.ps1`）

- 参数：`-TaskPrefix`（默认 `sa007`）、`-InstallDir`（`C:\sa007`）、`-ExePath`、`-DataDir`（默认 `%ProgramData%\super-agent\data`）、`-EnvFile`（默认 `%ProgramData%\super-agent\.env`）、`-WrapperDir`（默认 `<InstallDir>\tasks`）、`-WorkDir`（默认 `<InstallDir>`）、`-RunAs`（默认 `SYSTEM`）、`-BackupTime` 03:30、`-RefineTime` 04:00、`-SelfEvolveTime` 04:30、`-RegistrySyncTime` 04:10、`-HeartbeatMinutes` 5、`-SkipRegistrySync`、`-KeepInProcess`、`-DryRun`、`-Uninstall`。
- 行为：调 `super-agent.exe task-plan ...` 拿 JSON（任务名/触发器/包装脚本内容/schtasks 参数数组，来自 `internal/schedule` 纯函数）→ 写 `<WrapperDir>\<name>.cmd`（`cd /d <WorkDir>` + `SUPER_AGENT_ENV/SUPER_AGENT_ENV_FILE=<EnvFile>` + `>> <data>\logs\task-<kind>.log 2>&1`）→ `schtasks.exe /Create /TN <name> /SC DAILY|MINUTE /ST ... /MO 5 /TR <wrapper> /RU SYSTEM /RL HIGHEST /F` → 默认往 `-EnvFile` 写 `SUPER_AGENT_EXTERNAL_SCHEDULER=1`（`-KeepInProcess` 不写）。`-Uninstall`：`schtasks /Delete /F` 6 个任务 + 删包装脚本 + 从 `-EnvFile` 移除 `SUPER_AGENT_EXTERNAL_SCHEDULER` 行。
- `super-agent.exe task-plan ...` 输出（6 任务，`-WrapperDir C:\sa007-l3-acc\wrappers -WorkDir <repo>`）：

```text
sa007-backup | DAILY | 03:30 | /Create /TN sa007-backup /SC DAILY /ST 03:30 /TR C:\sa007-l3-acc\wrappers\sa007-backup.cmd /RU SYSTEM /RL HIGHEST /F
sa007-refine | DAILY | 04:00 | /Create /TN sa007-refine /SC DAILY /ST 04:00 /TR C:\sa007-l3-acc\wrappers\sa007-refine.cmd /RU SYSTEM /RL HIGHEST /F
sa007-selfevolve | DAILY | 04:30 | /Create /TN sa007-selfevolve /SC DAILY /ST 04:30 /TR C:\sa007-l3-acc\wrappers\sa007-selfevolve.cmd /RU SYSTEM /RL HIGHEST /F
sa007-registry-sync | DAILY | 04:10 | /Create /TN sa007-registry-sync /SC DAILY /ST 04:10 /TR C:\sa007-l3-acc\wrappers\sa007-registry-sync.cmd /RU SYSTEM /RL HIGHEST /F
sa007-heartbeat | MINUTE | every 5 min | /Create /TN sa007-heartbeat /SC MINUTE /MO 5 /TR C:\sa007-l3-acc\wrappers\sa007-heartbeat.cmd /RU SYSTEM /RL HIGHEST /F
sa007-watchdog | MINUTE | every 5 min | /Create /TN sa007-watchdog /SC MINUTE /MO 5 /TR C:\sa007-l3-acc\wrappers\sa007-watchdog.cmd /RU SYSTEM /RL HIGHEST /F
```

包装脚本（`sa007-backup.cmd` 内容，任务计划生成原文）：

```bat
@echo off
setlocal
cd /d "<repo>"
set "SUPER_AGENT_ENV=C:\ProgramData\super-agent\.env"
set "SUPER_AGENT_ENV_FILE=C:\ProgramData\super-agent\.env"
if not exist "C:\ProgramData\super-agent\data\logs" mkdir "C:\ProgramData\super-agent\data\logs"
"<repo>\bin\super-agent.exe" ledger-backup --data-dir C:\ProgramData\super-agent\data >> "C:\ProgramData\super-agent\data\logs\task-backup.log" 2>&1
exit /b %ERRORLEVEL%
```

（第 5 步 `cd /d` 固定工作目录，`SUPER_AGENT_ENV` 让一次性命令读同一份 `.env`；`sa007-heartbeat.cmd` 同构，子命令为 `heartbeat-run`。）

#### 2) 注册（正式 `%ProgramData%` 数据目录 + `.env`）

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-tasks.ps1 -InstallDir <repo> -WrapperDir C:\sa007-l3-acc\wrappers -WorkDir <repo>
```

```text
[tasks OK] 已创建任务 sa007-backup（每日 03:30，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-refine（每日 04:00，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-selfevolve（每日 04:30，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-registry-sync（每日 04:10，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-heartbeat（每 5 分钟，RU=SYSTEM）
[tasks OK] 已创建任务 sa007-watchdog（每 5 分钟，RU=SYSTEM）
[tasks OK] 已在 C:\ProgramData\super-agent\.env 写入 SUPER_AGENT_EXTERNAL_SCHEDULER=1（重启 super-agent 服务后进程内每日循环关闭）
[tasks RESULT] OK（6 个任务）   (exit 0)
wrapper files: sa007-backup.cmd 616B / sa007-heartbeat.cmd 619B / sa007-refine.cmd 613B / sa007-registry-sync.cmd 633B / sa007-selfevolve.cmd 621B / sa007-watchdog.cmd 617B
```

#### 3) `schtasks /Query /V /FO LIST` 核对（注册后、触发前）

| 任务 | Schedule Type | Start Time | Repeat: Every | Run As User | Task To Run | Last Result（触发前） |
| --- | --- | --- | --- | --- | --- | --- |
| `sa007-backup` | Daily（Every 1 day） | 3:30:00 | Disabled | SYSTEM | `C:\sa007-l3-acc\wrappers\sa007-backup.cmd` | 267011（尚未运行） |
| `sa007-refine` | Daily | 4:00:00 | Disabled | SYSTEM | `...\sa007-refine.cmd` | 267011 |
| `sa007-selfevolve` | Daily | 4:30:00 | Disabled | SYSTEM | `...\sa007-selfevolve.cmd` | 267011 |
| `sa007-registry-sync` | Daily | 4:10:00 | Disabled | SYSTEM | `...\sa007-registry-sync.cmd` | 267011 |
| `sa007-heartbeat` | One Time Only, Minute | 17:01:00（注册时刻） | 0 Hour(s), 5 Minute(s) | SYSTEM | `...\sa007-heartbeat.cmd` | 267011 |
| `sa007-watchdog` | One Time Only, Minute | 17:01:00 | 0 Hour(s), 5 Minute(s) | SYSTEM | `...\sa007-watchdog.cmd` | 267011 |

（Logon Mode 均为 `Interactive/Background`；`Start In: N/A`；`Repeat: Until: Time: None`；`Repeat: Stop If Still Running: Disabled`。）

#### 4) 逐个 `schtasks /Run /TN <name>` 手动触发（全部 `Last Result: 0`）

| 任务 | `schtasks /Run` 后 `Last Result` | Last Run Time | 证据（日志 / 文件） |
| --- | --- | --- | --- |
| `sa007-backup` | **0** | 2026/12/16 17:02:02 | `data\backups\ledger-2026-12-16.db`（98304 B）+ `data\backup_last` = `2026-12-16`；`task-backup.log`：`backup ledger: ...\backups\ledger-2026-12-16.db (pruned 0 old)` / `ledger-backup done: ...` |
| `sa007-heartbeat` | **0** | 2026/12/16 17:02:09 | `data\heartbeat.json`：`{"ts":"2026-12-16T17:02:09.3317082+08:00","unix":1797411729,"pid":264,"version":"v0.1.0","gateway_ok":true,"listen":"127.0.0.1:6262"}`；`task-heartbeat.log`：`heartbeat-run: wrote ...\heartbeat.json gateway_ok=true listen=127.0.0.1:6262` |
| `sa007-watchdog` | **0** | 2026/12/16 17:02:10 | `task-watchdog.log`：`watchdog-run: timeout=0 recovered=0` |
| `sa007-selfevolve` | **0** | 2026/12/16 17:02:27 | `task-selfevolve.log`：`selfevolve review 2026-12-16: 无信号，未调模型` / `self-evolve forge: 处理 0 个缺口（2026-12-16）` / `selfevolve-run done: date=2026-12-16 shadow=false`（正常流程，非影子） |
| `sa007-refine` | **0** | 2026/12/16 17:02:20 | `task-refine.log`：`refine 2026-12-15: 当天无 L1 日志，跳过` / `refine-run done: date=2026-12-15 lines=0 written=0 failed=0 skipped=true`（无 L1 输入，未触发模型调用） |
| `sa007-registry-sync` | **0** | 2026/12/16 17:02:21 | `task-registry-sync.log`：`registry-sync done: updated=0` / `registry-sync: 处理 0 条`（ProgramData 131 条 `when_to_use` 均非空，无缺失项） |

> 备份文件名实际为 `ledger-YYYY-MM-DD.db`（`ledger-2026-12-16.db`），任务书写的是 `ledger-YYYYMMDD.db`，以代码/实跑为准。`heartbeat.json` 的 `pid` 是 heartbeat-run 一次性进程 PID（264），不是服务 PID；`gateway_ok=true` 表示经 `GET http://127.0.0.1:6262/sessions` 探活成功（当时服务 PID 14444 在线）。

#### 5) 防双跑：`SUPER_AGENT_EXTERNAL_SCHEDULER=1` 生效 + 默认行为

```text
# .env 写入后：Get-Content %ProgramData%\super-agent\.env | Select-String SUPER_AGENT_EXTERNAL_SCHEDULER
SUPER_AGENT_EXTERNAL_SCHEDULER=1

# Restart-Service super-agent（PID 18392，17:01:18）后日志：
2026/12/16 17:01:18 config ready: data_dir=C:\ProgramData\super-agent\data listen=127.0.0.1:6262 shadow=false env_file=C:\ProgramData\super-agent\.env
2026/12/16 17:01:18 scheduler: external Task Scheduler mode (SUPER_AGENT_EXTERNAL_SCHEDULER=1); in-process daily loops disabled
2026/12/16 17:01:19 registry-sync loop disabled: external scheduler enabled (task sa007-registry-sync runs `registry-sync --missing`)
2026/12/16 17:01:19 refine loop disabled: external scheduler enabled (task sa007-refine runs `refine-run`)
2026/12/16 17:01:19 self-evolve loop disabled: external scheduler enabled (task sa007-selfevolve runs `selfevolve-run`)
2026/12/16 17:01:19 backup loop disabled: external scheduler enabled (task sa007-backup runs `ledger-backup`)
2026/12/16 17:01:19 gateway ready: listening 127.0.0.1:6262 (POST /wake), session=sa-20261216T090119Z-763324
# GET / -> 200；GET /sessions -> 200
```

- 默认行为（**未设置** 开关时的首启 17:00:40 日志，服务启动时 `.env` 尚无该行）：

```text
2026/12/16 17:00:41 refine loop started: daily 04:00 Beijing, model=deepseek-flash
2026/12/16 17:00:41 self-evolve loop started: daily 04:30 Beijing, rebuild Sunday 04:30
2026/12/16 17:00:41 backup loop started: daily 03:30 Beijing
2026/12/16 17:00:41 gateway ready: listening 127.0.0.1:6262 (POST /wake), session=sa-20261216T090041Z-04a513
```

  （registry-sync 进程内循环默认在 `externalSched=false` 分支启动 goroutine，无 `started` 日志行；4 个每日循环全部由进程内接管。）单测 `TestExternalSchedulerEnabled`（`cmd/super-agent/oneshot_test.go`）覆盖 `1/true/yes/on` → true、`0/false/""` → false。

#### 6) 卸载清理

```text
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-tasks.ps1 -WrapperDir C:\sa007-l3-acc\wrappers -Uninstall
# [tasks OK] 已删除任务 sa007-backup / sa007-refine / sa007-selfevolve / sa007-registry-sync / sa007-heartbeat / sa007-watchdog
# [tasks OK] 已从 C:\ProgramData\super-agent\.env 移除 SUPER_AGENT_EXTERNAL_SCHEDULER
# [tasks RESULT] UNINSTALLED   (exit 0)
tasks remaining: 0；wrappers remaining: 0；scheduler line in .env: 0
```

- `.env` 最终 sha256 = `5835BAA2…E97C`（与合入本地密钥后一致：`install-tasks.ps1` 追加的开关行被 `-Uninstall` 精确移除，其余 26 个键行不变）。
- 说明：`uninstall-service.ps1` 不清任务（按设计），任务由 `install-tasks.ps1 -Uninstall` 清理；两项合并后无残留。
- **未发现 bug**（本轮项 1/2 未触发代码修改）。

### 10.3 验收项 3：`upgrade-rollback.ps1` 验证 — **PASS**

全部在隔离目录 `C:\sa007-l3-acc\up` + 临时服务 `sa007-l3-up`（`-Listen 127.0.0.1:46262`，隔离 `.env` 只含键 `PROMPT_KEY`/`DEEPSEEK_API_KEY`/`WORKER_MODEL`/`DATA_DIR`/`LISTEN_ADDR`/`MODE`/`SHADOW_MODE`/`TIMEOUT_SEC`/`BACKUP_ENABLED`/`SUPER_AGENT_EXTERNAL_SCHEDULER`）内进行，**未碰正式 `%ProgramData%` 数据与正式服务**。

#### 1) `-SelfTest`（纯函数 4 分支）

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\upgrade-rollback.ps1 -SelfTest
# [upgrade] SelfTest: phase=new health_ok=False → rollback
# [upgrade] SelfTest: phase=new health_ok=True → commit
# [upgrade] SelfTest: phase=rollback health_ok=True → rolled-back
# [upgrade] SelfTest: phase=rollback health_ok=False → rollback-failed
# [upgrade RESULT] SELFTEST_PASS        (exit 0)
```

#### 2) `-DryRun`（隔离路径）

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\upgrade-rollback.ps1 -DryRun -ServiceName sa007-l3-up `
  -ExePath C:\sa007-l3-acc\up\bin\super-agent.exe -NewExe C:\sa007-l3-acc\up\new\super-agent.exe `
  -DataDir C:\sa007-l3-acc\up\data -EnvFile C:\sa007-l3-acc\up\super-agent.env `
  -HealthUrl http://127.0.0.1:46262 -RollbackRoot C:\sa007-l3-acc\up\rollback -RestoreData
# [upgrade] DryRun: 1) sc.exe stop sa007-l3-up → 等 STATE=STOPPED（30s）
# [upgrade] DryRun: 2) 备份 exe ... → C:\sa007-l3-acc\up\rollback\<yyyyMMdd-HHmmss>\exe\super-agent.exe；data 关键文件（ledger.db*、registry、index、memory、session-state.json）→ ...\data\
# [upgrade] DryRun: 3) 替换 exe：...\new\super-agent.exe → ...\bin\super-agent.exe
# [upgrade] DryRun: 4) sc.exe start sa007-l3-up → 健康门：GET http://127.0.0.1:46262/sessions 与 GET http://127.0.0.1:46262/ 均 200（≤30s；优先 health-gate，回落 PowerShell HTTP）
# [upgrade] DryRun: 5) 健康门通过 → commit；失败 → 停服务 → 还原 exe（-RestoreData=True 时还原 data）→ 启服务 → 健康门 → rolled-back(exit 2) / rollback-failed(exit 1)
# [upgrade] DryRun: 6) 回滚包保留最近 5 份（...\rollback），旧的删除；.env 不入包、不改动（只记 sha256）
# [upgrade RESULT] DRYRUN                 (exit 0)
```

#### 3) `-RestoreData` 实跑（坏新版本 → 健康失败 → 回滚 + 还原 data）

构造（隔离实例准备）：

```text
up\bin\super-agent.exe  ← 复制仓库 bin\super-agent.exe（旧版本，sha256 3A03979A4B52E66218699EDECBB8ED24576F66DDB6436CB07F9320FEFC70F629）
up\data\                 ← 复制 install\seed-data（131:131）后用旧 exe 在 46262 起一次再优雅停：生成 ledger.db(98304B)、memory\（vectors.db 20480B + carryover/l1/wiki）；升级前快照 145 个 data 文件
up\new\super-agent.exe   ← “坏新版本”桩（Go 编译，sha256 4361AE909691C35D1C173EE1841356A1B65553C663511711D02E14112BCA89B5）：
                            启动时按 --data-dir 把 ledger.db 写成 "TAMPERED-BY-BAD-NEW-EXE"、registry.json 写成 {"tampered":true}、
                            memory\tampered-by-new-exe.txt 写 "tampered"，睡 4s 后 exit 1（不连 SCM、不监听）→ sc start FAILED 1053
临时服务 sa007-l3-up：install-service.ps1 -ServiceName sa007-l3-up -ExePath up\bin\super-agent.exe -DataDir up\data -EnvFile up\super-agent.env -Listen 127.0.0.1:46262
                    -FailureActions 'restart/3600000/restart/3600000/restart/3600000/restart/3600000'（避免 SCM 5s 立即重启干扰；隔离实例）
```

实跑（`-RestoreData`）：

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\upgrade-rollback.ps1 -ServiceName sa007-l3-up `
  -InstallDir C:\sa007-l3-acc\up -ExePath C:\sa007-l3-acc\up\bin\super-agent.exe -NewExe C:\sa007-l3-acc\up\new\super-agent.exe `
  -DataDir C:\sa007-l3-acc\up\data -EnvFile C:\sa007-l3-acc\up\super-agent.env `
  -HealthUrl http://127.0.0.1:46262 -RollbackRoot C:\sa007-l3-acc\up\rollback -HealthTimeoutSec 20 -RestoreData
```

```text
[upgrade] 1) 停服务 sa007-l3-up ...
[upgrade] 2) 备份当前 exe 与 data 关键文件 ...
[upgrade OK] 回滚包：C:\sa007-l3-acc\up\rollback\20261216-170603（exe sha256=3A03979A…F629，data 备份项=ledger.db,registry\,index\,memory\）
[upgrade] 3) 替换 exe：C:\sa007-l3-acc\up\new\super-agent.exe → C:\sa007-l3-acc\up\bin\super-agent.exe
[upgrade] 4) 启服务并健康门（≤20s）...
[upgrade WARN] 服务未进入 RUNNING（当前 STOPPED）：[SC] StartService FAILED 1053 (The service did not respond ...)
[upgrade WARN] 新版本健康门未通过（startOk=False healthOk=False），开始自动回滚 ...
[upgrade] 按 -RestoreData 还原 data 关键文件 ...
[upgrade OK] 回滚成功：旧版本 exe 已还原并在运行（http://127.0.0.1:46262；exe sha256=3A03979A…F629；data 是否还原=True）
[upgrade RESULT] ROLLED_BACK（rollback_pkg=C:\sa007-l3-acc\up\rollback\20261216-170603）
upgrade exit=2 elapsed=7.9s
```

回滚包 `meta.json`（备份项与环境哈希，**不含密钥值**）：

```json
{
  "timestamp": "20261216-170603", "service": "sa007-l3-up",
  "exe_before": "3A03979A4B52E66218699EDECBB8ED24576F66DDB6436CB07F9320FEFC70F629",
  "exe_new": "4361AE909691C35D1C173EE1841356A1B65553C663511711D02E14112BCA89B5",
  "data_backed": ["ledger.db", "registry\\", "index\\", "memory\\"],
  "env_sha256": "F76F0DCA…6662", "restore_data": true
}
```

回滚后核对：

```text
up\bin\super-agent.exe sha256 = 3A03979A…F629（== 旧版本，已还原）
回滚包 data\ledger.db sha256 == 升级前 ledger.db 快照哈希：True
up\data\memory\tampered-by-new-exe.txt exists: False
up\data\registry\registry.json 恢复为合法 JSON：total 131 entries 131
旧服务 RUNNING；GET http://127.0.0.1:46262/ → 200；GET /sessions → 200
```

数据哈希比对（旧服务停稳后快照 vs 升级前 145 文件）：

```text
pre files 145, post files 145
registry/ + index/ + memory/ 下 143 个文件（含 registry.json 与全部 index/L1、L2、L3）：哈希逐一相等，无缺失/无多余
ledger.db、memory/vectors.db 两项与升级前不同 → 对照实验：对还原后的旧服务再做一次 Start-Service→200→Stop-Service，
  ledger.db 哈希 4201B01E… vs 406AE7C3… 不同、vectors.db 哈希也不同 → 这两个 SQLite 文件每次正常启停都会被运行时写入，
  属于预期；还原时点的内容由“回滚包 data\ledger.db sha256 == 升级前快照”证明（Restore-DataFiles 是停服状态下的整文件 Copy-Item）。
```

反向对照（**不带** `-RestoreData` 重跑同一坏新版本升级，`-HealthTimeoutSec 8`）：

```text
[upgrade WARN] 新版本健康门未通过（startOk=False healthOk=False），开始自动回滚 ...
[upgrade RESULT] ROLLBACK_FAILED（startOk=False healthOk=False exe_sha256=3A03979A…F629；回滚包 ...\20261216-170704；-RestoreData=False）
upgrade(no RestoreData) exit=1 elapsed=8.3s
service state: STOPPED
exe sha256: 3A03979A…F629（exe 仍按脚本边界还原）
data ledger.db head: TAMPERED-BY-BAD-NEW-EXE
data registry.json head: {"tampered":true}
tamper marker exists: True
```

> 反向对照说明：只回滚 exe 时坏版本留下的数据破坏保留，旧 exe 启动即因 registry/ledger 损坏退出，健康门失败 → `ROLLBACK_FAILED`（exit 1）——**与上一条 exit 2 的 `ROLLED_BACK` 形成对照，证明 `-RestoreData` 分支确实执行并生效**（不是空跑）。

#### 4) 清理

```text
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\uninstall-service.ps1 -ServiceName sa007-l3-up
# [service OK] 服务 sa007-l3-up 已删除 / [service RESULT] UNINSTALLED   (exit 0)
sc.exe query sa007-l3-up → OpenService FAILED 1060
processes(super-agent): 0；listen 46262: 0；C:\sa007-l3-acc\up exists: False（隔离目录、回滚包、桩源码、隔离 .env 已整体删除）
```

- **未发现 bug**（脚本无需修改）。

### 10.4 验收项 4：真实模型调用验证（`refine-run` / `registry-sync`）— **PASS**

隔离目录 `C:\sa007-l3-acc\model`：`data\` ← `install\seed-data` 副本（`registry.json` `total=131 entries=131`、`index\L3` 131 篇、`index\L1.md` 在）；隔离 `.env`（9 键：`WORKER_MODEL=deepseek-flash`、`DATA_DIR=C:\sa007-l3-acc\model\data`、`LISTEN_ADDR=127.0.0.1:46363`、`MODE=unrestricted`、`SHADOW_MODE=0`、`BACKUP_ENABLED=0`、`TIMEOUT_SEC=300`、`PROMPT_KEY`(len 64)、`DEEPSEEK_API_KEY`(len 35)——后两个由脚本从仓库根 `.env` 静默读入，**全程未打印值**）。命令进程内 `$env:SUPER_AGENT_ENV=...\model\.env`（不写系统/用户环境变量）。

#### 1) `refine-run`（真实 LLM 精炼 L1 → Wiki）

输入：隔离 `data\memory\l1\2026-12-16.log`（1228 B，3 行：Windows 服务注册/`sc failure` 参数、`fanoutWriter` 日志修复与杀进程 SCM 5.2s 拉起、6 个计划任务与 `SUPER_AGENT_EXTERNAL_SCHEDULER` 外部调度约定）。

```powershell
$env:SUPER_AGENT_ENV='C:\sa007-l3-acc\model\.env'
.\bin\super-agent.exe refine-run --data-dir C:\sa007-l3-acc\model\data --date 2026-12-16
# 2026/12/16 17:09:10 refine 2026-12-16: lines=3 written=3 failed=0
# 2026/12/16 17:09:10 refine-run done: date=2026-12-16 lines=3 written=3 failed=0 skipped=false
# exit=0  elapsed=3.4s
```

产物（真实模型响应落盘，无错误/无重试）：

```text
data\memory\wiki\concepts\fanoutWriter 日志写入修复.md                       773 B
data\memory\wiki\concepts\SUPER_AGENT_EXTERNAL_SCHEDULER 外部调度约定.md    670 B
data\memory\wiki\entities\super-agent Windows 服务部署.md                   719 B
data\refine_last = 2026-12-16
data\prompts\refine-2026-12-16\1797412147281411200-a2d4b3a52e6a0046.json.gz   1496 B（prompt 留痕）
data\ledger.db:
  execution_ledger 1 行：task_id=refine-2026-12-16  tool_id=refine-daily  command="refine 2026-12-16"
                        exit_code=0  status=success  ts=2026-12-16T09:09:10Z  stdout_tail="lines=3 written=3 failed=0"
  expense_ledger   1 行：task_id=refine-2026-12-16  session_id=sa-20261216T090907Z-5674c0  model=deepseek-flash
                        prompt_tokens=555  completion_tokens=880  cost_cny_milli=4
```

Wiki 词条摘要（模型生成，节选）：`fanoutWriter 日志写入修复.md` → “SCM 启动时 stderr 句柄无效会导致 io.MultiWriter 直接无法继续写入、日志文件 0 字节；改为 fanoutWriter 后日志可正常写入”。

#### 2) `registry-sync --missing`（真实 LLM 补齐 `when_to_use` → 落库）

隔离数据准备：在副本 `registry.json` 中把 `cap-code-codegraph` 的 `when_to_use` 置空（`empty when_to_use 1 ['cap-code-codegraph']`，`total 131 entries 131` 不变；`index\L3` 仍 131 篇）。`registry-sync` 的 `--data-dir` 走 `config.Load()` 的 `DATA_DIR`（隔离 `.env`），故不传全局 `--data-dir`。

```powershell
$env:SUPER_AGENT_ENV='C:\sa007-l3-acc\model\.env'
.\bin\super-agent.exe registry-sync --missing
# cap-code-codegraph               when=查询代码符号、调用路径和改动影响面时使用         sub=search     conf=0.96
# 2026/12/16 17:09:28 registry-sync done: updated=1
# 2026/12/16 17:09:28 registry-sync: 处理 1 条
# exit=0  elapsed=1.3s
```

回读隔离 `data\registry\registry.json`：

```text
cap-code-codegraph: when_to_use='查询代码符号、调用路径和改动影响面时使用'  subcategory=search  one_liner_len=82
total=131 entries=131；empty when_to_use now: 0
data\prompts\registry-sync\1797412166995039600-59401d6bbf49ea69.json.gz  1214 B（prompt 留痕）
```

> 说明：`runRegistrySyncCmd` 只接线了 `lc.DataDir`（prompt 留痕），未把 `lc.Ledger` 接上，因此 `registry-sync` 不在 `ledger.db` 记账——证据为模型输出行（`when=… conf=0.96`）+ `registry.json` 实际落库（`updated=1`）+ prompt 留痕文件。`refine-run` 则同时写 `execution_ledger` 与 `expense_ledger`。两次调用均真实连上 `https://api.deepseek.com`（模型 `deepseek-flash`），未见 key 无效/网络/配额错误，无重试。

#### 3) 清理

隔离目录 `C:\sa007-l3-acc\model`（含隔离 `.env`、数据、Wiki 产物、ledger、留痕）随 §10.5 整体删除；未改仓库数据与 `%ProgramData%` 数据。

- **未发现 bug**（无需代码修改）。

### 10.5 最终验证、清理确认与剩余风险

#### 1) 最终验证（收尾后重跑）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（windows/amd64） | exit 0（12.4s） |
| `go vet ./...` | exit 0（19.2s） |
| `GOOS=linux go build ./...` | exit 0 |
| `go test ./... -count=1` | exit 0（65s），全部有测试包 `ok`、**0 FAIL** |
| `verify-windows.ps1`（PS 5.1） | exit 0（88.4s），**总计 24 项，PASS 24，FAIL 0**，`[VERIFY RESULT] PASS` |

> 本轮**只改文档**（`STATUS.md`、`L3-REPORT.md`），无代码改动、无新增/删除测试；`bin\super-agent.exe` 系第 10 节开头 `go build` 重建（`.gitignore` 未跟踪）。

#### 2) 提交（仅本地，未 push、未动 `main`）

```text
b15cedb docs(l3): acceptance — service auto-restart verified
24b7186 docs(l3): acceptance — scheduled tasks verified (6 tasks, Last Result 0, external scheduler switch)
220c417 docs(l3): acceptance — upgrade-rollback verified (SelfTest, DryRun, -RestoreData real rollback)
c293603 docs(l3): acceptance — real model calls verified (refine-run, registry-sync)
<this>  docs(l3): acceptance — final verification and cleanup
```

#### 3) 残留清理确认

```text
services (sa007*/super-agent): 0；sc query super-agent → 1060；sc query sa007-l3-up → 1060
计划任务 sa007-*: 0；进程 super-agent/super-agent-verify: 0；监听 6262/46262/46363/57509: 0
C:\sa007-l3-acc: False（全部隔离目录/回滚包/桩/隔离 .env/临时脚本已删除）
C:\sa007: 存在但为 L2 install-007.ps1 既有产物（CreationTime 2026/12/16 15:31:03，早于本轮，未改动）
%TEMP%\sa007-*（日志/最终验证输出）: L2/L3 既有文件（15:3x–16:2x），本轮未新增
```

#### 4) 正式 `%ProgramData%` 变更说明（如实记录，供交接）

- `%ProgramData%\super-agent\.env`：合入本地 `PROMPT_KEY`(len 64)、`DEEPSEEK_API_KEY`(len 35)（另有原模板 24 键未动，共 26 个键行；`SUPER_AGENT_EXTERNAL_SCHEDULER` 行已被 `install-tasks.ps1 -Uninstall` 移除），sha256 `5835BAA2214BA66A684BEF411D14C8B321CEB3833396953ED1E4EA471762E97C`。位于仓库外，**未被 git 跟踪**（`git status` 干净），密钥值未出现在任何命令输出/文档/提交中。
- `%ProgramData%\super-agent\data\`：正式服务/任务验收产生的**运行时数据**（保留作证据，非临时目录）：`ledger.db` 98304 B、`memory\`（含 `vectors.db` 20480 B 与 carryover/l1/wiki 空目录）、`logs\super-agent.log` 46244 B + `task-{backup,refine,selfevolve,registry-sync,heartbeat,watchdog}.log`、`backups\ledger-2026-12-16.db` 98304 B、`heartbeat.json` 159 B、`backup_last`/`forge_last`/`refine_last`/`selfevolve_last`、`forge\`；`registry\` 与 `index\` 保持 131:131（registry-sync 处理 0 条，未改动）。
- 正式服务/任务最终均已卸载（`super-agent` 服务不存在、`sa007-*` 任务 0），`%ProgramData%` 路径可用 `install-service.ps1` / `install-tasks.ps1` 直接重新注册。

#### 5) 剩余风险

1. **真重启自启未实测**：无盘还原系统，重启即还原；等效证据为 `AUTO_START (DELAYED)` + 杀进程后 SCM 5.2s 拉起。真实重启后 `delayed-auto` 进入 RUNNING 的时延需在持久化 Windows VM/实机复核。
2. **`%ProgramData%\super-agent\.env` 含真实本地密钥且不在仓库权限模型内**：Windows 上 `EnvPermTooOpen` 恒 false、无 0600 告警；建议正式部署时用 `icacls` 限制为 `SYSTEM` + `Administrators` 只读（本轮未改 ACL，避免超出验收范围），必要时轮换 `DEEPSEEK_API_KEY`/`PROMPT_KEY`。
3. **`registry-sync` 不写 `ledger.db`**（现设计，`runRegistrySyncCmd` 未接 `lc.Ledger`）：其真实调用证据依赖 stdout/registry 落库/prompt 留痕；如需账本审计需另行接线（本轮不需改）。
4. **真实模型调用的输入是构造的隔离样例**（1 份 3 行 L1 + 1 条空 `when_to_use`），只证明链路可用，不代表长期配额/稳定性。
5. **正式 `%ProgramData%\data` 留有验收运行时数据**（见上），如要求与验收前完全一致需手动清理这些运行时文件（保留 `registry\`+`index\` 即 131:131）。
6. L2 遗留未变：Ollama 未实装（`semantic ready` 打开 vectors.db 成功但 `docs=0 dim=0`，无 embedding 服务）；22 个非 core 工具仅清单/DryRun。→ **已在 §11（阶段 B）关闭**。

## 11. L3 收尾验收（阶段 B：验收项 5 —— L2 遗留）

> 2026-12-16 17:20–18:55；分支 `feat/windows-native`（仅本地提交，未 push、未动 `main`、未重启）。
> 结论：**Ollama 安装 / pull / `/api/embed` / 语义记忆召回 / 计划任务 = PASS（真重启自启 SKIP）**；
> **39 工具：PASS 38 / FAIL 0 / SKIP 1（lightpanda，Windows 无官方二进制）**；本机无 winget/scoop/choco。
> 实装逐项明细见 `install/TOOLS-WINDOWS.md` §3（本机验证状态表）。

### 11.1 验收项 5-A：Windows 版 Ollama + qwen3-embedding:0.6b + 语义记忆召回

| 步骤 | 结果 | 证据（命令 + 关键输出） |
| --- | --- | --- |
| `install-ollama.ps1 -DryRun` | PASS | `DryRun: 已安装 ollama（…\Programs\Ollama\ollama.exe），将执行 pull qwen3-embedding:0.6b` / `将创建计划任务 sa007-ollama（ONSTART / RU SYSTEM）` / `将把 ollama.exe 所在目录幂等写入 Machine PATH` / `[ollama RESULT] DRYRUN` |
| 安装 Ollama | PASS | 官方安装器 `https://ollama.com/download/OllamaSetup.exe` 307 重定向到 GitHub release `v0.40.22/OllamaSetup.exe`（**2,044,830,112 B**；单连接仅 30–90KB/s，GitHub 直连间歇超时）。用 `curl.exe` 24 连接 8MB Range 分段 + 续传（`.parts` 断点目录，镜像 `ghfile.geekertao.top` / `gh-proxy.com` 回退）下完：首轮 129/244 块后直连中断，换可续传脚本续完余下 115 块，最终 `size=2044830112`（本段 1032s，均速 1934KB/s）。`OllamaSetup.exe /VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-` 静默安装 → `%LOCALAPPDATA%\Programs\Ollama\ollama.exe`（41.4MB）+ `ollama app.exe`；`ollama --version` → `ollama version is 0.40.22` |
| `install-ollama.ps1` 实跑 | PASS | exit 0：`[ollama OK] 已把 Ollama 目录写入 Machine PATH：C:\Users\Administrator\AppData\Local\Programs\Ollama` → `服务未监听，后台启动 ollama serve ...` → `[ollama OK] 服务可达：http://127.0.0.1:11434` → `ollama pull qwen3-embedding:0.6b` → `[ollama OK] 已创建计划任务 sa007-ollama（ONSTART / SYSTEM，无登录也运行）` → `[ollama RESULT] OK：model=qwen3-embedding:0.6b embeddings=1 dim=1024 url=http://127.0.0.1:11434`。脚本同时写 Machine 级 `OLLAMA_MODELS=C:\ProgramData\super-agent\ollama-models`（模型落盘 `models\manifests` + `blobs\sha256-06507c7b…`，639,150,858 B） |
| `ollama pull` / `list` / `show` | PASS | `ollama list` → `qwen3-embedding:0.6b  ac6da0dfba84  639 MB`；`/api/tags` → `name=qwen3-embedding:0.6b, size=639150858, digest=ac6da0dfba84…, details.format=gguf, family=qwen3, parameter_size=595.78M, quantization_level=Q8_0, embedding_length=1024, capabilities=[tools,thinking,embedding]`；`ollama show qwen3-embedding:0.6b` → `architecture qwen3 / parameters 595.78M / context length 32768 / embedding length 1024 / quantization Q8_0 / Capabilities: tools, thinking, embedding` |
| `/api/embed` | PASS | POST `http://127.0.0.1:11434/api/embed` body `{"model":"qwen3-embedding:0.6b","input":"测试句子"}` → HTTP 200（4.4s，首次加载模型），响应 12,890 B：`embeddings=1 dim=1024 nonzero=1024 first3=-0.019158347,-0.088112175,-0.013519129`；`install-ollama.ps1` 自检同样 `embeddings=1 dim=1024`（连续两次实跑一致） |
| 语义记忆召回（真实代码路径） | PASS | ① 新增 live 测试 `internal/memory/semantic_live_test.go::TestLiveSemanticRecall`（默认 skip；`SA007_LIVE_OLLAMA=1` 才跑，本机实跑 **PASS** 0.13s）：temp 目录写 4 篇 Wiki（向量检索 / 无头浏览器抓取 / 差旅报销 / 午夜巡检）→ `Rebuild` 4/4 → `Dim()==1024` → 问句 `如何度量两段表述的含义是否相同`（测试内用 `score(doc, keywords(q))` 断言 4 篇全为 0，即**零词法重叠**）→ `Recall` 首位 `wiki/concepts/向量检索`，`Search` 首位同源且相似度 ≥ `SemanticMinSim(0.30)`。② 隔离数据目录（`…\_sa007-dl\memacc\data`，未碰 `%ProgramData%`）：`super-agent.exe index-memory --data-dir <iso>` → `semantic rebuild: 已向量化 4/4 篇` / `index-memory done: 本次向量化 4 篇，库内共 4 篇，模型 qwen3-embedding:0.6b`；增量为 0 时第二次 → `本次向量化 0 篇，库内共 4 篇`；`recall-check.exe <iso>\memory "如何度量两段表述的含义是否相同"` → `semantic: model=qwen3-embedding:0.6b docs=4 dim=1024` / `query="…" err=<nil> hits=1` / `[wiki/concepts/向量检索] score=24 text=把陈述句编码为高维浮点数组…`（24 = `int(0.42*100)*60/100`，纯语义分）；对照词法查询 `"差旅发票报销"` → `[wiki/entities/差旅报销] score=84` |
| 计划任务 sa007-ollama | PASS | `schtasks /Query /TN sa007-ollama /V /FO LIST` → `TaskName: \sa007-ollama / Status: Ready / Task To Run: "C:\ProgramData\super-agent\bin\ollama-serve.cmd" / Run As User: SYSTEM / Schedule Type: At system start up / Logon Mode: Interactive/Background`；wrapper 内容：`set "OLLAMA_HOST=127.0.0.1:11434"` + `set "OLLAMA_MODELS=C:\ProgramData\super-agent\ollama-models"` + `"C:\Users\Administrator\AppData\Local\Programs\Ollama\ollama.exe" serve`。进程：`ollama`（PID 13016，`ollama serve`）在跑；`127.0.0.1:11434` 可达 |
| 真重启自启 | **SKIP** | 无盘还原系统，不重启（红线）；等效证据 = 任务 `Schedule Type: At system start up` + `Run As User: SYSTEM` + `Status: Ready`，且 wrapper 用绝对路径、`OLLAMA_MODELS` 已落 Machine 环境变量 |

**`-Uninstall` / 清理口径（按脚本行为记录，本轮未执行——Ollama 为正式交付物）**：`install-ollama.ps1` 没有 `-Uninstall` 参数
（只有 `-DryRun` / `-SkipAutostart`）。要卸载等价于：`schtasks /Delete /TN sa007-ollama /F` →
删除 `C:\ProgramData\super-agent\bin\ollama-serve.cmd` → 运行 Ollama 自带卸载器
`%LOCALAPPDATA%\Programs\Ollama\unins000.exe /VERYSILENT` → 视需要删除 `%ProgramData%\super-agent\ollama-models`、
清掉 Machine `OLLAMA_MODELS` 与 Machine PATH 里的 Ollama 目录（安装器写的 User PATH 项也要手动删）。

**判定口径的一处坑（非 bug，已写进 live 测试注释）**：最初用的问句 `两段文字意思相近可以用什么办法自动分辨`
在两处进了词法一路——「可以」被 Playwright 页的「可以驱动浏览器」命中（词法归一化 40 分），加语义 18 分后以 58 分
反超「向量检索」的 27 分。`Recall` 按设计就是「词法 0–40 + 语义 0–60 同源相加取前 3」，这正说明两路合并在工作；
换用零词法重叠的问句后 `hits=1 [wiki/concepts/向量检索] score=24`，才是纯语义证据。调试时还核对过：
DB 内存向量与 `/api/embed` 新算的查询向量余弦 = 0.4198（向量检索）> 0.2019 / 0.1869 / 0.1266，与 Go `Search` 输出一致。

### 11.2 验收项 5-B：剩余非 core 工具实装与验证（PASS 38 / FAIL 0 / SKIP 1）

起点（`-Tools all -DryRun`）：39 工具里 present 15（curl/git/python3/node/uv/codegraph/bandit/rg/4 个种子/edge-tts/jq/npm），
unavailable 1（lightpanda），其余 23 项 dryrun。逐项实装后，最终 `install-007.ps1 -Tools all`（含 Ollama 接入）**exit 0，81.9s**：

```text
 汇总
 ok                     4      （super-agent.exe、seed-data、chrome-nosandbox、ollama）
 present                38     （.env + 37 工具，全部“已安装，自检通过”）
 unavailable            1      （lightpanda）
[RESULT] DONE（43 项记录，0 项需关注）
```

**39 工具统计：PASS 38 / FAIL 0 / SKIP 1**。逐项版本/验证输出见 `install/TOOLS-WINDOWS.md` §3；要点：

- 新装（23 项，全部 PASS）：agent-reach、playwright、scrapling、httpx、yt-dlp、gh、camoufox、chrome-nosandbox、rea、
  semgrep、ast-grep、trivy、gitleaks、pip-audit、hyperframes、yarn、java、pandoc、ffmpeg、tesseract、magick、mpv、ghidra。
- 原本已装（15 项保持 present）：curl、git、python3、node、npm、uv、rg、bandit、edge-tts、jq、4 个私密种子（claude-seo /
  geo-seo-aeo / content-scorers / impeccable）。**codegraph**：L2 时既有的 1.6.7 在批量 `npm install -g` 重排全局树后丢失，
  本轮按清单钉死版本 `@colbymchenry/codegraph@1.6.2` 与其余 4 个 npm 包**同一条命令**重装，`codegraph --version` → `1.6.2`。
- **lightpanda — SKIP**：无 Windows 官方二进制（manifest `method=unavailable`，registry 探针在 Windows 上失败、watchdog 标 broken）。
- 下载现实性处理（本机无 winget/scoop/choco；GitHub 直连 30–90KB/s 且间歇 000）：
  - 自写 `curl.exe` 多连接 Range 分段 + 断点续传（`.parts` 目录逐块校验字节数，轮次重试，镜像回退 `ghfile.geekertao.top` /
    `gh-proxy.com`）；小文件失败自动换轮。gh 15.2MB 首轮 478s（31KB/s，直连），随后走镜像明显变快。
  - 各下载实测：jdk25.zip 141,295,462 B / 170s（813KB/s）；trivy 53,886,844 B / 249s；ghidra 569,712,708 B / 724s（769KB/s）；
    ghidra 解压 23.8s；pandoc 22,860,750 B / 290s；gitleaks 8,438,883 B / 45s；ast-grep 16,249,102 B；mpv 34,578,079 B / 151s；
    tesseract 50,175,248 B / 132s；magick 12,325,936 B / 201s（8 连接 2MB 分块，`download.imagemagick.org` 单连接仅 8KB/s）；
    ffmpeg 第一来源 gyan.dev 16 连接实测仅 ~50KB/s（25 分钟上限内只到 ~65/119MB，**未完成**）→ 改用 BtbN
    `ffmpeg-master-latest-win64-gpl.zip`（205,726,803 B，经 `ghfile.geekertao.top` 564s，356KB/s）；
    playwright 浏览器 node 下载器停在 `0% of 197.5 MiB` ~5 分钟无字节 → 杀掉，改用 curl 分段下 4 个包
    （chromium.zip 207,073,013 B / 346s、headless.zip 123,826,519 B / 367s、ffmpeg.zip 1,663,577 B、winldd.zip 128,684 B）
    解压到 `%LOCALAPPDATA%\ms-playwright\{chromium-1248, chromium_headless_shell-1248, ffmpeg-1013, winldd-1007}` 并写
    `INSTALLATION_COMPLETE` 标记 → 之后 `npx playwright install chromium` exit 0（识别为已装），node 实测
    `chromium.launch()` 出 `pw-ok`（JS 执行后 `pw-ok-js`），`executablePath` = `…\chromium-1248\chrome-win64\chrome.exe`。
  - 解压：zip 用系统 `tar.exe`；7z（ImageMagick/mpv）系统 `tar.exe` 报 `LZMA codec is unsupported`，用 `7zr.exe`
    （7-Zip 26.04，602KB，仅临时下载目录里的解压工具，不在 39 清单）。ImageMagick portable 7z → `C:\tools\magick`；
    mpv shinchiro 20261210 → `C:\tools\mpv`。
  - tesseract：digi.bib.uni-mannheim.de 对本站 403、无 winget → 用 GitHub `UB-Mannheim/tesseract` release
    `v5.4.0.20240606` 的安装器 `/S` 静默安装（`/D=C:\tools\tesseract` 未生效，落在默认 `C:\Program Files\Tesseract-OCR`），
    已加 Machine PATH；`tesseract --version` → `tesseract v5.4.0.20240606 / leptonica-1.84.1`。
- 适配修复（本轮改动，均已回归）：
  1. **httpx CLI 在中文 Windows 崩**：`uv tool install httpx[cli]==0.28.1` 后 `httpx --help` 走 piped stdout（GBK）
     打印 `🦋` 抛 `UnicodeEncodeError: 'gbk' codec can't encode character '\U0001f98b'` → exit 1，安装脚本自检失败。
     修：`install-007.ps1` 顶部 `$env:PYTHONUTF8='1'`（DryRun 自检也生效）+ `Set-EnvVar 'PYTHONUTF8' '1'` 落 Machine；
     `httpx --help` 正常输出 `HTTPX 🦋 …`；`TOOLS-WINDOWS.md` 第 5 行注明。
  2. **camoufox 验证命令错**：上游 CLI 只有子命令 `version`（`camoufox --version` 打 Usage、exit 2）→ `windows-tools.json`
     与 `TOOLS-WINDOWS.md` 的 verify 改为 `camoufox version`（输出 `Camoufox v0.5.9 / Playwright v1.62.0`）。
  3. **ghidra shim 不支持 `--version`**：`analyzeHeadless.bat` 遇 `--version` 直接 Usage、exit 255（verify 失败，
     状态 `installed-unverified`）→ `install-007.ps1` 生成 `ghidra.cmd` 时对 `--version` / `-version` 特判：从
     `<ghidra>\Ghidra\application.properties` 的 `application.version=` 读出版本并打印 `Ghidra 12.2`、exit 0；
     其它参数原样 `call analyzeHeadless.bat %*`。实测 `ghidra.cmd <tmp> TestProj -import C:\Windows\System32\hostname.exe -noanalysis`
     → `REPORT: Import succeeded (HeadlessAnalyzer)`（24s，JDK 25 生效）。
  4. **`install-ollama.ps1` 补 Machine PATH**：Ollama 安装器只写 User PATH；脚本在管理员下幂等把 `ollama.exe`
     目录写进 Machine PATH（`where.exe ollama` 在仅 Machine PATH 的新进程可解析），DryRun 增加对应提示行。
  5. **npm -g 全局树重排**：在 node 目录（`npm prefix` = `C:\tools\node\node-v22.23.4-win-x64`，npm 无 package.json）
     `npm install -g` 会重建整棵全局树；分次安装曾让既有 `codegraph 1.6.7` 消失（`node_modules` 只剩 npm/corepack+新装 4 项）。
     处理：把 5 个 npm 包放进**同一条** `npm install -g`（registry 用 `https://registry.npmmirror.com`）重装 →
     `playwright 1.64.1 / rea 6.8.0 / hyperframes 0.9.63 / yarn 1.22.22 / codegraph 1.6.2` 全部 `--version` 通过。
     以后批量更新 npm 工具须一次带上全部 5 个。
- PATH 核对（新进程、仅 Machine PATH）：`where.exe ollama/super-agent/python3/node/npm/uv/git/go/gh/playwright/codegraph/rea/
  hyperframes/yarn/java/pandoc/ffmpeg/tesseract/magick/mpv/ghidra/trivy/gitleaks/ast-grep/yt-dlp/rg/jq` 全部命中；
  `%ProgramData%\super-agent\.env` sha256 仍为 `5835BAA2214BA66A684BEF411D14C8B321CEB3833396953ED1E4EA471762E97C`（未改密钥）；
  数据种子 `131:131`、`.env` 未覆盖。
- **未装/未覆盖**：无 FAIL；唯一 SKIP = lightpanda（无 Windows 官方二进制）。ghidra 走 `analyzeHeadless` 验证（GUI 未验）；
  camoufox 未下载其浏览器（`camoufox fetch` 未执行，CLI `version` 已通过）；ffmpeg 实际来源为 BtbN 构建（版本随源，
  manifest 的 `url` 仍指向 gyan.dev —— 本机实测其限速，仅作记录，未改清单 URL）。

### 11.3 最终验证、清理确认与剩余风险

#### 1) 最终验证（收尾后重跑，含本轮 3 处脚本修复 + 1 个新测试）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（windows/amd64） | exit 0（27.9s） |
| `go build -o .\bin\super-agent.exe .\cmd\super-agent` | exit 0（7.8s） |
| `go vet ./...` | exit 0（18.7s） |
| `GOOS=linux go build ./...` | exit 0（18.6s） |
| `go test ./... -count=1` | exit 0（40.3s），23 个有测试包全 `ok`、**0 FAIL**；`TestLiveSemanticRecall` 未设 `SA007_LIVE_OLLAMA` 时 SKIP（设 `=1` 实跑 PASS） |
| `verify-windows.ps1`（PS 5.1） | exit 0（159.1s），**总计 24 项，PASS 24，FAIL 0**，`[VERIFY RESULT] PASS` |

#### 2) 提交（仅本地，未 push、未动 `main`）

```text
<this>  docs(l3): acceptance — remaining tools installed/verified
<prev>  docs(l3): acceptance — ollama installed and semantic recall verified
<prev>  fix(install): windows tool shims + PYTHONUTF8 + live semantic test
```

改动文件：`install/install-007.ps1`（PYTHONUTF8、ghidra shim）、`install/install-ollama.ps1`（Machine PATH）、
`install/windows-tools.json`（camoufox verify）、`install/TOOLS-WINDOWS.md`（§2 补充 + §3 本机验证状态 39 行）、
`internal/memory/semantic_live_test.go`（新增，默认 skip）、`STATUS.md`、`L3-REPORT.md`。未改 Go 业务逻辑。

#### 3) 残留清理确认

```text
临时下载目录 C:\Users\Administrator\Desktop\pojia007\_sa007-dl（OllamaSetup.exe 2.04GB、分段 .parts、
  ghidra.zip 570MB、jdk/ffmpeg/trivy 等安装包、7zr.exe、memacc 隔离数据、ghidra-proj 工程、全部日志）→ 已整体删除
$env:TEMP 下本轮测试物（pdl-test / imtest / btbn-test / cn-out / embed-*.json / *.py 等）→ 已删除
临时进程/下载器（python/cURL 下载子进程、chrome-nosandbox 挂起的 headless chrome、npm/node 安装进程）→ 0
保留交付物：Ollama 0.40.22（%LOCALAPPDATA%\Programs\Ollama）+ 模型 qwen3-embedding:0.6b（%ProgramData%\super-agent\ollama-models）
  + 计划任务 sa007-ollama + wrapper C:\ProgramData\super-agent\bin\ollama-serve.cmd + ollama serve 进程（127.0.0.1:11434）
  + C:\tools\* 全部工具 + C:\sa007\bin shim（chrome-nosandbox.cmd / ghidra.cmd / python3.cmd）+ Machine PATH + PYTHONUTF8=1
  + %LOCALAPPDATA%\ms-playwright\chromium-1248 等 4 个浏览器目录
```

#### 4) 剩余风险

1. **真重启自启未实测**：`sa007-ollama` 的 ONSTART/SYSTEM 仅 `schtasks /Query` 核对，未重启（无盘还原系统）；重启后
   `ollama serve` 以 SYSTEM 身份读 `OLLAMA_MODELS=C:\ProgramData\super-agent\ollama-models` 是否可访问需在持久化 VM 复核。
2. **Ollama 常驻内存占用**：`ollama serve` 常驻并首次 embed 后持有模型（639MB Q8_0，加载后数 GB 级）；内存紧张的机器需评估。
3. **ffmpeg 来源偏差**：manifest `url` 指向 gyan.dev essentials（本机限速到 ~50KB/s 未下完）；实际装的是 BtbN
   `master-latest-win64-gpl`（ffmpeg N-129999，2026-12-15）。若要求与清单来源一致，可在网络好时改用 gyan.dev / winget 重装。
4. **codegraph 版本 1.6.7 → 1.6.2**：L2 既有 1.6.7 被 npm 全局树重排移除，按清单钉死版本重装 1.6.2；功能回归只做了
   `--version`。npm 全局树重排风险见 §11.2 第 5 条。
5. **playwright 浏览器为手工解压**：`%LOCALAPPDATA%\ms-playwright\*` 目录 + `INSTALLATION_COMPLETE` 标记由本轮手工写入，
   `npx playwright install chromium` 已识别（exit 0），node 实测可启动；后续 `npx playwright install --force` 若走它自己的
   下载器（本机曾卡 0%）需注意。
6. **tesseract 装在默认 `C:\Program Files\Tesseract-OCR`**（`/D=` 未生效），非 `C:\tools\...`；已加 Machine PATH。
7. **ghidra 仅验证 headless 导入**（`-noanalysis`），未验 GUI 与完整分析；`ghidra.cmd` 会把所有参数转发给 `analyzeHeadless.bat`。
