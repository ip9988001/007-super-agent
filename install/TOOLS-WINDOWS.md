# 007 工具链 Windows 适配清单（39 个工具）

> 口径：与 `README.md` 的「007 自带什么」和 `install-toolchain.sh` 的 39 个工具一致
> （抓取与浏览器 10 + 代码与审计 11 + SEO 脚本 3 + 设计 2 + 基础运行环境 13 = 39）。
> 机器可读版本：`install/windows-tools.json`（`install-007.ps1` 直接按它执行）。
> 更新：2026-12-16（L2）。

## 0. 安装脚本与参数

```powershell
# 根目录转发脚本（等价于 install\install-007.ps1）
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -DryRun
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -Tools core
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-007.ps1 -Tools "rg,jq,node"
```

兼容 Windows PowerShell 5.1 与 PowerShell 7；不依赖 winget/scoop/choco（winget 有则优先）。

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-InstallDir` | `C:\sa007` | 组件目录（短路径避开 MAX_PATH）；二进制放 `bin\` |
| `-DataDir` | `%ProgramData%\super-agent\data` | 数据目录（registry/index/ledger.db/memory） |
| `-Tools` | `core` | `all` \| `core` \| 逗号/空格分隔的工具名（如 `rg,jq,node`） |
| `-DryRun` | 关 | 只检查与打印计划，不写文件、不下载、不改 PATH |
| `-SkipTools` | 关 | 跳过 39 工具安装（只装组件/数据种子/.env 模板/shim/PATH） |
| `-NoService` | 关 | 服务化留 L3；L2 不注册常驻服务（当前等价默认行为） |
| `-ToolsDir` | `C:\tools` | 工具根目录（`<ToolsDir>\<tool>` 与 `<ToolsDir>\bin`） |
| `-SkipOllama` | 关 | 跳过 `install\install-ollama.ps1` |
| `-EnvFile` | `%ProgramData%\super-agent\.env` | `.env` 模板路径（已存在不覆盖） |

安装脚本执行顺序：清单校验 → 种子一致性（registry:index/L3 = 131:131）→ 建目录 →
`go build`（`super-agent.exe` / `ctxread.exe`）→ 复制 `install\seed-data`（不覆盖已有）→
写 `.env` 模板（已存在跳过，ACL 收紧）→ 按清单安装工具（单工具失败不阻断）→
生成 shim → PATH 写入（管理员写 Machine；非管理员降级 User 并提示）→ Ollama（可选）→
逐项自检（`--version` 等）→ 打印汇总并写 `InstallDir\install-report.json`。

`core` 子集（10 项）：`yt-dlp, curl, gitleaks, rg, git, python3, node, npm, uv, jq`。

### 数据目录种子（131:131）

`install/seed-data/` 是构建时从 `data/registry/registry.json` + `data/index/{L1.md,L2,L3}`
取的一致快照（131 条 registry、131 份 L3）。**不是** `step1/` 的 86 条冻结快照；
`registry.Load` 的 1:1 校验（`checkL3Correspondence`）保持原样不放宽，安装脚本复制前
校验 `total == entries == index/L3 md 数`，不一致直接退出码 2。

### shim

| shim | 位置 | 作用 |
| --- | --- | --- |
| `python3.cmd` / `python3.exe` | `C:\tools\python311\python3.exe`（`python.exe` 硬链接）+ `C:\sa007\bin\python3.cmd` | 绕开 `%LOCALAPPDATA%\Microsoft\WindowsApps\python3.exe` 的 Microsoft Store 占位；`python3` 前置进 PATH 后优先命中真解释器 |
| `chrome-nosandbox.cmd` | `C:\sa007\bin\chrome-nosandbox.cmd`（模板在 `install\install-007.ps1` 的 `New-GenerateChromeNosandboxShim`） | 定位 playwright chromium（`CHROME_EXE`，其次 `CHROME_PATH`——已跳过指向自身的递归——再按 `PLAYWRIGHT_BROWSERS_PATH` / `%LOCALAPPDATA%\ms-playwright` 搜索），加 `--headless=new --no-sandbox --disable-dev-shm-usage --disable-gpu` |
| `lightpanda.cmd` | `C:\sa007\bin\lightpanda.cmd`（模板 `install\shims\lightpanda.cmd`，安装脚本 `method=replacement` 复制） | lightpanda 无 Windows 官方构建，用无头 Chromium 兼容替代：`version` 输出替代说明 + Chromium 版本；`fetch <url>` / `<url>` 经同目录 `chrome-nosandbox.cmd --dump-dom` 输出渲染后 HTML DOM；`--dump markdown/semantic_tree` 降级为 HTML，`serve`/`mcp` 不支持；不写死盘符 |
| `ghidra.cmd` | `C:\sa007\bin\ghidra.cmd` | 包装 `<ghidra>\ghidra_*_PUBLIC\support\analyzeHeadless.bat`（安装 ghidra 时生成） |
| `ast-grep.cmd` | `C:\tools\bin\ast-grep.cmd` | 若官方 zip 只带 `sg.exe`，补一个 `ast-grep.cmd → sg.exe` |

入口分派（Go 代码层，见 `internal/winenv` + `internal/registry/probe_path_windows.go`）：
`.sh` → Git Bash `bash.exe`；`.py` → `python3/python/py`（跳过 WindowsApps 占位）；
`.js/.cjs/.mjs` → `node`；`.ps1` → `powershell.exe -File`；**无扩展名脚本按 shebang 判**
（`#!/bin/sh`、`#!/usr/bin/env bash` → Git Bash；`#!/usr/bin/env python3` → python；
`#!/usr/bin/env node` → node——覆盖 `tools/lean-ctx`、`tools/dispatch-guard`、
`claude-seo`、`tools/scripts/chrome-nosandbox`、`impeccable` 等）；registry 里 Linux 绝对路径
（`/usr/local/bin/xxx`、`/root/.local/bin/xxx`、`/opt/007-venv/bin/xxx`）按 basename 映射成
Windows 命令名再 `LookPath`（`/root/super-agent-007/tools/scripts/ghidra-headless.sh` → `ghidra`，
`lean-ctx-wrapper.sh` → `lean-ctx`），映射不到 / 命令不在 PATH 时探针明确失败（不把 Linux 路径坏条目当正常）。

**仓库内相对 entry_point 解析**（阶段 5）：`tools/lean-ctx`、`tools/dispatch-guard`、
`tools/scripts/*.sh|*.js`、`tools/seo-toolkit/claude-seo/scripts/claude-seo` 等相对路径不再依赖
进程 cwd——`winenv.RepoRoot()` 按 ① 环境变量 `SUPER_AGENT_REPO_ROOT`（安装脚本写入 Machine 级）
② 从 exe 目录向上 ≤6 级（含直接子目录扫描，覆盖 `<InstallDir>\bin` 与同级仓库）
③ 从 cwd 向上逐级 的顺序解析仓库根（含 `tools/scripts` 与 `install` 的目录），不写死盘符。
探针（cli + service）与执行（`winenv.AdaptArgv`）共用同一 `ResolveRepoPath` / `ScriptKind` 口径；
`Load` 的 131:131 校验未放宽。

## 1. 39 个工具逐条适配表

分流口径：**原样用** = Windows 原生 .exe/.cmd 直接跑；**shim** = 安装脚本生成包装脚本或
解释器 shim；**脚本化** = 需要 Git Bash / python 解释器调用种子脚本；**不可用** = Windows 无官方构建。

| # | 名称 | 类别 | Linux 原版本 | Windows 获取方式（winget → 直链/包源） | 安装后可执行文件 | 验证命令 | 适配分流 |
|---|---|---|---|---|---|---|---|
| 1 | agent-reach | fetch | 1.6.0 | winget 无 → `uv tool install git+https://github.com/Panniantong/agent-reach.git@v1.6.0` | `C:\tools\bin\agent-reach.exe` | `agent-reach help` | 原样用（uv 装） |
| 2 | playwright | fetch | 1.64.1 | npm `playwright@1.64.1`（需 node）；浏览器 `npx playwright install chromium` | `node\node_modules\.bin\playwright.cmd`、`npx.cmd` | `playwright --version` | 原样用（.cmd） |
| 3 | lightpanda | fetch | 1.1.0-nightly | **无 Windows 官方构建** → 安装 `install\shims\lightpanda.cmd`（headless Chromium / `chrome-nosandbox.cmd` 替代） | `C:\sa007\bin\lightpanda.cmd` | `lightpanda version`（替代说明 + Chromium 版本） | replacement（兼容 shim，降级为 HTML DOM） |
| 4 | scrapling | fetch | 0.5 | `uv tool install "scrapling[all]==0.5"` | `C:\tools\bin\scrapling.exe` | `scrapling --version` | 原样用（uv 装） |
| 5 | httpx | fetch | 0.28.1 | `uv tool install "httpx[cli]==0.28.1"`（安装脚本写机器级 `PYTHONUTF8=1`，避免 GBK 管道下打印 emoji 崩溃） | `C:\tools\bin\httpx.exe` | `httpx --help` | 原样用（uv 装） |
| 6 | yt-dlp | fetch | 2026.10.21 | GitHub release `yt-dlp.exe` 单文件 | `C:\tools\bin\yt-dlp.exe` | `yt-dlp --version` | 原样用 |
| 7 | curl | fetch | 7.88.1 | Windows 10/Server 2019+ 自带 `System32\curl.exe`（winget `curl.curl` 兜底） | `C:\Windows\System32\curl.exe` | `curl --version` | 原样用（版本随系统） |
| 8 | gh | fetch | 2.103.2 | winget `GitHub.cli` → 直链 `gh_2.103.2_windows_amd64.zip` | `C:\tools\gh\...\bin\gh.exe` | `gh --version` | 原样用 |
| 9 | camoufox | fetch | 0.5.9 | `uv tool install camoufox==0.5.9`（Linux 为 Python API） | `C:\tools\bin\camoufox.exe` | `camoufox version` | 原样用（uv 装） |
| 10 | chrome-nosandbox | fetch | playwright chromium 封装 | 安装脚本生成 shim（定位 playwright chromium） | `C:\sa007\bin\chrome-nosandbox.cmd` | `chrome-nosandbox --version` | shim |
| 11 | rea | code | 6.8.0 | npm `rea-agents@6.8.0` | `...\node_modules\.bin\rea.cmd` | `rea --version` | 原样用（.cmd） |
| 12 | codegraph | code | 1.6.2 | npm `@colbymchenry/codegraph@1.6.2` | `...\bin\codegraph.cmd` | `codegraph --version` | 原样用（.cmd） |
| 13 | semgrep | code | 1.182.1 | `uv tool install semgrep==1.182.1` | `C:\tools\bin\semgrep.exe` | `semgrep --version` | 原样用（uv 装） |
| 14 | ast-grep | code | 0.51.0 | 直链 `app-x86_64-pc-windows-msvc.zip` | `ast-grep.exe` / `sg.exe`（必要时 `ast-grep.cmd` shim） | `ast-grep --version` | 原样用 / shim |
| 15 | trivy | code | 0.76.1 | 直链 `trivy_0.76.1_windows-64bit.zip` | `C:\tools\trivy\...\trivy.exe` | `trivy --version` | 原样用 |
| 16 | gitleaks | code | 8.30.1 | 直链 `gitleaks_8.30.1_windows_x64.zip` | `C:\tools\gitleaks\...\gitleaks.exe` | `gitleaks version` | 原样用 |
| 17 | bandit | code | 1.9.4 | `uv tool install bandit==1.9.4` | `C:\tools\bin\bandit.exe` | `bandit --version` | 原样用（uv 装） |
| 18 | pip-audit | code | 2.10.1 | `uv tool install pip-audit==2.10.1` | `C:\tools\bin\pip-audit.exe` | `pip-audit --version` | 原样用（uv 装） |
| 19 | ghidra | code | 12.2 | 直链 `ghidra_12.2_PUBLIC_20261016.zip`（约 570MB，需 JDK 25） | `C:\tools\ghidra\...\support\analyzeHeadless.bat` + `ghidra.cmd` | `ghidra --version` | shim（+JDK） |
| 20 | rg | code | 13.0.0 | winget `BurntSushi.ripgrep.MSVC` → 直链 `ripgrep-13.0.0-x86_64-pc-windows-msvc.zip` | `C:\tools\rg\...\rg.exe` | `rg --version` | 原样用 |
| 21 | git | code | 2.39.5 | winget `Git.Git` → 直链 PortableGit 2.56.1 `7z.exe`；本机已装 2.56.1 时跳过 | `C:\tools\PortableGit\cmd\git.exe`、`bin\bash.exe` | `git --version` | 原样用（Git Bash 供 .sh） |
| 22 | claude-seo | seo | 无独立版本号（种子） | 私密种子 `tools/seo-toolkit/claude-seo/scripts/claude-seo` | 种子文件 | —（文件存在性） | 脚本化（Git Bash） |
| 23 | geo-seo-aeo | seo | 无独立版本号（种子） | 私密种子 `tools/seo-toolkit/geo-seo-aeo-skill/scripts/audit.py` | 种子文件 | `python3 ...\audit.py` | 脚本化（python3） |
| 24 | content-scorers | seo | 无独立版本号（种子） | 私密种子 `tools/seo-toolkit/claude-seo/scripts/content_quality.py` | 种子文件 | `python3 ...\content_quality.py` | 脚本化（python3） |
| 25 | hyperframes | design | 0.9.63 | npm `hyperframes@0.9.63` | `...\bin\hyperframes.cmd` | `hyperframes --version` | 原样用（.cmd） |
| 26 | impeccable | design | 4.7.0 | 私密种子 `tools/skills/impeccable/scripts/impeccable` | 种子文件 | —（文件存在性） | 脚本化（Git Bash） |
| 27 | python3 | runtime | 3.11.2 | winget `Python.Python.3.11` → 直链 `python-3.11.2-amd64.exe /quiet TargetDir=C:\tools\python311` | `C:\tools\python311\python.exe` + `python3.exe` 硬链接 + `C:\sa007\bin\python3.cmd` | `python3 --version` | shim（绕 Store 占位） |
| 28 | node | runtime | v22.23.4 | 直链 `node-v22.23.4-win-x64.zip`（约 35MB，自带 npm/npx） | `C:\tools\node\node-v22.23.4-win-x64\node.exe` | `node --version` | 原样用 |
| 29 | npm | runtime | 10.9.9 | 随 node 官方 zip 自带（npm.cmd/npx.cmd） | `...\npm.cmd` | `npm --version` | 原样用（.cmd） |
| 30 | uv | runtime | 0.13.5 | 直链 `uv-x86_64-pc-windows-msvc.zip`（约 15MB） | `C:\tools\uv\...\uv.exe`、`uvx.exe` | `uv --version` | 原样用 |
| 31 | yarn | runtime | 1.22.22 | npm `yarn@1.22.22` | `...\yarn.cmd` | `yarn --version` | 原样用（.cmd） |
| 32 | java | runtime | Temurin 25.0.5 | Adoptium API `latest/25/ga/windows/x64/jdk`（约 190MB zip） | `C:\tools\jdk25\...\bin\java.exe` | `java -version` | 原样用 |
| 33 | pandoc | runtime | 2.17.1.1 | 直链 `pandoc-2.17.1.1-windows-x86_64.zip`（约 22MB） | `C:\tools\pandoc\...\pandoc.exe` | `pandoc --version` | 原样用 |
| 34 | ffmpeg | runtime | 5.1.9 | winget `Gyan.FFmpeg` → 回退 gyan.dev release zip（版本随源） | `ffmpeg.exe`、`ffprobe.exe` | `ffmpeg -version` | 原样用 |
| 35 | edge-tts | runtime | 7.3.1 | `uv tool install edge-tts==7.3.1` | `C:\tools\bin\edge-tts.exe` | `edge-tts --version` | 原样用（uv 装） |
| 36 | jq | runtime | 1.6 | winget `jqlang.jq` → 直链 `jq-win64.exe` 单文件 | `C:\tools\bin\jq.exe` | `jq --version` | 原样用 |
| 37 | tesseract | runtime | 5.3.0 | winget `UB-Mannheim.TesseractOCR`（无稳定直链；缺失时手工装） | `tesseract.exe` | `tesseract --version` | 原样用 |
| 38 | magick | runtime | 6.9.11-60 | winget `ImageMagick.ImageMagick`（Windows 为 7.x） | `magick.exe` | `magick --version` | 原样用（主版本不同） |
| 39 | mpv | runtime | 0.35.1 | winget `mpv`（id 以 `winget search mpv` 为准；否则手工 shinchiro 构建） | `mpv.exe` | `mpv --version` | 原样用 |

### 说明

- 版本钉死以 Linux 口径为准；标记「版本随源 / 主版本不同」的项（curl、git、ffmpeg、java、magick、mpv、
  tesseract）在 `install-report.json` 里记录本机实际版本。Java 用 Adoptium API `latest/25/ga`（期望 25.0.5）。
- `lightpanda` 无 Windows 官方二进制：阶段 5 起用 `lightpanda.cmd` 兼容 shim 替代（headless Chromium
  经 `chrome-nosandbox.cmd --dump-dom`），manifest 由 `unavailable` 改 `replacement`，`verify` 可跑通；
  `--dump markdown/semantic_tree` 兼容接受但降级为 HTML DOM，`serve`/`mcp` 不支持（不假装是原版引擎）。
- 3 个 SEO 脚本 + impeccable 来自私密种子（`scripts/seed-tools.sh` 恢复），公开源没有；缺种子时报表记 `skipped`。
- 本机实测状态见 `L2-REPORT.md` 第 4 节（已实装验证 / 仅 DryRun / 未安装）。

## 2. Ollama qwen3-embedding:0.6b（本地语义检索）

`internal/memory/semantic.go` 固定访问 `http://127.0.0.1:11434/api/embed`，默认模型
`qwen3-embedding:0.6b`，超时 120s，失败降级回词法检索。Windows 接入脚本：

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-ollama.ps1 -DryRun
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-ollama.ps1
```

- 安装：winget `Ollama.Ollama` 优先；缺失时下载官方 `https://ollama.com/download/OllamaSetup.exe`
  `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART`（v0.40.22 实际约 2.0GB，GitHub release 单连接仅几十 KB/s；
  本机 L3 阶段 B 用多连接分段下载后手动 `OllamaSetup.exe /VERYSILENT ...` 静默安装，再跑本脚本接管）。
- PATH：安装器只写 User PATH；脚本在管理员下幂等把 `ollama.exe` 所在目录补进 **Machine PATH**，
  新进程 `where.exe ollama` 可解析（SYSTEM 计划任务用绝对路径，不依赖 PATH）。
- 拉模型：`ollama pull qwen3-embedding:0.6b`；模型目录统一到 `%ProgramData%\super-agent\ollama-models`
  （`OLLAMA_MODELS` 机器级环境变量）。
- 开机自启 / 无登录可用：管理员下创建计划任务 `sa007-ollama`（`ONSTART`，`SYSTEM` 运行
  `%ProgramData%\super-agent\bin\ollama-serve.cmd` → `ollama serve`）；非管理员降级为 Ollama 默认的
  当前用户登录自启并提示（留 L3 服务化统一管理）。
- 验证：POST `/api/embed` `{"model":"qwen3-embedding:0.6b","input":["..."]}` → 检查 `embeddings[0]` 非空并打印维度（1024）。
- 单测覆盖：`internal/memory/semantic_http_test.go` 用 `httptest` 构造 Ollama `/api/embed` mock
  （1024 维向量 + 404 错误），走真实 HTTP 代码路径验证 Rebuild/Search/QueryInstruction 与错误传播。
- 真实服务验收测试：`internal/memory/semantic_live_test.go` 的 `TestLiveSemanticRecall` 默认 skip，
  本机已装 Ollama 时用 `SA007_LIVE_OLLAMA=1 go test ./internal/memory -run TestLiveSemanticRecall -v -count=1`
  跑真实 `qwen3-embedding:0.6b`：Rebuild 4 篇 → `Dim()==1024` → 零词法重叠问句经 `Recall` 命中语义最近页。

## 3. 本机验证状态（L3 收尾验收 阶段 B，2026-12-16）

`install\install-007.ps1 -Tools all` 全量重跑：exit 0，**43 项记录 = ok 4（super-agent.exe / seed-data /
chrome-nosandbox / ollama）+ present 38（.env + 37 工具）+ unavailable 1（lightpanda），需关注 0**；
`C:\sa007\install-report.json` 为本次结果。39 工具口径：**PASS 38 / FAIL 0 / SKIP 1（lightpanda）**。
所有 PATH 目录已写入 Machine PATH，新进程（仅 Machine PATH）`where.exe <tool>` 全部可解析。

| # | 工具 | 结果 | 实测版本 / 关键输出（`verify` 命令） | 实装方式 / 备注 |
|---|---|---|---|---|
| 1 | agent-reach | PASS | `agent-reach help` → `agent-reach — internet access for AI agents` | uv tool `git+…@v1.6.0`（首次网络失败，重试成功） |
| 2 | playwright | PASS | `playwright --version` → `Version 1.64.1`；Chromium 156.0.8078.4 已装，`chromium.launch()` 实测出 `pw-ok-js` | npm -g；浏览器包 curl 分段下载后解压到 `%LOCALAPPDATA%\ms-playwright\chromium-1248` 等 4 个目录 + `INSTALLATION_COMPLETE`（node 下载器卡 0%，见 §11 报告） |
| 3 | lightpanda | **SKIP** | — | 无 Windows 官方二进制（manifest `method=unavailable`） |
| 4 | scrapling | PASS | `scrapling --version` → `Scrapling, version 0.5` | uv tool `scrapling[all]==0.5` |
| 5 | httpx | PASS | `httpx --help` → `HTTPX 🦋 …` | uv tool；中文 Windows GBK 管道下打印 emoji 会 `UnicodeEncodeError`，安装脚本已写机器级 `PYTHONUTF8=1` |
| 6 | yt-dlp | PASS | `yt-dlp --version` → `2026.10.21` | 单文件 exe → `C:\tools\bin\yt-dlp.exe` |
| 7 | curl | PASS | `curl --version` → `curl 8.9.1 (Windows)` | 系统内置 `System32\curl.exe` |
| 8 | gh | PASS | `gh --version` → `gh version 2.103.2 (2026-10-23)` | zip → `C:\tools\gh\bin\gh.exe` |
| 9 | camoufox | PASS | `camoufox version` → `Camoufox v0.5.9 / Playwright v1.62.0` | uv tool；上游无 `--version`，manifest 验证命令已改 `camoufox version` |
| 10 | chrome-nosandbox | PASS | `chrome-nosandbox.cmd --dump-dom file:///…/cn-test.html` → `<h1 id="t">sa007-chrome-ok-js</h1>` | shim；注意 `--version` 会被 headless Chrome 当普通参数挂起，功能验证用 `--dump-dom` |
| 11 | rea | PASS | `rea --version` → `6.8.0` | npm -g `rea-agents@6.8.0` |
| 12 | codegraph | PASS | `codegraph --version` → `1.6.2` | npm -g `@colbymchenry/codegraph@1.6.2`（L2 既有 1.6.7 在批量 npm -g 重排全局树后丢失，已按清单固定版本重装） |
| 13 | semgrep | PASS | `semgrep --version` → `1.182.1` | uv tool |
| 14 | ast-grep | PASS | `ast-grep --version` → `ast-grep 0.51.0` | zip → `C:\tools\ast-grep`（含 `ast-grep.exe`、`sg.exe`，无需 shim） |
| 15 | trivy | PASS | `trivy --version` → `Version: 0.76.1` | zip → `C:\tools\trivy\trivy.exe` |
| 16 | gitleaks | PASS | `gitleaks version` → `8.30.1` | zip → `C:\tools\gitleaks\gitleaks.exe` |
| 17 | bandit | PASS | `bandit --version` → `bandit 1.9.4` | uv tool（L2 已装） |
| 18 | pip-audit | PASS | `pip-audit --version` → `pip-audit 2.10.1` | uv tool |
| 19 | ghidra | PASS | `ghidra --version` → `Ghidra 12.2`；`ghidra.cmd <proj> TestProj -import C:\Windows\System32\hostname.exe -noanalysis` → `Import succeeded`（24s） | zip → `C:\tools\ghidra\ghidra_12.2_PUBLIC`；shim 对 `--version/-version` 读 `Ghidra\application.properties` 输出，其余参数转发 `analyzeHeadless.bat` |
| 20 | rg | PASS | `rg --version` → `ripgrep 13.0.0` | L2 已装 |
| 21 | git | PASS | `git --version` → `git version 2.56.1.windows.2` | L2 已装（PortableGit） |
| 22 | claude-seo | PASS | 种子文件存在 `tools/seo-toolkit/claude-seo/scripts/claude-seo` | 私密种子 |
| 23 | geo-seo-aeo | PASS | 种子文件存在 `tools/seo-toolkit/geo-seo-aeo-skill/scripts/audit.py` | 私密种子 |
| 24 | content-scorers | PASS | 种子文件存在 `tools/seo-toolkit/claude-seo/scripts/content_quality.py` | 私密种子 |
| 25 | hyperframes | PASS | `hyperframes --version` → `0.9.63` | npm -g |
| 26 | impeccable | PASS | 种子文件存在 `tools/skills/impeccable/scripts/impeccable` | 私密种子 |
| 27 | python3 | PASS | `python3 --version` → `Python 3.11.2` | L2 已装（`C:\sa007\bin\python3.cmd` shim） |
| 28 | node | PASS | `node --version` → `v22.23.4` | L2 已装 |
| 29 | npm | PASS | `npm --version` → `10.9.9` | L2 已装 |
| 30 | uv | PASS | `uv --version` → `uv 0.13.5` | L2 已装 |
| 31 | yarn | PASS | `yarn --version` → `1.22.22` | npm -g |
| 32 | java | PASS | `java -version` → `openjdk version "25.0.5.1" … Temurin-25.0.5.1+2` | Adoptium zip → `C:\tools\jdk25\jdk-25.0.5.1+2`（Ghidra 依赖） |
| 33 | pandoc | PASS | `pandoc --version` → `pandoc.exe 2.17.1.1` | zip → `C:\tools\pandoc\pandoc-2.17.1.1` |
| 34 | ffmpeg | PASS | `ffmpeg -version` → `ffmpeg version N-129999-g28c10b376f-20261215`（BtbN master-latest gpl） | gyan.dev 实测 ~50KB/s（25 分钟下不完 119MB），改用 BtbN/FFmpeg-Builds 镜像下载 → `C:\tools\ffmpeg\ffmpeg-master-latest-win64-gpl\bin`（版本随源，与清单「版本随源」口径一致） |
| 35 | edge-tts | PASS | `edge-tts --version` → `7.3.1` | uv tool（L2 已装） |
| 36 | jq | PASS | `jq --version` → `jq-1.6` | L2 已装 |
| 37 | tesseract | PASS | `tesseract --version` → `tesseract v5.4.0.20240606` / `leptonica-1.84.1` | 无 winget、digi.bib 403 → GitHub `UB-Mannheim/tesseract` v5.4.0.20240606 安装器 `/S` 静默装到默认 `C:\Program Files\Tesseract-OCR`（`/D=` 未生效），已加入 Machine PATH |
| 38 | magick | PASS | `magick --version` → `ImageMagick 7.1.2-38 Q16 x64` | `download.imagemagick.org` portable 7z（12.3MB，分段下载）→ `C:\tools\magick`（7zr 解压） |
| 39 | mpv | PASS | `mpv --version` → `mpv v0.42.0-269-gafd386480` | shinchiro 20261210 7z → `C:\tools\mpv`（7zr 解压） |

补充：本机无 winget/scoop/choco；大文件（OllamaSetup.exe 2.04GB、ghidra 570MB、jdk 141MB、ffmpeg 119MB、
playwright 浏览器 330MB、模型 639MB）均先 HEAD 测速，用 `curl.exe` 多连接 Range 分段 + 续传下载；
GitHub 直连不稳时回退 `ghfile.geekertao.top` / `gh-proxy.com` 镜像。`7zr.exe`（7-Zip 26.04，602KB）仅作
ImageMagick/mpv 解压工具，未纳入 39 工具清单（位于临时下载目录，验收后已清理；系统 `tar.exe` 的
libarchive 不支持 7z 的 LZMA 编码）。

## 4. 旧 Linux registry 条目 Windows 化（阶段 5，2026-12-27）

探针口径（`internal/registry.ProbeEntry` / `ProbeAll`）只查「入口存在 + 解释器可用」，阶段 5 做了三件事：
① 把 14 条旧 Linux 入口改成 Windows 可解析（裸命令名走 PATH / 仓库内相对路径走 `winenv.RepoRoot()`）；
② 无扩展名脚本（`lean-ctx`、`dispatch-guard`、`claude-seo`、`chrome-nosandbox` 等）按 shebang 判解释器；
③ 7 条 `service` 相对路径（`tools/scripts/*`）不再依赖服务 cwd（System32），按仓库根解析，探针与
`winenv.AdaptArgv` 执行口径一致。

**探针前后（真实服务，数据目录 `X:\000777\sa007-data` —— 本机示例，无盘持久层布局；启动日志）**

| 指标 | 阶段 5 前（2026-12-26 22:57） | 阶段 5 后（2026-12-27 00:23） |
| --- | --- | --- |
| `watchdog check:` | 105 checked, **82 ok, 23 broken**, 26 skipped | 105 checked, **105 ok, 0 broken**, 26 skipped |
| `registry probe:` | 71 checked, **48 ok, 23 failed** | 71 checked, **71 ok, 0 failed** |

隔离实例（`install\seed-data` 拷贝 + 部署位置 `sa007\bin\super-agent.exe`，cwd=System32，
**不设** `SUPER_AGENT_REPO_ROOT` 验证自动推导）：同样 105/105/0 broken、71/71/0 failed。

**逐条（23 条原 broken）**

| tool_id | 原 entry_point | 现 entry_point（call_type） | Windows 实现 / 安装方式 | 实测证据 |
| --- | --- | --- | --- | --- |
| auto-dotenv | `/usr/local/bin/dotenv` | `dotenv` | `uv tool install 'python-dotenv[cli]'` → `tools\bin\dotenv.exe` | `dotenv -f x.env list` → `FOO=bar` |
| auto-htmldate | `/opt/007-venv/bin/htmldate` | `htmldate` | `uv tool install htmldate` → `tools\bin\htmldate.exe` | `htmldate -u http://127.0.0.1:8766/a.html` → `2024-05-01` |
| auto-idna | `/usr/local/bin/idna` | `idna` | `uv tool install idna` → `tools\bin\idna.exe` | `idna münchen.de` → `xn--mnchen-3ya.de`；`idna -e 中文.tw` → `xn--fiq228c.tw` |
| auto-jsonschema | `/usr/local/bin/jsonschema` | `jsonschema` | `uv tool install jsonschema` → `tools\bin\jsonschema.exe` | 合法实例 exit 0；非法实例 exit 1 |
| auto-lean-ctx | `/root/.local/bin/lean-ctx` | `tools/lean-ctx` | 仓库内独立实现（python shebang，RepoRoot 解析） | `status` → `lean-ctx 007-standalone-1.0 OK` |
| auto-markdown-it | `/usr/local/bin/markdown-it` | `markdown-it` | `npm install -g markdown-it`（15.2.1，node 全局 `.cmd`） | `--version` → `15.2.1`；stdin `# Title` → `<h1>Title</h1>` |
| auto-trafilatura | `/opt/007-venv/bin/trafilatura` | `trafilatura` | `uv tool install trafilatura`（2.4.0）→ `tools\bin\trafilatura.exe` | `--version` → `Trafilatura 2.4.0 - Python 3.11.2`；`--input-dir` 抽出正文 |
| auto-uvicorn | `/usr/local/bin/uvicorn` | `uvicorn` | `uv tool install uvicorn`（0.58.0）→ `tools\bin\uvicorn.exe` | `--version` → `Running uvicorn 0.58.0 with CPython 3.11.2 on Windows` |
| auto-xray | `/usr/local/bin/xray` | `xray` | Xray-core 官方 `Xray-windows-64.zip` v26.12.22 → `tools\bin\xray.exe`（+`geoip.dat`/`geosite.dat`） | `xray version` → `Xray 26.12.22 ... windows/amd64` |
| cap-ops-lean-ctx | `/root/super-agent-007/tools/scripts/lean-ctx-wrapper.sh` | `tools/lean-ctx` | 同上（不再走 Linux 包装器） | 同上；`-c "echo lean-ctx-run-ok"` → `lean-ctx-run-ok` |
| cap-ops-dispatch-guard | `/root/super-agent-007/tools/dispatch-guard` | `tools/dispatch-guard` | python shebang → python（RepoRoot 解析） | `check ...` 可运行，gh 未认证时按设计 fail-closed exit 2 |
| cap-seo-claude-seo | `tools/seo-toolkit/claude-seo/scripts/claude-seo` | 不变（相对仓库根） | bash shebang → Git Bash | `--help` OK；`doctor` → `Runtime: setup required`（托管 venv 未 setup，与 Linux 现状一致） |
| cap-design-impeccable | `impeccable` | 不变（PATH） | `impeccable-windows-x64.exe`（engine-v0.1.16，sha256 `c7dfa884…8ccff2` 校验）→ `tools\bin\impeccable.exe` | `engine-probe` → `impeccable-engine 0.1.16`；`detect --json` → `[]` |
| cap-ops-script-chrome-nosandbox | `tools/scripts/chrome-nosandbox`（service） | `chrome-nosandbox`（cli） | PATH 上的 `chrome-nosandbox.cmd`；并修复 `CHROME_PATH` 指向自身时的 setlocal 递归 | `--dump-dom file:///…` → 渲染后 DOM |
| cap-fetch-lightpanda | `lightpanda` | 不变（PATH） | `lightpanda.cmd` 兼容 shim（`install\shims\lightpanda.cmd` → `sa007\bin`） | `version` → `Chromium 156.0.8078.4`；`fetch http://127.0.0.1:8765/...` → DOM 含 JS 渲染结果，exit 0 |
| cap-fetch-tvly | `tvly` | 不变（PATH） | `npm install -g @tavily/cli`（1.0.2）→ node 全局 `tvly.cmd` | `tvly --status` → `tavily v1.0.2 / Authenticated via TAVILY_API_KEY` |
| cap-code-run-audit | `tools/scripts/run-audit.sh`（service） | 不变 | RepoRoot 解析 → Git Bash | 无参 → 用法提示 exit 2 |
| cap-ops-script-cap-drift | `tools/scripts/cap-drift.sh`（service） | 不变 | 同上 | 输出能力漂移报告 |
| cap-ops-script-cap-scan | `tools/scripts/cap-scan.sh`（service） | 不变 | 同上 | 输出扫描报告 |
| cap-ops-script-chrome-cdp | `tools/scripts/chrome-cdp.sh`（service） | 不变 | 同上；脚本内补 Windows chromium 发现（`CHROME_EXE` / `PLAYWRIGHT_BROWSERS_PATH` 下 `chrome-win*/chrome.exe`，`cygpath` 转 profile 路径） | `CDP_PORT=9333` → `OK: CDP ready`；`/json/version` → `Chrome/156.0.8078.4` |
| cap-ops-script-inventory | `tools/scripts/inventory.sh`（service） | 不变 | 同上 | 运行 exit 0，写出 `data/state/inventory/raw-*.txt`（Linux 专属小节为空） |
| cap-ops-script-inventory2 | `tools/scripts/inventory2.sh`（service） | 不变 | 同上 | 运行 exit 0，写出 `raw-full-*.txt`（`/root/...` 小节缺失） |
| cap-ops-script-totp | `tools/scripts/totp.js`（service） | 不变 | RepoRoot 解析 → node | `require` + `current(secret, 1700000000)` → `{step: 28333333, digits: 5, code: '73932'}` |

**新增环境变量（Machine 级，已写入本机快照 `X:\000777\env-snapshot.json`；该快照属本机示例、不入库，仓库只带模板 `install\env-snapshot.example.json`）**

- `SUPER_AGENT_REPO_ROOT=<仓库根>`：`winenv.RepoRoot()` 的显式覆盖；未设时自动从 exe 目录 / cwd 推导。
- `IMPECCABLE_SKILL_DIR=<仓库>\tools\skills\impeccable`：impeccable 引擎的 skill 目录（可选）。

**新增/变更 shim 与安装物（下文 X: 路径为本机示例；默认装到 `<InstallDir>` / `<ToolsDir>`，C: 标准布局即 `C:\sa007` / `C:\tools`；无盘符写死在代码/registry）**

- `install\shims\lightpanda.cmd`（模板）→ `<InstallDir>\bin\lightpanda.cmd`（本机是 `X:\000777\sa007\bin\lightpanda.cmd`）；`install\windows-tools.json` 的
  lightpanda 改 `method=replacement` / `adapt=replacement` / `verify=lightpanda version`，`install-007.ps1` 新增
  `replacement` 分支复制模板到 `InstallDir\bin`。
- `<InstallDir>\bin\chrome-nosandbox.cmd`（本机 `X:\000777\sa007\bin\chrome-nosandbox.cmd`）与 `install-007.ps1` 生成模板：`CHROME_PATH` 指向自身时跳过（修递归）；模板里的 Playwright 目录来自 `-PlaywrightDir`（默认 `%LOCALAPPDATA%\ms-playwright`）。
- `<ToolsDir>\bin\`（本机 `X:\000777\tools\bin\`）：`dotenv.exe` `htmldate.exe` `idna.exe` `jsonschema.exe` `trafilatura.exe` `uvicorn.exe`
  （uv tool，venv 在 `<ToolsDir>\uv-tools\<name>`，即 `-UvDir`）、`xray.exe` + `geoip.dat` / `geosite.dat`、`impeccable.exe`；
  node 全局：`markdown-it.cmd`、`tvly.cmd`（`-NpmPrefix`，默认 `<ToolsDir>\node`；本机 `X:\000777\tools\node\node-v22.23.4-win-x64`）。
- 注意：这 9 个自动扫描 CLI 以及 tvly / impeccable 引擎不在 39 项 `windows-tools.json` 清单里，
  39 项口径未变；新机重装后需按上表重跑 `uv tool install` / `npm -g` / 下载 xray、impeccable 二进制（本节为记录）。
