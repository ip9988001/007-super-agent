# L2 修复报告：askpass 12 项转绿 / PowerShell 安装 / 39 工具 Windows 适配 / Ollama 接入 / 一键验收

分支：`feat/windows-native`（未 push）；L1 收尾基线：`d86a651`。
L2 共 5 个提交（4 个代码/脚本 + 1 个文档）：

```
9998336 fix(backup): platform-split askpass (.cmd on Windows) and close ledger in tests
0bd4eeb feat(windows): script entry dispatch, Linux path mapping, registrysync dirs, forge cmd/ps1 wrappers
d97b53f feat(windows): PowerShell installer, 39-tool Windows manifest, 131:131 seed snapshot, shims
bfd5fa9 feat(windows): Ollama embedding setup script, verify-windows acceptance, env/timing test guards
`docs 提交（HEAD）`  docs: L2 status and report (STATUS.md, L2-REPORT.md)
```

> 说明：仓库根已有 tracked `report.md`，Windows 文件系统大小写不敏感，本报告命名为 `L2-REPORT.md`。

---

## 1. 结论一览

| L2 验收项 | 结果 |
| --- | --- |
| ① 12 个 askpass 测试转绿 | ✅ `go test ./internal/backup -count=1` 全 PASS（原 12 项 + 新增真实 git askpass 用例）；根因有 **两个**：`.sh` 脚本在 Windows 不可 exec，以及测试 `testLedger` 未关闭 `ledger.db` 导致 12 项全部在 `TempDir RemoveAll` 清理阶段失败 |
| ② PowerShell 一键安装脚本 | ✅ `install/install-007.ps1` + 根目录转发 `install-windows.ps1`；PS 5.1 `-DryRun` 实跑通过（core 10 项 / all 39 项）；本机真实安装并自检通过 python3、node、uv、rg、jq、bandit、edge-tts 等 |
| ③ 39 工具 Windows 适配清单 | ✅ 机器可读 `install/windows-tools.json`（39 项，fetch:10 code:11 seo:3 design:2 runtime:13）＋ 人读 `install/TOOLS-WINDOWS.md`；安装脚本直接按清单执行 |
| ④ cap-ops-bash / 工具调用链适配 | ✅ `internal/winenv` 平台隔离：`.sh`→Git Bash、`.py`→python/python3 shim、`.js/.cjs`→node、`.ps1`→powershell；Linux 绝对路径→Windows 命令名 LookPath；registrysync 补 Windows 扫描目录；forge wrapper 生成 `.cmd`/`.ps1`；`registry.Load` 1:1 校验未放宽 |
| ⑤ Ollama `qwen3-embedding:0.6b` 接入 | ✅ `install/install-ollama.ps1`（安装/pull/计划任务/`/api/embed` 验证）+ `-DryRun` 通过；`internal/memory/semantic_http_test.go` 用 `httptest` 构造 `/api/embed` mock（1024 维 + 404）走真实 HTTP 代码路径；**本机未实装 Ollama**（安装包约 1GB，见第 6 节） |
| ⑥ 验收与报告 | ✅ `verify-windows.ps1` 实跑 **16 项 PASS / 0 FAIL**；`go test ./... -count=1` **0 FAIL**；`go build`（windows/linux）/ `go vet` 全 exit 0 |

---

## 2. 验收项 ①：askpass Windows 修复（12 项转绿）

### 2.1 失败根因（实跑 `go test ./internal/backup` 输出）

1. `TestAskpassScriptHasNoToken`：
   `askpass 脚本必须可执行（git 要 exec 它），当前权限 0666` —— Windows 无 Unix 执行位，`chmod 0700` 后 `Mode().Perm()` 仍是 0666。
2. 其余 11 项全部失败在同一处：
   `testing.go:1464: TempDir RemoveAll cleanup: unlinkat ...\ledger.db: The process cannot access the file because it is being used by another process.`
   —— `testLedger()` 打开的 SQLite 账本从未关闭，Linux 允许 unlink 已打开文件，Windows 不允许，`t.TempDir()` 清理失败即判 FAIL。业务逻辑本身（push/pull、记账、remote 校验）在 Windows 上实际是跑通的。

### 2.2 修复

- 平台隔离（生产代码只改 `writeAskpass` 调用点）：
  - `internal/backup/askpass_unix.go`（`!windows`）：`sa007-askpass-*.sh`，内容 `#!/bin/sh\nprintf '%s\n' "$SUPER_AGENT_GIT_TOKEN"`，权限 0700（与原来逐字节一致）。
  - `internal/backup/askpass_windows.go`（`windows`）：`sa007-askpass-*.cmd`，内容 `@echo off\r\necho %SUPER_AGENT_GIT_TOKEN%`（忽略 GIT_ASKPASS 传入的提示串参数，语义与 Unix 版一致；脚本里不含 Token 值），权限 0600（Windows 仅语义占位）。
  - `backup.go`：`writeAskpass()` 改用 `askpassTempPattern()/askpassScriptBody()/askpassFileMode()`，其它业务逻辑一行未动。
- 测试平台断言（不删断言）：
  - `askpass_platform_unix_test.go`：保留原“执行位 0111”断言。
  - `askpass_platform_windows_test.go`：断言 `.cmd` 后缀，并**真实调用** `cmd /c <askpass> "<提示串>"` 断言输出恰好是环境变量里的 Token。
  - `backup_test.go`：`testLedger()` 增加 `t.Cleanup(ledger.Close)`；`TestAskpassScriptHasNoToken` 调平台检查；**新增 `TestAskpassWorksWithRealGit`**：用真实 `git -c credential.helper= credential fill` 验证 Git 通过 GIT_ASKPASS 协议从 `.sh/.cmd` 取到 `username/password=REAL-TOKEN-XYZ`（本机 Git 2.56.1 实测通过）。

### 2.3 验证

```
go test ./internal/backup -count=1 -run 'TestAskpass' -v
--- PASS: TestAskpassScriptHasNoToken (0.02s)
--- PASS: TestAskpassWorksWithRealGit (0.09s)

go test ./internal/backup -count=1
ok  	007-super-agent/internal/backup	25.188s
```

---

## 3. 验收项 ④：工具调用链 Windows 适配（registry / llm / executor / registrysync / forge）

### 3.1 新增 `internal/winenv`（平台隔离，Unix 全部为恒等/空实现 → Linux 行为零变化）

- `AdaptArgv(argv)`（Windows）：
  - `.sh` → `[<Git Bash bash.exe>, script, args...]`（由 PATH 上 `git.exe` 推导 PortableGit/Git for Windows 布局，也认 `%ProgramFiles%\Git\bin\bash.exe`、`C:\tools\PortableGit\bin\bash.exe`、`SUPER_AGENT_BASH`，排除 System32 的 WSL stub）；
  - `.py` → `python3/python/py`（跳过 `\WindowsApps\` 下的 Microsoft Store 占位）；
  - `.js/.cjs/.mjs` → `node`；`.ps1` → `powershell.exe -NoProfile -ExecutionPolicy Bypass -File`；
  - Linux 绝对路径（`/usr/local/bin/x`、`/root/.local/bin/x`、`/opt/007-venv/bin/x`）→ basename 映射 Windows 命令名并 `LookPath`；`ghidra-headless.sh`→`ghidra`、`lean-ctx-wrapper.sh`→`lean-ctx`、`tools/dispatch-guard`→`dispatch-guard`。
  - 幂等：已改写 argv（argv[0] 为解释器）再次调用原样返回。
- `internal/llm/llm.go BuildArgv`：`argv := winenv.AdaptArgv(strings.Fields(ep))`；重复首参去除仍按 entry_point 原始首词比较（避免 Windows 上 argv[0] 变成解释器后失配）。
- `internal/executor/executor.go`：`runCmd` 里对 `req.Argv` 再做一次 `winenv.AdaptArgv`（覆盖 forge / 直接 RunRequest 不经过 BuildArgv 的路径；幂等）。
- `internal/registry`：
  - `execbit_windows.go`：可执行扩展名扩为 `.exe/.com/.bat/.cmd/.ps1/.sh/.py/.js/.cjs/.mjs`（解释器是否可用另查）。
  - `probe_path_unix.go`：与 L1 之前行为逐字节一致（存在 + 执行位）。
  - `probe_path_windows.go`：路径存在 → 按扩展名 + `probeInterpreter`（`.sh` 需 Git Bash、`.py` 需 python、`.js/.cjs` 需 node、`.ps1` 需 PowerShell）；Linux 绝对路径 → `winenv.UnixPathAlias` 后 `LookPath`，映射不到或命令缺失时**明确失败**（不把 Linux 路径条目当正常）。
  - `registry.go ProbeEntry`：service 分支追加 `probeInterpreter`（Unix no-op）；cli 路径分支改调 `probePathEntry`。`registry.Load` / `checkL3Correspondence` 未改。
- `internal/registrysync`：`scan_platform_unix.go` 保留原 `/usr/local/bin`、`/root/.local/bin`、`/opt/*/bin`、pipx 等扫描；`scan_platform_windows.go` 新增 `%LOCALAPPDATA%\Programs`、WinGet Links、scoop shims、npm 全局、`.local\bin`、Go bin、chocolatey、`C:\tools`（含一层子目录及 `bin`/`cmd`）；Windows 按扩展名判可执行、去 `.exe/.cmd/.bat/.com` 后去重；不扫 WindowsApps 占位。
- `internal/forge`：`adopt_wrapper_unix.go` 原样写 `wrapper.sh`（0700）；`adopt_wrapper_windows.go` 按内容写 `wrapper.cmd`（调用 Git Bash 跑 `wrapper.sh`）或 `wrapper.ps1`（带 UTF-8 BOM，PS 5.1 中文安全）。
- 附带修复：`internal/llm` prompt 留痕文件名时间戳改为原子严格递增（`nextPromptStamp`），修掉 Windows 时钟粒度导致的 `TestDumpPromptHashStable` 偶发撞名。

### 3.2 回归测试（新增，Windows build tag）

- `internal/winenv/winenv_windows_test.go`：Linux 路径映射、`.sh` 分流与幂等、`/usr/local/bin/git` → `git.exe`。
- `internal/registry/probe_winpath_windows_test.go`：`/usr/local/bin/git` 通过；映射命令不存在 / 无映射 Linux 路径明确失败；`.sh/.js/.py` 探针按解释器可用性通过或失败。
- `internal/executor/executor_windows_dispatch_test.go`：executor 直接跑 `.sh`（经 Git Bash）、`.cmd`、Linux 路径 `/usr/local/bin/git --version` 均成功。

### 3.3 实测：registry 探针在 Windows 上的通过数

- 安装工具前（data/ 131 条，89 条可执行类）：`probe ok=11 fail=78`
- 本机装完 core 工具后：`probe ok=24 fail=65`
- 失败项均为“命令不在本机 PATH / 私有 staging 不存在”，**Linux 路径条目给出了明确的 Windows 命令映射失败原因**，不再出现“Linux 路径存在即 verified”的假通过。

---

## 4. 验收项 ②③：PowerShell 安装脚本与 39 工具清单

### 4.1 新增文件

- `install/install-007.ps1`（主安装脚本）、`install-windows.ps1`（根目录转发，参数透传）
- `install/windows-tools.json`（39 工具机器可读清单）、`install/TOOLS-WINDOWS.md`（人读表 + 参数 + shim + Ollama 说明）
- `install/seed-data/`：registry.json + index/L1.md + 10 份 L2 + 131 份 L3 的**构建时一致快照**（143 文件，约 256KB）。
  - 与 `step1/` 的 86 条区分：本快照来自 `data/` 当前 131 条状态，`total=131 entries=131 L3=131`。
  - 已用 `registry.Load("install/seed-data")` 实测 `LOAD OK: entries=131`，1:1 校验原样通过。
  - 安装脚本复制前自检 131:131，不一致直接 exit 2；已有数据不覆盖、只核对并告警。

### 4.2 脚本参数（PS 5.1 / PS 7 兼容，UTF-8 BOM，UTF-8 控制台输出）

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-InstallDir` | `C:\sa007` | 组件目录（`bin\super-agent.exe`、`install-report.json`） |
| `-DataDir` | `%ProgramData%\super-agent\data` | 数据目录 |
| `-Tools` | `core` | `all` / `core` / 逗号或空格分隔工具名 |
| `-DryRun` | 关 | 只检查与打印计划，不写文件/不下载/不改 PATH |
| `-SkipTools` | 关 | 跳过工具安装 |
| `-NoService` | 关 | 服务化留 L3（L2 不注册常驻服务） |
| `-ToolsDir` | `C:\tools` | 工具根目录 |
| `-SkipOllama` | 关 | 跳过 Ollama 接入 |
| `-EnvFile` | `%ProgramData%\super-agent\.env` | `.env` 模板（已存在不覆盖，icacls 收紧） |

脚本流程：清单校验 → 种子 131:131 校验 → 建目录 → `go build`（super-agent.exe）→ 复制种子（不覆盖）→ 写 `.env` 模板 + `SUPER_AGENT_ENV` → 按清单装工具（依赖分阶段：git/curl/python3/node/uv 先装，带 needs 的如 ghidra 最后；单工具失败继续）→ 生成 shim → 写 PATH（管理员 Machine，非管理员降级 User 并提示；前置追加避免被 WindowsApps 占位抢先）→ Ollama（子进程调用 install-ollama.ps1）→ 逐项 `--version` 自检 → 汇总 + `InstallDir\install-report.json`。

### 4.3 本机实跑记录

1. `-DryRun`（core）：`本次选中工具：10 项`、`种子一致（131:131）`、`[RESULT] DONE（14 项记录，0 项需关注）`，exit 0。
2. `-DryRun -Tools all`：`本次选中工具：39 项`；结果 dryrun 27 / present 14（其中工具 present 13：curl、git、python3、node、uv、codegraph、rg、jq、npm + 4 个种子文件；unavailable 1：lightpanda），exit 0。
3. 真实安装（core 分批执行，`C:\tools` 与 `C:\sa007`、`%ProgramData%\super-agent\data`）：
   - `super-agent.exe` 构建成功（19,561,984 bytes）→ `C:\sa007\bin\super-agent.exe`
   - 种子复制 143 文件，registry=L3=131。
   - `.env` 模板生成于 `C:\ProgramData\super-agent\.env`（第二次起 present 不覆盖）。
   - python3 3.11.2：官方 `python-3.11.2-amd64.exe` 静默装到 `C:\tools\python311`，生成 `python3.exe` 硬链接 + `C:\sa007\bin\python3.cmd` shim，自检 `Python 3.11.2`。
   - node v22.23.4：官方 zip 解压 `C:\tools\node\node-v22.23.4-win-x64`，自检 `v22.23.4`；npm 自带 `10.9.9` 自检通过。
   - rg 13.0.0：官方 msvc zip 下载→解压→PATH→自检 `ripgrep 13.0.0`。
   - jq 1.6：官方 `jq-win64.exe` → `C:\tools\bin\jq.exe`，自检 `jq-1.6`。
   - uv 0.13.5：GitHub 直链下载极慢（实测约 42–48KB/s，前期 curl 单次卡住 3 分钟），改为 **PyPI `python -m pip install uv==0.13.5` 优先**，装到 `C:\tools\python311\Scripts\uv.exe`，自检 `uv 0.13.5`。
   - bandit 1.9.4、edge-tts 7.3.1：`uv tool install` → shim 落 `C:\tools\bin`（`UV_TOOL_BIN_DIR`），自检通过。
   - git 2.56.1（既有 PortableGit）、curl 8.9.1（Windows 内置）、codegraph 1.6.7（既有）自检 present。
   - `chrome-nosandbox.cmd` shim 生成于 `C:\sa007\bin`（本机未装 Playwright chromium，未跑 `--version`）。
   - PATH：`PATH(Machine) 前置追加 6 个目录`；新开进程按注册表 PATH 解析实测：`rg→rg.exe、jq→C:\tools\bin\jq.exe、node→node.exe、npm→npm.cmd、uv→uv.exe、python3→C:\sa007\bin\python3.cmd、git→git.exe、curl.exe→System32\curl.exe`。
   - **未完成的实装**：`gitleaks`、`yt-dlp` —— GitHub release 大文件下载链路约 40KB/s，90 秒仅拉到 3.8MB（gitleaks zip 不完整，未解压）；未再耗时重试。二者仅完成 DryRun。
4. 测试过程中修掉的脚本问题（避免在新机器复现）：新增目录未即时进当前进程 PATH 导致装完立刻自检失败；`Get-Command npm` 优先返回 `npm.ps1` 导致 Process 直接启动 `.ps1` 挂起（已统一优先选 `.exe/.cmd/.bat/.com` 并排除 `.ps1`）；`-DryRun` 下 Ollama 子脚本状态误记为 ok；下载加 `--speed-limit/--retry-all-errors`；zip/exe/single 增加断点幂等（已有解压目录或安装结果则跳过下载）。

### 4.4 39 工具实测状态分类

**A. 本机自检通过（11 项）**

| 工具 | 版本实测 | 来源 |
| --- | --- | --- |
| curl | 8.9.1 (Windows) | 系统内置 |
| git | 2.56.1.windows.2 | 既有 PortableGit |
| python3 | 3.11.2 | 安装脚本 exe 实装 + shim |
| node | v22.23.4 | 安装脚本 zip 实装 |
| npm | 10.9.9 | 随 node zip |
| uv | 0.13.5 | 安装脚本 pip 兜底实装 |
| rg | 13.0.0 | 安装脚本 zip 实装 |
| jq | 1.6 | 安装脚本 single exe 实装 |
| bandit | 1.9.4 | 安装脚本 uv tool 实装 |
| edge-tts | 7.3.1 | 安装脚本 uv tool 实装 |
| codegraph | 1.6.7（Linux 口径 1.6.2，版本随既有环境） | 既有全局包 |

**B. 种子文件在位（4 项，未执行）**：claude-seo、geo-seo-aeo、content-scorers、impeccable（仓库 `tools/` 种子存在，安装脚本记 present；Windows 上分别需 Git Bash / python3 调用）。

**C. 仅脚本 + DryRun（22 项，本机未实装）**：yt-dlp、gitleaks（尝试下载未完成）、gh、ast-grep、trivy、semgrep、pip-audit、rea、playwright、camoufox、scrapling、httpx、agent-reach、hyperframes、yarn、java、pandoc、ffmpeg、tesseract、magick、mpv、ghidra。

**D. 不可用（1 项）**：lightpanda（官方 nightly 无 Windows 二进制；探针失败、规划器自动排除）。

**E. shim 已生成（1 项）**：chrome-nosandbox（`C:\sa007\bin\chrome-nosandbox.cmd`；未装 chromium，未实测 `--version`）。

---

## 5. 验收项 ⑤：Ollama qwen3-embedding:0.6b

- `internal/memory/semantic.go` 检查结论：默认 `http://127.0.0.1:11434`、模型 `qwen3-embedding:0.6b`、`POST /api/embed` 批量输入、超时 120s、非 200 返回错误、Recall 降级到词法。**代码无需改动**。
- 新增 `install/install-ollama.ps1`：
  - 检测 ollama（PATH / `%LOCALAPPDATA%\Programs\Ollama\ollama.exe` / `%ProgramFiles%\Ollama\ollama.exe`）与 `/api/tags`；
  - 安装：winget `Ollama.Ollama` 优先 → 回退官方 `https://ollama.com/download/OllamaSetup.exe`（`/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /SP-`）；
  - 设置机器级 `OLLAMA_MODELS=%ProgramData%\super-agent\ollama-models`；`ollama serve` 后台启动并轮询就绪；`ollama pull qwen3-embedding:0.6b`；
  - 无登录自启：管理员下写 `%ProgramData%\super-agent\bin\ollama-serve.cmd` 并 `schtasks /Create /TN sa007-ollama /SC ONSTART /RU SYSTEM /RL HIGHEST`；非管理员降级为 Ollama 默认的当前用户登录自启并提示；
  - 验证：`POST /api/embed` 检查 `embeddings[0]` 非空并打印维度；`-DryRun` 只打印计划。
- 本机实测：
  - `install-ollama.ps1 -DryRun` exit 0（输出计划，含 `ollama.exe=(未安装)`、`/api/tags 可达=False`）。
  - **未实装 Ollama**：安装包约 1GB，本机无 ollama，网络实测 GitHub 大文件 ~40KB/s、无法在合理时间内完成下载；`ollama pull` 与 `schtasks` 未实机验证。
  - 代码路径验证：`internal/memory/semantic_http_test.go`（2 个用例，PASS）：
    - `TestOllamaEmbedHTTPMock`：`httptest` mock `POST /api/embed`，校验请求 `{model:"qwen3-embedding:0.6b", input:[...]}`、返回 1024 维向量、`OpenSemantic→Rebuild→Search` 走真实 HTTP 代码路径且 `Score=100`、Search 查询带 `QueryInstruction` 前缀；
    - `TestOllamaEmbedHTTPError`：mock 返回 404（模型未 pull）时错误带 `HTTP 404` 并向上传播（Recall 降级分支依赖）。

---

## 6. 验收项 ⑥：verify-windows.ps1（一键验收）

`verify-windows.ps1`（根目录，PS 5.1，BOM）依次执行：

1. 编译：`go build ./...`（windows/amd64）、`go build -o bin\super-agent.exe ./cmd/super-agent`、`go vet ./...`、`go build ./...`（linux/amd64）。
2. 关键单测：`go test -count=1 ./internal/backup ./internal/registry ./internal/executor ./internal/winenv ./internal/memory ./internal/forge ./internal/llm ./internal/registrysync`（`-FullTests` 可跑 `./...`）。
3. 安装脚本 DryRun：`install\install-007.ps1 -DryRun`，校验 39 项 / 131:131 / `[RESULT] DONE`。
4. 隔离实例冒烟（**不改仓库源码**）：
   - `%TEMP%\sa007-verify-*` 下复制 `go.mod/go.sum/cmd/internal` 为隔离副本；
   - 仅在**隔离副本**里把 `prompt.MustLoad()` 的 fatal 降级为日志（本机无 `PROMPT_KEY`，内置提示词无法解密；仓库源码与加密资产零改动，脚本输出 `[note]` 明确标注）；
   - 编译隔离 exe，配隔离数据目录（`install/seed-data` 131:131）与隔离 `.env`：`MODE=safe`、`SHADOW_MODE=1`、`ALLOW_SHADOW=1`、假 `DEEPSEEK_API_KEY`（影子模式只写 `shadow_agent` 回执，不调模型、不执行工具、不连线上服务器）；
   - 预置 `session-state.json`（key=`smoke-sess`）验证会话硬删除；
   - 请求：`GET /`、`GET /sessions`、`POST /wake`、轮询 L1 日志确认 `status=shadow_agent`、`GET /sessions/smoke-sess`、`DELETE /sessions/smoke-sess`、删除后再 `GET` 应 404。

**实跑输出（`powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\verify-windows.ps1`）**：

```
[PASS] go build ./... (windows/amd64)
[PASS] go build -o bin\super-agent.exe ./cmd/super-agent
[PASS] go vet ./...
[PASS] go build ./... (linux/amd64)
[PASS] go test 关键包 -count=1 — ok backup | registry | executor | winenv | memory | forge | llm
[PASS] install-007.ps1 -DryRun (PS 5.1) — 39 项 | 131:131 | [RESULT] DONE
[PASS] isolated build（隔离副本）
[PASS] instance ready (127.0.0.1:49347)
[PASS] GET / → 200 (WebUI) — status=200 bytes=74182
[PASS] GET /sessions → 200
[PASS] POST /wake → 200 (receipt)
[PASS] wake task processed (shadow, 无外呼)
[PASS] GET /sessions/smoke-sess → 200
[PASS] DELETE /sessions/smoke-sess → 200 ok:true — {"deleted":"smoke-sess","ok":true}
[PASS] GET /sessions/smoke-sess after DELETE → 404
[PASS] shadow branch taken（无真实执行）
总计 16 项，PASS 16，FAIL 0
[VERIFY RESULT] PASS   (exit 0)
```

---

## 7. 最终硬性验证（输出）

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
| `go test ./... -count=1` | **exit 0，20 个有测试包全部 ok，0 FAIL** |
| `go build ./...`（linux/amd64） | exit 0 |
| `verify-windows.ps1` | exit 0，16 PASS / 0 FAIL |
| `install-windows.ps1 -DryRun` / `-Tools all -DryRun` | exit 0 |
| `install-ollama.ps1 -DryRun` | exit 0 |

`go test ./... -count=1` 包级结果：

```
ok  007-super-agent/cmd/super-agent
ok  007-super-agent/internal/account
ok  007-super-agent/internal/agent
ok  007-super-agent/internal/backup
ok  007-super-agent/internal/config
ok  007-super-agent/internal/executor
ok  007-super-agent/internal/forge
ok  007-super-agent/internal/gateway
ok  007-super-agent/internal/ledger
ok  007-super-agent/internal/llm
ok  007-super-agent/internal/memory
ok  007-super-agent/internal/nativetools
ok  007-super-agent/internal/prompt
ok  007-super-agent/internal/registry
ok  007-super-agent/internal/retrieval
ok  007-super-agent/internal/sanitize
ok  007-super-agent/internal/selfevolve
ok  007-super-agent/internal/triage
ok  007-super-agent/internal/watchdog
ok  007-super-agent/internal/winenv
```

> 本机安装过程带来的两处测试环境适配（未改生产逻辑）：
> - `internal/config` `TestLoadNoFileAllDefaults`：安装脚本会在 `%ProgramData%\super-agent\.env` 生成模板，`Load()` 的默认候选会读到它；该用例在“系统存在默认 .env”时显式 `t.Skip`，干净环境原断言照常执行。
> - `internal/gateway` `TestMergeAndSerial`：`rec.list()` 早于网关 `finish()` 更新水位可见，Windows 调度下偶发 `acked=1`；改为 5 秒内轮询水位（断言不变）。

---

## 8. 改动 / 新增文件清单

### 提交 9998336（askpass + backup）
- 新增：`internal/backup/askpass_unix.go`、`askpass_windows.go`、`askpass_platform_unix_test.go`、`askpass_platform_windows_test.go`
- 修改：`internal/backup/backup.go`（仅 `writeAskpass` 调用平台 helper）、`internal/backup/backup_test.go`（关闭账本、平台断言、真实 git askpass 用例）

### 提交 0bd4eeb（注册表/分派/registrysync/forge）
- 新增：`internal/winenv/winenv.go`、`winenv_unix.go`、`winenv_windows.go`、`winenv_windows_test.go`
- 新增：`internal/registry/probe_path_unix.go`、`probe_path_windows.go`、`probe_winpath_windows_test.go`
- 新增：`internal/registrysync/scan_platform_unix.go`、`scan_platform_windows.go`
- 新增：`internal/forge/adopt_wrapper_unix.go`、`adopt_wrapper_windows.go`
- 新增：`internal/executor/executor_windows_dispatch_test.go`
- 修改：`internal/registry/execbit_windows.go`、`internal/registry/registry.go`、`internal/llm/llm.go`、`internal/executor/executor.go`、`internal/registrysync/sync.go`、`internal/forge/adopt.go`

### 提交 d97b53f（安装脚本 + 清单 + 种子）
- 新增：`install-windows.ps1`、`install/install-007.ps1`、`install/windows-tools.json`、`install/TOOLS-WINDOWS.md`
- 新增：`install/seed-data/`（143 文件：registry/registry.json + index/L1.md + 10 L2 + 131 L3）

### 提交 bfd5fa9（Ollama + verify + 测试守卫）
- 新增：`install/install-ollama.ps1`、`verify-windows.ps1`、`internal/memory/semantic_http_test.go`
- 修改：`internal/config/config_test.go`、`internal/gateway/gateway_test.go`

### 文档提交
- 修改：`STATUS.md`；新增：`L2-REPORT.md`

### 未改动
- `data/`、`.env`、`credentials/`、`memories/`、`secrets/`、`step1/`、`registry.Load` 1:1 校验、`internal/backup` 业务逻辑（除 writeAskpass 拆分）、既有功能（破甲 / WebUI / 会话硬删除 / 记忆 / 账本 / 自进化）均未删改；未 push。

---

## 9. 剩余未解决项与留给 L3 的事项

1. **Ollama 实装/真模型验证**：本机未装 Ollama，`install-ollama.ps1` 仅 DryRun + mock HTTP 单测；真机需验证 `OllamaSetup.exe /VERYSILENT`、`ollama pull qwen3-embedding:0.6b` 与 `schtasks sa007-ollama`（ONSTART/SYSTEM）在无登录场景可用。
2. **非 core 工具实装**：22 项仅清单 + DryRun（gh/ast-grep/trivy/ghidra/java/pandoc/ffmpeg/tesseract/magick/mpv/playwright 等）；其中 `tesseract`/`magick`/`mpv`/`ffmpeg` 依赖 winget（本机无 winget，winget id 需在有 winget 的机器上核实）；`gitleaks`/`yt-dlp` 因 GitHub 大文件带宽未在本机完成安装。
3. **lightpanda**：官方无 Windows 二进制，属“设计上不可用”；如需在 Windows 上提供，需 WSL2 或源码自建（Zig）。
4. **服务化（L3）**：`super-agent` 的 Windows Service / 计划任务、开机自启、与 Ollama 计划任务统一管理仍留 L3；`-NoService` 已占位。
5. **README 支持系统表**仍写“Windows 原生目前编不过”，建议 L3 文档一并更新。
6. **本机环境副作用（来自真实安装验证，非仓库改动）**：`C:\sa007`、`C:\tools\{python311,node,rg,bin}`、`C:\ProgramData\super-agent\{.env 模板,data}` 已存在；Machine PATH 与机器级环境变量 `SUPER_AGENT_ENV` 已更新；如要恢复需手工清理（不影响仓库）。
