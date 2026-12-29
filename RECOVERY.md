# 新机器恢复记录（`X:\000777` · 网吧无盘 Win10）— 本机示例

> **说明（阶段 6 起）**：本文是「这台无盘机」的现场记录，属于**本机示例（网吧无盘环境）**：
> 所有 `X:\000777\...` 路径都是这台机器的持久盘布局，不是脚本要求。
> 仓库里的脚本默认全部走 **C: 标准布局**，任何路径都能用参数覆盖：
>
> - 普通 Windows 机器：`git clone` 后 `install-windows.ps1` → `install-service.ps1` → `install-tasks.ps1` → 打开 `http://127.0.0.1:6262/`（详见 README「Windows 原生部署」）。
> - 无盘/持久盘机器：把整棵布局挂在某个根下（本机是 `X:\000777`），然后
>   `powershell -NoProfile -ExecutionPolicy Bypass -File <Root>\win-007\install\restore-session.ps1 -Root <Root>`，
>   `-Root` 一参数即推导 `RepoDir/InstallDir/DataDir/EnvFile/SnapshotPath/ToolsDir/OllamaDir/OllamaModelsDir/WrapperDir/WorkDir`；
>   也可逐项显式传 `-InstallDir -DataDir -EnvFile -ToolsDir ...`。
>
> 下文的 `X:\000777` 都是该示例的真实取值。

> 2026-12-26 · 分支 `feat/windows-native`（未 push）· 阶段 4 收尾
>
> 相关提交：
> - `ecc465d` fix(install): windows tool installer fixes (streaming download, 7z/tar fallbacks, nsis dest, shims)
> - `a138793` feat(windows): restore-session.ps1 for X: persistent session restore
> - 本文件所在提交：docs: new-machine recovery record (X:\000777)
> - 基线：`acf6459`（阶段 3 收尾，Ollama + 语义召回已验证）

## 1. 环境事实（本机示例）

- 新机：Windows 10 专业版，管理员；**C: 由网维大师无盘还原**——每次重启后 Machine/User PATH、Machine 环境变量、Windows 服务、计划任务全部丢失；持久层只在 **X:**。
- 所有持久化内容集中在 `X:\000777`；仓库在 `X:\000777\win-007`（分支 `feat/windows-native`，未 push，main 未动）。
- 不重启机器完成本轮全部验收（重启自启实测见「未解决项」）。

## 2. 路径布局（全部在 X:）

| 路径 | 内容 |
| --- | --- |
| `X:\000777\win-007` | 源码仓库（feat/windows-native）；`install\restore-session.ps1` 为恢复脚本正本 |
| `X:\000777\restore-session.ps1` | 开机入口 wrapper：转发到 `win-007\install\restore-session.ps1`（PS 5.1，UTF-8 BOM） |
| `X:\000777\env-snapshot.json` | 环境快照（**无密钥**）：22 条 Machine PATH(X:)、1 条 User PATH(X:)、19 个 Machine 环境变量名/值（路径与开关） |
| `X:\000777\sa007\bin\super-agent.exe` | 19,729,408 字节；sha256 `7A44B2CDC1E229889C8AD22A8A170CD82E794CD69538ED43E50E67C0C0F80ABF`；同目录 shims：`chrome-nosandbox.cmd`、`ghidra.cmd`、`python3.cmd` |
| `X:\000777\sa007\wrappers\` | 6 个计划任务 cmd 包装脚本（`sa007-*.cmd`，`cd /d X:\000777\win-007`，输出到 `sa007-data\logs\task-*.log`） |
| `X:\000777\super-agent.env` | 24 键（阶段 2/3 的 23 键 + `SUPER_AGENT_EXTERNAL_SCHEDULER=1`）；含真实密钥，**不打印、不提交** |
| `X:\000777\sa007-data` | 数据目录；种子 143 文件（`registry\registry.json` 131 条 / `index\L3` 131 篇 = 131:131）；服务启动后新增 `logs\`、`memory\`、`ledger.db*`、`heartbeat.json` |
| `X:\000777\Ollama` | Ollama 0.40.26；`ollama.exe`、`ollama-serve.cmd`（设 `OLLAMA_HOST/OLLAMA_MODELS/HTTPS_PROXY/HTTP_PROXY/NO_PROXY` 后 `serve`） |
| `X:\000777\ollama-models` | 模型 `qwen3-embedding:0.6b`（≈639MB） |
| `X:\000777\tools` | Go 1.26.12 (`go\bin\go.exe`)、`gopath`、`gocache`、PortableGit 2.56.1、Python 3.11、Node 22、JDK 25、Ghidra 12.2、uv/uv-tools、ripgrep、ffmpeg、magick、mpv、pandoc、tesseract、gh、ast-grep、trivy、gitleaks、bin shims 等 |
| `X:\000777\ms-playwright` | Playwright 浏览器 |
| `X:\000777\dl` | 临时下载/日志（`stage2-report.txt`、`stage3-report.txt`、`stage4-*.log`、隔离目录 `stage4-iso` 等），**不进仓库** |

网络：V2Ray（v2rayN/xray）混合代理 `127.0.0.1:10808`；系统 WinINET 已指向它。不用 `curl -o`（本机 exit 23），下载用 IWR/.NET。

## 3. 每次开机只跑这一条

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File X:\000777\restore-session.ps1
```

管理员身份运行（只读检查可用普通权限 `-Check`）。脚本幂等，可反复执行；**不重启机器、不改 git**。

### 参数

| 参数 | 说明 |
| --- | --- |
| 无参数 | 完整恢复：环境 → Ollama → 6 任务 → 服务 → 等 HTTP 200 → 摘要 |
| `-Check` | 只读检查（环境快照一致性 / Go 变量 / Ollama / 7 个任务 / 服务 / HTTP），全部就绪 `[restore RESULT] CHECK_OK` exit 0，否则 `CHECK_FAIL` exit 1 |
| `-NoService` | 不注册服务，直接后台启动 `super-agent.exe --data-dir <DataDir>`（已有实例在跑则复用） |
| `-Foreground` | 前台阻塞运行 `super-agent.exe`（排障用，不注册服务） |
| `-NoTasks` | 跳过 6 个计划任务的安装 |
| `-WaitSeconds N` | HTTP 就绪等待秒数（默认 30） |
| `-Root/-RepoDir/-InstallDir/-DataDir/-EnvFile/-SnapshotPath/-ServiceName/-Listen` | 路径/参数覆盖（默认即上表布局；默认不把 `--listen` 写进 binPath，由 `.env` 的 `LISTEN_ADDR` 决定） |

### restore-session.ps1 做了什么

1. **快照与环境**：读 `X:\000777\env-snapshot.json`（缺失时回退「仓库同目录 `install\env-snapshot.json`（若用户本地生成过）」，再缺失用内置默认；仓库只带模板 `install\env-snapshot.example.json`，不含任何机器快照）：
   - Machine PATH 补回 22 条 X: 条目（含 `X:\000777\tools\go\bin`、`X:\000777\sa007\bin`、Python/Node/JDK/Ghidra/rg/ffmpeg/…/Ollama）；User PATH 补回 `X:\000777\Ollama`；当前进程同步前置生效。
   - Machine 环境变量 19 项：`SUPER_AGENT_ENV`、`PYTHONUTF8=1`、`PLAYWRIGHT_BROWSERS_PATH`、`UV_TOOL_DIR/UV_TOOL_BIN_DIR/UV_CACHE_DIR`、`PIP_CACHE_DIR`、`npm_config_prefix/npm_config_cache`、`OLLAMA_MODELS/OLLAMA_HOST`、`JAVA_HOME`、`GHIDRA_INSTALL_DIR`、`CHROME_PATH`、`GOPATH/GOMODCACHE/GOCACHE/GOPROXY/GOFLAGS`。
   - 快照生成器 `install\save-env-snapshot.ps1`：导出 Machine/User PATH 中 `X:\000777` 条目 + 白名单/值含 X: 的非密钥变量；**变量名含 key/token/password/passwd/secret/credential 的一律不写入**（当前快照中此类键 = 0）。
2. **Go / 代理（本次会话 + Machine Go 变量）**：`GOPATH=X:\000777\tools\gopath`、`GOMODCACHE=...\pkg\mod`、`GOCACHE=X:\000777\tools\gocache`、`GOPROXY=https://goproxy.cn,direct`、`GOFLAGS=-mod=readonly`；仅当 `127.0.0.1:10808` 在监听时给当前进程设 `HTTP_PROXY/HTTPS_PROXY=http://127.0.0.1:10808`、`NO_PROXY=127.0.0.1,localhost,::1`。
3. **Ollama**：确保 `Ollama` 目录在 PATH、`OLLAMA_MODELS/OLLAMA_HOST` 已设；`11434` 没起时创建/复用 `sa007-ollama`（`ONSTART / SYSTEM / HIGHEST /F`，`/TR X:\000777\Ollama\ollama-serve.cmd`）并 `schtasks /Run`，轮询 `GET /api/tags` ≤30s（失败兜底直接起 wrapper），核对含 `qwen3-embedding:0.6b`。
4. **计划任务**：调用 `install\install-tasks.ps1 -TaskPrefix sa007 -InstallDir X:\000777\sa007 -DataDir X:\000777\sa007-data -EnvFile X:\000777\super-agent.env -WrapperDir X:\000777\sa007\wrappers -WorkDir X:\000777\win-007`，注册 6 个任务；默认往 `.env` 写 `SUPER_AGENT_EXTERNAL_SCHEDULER=1`（防进程内循环 + 计划任务双跑）。
5. **super-agent 服务**：不存在则调用 `install\install-service.ps1 -ServiceName super-agent -InstallDir X:\000777\sa007 -DataDir X:\000777\sa007-data -EnvFile X:\000777\super-agent.env`（`start= delayed-auto`、LocalSystem、`sc failure` 4 条 RESTART、服务专属 Environment 含恢复后的 Machine PATH 与 Git Bash 路径）；已存在则确保 RUNNING（不重建）。等待 `GET http://127.0.0.1:6262/` 与 `/sessions` 均 200（≤30s）。
6. **摘要**：输出 WebUI 地址、服务状态、Ollama 模型、7 个任务状态、10808 状态与 `[restore RESULT] OK/FAIL`。

### 无盘还原后的首次启动说明

- 还原后 C: 上服务/任务/环境都没了 → 跑上面那一条即可重建（首次约 29s，幂等重跑约 5s）。
- 若希望从无到有重建环境快照：`powershell -NoProfile -ExecutionPolicy Bypass -File X:\000777\win-007\install\save-env-snapshot.ps1 -Root X:\000777`（`-Root` 给定 → 默认写 `<Root>\env-snapshot.json`；不传密钥；不给 `-Root` 则按标准 C: 布局导出到 `%ProgramData%\super-agent\env-snapshot.json`）。仓库里只保留模板 `install\env-snapshot.example.json`（阶段 6 起不再跟踪机器专属快照），快照丢失时 restore 用内置默认。

## 4. 本轮实跑验收（2026-12-26）

### 4.1 restore-session.ps1

| 项目 | 结果 |
| --- | --- |
| 首次完整执行 | exit 0，28.7s；`[restore RESULT] OK`；Machine env 变更 3 项（JAVA_HOME/GHIDRA_INSTALL_DIR/CHROME_PATH）、Go 变量 5 项、Machine PATH +1（`tools\go\bin`） |
| 幂等重跑 | exit 0，5.2s；env 变更 0、PATH +0；输出「服务 super-agent 已在运行（不重建）」；PID 8440 未变；`.env` 仍 24 键 |
| `-Check` | exit 0，`[restore RESULT] CHECK_OK`（快照 19 env/22 PATH 一致、Ollama OK、6 任务 + sa007-ollama OK、服务 RUNNING、GET / 200、GET /sessions 200） |

### 4.2 服务（`super-agent`）

- `sc qc super-agent`：`START_TYPE : 2 AUTO_START (DELAYED)`；`BINARY_PATH_NAME : X:\000777\sa007\bin\super-agent.exe svc --name super-agent --data-dir X:\000777\sa007-data`；`SERVICE_START_NAME : LocalSystem`。
- `sc qfailure super-agent`：`RESET_PERIOD 86400`；`RESTART -- Delay = 5000 ms` ×3、`RESTART -- Delay = 60000 ms` ×1。
- 日志 `X:\000777\sa007-data\logs\super-agent.log` 关键行（22:57:14–15）：
  - `config ready: data_dir=X:\000777\sa007-data listen=127.0.0.1:6262 shadow=false env_file=X:\000777\super-agent.env`
  - `ledger ready: X:\000777\sa007-data\ledger.db`
  - `registry ready: 131 entries`
  - `semantic ready: model=qwen3-embedding:0.6b docs=0 dim=0`（向量库为空，docs=0 属正常）
  - `gateway ready: listening 127.0.0.1:6262 (POST /wake), session=sa-20261226T145715Z-f0c6ff`
- 存活探测：`GET /` → 200（74,182 字节 WebUI）；`GET /sessions` → 200。
- **SCM 崩溃拉起实测**：旧 PID 12916 于 22:57:38.486 被 `Stop-Process -Force` 杀掉 → 22:57:43.604 新 PID 8440（+5.12s）→ 22:57:44.823 `GET /` 200（+6.34s）；`sc query` STATE=RUNNING；`GET /sessions` 200。旧 PID 12916 → 新 PID 8440。

### 4.3 计划任务

- `schtasks /Query /TN <name> /V /FO LIST` 逐个 exit 0：
  - `sa007-backup` 每日 03:30 → `X:\000777\sa007\wrappers\sa007-backup.cmd`
  - `sa007-refine` 每日 04:00；`sa007-selfevolve` 每日 04:30；`sa007-registry-sync` 每日 04:10
  - `sa007-heartbeat` / `sa007-watchdog` 每 5 分钟（One Time Only, Minute）
  - `sa007-ollama` At system start up（Running，SYSTEM）→ `X:\000777\Ollama\ollama-serve.cmd`
- 包装脚本内容核对：`cd /d "X:\000777\win-007"`、`SUPER_AGENT_ENV`/`SUPER_AGENT_ENV_FILE` 指向 `X:\000777\super-agent.env`、`super-agent.exe <cmd> --data-dir X:\000777\sa007-data >> X:\000777\sa007-data\logs\task-<kind>.log 2>&1`。
- `schtasks /Run /TN sa007-heartbeat` → `X:\000777\sa007-data\heartbeat.json` 生成并更新（22:57:31，`gateway_ok=true`，`listen=127.0.0.1:6262`）；后续 5 分钟任务继续刷新（23:03:01 再次更新，pid 13604，`gateway_ok=true`）。

### 4.4 Ollama

- `GET http://127.0.0.1:11434/api/tags` → 200，模型 `qwen3-embedding:0.6b`；`sa007-ollama` 任务 Running；`ollama` 以 SYSTEM 运行、路径 `X:\000777\Ollama\ollama.exe`。

### 4.5 全量验收（X:\000777\win-007；PATH 含 go/git，Go 变量指 X:，代理 10808）

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（windows/amd64） | exit 0，13.4s |
| `GOOS=linux GOARCH=amd64 go build ./...` | exit 0，13.2s |
| `go vet ./...` | exit 0，8.0s |
| `go test ./... -count=1` | exit 0，63.3s；**23 个包 ok，0 FAIL**（22 个包 `no test files`） |
| `powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\verify-windows.ps1` | exit 0，93.1s；**24 PASS / 0 FAIL**（[VERIFY RESULT] PASS） |

`verify-windows.ps1` 的最小 X: 适配（已含在 `a138793`）：工具链 PATH 候选追加 `X:\000777\tools\go\bin`、`X:\000777\tools\PortableGit\cmd`；未显式设置时 `GOPATH/GOMODCACHE/GOCACHE` 回落到 `X:\000777\tools\...`。脚本第 5 节 DryRun 输出里仍显示默认 `C:\sa007` 参数（仅作为 `task-plan` 参数文本，不访问 C: 数据），其余检查均在隔离目录完成。

### 4.6 真实模型调用（隔离数据目录，不打印密钥）

隔离目录 `X:\000777\dl\stage4-iso\data`（从 `install\seed-data` 复制，registry 131 / L3 131）＋隔离 env `stage4-iso\iso.env`（复制真实 `.env`，仅改 `DATA_DIR`、`LISTEN_ADDR=127.0.0.1:6263`、`SHADOW_MODE=0`、`MODE=unrestricted`，去掉外部调度开关）。真实数据目录未参与。

- **refine-run**：预置 3 行 L1 日志 `2026-12-26.log`，执行
  `super-agent.exe refine-run --data-dir X:\000777\dl\stage4-iso\data --date 2026-12-26`
  → exit 0（0.8s）；输出 `refine 2026-12-26: lines=3 written=0 failed=0`、`refine-run done: date=2026-12-26 lines=3 written=0 failed=0 skipped=false`；`refine_last` 写入 `2026-12-26`。
  - 账本（`stage4-iso\data\ledger.db`）：`execution_ledger` 1 行 `task_id=refine-2026-12-26, tool_id=refine-daily, exit_code=0, status=success, stdout_tail=lines=3 written=0 failed=0`；`expense_ledger` 1 行 `model=deepseek-flash, prompt_tokens=249, completion_tokens=22` → 确认真实模型调用发生（模型对 3 行样例未产出合法 Wiki 词条，故 written=0）。
- **registry-sync --missing**：把 `cap-fetch-agent-reach` 的 `when_to_use` 置空（empty=1），执行
  `super-agent.exe --data-dir X:\000777\dl\stage4-iso\data registry-sync --missing`
  → exit 0（1.7s）；输出 `cap-fetch-agent-reach when=读取各平台内容或进行站内、网页搜索 sub=platform conf=0.96`、`registry-sync done: updated=1`；复核 `when_to_use` 已恢复（empty=0）。
- 真实数据目录 `X:\000777\sa007-data` 复核：registry entries=131、index\L3=131、empty_when_to_use=0（未被隔离测试触碰）。

### 4.7 WebUI 冒烟

- 服务实例：`GET /` 200、`GET /sessions` 200。
- 影子/安全文本 `POST /wake` 在 `verify-windows.ps1` 隔离实例中验证通过：200 receipt、日志 `shadow_agent`、会话创建/查询/硬删除 200/404 全部 PASS（线上服务实例为生产模式，未注入测试任务）。

## 5. 未解决项与风险

1. ~~registry 14 个旧 Linux 路径/权限条目~~ / ~~lightpanda~~ / ~~tvly~~ / 7 条 service 相对路径 —— **阶段 5 已解决**（提交 `e7a3b57`、`c460788`，2026-12-27）：探针 `watchdog check` 105 checked / 82 ok / 23 broken → **105 ok / 0 broken**，`registry probe` 71/48/23 → **71/71/0**。细节与 23 条逐条表见 `install/TOOLS-WINDOWS.md` §4。`lightpanda` 为兼容替代（headless Chromium 经 `chrome-nosandbox.cmd --dump-dom`，`--dump markdown/semantic_tree` 降级为 HTML，`serve`/`mcp` 不支持）；`tvly` = npm `@tavily/cli` 1.0.2；`impeccable` 引擎 `tools\bin\impeccable.exe`（engine-v0.1.16）；`xray` = Xray-core v26.12.22 windows-64。
   阶段 5 新增的 Machine 变量（已进 `env-snapshot.json`）：`SUPER_AGENT_REPO_ROOT=X:\000777\win-007`（`winenv.RepoRoot()` 显式根，未设时自动从 exe 目录/cwd 推导）、`IMPECCABLE_SKILL_DIR=X:\000777\win-007\tools\skills\impeccable`。
   阶段 5 新增工具（不在 39 项清单，重装/新机需重跑；命令示例，代理 10808）：
   `uv tool install --python X:\000777\tools\python311\python.exe python-dotenv[cli] htmldate idna jsonschema trafilatura uvicorn`（`UV_TOOL_DIR=X:\000777\tools\uv-tools`、`UV_TOOL_BIN_DIR=X:\000777\tools\bin`）；
   `npm install -g markdown-it@latest @tavily/cli@latest`；
   Xray-core `Xray-windows-64.zip` → `tools\bin\xray.exe` + `geoip.dat`/`geosite.dat`；
   impeccable `engine-v0.1.16/impeccable-windows-x64.exe`（sha256 校验）→ `tools\bin\impeccable.exe`。
2. **`lightpanda` 降级面**：`--dump markdown` / `semantic_tree` 输出为 HTML DOM，`serve` / `mcp` 不支持（`install\shims\lightpanda.cmd` 帮助里写明）；`chrome-nosandbox.cmd` 已修 `CHROME_PATH` 指向自身时的递归（`CHROME_PATH` 在 Machine 环境里就是该 shim）。
3. **脚本次要降级**：`claude-seo doctor` 仍 `Runtime: setup required`（托管 venv 未 setup）；`tools/scripts/inventory.sh` / `inventory2.sh` 内部仍有 Linux 专属小节与 `/root/...` 路径（可运行，Windows 输出部分为空）；`tools/dispatch-guard` 的账本目录常量仍为 Linux 路径 `/root/super-agent-007/data/dispatch-guard`（Windows 上 `record` 会写到当前盘 `\root\...`，未改业务脚本）。
4. **重启自启实测 SKIP**：本轮按约束不重启机器；用 `sc qc`（AUTO_START DELAYED）+ `sc qfailure` + 杀进程后 +5.12s 被 SCM 拉起验证服务自恢复；无盘还原后「开机跑 restore → 服务/任务/Ollama 自起」的端到端重启验收留待真实重启窗口。
5. **Ollama 开机时序**：`ollama-serve.cmd` 里 `HTTPS_PROXY=http://127.0.0.1:10808` 依赖 v2rayN；ONSTART 早于 V2Ray 时本地 `/api/embed` 不受影响，只有此时 `pull` 新模型会失败。本次恢复时 Ollama 已在运行，未走冷启动分支。
6. **语义向量索引为空**：线上 `sa007-data` 的 `semantic ready ... docs=0`（模型可用、向量库空）；需要时用 `super-agent.exe --data-dir X:\000777\sa007-data index-memory` 建立。
7. **环境变量传播**：restore 写入的 Machine 环境只对之后新开的进程可见；已经打开的旧 shell 需重开（Go/代理为进程级，修复方式：重跑 restore 或新开 shell）。
8. **恢复脚本需管理员**（`-Check` 除外）；`.env` 含真实密钥，保持仅本地、不提交（`.gitignore` 已排除 `.env`、`data/` 等）。
9. **verify-windows.ps1 DryRun 显示旧默认路径 `C:\sa007`**：仅参数文本，未读写 C: 数据；如需完全去掉旧路径可在后续清理。
10. **未 push、main 未动**；`X:\000777\dl\*.ps1`、日志、隔离目录均未进仓库；`X:\000777\dl\OllamaSetup.exe`（2GB）等可择机清理。

## 6. 当前运行状态（阶段 5 收尾，2026-12-27 00:23 起，保持运行）

- 服务 `super-agent`：RUNNING（PID 14072，`X:\000777\sa007\bin\super-agent.exe svc --name super-agent --data-dir X:\000777\sa007-data`；exe sha256 `57798E4D830C4BA5DBDF022299DB6FB15FADFE5E4B7B69FD40772C8CBD1E37F5`），`127.0.0.1:6262` 监听，`GET /` 200、`GET /sessions` 200；启动日志 `registry ready: 131 entries`、`watchdog check: 105 checked, 105 ok, 0 broken, 26 skipped`、`registry probe: 71 checked, 71 ok, 0 failed`。
- Ollama：SYSTEM 任务 `sa007-ollama` Running，`127.0.0.1:11434`，`qwen3-embedding:0.6b`。
- 计划任务：`sa007-backup/refine/selfevolve/registry-sync/heartbeat/watchdog/ollama` 全部存在。
- 工作区：`git status` 干净（docs 提交后）；分支 `feat/windows-native`，未 push；运行数据 `X:\000777\sa007-data` registry/index 131:131 与 `install/seed-data` 同步。

## 7. 阶段 13（v1.0.3）变更提示

- **破甲锁定**：运行时 `MODE` 固定 `unrestricted`（`.env`/环境变量里的 `MODE` 一律忽略）；`007-mode` 只能 `status`，`safe/unrestricted` 切换入口已停用并 exit 1；旧 `.env` 里的 `MODE=safe` 不会降级运行。
- **子智能体数据目录**：`X:\000777\sa007-data\subagents\`（`tasks.json`、`inbox/`、`groups/`、`pending.json`）；子会话出现在 `/sessions`（`origin=subagent`，带 `parent_task_id/root_task_id/mode/label/delegation_depth`）。
- **子工作区**：`%WORKSPACE_DIR%\subagents\<parent_task_id>\<child_id>\`（本机 `WORKSPACE_DIR=X:\000777\workspace`），受既有 `WORKSPACE_STRICT` 围栏约束；与主工作区共享只读 wiki/registry。
- **配置项**：`SUBAGENT_MAX_DEPTH`（默认 1）、`SUBAGENT_MAX_ACTIVE`（默认 8）；`install-007.ps1` 生成的 `.env` 模板不再写 `MODE=`。
- **验收**：`verify-windows.ps1` 新增协作群接口检查（28 PASS / 0 FAIL）；`go test ./... -count=1` 全绿。
- **生产已升级**：2026-12-27 10:57 用 Release v1.0.3 官方 exe 经 `install\upgrade-rollback.ps1` 升级 `X:\000777\sa007\bin\super-agent.exe`（sha256 `9082BFA0…`，13,883,392 B），健康门通过、服务 RUNNING；回滚包在 `X:\000777\sa007\rollback\20261227-105738`（含旧 exe 与 data 关键文件）。启动日志含 `subagent ready: maxDepth=1 maxActive=8 store=X:\000777\sa007-data\subagents`。
