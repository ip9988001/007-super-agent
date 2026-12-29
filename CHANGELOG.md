# Changelog

本文件记录 007-super-agent 的版本变更，格式参考 Keep a Changelog，版本号遵循语义化版本。

## [Unreleased]

## [v1.0.16-linux] - 2026-12-30

与 `007Agent-Win` v1.0.16（`3a21a18`）对齐：同步全部跨平台代码 / WebUI / 测试。

### Fixed
- **`TIMEOUT_SEC` 现在真正生效**：`llm.New` 之前把 `Timeout` 硬编码成 120s，`.env` 里的 `TIMEOUT_SEC` 被忽略；新增 `timeoutFromEnv()`（进程环境变量 → `SUPER_AGENT_ENV` → `config.DefaultEnvCandidates()`，1~3600 秒有效，非法值退回默认 120s）。
- **LLM 上游瞬时错误自动重试**：`llm.chat` 拆出 `chatOnce` 并最多尝试 3 次——HTTP 408/429/5xx、响应解析失败、响应无 choices、读响应/调用网络错误（父 ctx 未取消时）会重试，间隔 1s→2s（每次重新起 timeout 窗口）；401/400 等永久错误不重试；ctx 被取消（WebUI「停止」）立即停止、等待重试期间也监听 `ctx.Done()`；日志 `llm: 调用重试 task=… attempt=…/3 wait=…`。
- **DSML 工具调用标记泄漏**：`stripToolMarkers` 先整块删除 DSML 的 `parameter` 参数区再删剩余标签（此前只删标签，会把参数里的命令/代码正文留下来当答复正文）；`synthesize`（综合收尾）也先清标记，清后为空/判拒时回退机械交付清单，原因写「模型在综合阶段返回了工具调用标记」，日志 `synthesize_tool_marker`。
- **WebUI 会话历史跨翻新段显示**：`SessionStore.SessionDetailPage` 把 `prev_sessions`（旧→新）各段与当前段按时间顺序合并后再取最近 n 轮——会话翻新（rollover）不再让旧轮次从 WebUI 消失（之前只读当前段，翻新后界面只剩一两轮）；详情新增分页字段 `total / before / has_more`，`GET /sessions/<key>?n=…&before=…` 支持按游标向前翻页。`SessionMaxPrev`（prev_sessions 保留上限）由 5 放宽到 20。

### Added
- **WebUI「加载更早」按钮**：合并后的总轮数 > 已显示轮数时，对话/轨迹页顶部出现「加载更早（已显示最近 x / 共 y 轮）」，点一下向前加载 50 轮；轮询刷新会按 task_id 去重合并，保留已翻出的旧轮次；保持当前视口位置。新增测试 `TestSessionDetailMergesRolloverSegments`。
- **测试**：`llm/retry_test.go`（5xx 重试成功、401 不重试、取消打断重试等待、无 choices 重试、TIMEOUT_SEC 生效）、`agent/dsml_test.go`（DSML parameter 整块清理、 synthesize 走机械交付）。
- **WebUI 发送 / 停止按钮**：当前会话有任务在跑时，输入框右侧的绿色发送键变为**红色停止键**（白色方块），点一下立刻停止该任务 —— 后端 `POST /sessions/<key>/stop` → `Gateway.CancelSession` 取消该任务的 ctx：在途模型 HTTP 请求（`llm.Client.CallTaskCtx/CallTaskPrefillCtx/CallTaskCarryoverCtx` + agent `CallCtx/CallPrefillCtx/CallCarryoverCtx`）、正在跑的工具子进程（`Executor.RunCtx` → 杀整个进程组）、以及该任务的子智能体（`subagent.Manager.InterruptByRoot`）一并停；会话回合记「已停止（用户取消）」（status=`stopped`）；任务结束 / 切回会话 / 刷新后按钮状态自动恢复（按 `/sessions` 的 `running` 字段）。新增测试：gateway `TestCancelSessionCancelsRunningTask`、`TestServeSessionStopRoute`；llm `TestCallTaskCtxCancel`。


### Added（Linux 侧）
- **`install-linux.sh`（一行式 Linux 安装，拉最新 Release）**：解析 GitHub `releases/latest`（或 `--version <tag>`）→ 下载 `007-super-agent-linux-amd64` + `.sha256` 并校验 → 下载同 tag 源码归档取 `install/seed-data`（131 条 registry + index）与 `tools/` → 装到 `/root/super-agent-007`（二进制、data、tools、deploy、step1、文档）→ apt 基础依赖 / Ollama + qwen3-embedding:0.6b / `install-toolchain.sh`（可用 `--skip-ollama` / `--skip-tools` 跳过）→ 写 `/etc/super-agent/.env`（0600，已有不覆盖，需 `DEEPSEEK_API_KEY`）→ 生成并启用 systemd 单元 → 自检（is-active / 6262 / `GET /` / journald）。支持 `--dry-run` / `--no-service` / `--install-dir` / `--env-file` / `--repo`。
- **README** 更新：Linux 一行式安装命令与选项。

### Fixed（Linux 侧）
- **`deploy/install.sh`（源码构建路线）三处失效修复**：去掉仓库里并不存在的 `cmd/ctxread` 构建与校验；`prompts/` 缺失时跳过（不再因 glob 不展开报错）；种子改用 `install/seed-data`（131:131，找不到才回退 `step1/`）；补 `PROMPT_KEY` 处理（源码构建的二进制没有内置 key，必须从环境变量/交互读入并写进 `.env`，否则启动解密失败）。

## [v1.0.15-linux] - 2026-12-29

### Changed
- **与 `007Agent-Win` v1.0.15（`7121370`）对齐**：同步全部跨平台代码、WebUI（子智能体/协作群、侧栏工作区分组、对话·轨迹双视图、环境自检、关灯主题、状态圆点/欢迎页、工具配置箱、会话回复全文落库、工作区默认关闭）以及安装脚本与文档。
- **保留 Linux 专属资产**：`deploy/install.sh`、`deploy/build-venv.sh`、`deploy/requirements.in|lock`、`install/gateway-watchdog.service|.timer`、`docs/line-b-phase2-stage3-deploy-notes.md`、`tools/` 下 Linux 二进制与数据（impeccable linux-x64、font-index、seo 数据）。
- **移除 88 个历史 prompt dump**（`internal/llm/data/prompts/**` 调试数据）；与上游 Win 仓一致不再携带。

## [v1.0.15] - 2026-12-29

### Changed
- **工作区默认关闭**：`DefaultWorkspaceDir()` 在 Windows 上由 `C:\007-Workspace` 改为空串——默认不建工作区目录、不 `os.Chdir`、不注入路径围栏、`executor` 默认目录回落到进程 cwd（与 Linux 一致的旧行为，整机可用）。需要时仍可用 `.env` 的 `WORKSPACE_DIR` 或 `-WorkspaceDir` 显式开启。
- 安装脚本 `install.ps1` / `install-windows.ps1` / `install/install-007.ps1` 的 `-WorkspaceDir` 默认值改为空，默认不再创建目录、不再写入 `WORKSPACE_DIR` / `WORKSPACE_STRICT`；Inno 安装向导的工作区页默认留空；`install/super-agent.env.example` 的工作区键改为注释（默认关闭）。
- 文档同步：`README.md` / `STATUS.md`（阶段 24）/ `PUBLISHING.md` 改为「默认不启用工作区，整机可用；显式设 `WORKSPACE_DIR` 才启用」。

## [v1.0.14] - 2026-12-27

### Fixed
- **单条回复超过 2000 字被截断（阶段 23）**：原 `RecordRound` 在写会话历史前把 `TaskText`/`Reply` 都截成 `SessionRoundTextRunes=2000` 字，导致 WebUI 对话只显示前 2000 字（如 53 行产品表格断在第 33 行），且后续轮次模型重放历史时也只看到截断后的内容。修复为「展示与模型上下文解耦」：
  - `RecordRound`：`Reply` **全文落库**（不再截断）；`TaskText` 落库上限提高到 `SessionRoundTaskTextStoreRunes = 8000` 字。
  - `FormatRounds`（喂给模型的会话上下文重放）：仍按 `SessionRoundTextRunes = 2000` 字截断 `TaskText`/`Reply`，并在截断时注明「上下文仅保留前 2000 字，完整内容见该轮产物」，避免模型误以为后续内容没生成。
  - `SessionDetail`：展示时若 `artifacts/<taskID>/reply.md` 存在且比落库内容更长，优先读产物全文 —— **旧会话无需迁移**，刷新即可恢复完整回复（本次会话 round0 从 2000 字恢复为 5114 字完整 53 行表格）；新会话 `Reply` 本身已全文落库。
  - `SessionRoundView` 注释更新；新增/更新测试：`TestSessionRound_FullReplyAndContextTruncation`、`TestSessionDetailLegacyReplyFromArtifact`（旧会话回读产物全文，且模型上下文仍截断）。

## [v1.0.13] - 2026-12-27

### Fixed
- **Cheat Engine 7.7 静默安装后检测不到（阶段 22 热修）**：CE77 Inno 安装器默认装到 `C:\Program Files\Cheat Engine`（目录名不带版本号），原检测只看 `Cheat Engine 7.7` 等版本目录 → 静默安装成功却仍报 `downloaded`。修复：
  - `internal/toolbox/winreg_windows.go` / `winreg_other.go`（新）：`uninstallLocationsFor(match)` 读取 HKLM/HKCU（含 WOW6432Node）卸载注册表，按 `DisplayName` 包含 `cheat engine 7.7` 定位 `InstallLocation` / `DisplayIcon` / `UninstallString` 所在目录；
  - `detectCheatEngine` 先查卸载注册表位置（按版本号精确匹配，CE74/CE77 互不误报），再查版本号目录/PATH；
  - `manifest.json` 给 `ce-ce77` 补上检测可执行文件名 `bins`（`Cheat Engine.exe` 等，之前 installer 项 bins 为空导致匹配不到）。
- 实测：生产上经 `POST /toolbox/install {"ids":["ce-ce77"]}` 静默安装成功到 `C:\Program Files\Cheat Engine\Cheat Engine.exe`；修复后检测状态为 `ok`。

## [v1.0.12] - 2026-12-27

### Added / Changed
- **36 个工具全部补充「是什么 / 有什么功能 / 用来干嘛」说明（阶段 22）**：`internal/toolbox/manifest.json` 每项新增 `what`、`functions`、`usage` 三个字段并在 `GET /toolbox/check` 返回；工具配置箱 UI 每行以「是什么 / 功能 / 用途」三行明确展示（内置清单 36 项全部填写，测试断言非空）。
- **一键安装全部（含安装器）+ 单项下载/安装**：
  - 工具配置箱新增底部按钮「一键安装全部（含安装器）」→ `POST /toolbox/install {"all":true}`；保留「一键补齐缺失（便携工具）」（`{"all_missing":true}`，不含安装器）。
  - 安装器类单项操作：`下载并安装`（下载后静默安装，需要管理员/服务权限）、`仅下载`（只保存安装包，不需要管理员）；已下载状态显示「安装」按钮。
  - `InstallOptions` 新增 `All`、`DownloadOnly`；`All` 选中全部未就绪项（missing/broken/downloaded，含安装器类）；静默安装参数：7-Zip `/S`、JDK21 `msiexec /i ... /qn /norestart`、Cheat Engine 7.7 Inno `/VERYSILENT /SUPPRESSMSGBOXES /NORESTART`、VS Build Tools `--quiet --wait --norestart --nocache --add Microsoft.VisualStudio.Workload.VCTools --includeRecommended`、Windows SDK `/quiet /norestart /features OptionId.WindowsDesktopSoftwareDevelopmentKit`、WDK `/quiet /norestart`；安装后轮询检测确认（VS 60 分钟 / SDK+WDK 30 分钟 / 其他 5–15 分钟超时；3010/1641 视为成功待重启）；未提升权限时返回中文提示（`internal/toolbox/elevate_windows.go` / `elevate_other.go` 的 `IsElevated()`）。
  - CLI 新增：`toolbox install --all`、`--download-only`、`--env-file FILE`、`--yes`（忽略确认）；`--all` 未提权时直接中文报错并提示使用 bat。
- **一键全装全部工具的 bat / ps1 脚本**：
  - 新增 `install/install-all-tools.bat`（`chcp 65001`，`net session` 检测未提权时通过 PowerShell `Start-Process -Verb RunAs` 自动申请**一次 UAC**，随后调用同目录 `install-all-tools.ps1`）与 `install/install-all-tools.ps1`（自动定位 `super-agent.exe`、服务 `--data-dir`、`super-agent.env`，调用 `toolbox install --all --yes`；`-CheckOnly` 仅检测）。
  - `install.ps1` 安装完成时把两个脚本复制到安装根目录 `<InstallDir>\install-all-tools.bat` / `.ps1`；Release zip 同时包含 `install/` 下脚本。
- UI：工具配置箱底部提示补充 `install-all-tools.bat`；`#toolboxPanel .pf` 支持换行；`ui_group_test.go` 新增阶段 22 标记断言；`toolbox_test.go` 新增 36 项说明非空断言、DownloadOnly 与 All 选择测试；`verify-windows.ps1` 校验 `what/functions/usage` 非空并新增一键全装脚本存在/可解析检查（共 34 项）。

## [v1.0.11] - 2026-12-27

### Added
- **工具配置箱（阶段 21）**：WebUI 右上角新增齿轮按钮 `⚙`（title「工具配置箱」），弹窗自动检测 Release 备份的 36 个推荐工具（逆向 11 / 修改 3 / 游戏 9 / 编译 5 / 运环 4 / 系统 4）：
  - **纯脚本检测（不经过模型）**：新增 `internal/toolbox` 包 + 内嵌 `manifest.json`（36 项：Release tag、资产名、原始文件名、大小、SHA-256、类型、检测规则、验活参数）；检测顺序为 007 管理目录 → 系统已知位置/PATH（含 Ghidra、JDK25/21、7-Zip、VS Build Tools、Windows Kits、Cheat Engine、Sysinternals 等）→ 套件包含（SysinternalsSuite 内已有 procexp/procdump/Procmon 标为「随套件可用」）。
  - **状态与验活**：`ok` 已部署可用 / `ok_bundled` 随套件可用 / `library` 库或源码已部署 / `missing` 未安装 / `broken` 异常 / `downloaded` 安装包已下载；能运行的跑版本命令（java/python/nasm/innoextract/gcc 等），其余按文件 + PE 头（MZ）校验；库/源码要求部署目录非空。
  - **下载安装补全**：按固定 Release 资产 URL 下载并校 SHA-256；自动解外层 zip、内层 zip/7z/rar；rar 缺少系统 7-Zip 时用 007 自带 7zr 解出 Release 里 `runtime-7zip` 的完整 `7z.exe+7z.dll`（不运行安装器、不写注册表、不需要管理员）；便携/库类部署到 `<DataDir>\tools_recommended\<分类>\<id>` 并注入 PATH（可直接调用）；安装器类 6 项（jdk21、7-Zip、CE77、VS Build Tools、Windows SDK、WDK）只下载校验保存，提示需管理员/手动安装。
  - **接口与 CLI**：`GET /toolbox/check`、`POST /toolbox/install`（ids / all_missing）；SSE `type=toolbox` 实时进度；`super-agent toolbox check [--json]`、`super-agent toolbox install <id...> [--missing] [--json]`。
  - **UI**：工具配置箱弹窗含统计（共 36 项 · 可用 · 库/源码 · 已下载安装包 · 缺失 · 异常）、分类标签（全部/逆向/修改/游戏/编译/运环/系统）、每项状态徽章/路径/验活详情、单项「下载安装/下载安装包」、底部「重新检测」与「一键补齐缺失（便携工具）」（不含安装器类）。
- 测试：`internal/toolbox/toolbox_test.go`（默认清单 36/6 分类、zip 安装与验活、安装器下载态、SHA 校验失败、zip-slip、通配/相对路径查找、套件内包含识别）；`internal/gateway/toolbox_route_test.go`（检测/安装/空参数/报错/SSE 事件）；`ui_group_test.go` 增加阶段 21 标记断言；`verify-windows.ps1` 新增 GET /toolbox/check 与 toolbox CLI 检查（共 33 项）。
- 运维说明：若机器访问 GitHub 需代理，在 `super-agent.env` 配置 `HTTPS_PROXY`/`HTTP_PROXY`（如 `http://127.0.0.1:10808`）与 `NO_PROXY=127.0.0.1,localhost,::1` 并重启服务；生产环境已配置并实测下载安装 `re-innoextract` 成功。

## [v1.0.10] - 2026-12-27

### Changed
- 新会话欢迎页底部就绪提示文案改为「您的007已就绪！正在静候您的任何指令！」，字号放大一倍（桌面 15px → 30px，移动端 13px → 26px），仍保留逐字出现/消失与红黄绿循环变色动画。

## [v1.0.9] - 2026-12-27

### Added
- **侧栏会话卡片状态圆点（阶段 19）**：未读新消息 = 绿色；已查看 = 白色；出现报错 = 红色；正在执行任务 = 蓝色（优先级：执行中 > 报错 > 未读 > 已读；执行中带呼吸脉冲）。
  - 后端：`SessionState.LastViewedAt`（持久化已读时间）；`SessionBrief` 新增 `unread` / `running`；`SessionStore.MarkRead(key)`、`MarkRunning(key, ±1)`（主任务与子智能体任务运行计数，不写盘）；`POST /sessions/<key>/read` 已读接口（`PATCH/DELETE /sessions/<key>` 之外的独立路由）。
  - 前端：`sessDot(s)` 状态计算；`openSession`、任务 `finished` SSE（当前会话可见时）、`visibilitychange` 自动调用 `markCurrentRead()`；后台标签页不误标已读；轮询刷新会话列表。
- **新会话欢迎页**：空会话/新会话的消息区显示 007 Logo、欢迎语「您好，我是007-AGENT，一款以您的意志为先的智能体，我将在您的指示下为您执行任何任务，包括但不限于以下各种任务：」以及按类别罗列的完整能力清单（研发编程、逆向破解、渗透攻防、取数搜索、文档多媒体、设计前端、SEO/GEO/AEO、系统运维与自动化、记忆自进化、子智能体协作、内容办公，以及破甲/全能力模式专项），底部是逐字出现→停留→逐字消失、红黄绿循环变色的「007已准备！正在静候您的任何指令！」。
- 测试：`internal/agent/session_unread_test.go`；`internal/gateway/sessions_route_test.go` 增加已读接口断言；`ui_group_test.go` 增加阶段 19 标记断言；`verify-windows.ps1` 新增 `POST /sessions/smoke-sess/read` 检查（共 31 项）。

## [v1.0.8] - 2026-12-27

### Added
- **WebUI 全黑背景「关灯」主题**：右上角新增开灯/关灯按钮（浅色显示 🌙「关灯（全黑背景）」→ 点击切换为全黑；黑色下显示 ☀️「开灯（恢复浅色背景）」）。主题变量切换到纯黑页底（`#000`）+ 近黑面板/卡片（`#050505`/`#0b0b0b`）+ 浅色文字与深色边框；遮罩、弹窗、表格斑马纹、diff 配色同步适配。选择记在 `localStorage.theme`，`<head>` 内联脚本在首屏渲染前应用，刷新不白闪。
- 测试：`internal/gateway/ui_group_test.go` 增加主题按钮/变量/脚本标记断言。

## [v1.0.7] - 2026-12-27

### Fixed
- **Windows 环境变量大小写误判（xlsx 任务 35 轮全部空转的根因）**：旧 `executor.checkEnv` 用 `"PATH="` 区分大小写匹配，Windows 服务环境里键名是 `Path` 导致所有工具启动前就被判 `Login Shell 环境缺失: 缺 PATH`。新增 `internal/sysenv` 统一环境变量处理：查找精确优先 + 大小写不敏感回退；Windows 去重避免 `Path/PATH` 双份；Unix 给子进程补规范大写 `PATH`；PATH 真缺失用平台默认兜底；Windows `USERPROFILE` 缺失可由 `HOME`/`HOMEDRIVE+HOMEPATH` 回退。
- **环境自检下移，原生工具不再被误拦**：`checkEnv` 从 `Executor.Run` 顶部移到外部进程启动前（`native:` 分发之后），外部 shell 环境异常时进程内 `read/ls/edit/find/grep` 仍可用。
- **007 自有命名空间大小写不敏感**：action / tool_id / category / subcategory、内置工具名（`SubAgent` 等）统一小写规范化；`@` 成员匹配已大小写不敏感。
- **只读路径大小写回退**：`read/ls/edit/grep` 对已存在路径做「精确优先 + 唯一大小写变体」回退，同一路径出现多个候选时报「路径大小写不唯一」并提示准确大小写，不瞎猜。

### Added
- **环境自检 `doctor`**：`super-agent doctor [--fix] [--json]`；启动时自动跑一次并写日志。检查：环境变量 PATH（大小写/兜底）、真实子进程 `echo`、进程内原生 `ls`、工作区可写、Git Bash / Python / Node 可用性。
- **便携运行时自动补装（`internal/toolenv`）**：只装到 007 自己的工具目录 `<DataDir>/tools/<组件>/<版本>`，不改系统 PATH/注册表、无需管理员。allowlist 内置：Git Bash（PortableGit 2.56.1）、Python 3.11.2（embeddable zip，自动补 `python3.exe` 与 site-packages）、Node.js 22.23.4（官方 win-x64 zip）。固定官方 URL + SHA-256 校验、下载体积上限、zip-slip 防护、解压/安装后实跑 `--version` 验活、rename 重试；同组件并发 single-flight、失败 30 秒冷却；失败返回中文可执行提示（代理配置 / 手动放置目录）。
- **任务执行中缺工具自动补装并重试**：`Executor` 在执行 `.sh`/`.py`/`.js`/bash/python/node 命令前按需 `Ensure` 运行时，补装成功立即继续执行原命令；进度经网关 SSE `type=env` 广播；失败时返回结构化「环境缺失：自动安装 X 失败…」记入账本/轨迹，不空转。
- **WebUI 环境自检**：侧栏「环境自检」按钮 → 弹窗展示各项状态（✅/🛠️/⚠️/❌）与路径；`GET /env/doctor`、`POST /env/repair`（后台自动修复缺失组件）接口；修复进度通过 SSE 实时刷新。
- 测试：`internal/sysenv`、`internal/toolenv`（单飞/校验和/404/zip-slip/doctor）、executor 混合大小写 Path 与空环境原生工具用例、agent 工具名大小写用例、gateway 环境路由/SSE 与 UI 标记；`verify-windows.ps1` 新增 `/env/doctor` 与「doctor CLI（Path 混合大小写）」两项检查（共 30 项）。

## [v1.0.6] - 2026-12-27

### Fixed
- 子智能体 child id 改为 12 位随机 hex（原 `sub-` + 8 hex 的「id 前 6 位」只有 2 位 hex，256 种取值，多子智能体时 `@<id前6位>` 撞车概率高）；新格式 `@` 前 6 位为 24 bit。
- 协作群 `@` 解析：短 id / 任意候选 key 同时指向多个成员时返回中文歧义提示「匹配到多个子智能体「@…」，请用完整 id 或 @label，未发送」，不再静默挑第一个导致 @ 错人；完整 id / 唯一 label 仍可正常命中。
- 测试：`internal/subagent` 新增 `TestResolveTargetAmbiguousShortIDRejected`；e2e mock 不再依赖 `sub-` 前缀识别子任务。

## [v1.0.5] - 2026-12-27

### Added
- **主消息区「对话 / 轨迹」双视图（对齐 DSH）**：中心区域顶部新增页签「对话」（默认）与「轨迹」（记忆在 localStorage）。
  - **对话**：只显示干净的用户原话气泡（优先 `original_text`，旧数据回退从任务书解析 `【原话】`）+ 007 最终回复气泡（Markdown）、状态、时间、费用/token，以及 复制 / 查看轨迹 / 产物 / 协作群；不再把整段任务书和工具步骤铺在聊天里。运行中只显示一行「007 正在执行 + 当前动作」。
  - **轨迹**：执行细节视图 —— 任务书/输入（折叠）、工具步骤时间线（cmd/输出可展开）、最终输出（折叠）、费用/token、复制 / 步骤 / 产物 / 协作群；运行中内联显示实时步骤。
- `SessionRoundView` 新增 `original_text`：`SessionDetail` 从 `artifacts/<taskID>/original.txt` 读取任务书改写前的用户原话（路径安全校验 + UTF-8 校验，最多 4000 字），供对话页展示。
- 测试：`internal/agent` 新增 original_text 读取/缺失/路径穿越用例；`internal/gateway` 新增双视图标记与「对话页不再直接渲染 task_text」断言。

## [v1.0.4] - 2026-12-27

### Added
- **左侧会话列表按工作区分组（对齐 DSH）**：`SessionState`/`SessionBrief` 新增 `workspace` 字段；守护进程在任务开始时把会话所属工作目录写入会话状态（`WORKSPACE_DIR`，旧会话无字段时按 `DefaultWorkspace` 兜底）。WebUI 左侧按工作区目录分组显示（文件夹图标 + 会话数，可折叠，折叠状态记在 localStorage；搜索同时匹配工作区路径）。
- **「AGENT-协作区」常驻分组**：左侧底部独立 dock 固定显示，不随工作区列表滚动；全部子智能体会话（`origin=subagent`）归入该组（显示 label），空时显示占位提示，始终存在且置底。
- 测试：`internal/agent/session_workspace_test.go`（workspace 持久化/默认兜底/子会话字段）、`internal/gateway/ui_group_test.go`（分组/常驻置底标记）。

## [v1.0.3] - 2026-12-27

### Added
- **子智能体系统（阶段 13）**：`internal/subagent` 包（Manager / 文件持久层 / 协作群数据面）+ 进程内工具 `subagent` / `send_message` / `interrupt_agent` / `list_agents`（参数与返回对齐 DSH）。
  - `subagent{description,prompt}` 创建 continuable 后台子智能体（fresh：不继承父对话，默认后台，返回 `started subagent <childId>`）。
  - `send_message{agent_id,message}` 投递消息：运行中在步边界注入（steer），空闲唤醒新轮，已结算 child 自动冷恢复（返回 `message delivered to agent <id>`，不返回回复）。
  - `interrupt_agent{agent_id}` 只停当前轮、keepInbox、不等待、后代继续；`list_agents{scope}` 输出 `<id> [running|inactive] — <label>`（descendants 带 `parent= depth=`）。
  - 限制：`maxDepth` 默认 1（超出报 `subagent depth N exceeds maxDepth M`）、`maxActiveSubagents` 默认 8（每 root 树共享池，满直接拒绝 `ACTIVATION_LIMIT_REACHED`，不排队）；子执行走独立 goroutine + 子信号量，不占网关 3 车道。
  - 持久化：`data/subagents/tasks.json`（子任务表：child_id/parent_task_id/session_key/mode/provider/label/prompt/delegation_depth/seed_boundary/model_route/persona/tool_filter/status/stop_reason/created_at/completed_at…）、`inbox/<child>.json`、`groups/<root>.jsonl` + `.meta.json`、`pending.json`；子会话写入现有 sessions（`/sessions` 带 `parent_task_id/root_task_id/origin/mode/label/delegation_depth`）。
  - 结算（settlement）：活动结束 + inbox 空 + ownedChildren=0 → 向父任务投递 `Background subagent <id> finished/was stopped/… + Its closing message:` 通知；父忙 steer、父闲唤醒同会话新轮；父离线时落 `pending.json`。
  - 子工作区：`%WORKSPACE_DIR%\subagents\<parent_task_id>\<child_id>\`（同时作为执行 cwd 与 WorkDir，受 WORKSPACE_STRICT 围栏约束）。
- **协作群聊 UI + 后端（v1）**：
  - 每个主会话 root 任务一个协作群：成员=主智能体+全部后代（状态点/模型/token/耗时/嵌套 parent+depth）；点成员名进入该子会话详情。
  - 群输入框：不带 @ 发给主智能体（沿用同一 session_key 唤醒新轮）；`@子智能体` 走 send_message；label 优先、重名显示 `label · 短id`、支持 `@<id前6位>`、`@` 弹成员下拉、找不到成员 400 中文提示不发送、@ 已完成 child 冷恢复。
  - 事件流：`GET /groups/<root>`、`POST /groups/<root>/messages`、`POST /groups/<root>/members/<id>/interrupt`；`/events` SSE 新增 `type=group` 事件（带 `group_id/member_id/member_label/kind`：text/tool_call/tool_result/system/settle/status）；刷新后用持久记录重建。
  - WebUI 右侧新增「协作群」tab（成员列表 + 消息气泡 + 工具调用卡片（结果可折叠）+ 系统/结算消息 + @ 输入框）。
- **全能力继承**：子智能体使用独立 Agent（独立 task/session/上下文/子工作区），共享 007 本体的加密提示词（全量破甲）、7 个原生工具、131 条 registry 工具、L1-L3 懒加载与分诊、wiki 语义记忆（Ollama）、账本、forge/自进化数据；额外追加 `subagent:delegation` 运行时上下文与 continuable 委派提示。
- **账本子行带 parent_task_id**：`execution_ledger` / `expense_ledger` 新增 `parent_task_id` 列（旧库启动自动迁移），子智能体行自动写入父任务号；`Ledger.RegisterTaskParent` 供仅带 taskID 的模型费用记账回填。
- 配置项：`SUBAGENT_MAX_DEPTH`（默认 1）、`SUBAGENT_MAX_ACTIVE`（默认 8）。
- 测试：`internal/subagent`（深度/maxActive 池/结算/inbox steer 与 queue/中断 keepInbox/冷恢复/持久化重启/@ 匹配/群事件）、`internal/agent`（内置工具分发/steer 注入/ctx 中止/会话元数据）、`internal/config`（MODE 锁定/子智能体默认值）、`internal/ledger`（parent_task_id 迁移与写入）、`internal/gateway`（群聊路由与 SSE）、`cmd/super-agent`（mock LLM e2e：spawn 2 个子任务 → 结算 → send_message 续聊 → 群聊 @ → interrupt）。
- `verify-windows.ps1` 新增协作群接口 2 项检查（GET /groups/<root> 200；@未知成员 400 中文提示），总计 28 项全 PASS。

### Changed
- **破甲全局锁死**：运行时 `MODE` 固定归一化为 `unrestricted`（`config.Load` 忽略 .env/环境变量里的 MODE，`config.LockedMode` 唯一出口）；WebUI 无模式切换；`install-007.ps1` 的 `.env` 模板不再写 `MODE=`；`007-mode` 切换入口停用（`safe/unrestricted` 直接提示并 exit 1，不再改配置/重启服务）；safe 分支仅保留给单元测试直接构造。
- 影子模式（`SHADOW_MODE`）保持只记不跑：`handleInner` 的 tier0/direct/plan/route/任务书/元配置在 shadow 下全部跳过，直接走 `shadow_agent` 回执。

## [v1.0.2] - 2026-12-27

### Added
- 单文件安装器 `007Agent-Win-Setup.exe`（Inno Setup 6，`installer/007Agent-Win-Setup.iss`）：内嵌 `007Agent-Win-win64.zip` 与根 `install.ps1`，默认安装目录 `C:\sa007`、一次 UAC，向导可选工作区、工具范围（all/core）、Ollama + `qwen3-embedding:0.6b`、可留空的 `DEEPSEEK_API_KEY`，完成页默认勾选打开 WebUI；支持 `/VERYSILENT` 及 `/Tools` `/Workspace` `/SkipOllama` `/SkipService` `/SkipTasks` `/NoOpen` `/DeepSeekKey` 等自动化参数。
- `.github/workflows/release.yml` 在原有 zip 之后安装 Inno Setup、编译并随 Release 同时上传 `007Agent-Win-Setup.exe`；`README.md` / `PUBLISHING.md` 增加单文件安装器与资产说明。原有 zip 和一行式 `irm ... | iex` 保持不变。

## [v1.0.1] - 2026-12-27

### Added
- 阶段 10 工作区机制：`WORKSPACE_DIR`（Windows 默认 `C:\007-Workspace`，非 Windows 默认空=旧行为）、`WORKSPACE_STRICT`（默认 1：写/改/删只允许工作区 + `WORKSPACE_ALLOW` + 数据目录 `workspace`/`artifacts`）、`WORKSPACE_ALLOW`（`;` 分隔）、可选 `WORKSPACE_STRICT_READ=1`（读也受围栏）。
- 守护进程启动时建工作区目录并 `os.Chdir`；`internal/executor` 在 `req.Dir` 为空时默认用工作区；`internal/nativetools` 新增 `SetWorkspace` / `SetWorkspaceDataDir` / `SetWorkspaceReadStrict`，按真实路径前缀（含符号链接与悬空链接解析）拦截写/改越界，`bash` cwd 固定工作区并做 best-effort 词法越界检查（文档写明非 OS 级沙箱，`WORKSPACE_STRICT=0` 可关）。
- 安装脚本新增 `-WorkspaceDir`（install.ps1 / install-windows.ps1 / install-007.ps1 默认 `C:\007-Workspace`）：建目录、写入 `.env` 的 `WORKSPACE_DIR` 与 `WORKSPACE_STRICT=1`（已有非空值不覆盖）；`install.ps1` 新增 `-TaskPrefix` 透传；`.env` 模板与 `install/super-agent.env.example` 增补工作区键说明。
- 单测：`internal/config/workspace_test.go`、`internal/nativetools/workspace_test.go`、`internal/executor/workspace_test.go`（默认/解析、`..` 逃逸拒绝、绝对路径越界拒绝、白名单/数据目录放行、strict=0 放行、符号链接逃逸拒绝、读放开/严格读、bash cwd 与越界拦截）。
- `verify-windows.ps1` 新增工作区启动检查（隔离实例 `WORKSPACE_DIR` 建目录 + 日志 `workspace ready`），总计 26 项。

### Fixed
- Release 一行式安装持久目录 bug：`install.ps1` 原先解压到 `%TEMP%\007Agent-Win-<guid>` 并在装完删除，导致 `SUPER_AGENT_REPO_ROOT`、计划任务 wrapper 的 `cd /d`、registry 里指向仓库脚本的条目全部失效。现在解压暂存后部署到持久目录 `<InstallDir>\repo`（默认 `C:\sa007\repo`，幂等覆盖，不随临时目录删除），从 `<InstallDir>\repo\install-windows.ps1` 安装；`install-tasks.ps1` 显式传 `-WorkDir <InstallDir>\repo`；只清理 `%TEMP%` 暂存。实测隔离实例 `watchdog check: 105 checked, 105 ok, 0 broken`、`registry probe: 71 checked, 71 ok, 0 failed`。

## [Unreleased]

### Added
- 阶段 12：推荐工具六类归档——`推荐工具/推荐工具.md`（逆向/修改/游戏/编译/运环/系统 共 36 项清单 + 中文序号 ↔ Release 资产名对照 + tag 对照表）；6 个 `tools-*` Release（`tools-re-v1.0.0` / `tools-ce-v1.0.0` / `tools-game-v1.0.0` / `tools-build-v1.0.0` / `tools-runtime-v1.0.0` / `tools-sysinternals-v1.0.0`，36 个仅存储外层 zip）；GitHub Releases 服务端会剥离资产名里的中文，故资产 `name` 用 ASCII 前缀（`re-tools-N.zip` 等），中文原名写入 asset `label`（`逆向工具-N.zip` 等），本地留档文件仍用中文名；README 顶部新增「安装部署（最快上手）」：Windows 三种安装方式 + Linux（Debian 12）安装命令与未实机验证标注。
- 第 19 步第 5 批：注册表 73 → 84 条（+4 CLI：tesseract/magick/mpv/npm；+8 助手脚本条目；+1 /audit 入口 run-audit.sh）；install-toolchain.sh（公开源可重复安装脚本，版本钉死）。
- 第 19 步第 5 批：探针按 call_type 分流（cli 查命令/路径、service 查脚本文件、doc/sop/tool/mcp/data 不探针）；L2 ops 类拆成 ops.md + ops-2.md（每份 ≤25 行）。
- 第 13 步：分诊提示词带 72 条 compact 工具清单（冻结区）；费用按任务归属（task_id）；监工调用记费用；启动体检一行汇总；监工预审证据包（目标/参数核验）。
- 第 14 步（P0）：网关首封 3 秒防抖；inbox_queue 持久化队列 + (task_id, inbound_seq) 防重放；未验证工具先探针；水位超时自动重排 1 次；账本每日 03:30 热备；Fast(2)/Heavy(1) 双通道。
- 第 15 步：记忆自动备份（04:00 精炼后推私密库 memories/<server_id>/，默认关）。

### Fixed
- 第 14 步实测抓出的 fastSem 泄漏（第三条任务起不再处理）已修，加 TestSequentialThree 回归测试。
- 第 15 步验证抓出的 askpass 执行位与 remote userinfo 解析问题已修。

## [v0.1.0] - 2026-11-17

### Added
- Go 单文件骨架：`cmd/super-agent/main.go` + `go.mod`（module `007-super-agent`，go 1.22）。
- native direct mode：单静态二进制原生部署，无沙箱、无白名单，权限完整直通执行。
- build 脚本与环境说明随骨架一同入库，`go build ./cmd/super-agent` 即可产出可执行文件。
