# 007-super-agent

一个跑在一台服务器上的全能 Agent：收信、分诊、执行、记忆、记账，一个 Go 进程全包。没有 OS 级沙箱，只有一本账；**Windows 默认不启用工作区**（`WORKSPACE_DIR` 留空 = 不切 cwd、不做路径围栏，整机可用；需要时可用 `WORKSPACE_DIR` 显式开启）。

## 本仓库定位（Linux 主线）

本仓库是 **007 的 Linux 原版主线**。跨平台代码与 WebUI 已与 [`007Agent-Win`](https://github.com/ip9988001/007Agent-Win) **v1.0.15**（commit `7121370`）对齐；Windows 专属的安装器 / 服务 / 计划任务 / 工具配置箱由 `007Agent-Win` 发布，本仓库保留同一份源码（Linux 构建时由 build tag 自动排除 Windows 文件）。

Linux（Debian 12）一行式安装（拉 **最新 Release** 的 linux-amd64 二进制，内置 PROMPT_KEY）：

```bash
curl -fsSL https://raw.githubusercontent.com/ip9988001/007-super-agent/main/install-linux.sh | sudo bash
# 非交互 + 跳过 39 工具链：
curl -fsSL https://raw.githubusercontent.com/ip9988001/007-super-agent/main/install-linux.sh \
  | sudo DEEPSEEK_API_KEY=sk-... bash -s -- --skip-tools
```

`install-linux.sh` 选项：`--version <tag>`（默认 latest）、`--skip-tools`、`--skip-ollama`、`--no-service`、`--dry-run`。源码构建路线（需要 Go 1.26+）：`sudo bash deploy/install.sh`；或分步 `sudo bash deploy/deps.sh` → `go build -o super-agent ./cmd/super-agent`。

- 工作区**默认关闭**（`WORKSPACE_DIR` 留空 = 不切 cwd、不做路径围栏，整机可用；显式设 `WORKSPACE_DIR` 才启用）。
- v1.0.15 的功能在 Linux 侧同样可用：子智能体与协作群、对话/轨迹双视图、会话工作区分组、环境自检 `doctor` 与便携运行时自动补装、关灯主题、会话状态圆点/欢迎页、会话回复全文落库等。
- 工具配置箱里的 36 个推荐工具清单是 Windows 版；Linux 侧请用 `install-toolchain.sh` 的 39 工具清单。
- Linux 实机端到端（Debian 12）验证状态见 `STATUS.md` 阶段 25。
- 发布物（推 `v*` tag 自动构建）：`007-super-agent-linux-amd64`（单二进制）、`007-super-agent-linux-amd64-<tag>.tar.gz`（二进制 + `deploy/` + `install/` + `install-toolchain.sh` + README/CHANGELOG/LICENSE）、`007-super-agent-linux-amd64.sha256`、`RELEASE-LINUX.txt`；二进制内置 `PROMPT_KEY`（构建时由 GitHub Secret 注入）。

## 安装部署（最快上手）

**Windows（10/11/Server 64 位，管理员 PowerShell）**

1. **方式一（推荐）**：从 [Releases](https://github.com/ip9988001/007Agent-Win/releases/latest) 下载 `007Agent-Win-Setup.exe`，双击安装（只弹一次 UAC）。向导会问安装目录、工作区目录（**可留空**，默认不启用工作区）、工具范围（全部 39 项 / 仅核心 10 项）、是否安装 Ollama，以及 DeepSeek Key（**可留空**，装完到 WebUI 里填）。
2. **方式二（一行式）**：

   ```powershell
   irm https://raw.githubusercontent.com/ip9988001/007Agent-Win/main/install.ps1 | iex
   ```

3. **方式三**：下载 `007Agent-Win-win64.zip` 解压后：

   ```powershell
   powershell -ExecutionPolicy Bypass -File install.ps1
   ```

**Linux（Debian 12，root）**

```bash
git clone https://github.com/ip9988001/007Agent-Win.git && cd 007Agent-Win
sudo bash deploy/deps.sh   # 系统依赖 + Go 1.27.4 + Ollama/qwen3-embedding:0.6b，并调用根目录 install-toolchain.sh 装工具链
# 配 .env（模板 install/super-agent.env.example）：填 DEEPSEEK_API_KEY、PROMPT_KEY（源码构建必需）等真实值
sudo mkdir -p /etc/super-agent && sudo cp install/super-agent.env.example /etc/super-agent/.env
sudo chmod 600 /etc/super-agent/.env && sudoedit /etc/super-agent/.env
go build -o super-agent ./cmd/super-agent
# deploy/super-agent.service 内路径写死 /root/super-agent-007，按当前目录替换后安装
sudo sed "s#/root/super-agent-007#$(pwd)#g" deploy/super-agent.service | sudo tee /etc/systemd/system/super-agent.service >/dev/null
sudo systemctl daemon-reload && sudo systemctl enable --now super-agent
systemctl status super-agent --no-pager
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:6262/   # 200
```

> Linux 侧已通过 `GOOS=linux go build` 与 GitHub Actions（ubuntu-latest）的 `go test`；但上面这组 Linux 实机安装命令**尚未在原生 Linux 实机逐条验证**（命令取自仓库现有资产 `deploy/deps.sh`、`install-toolchain.sh`、`install/super-agent.env.example`、`deploy/super-agent.service`）。默认只监听 `127.0.0.1:6262`（`LISTEN_ADDR` 可改），WebUI 为 `http://127.0.0.1:6262/`，对外开放请走反向代理/防火墙。

---

> ## 铁律：没有 OS 级沙箱，一切可审计
>
> 007 假设你信任自己的工具。
> **没有 OS 级沙箱，没有工具白名单/黑名单，没有安全拦截。**
> 唯一保留的约束是账本：每一次调用、每一分钱花销都记下来，可查可审计。
> **能力不打折，账目不糊涂。**
>
> **工作区默认关闭**：`WORKSPACE_DIR` 默认空 = 不建工作区目录、不 `chdir`、不做路径围栏，进程 cwd 是哪就是哪，bash 可访问任意盘符，写/改无路径校验，整机可用（Windows 与 Linux 一致）。需要时可在 `.env` 里显式设 `WORKSPACE_DIR=<目录>`（并可配 `WORKSPACE_STRICT` / `WORKSPACE_ALLOW` / `WORKSPACE_STRICT_READ`）重新打开应用级「工作区」；它只是 best-effort 词法检查，**不是 OS 级沙箱**。

---

## 先说清楚：它不适合所有人

007 是给**自己有服务器、想让 Agent 放手干活**的人准备的。它跑在你的机器上，拥有完整权限，能删文件、能调工具、能花你的模型额度——这正是它的设计，不是 bug。

- 适合：你有一台常年在线的 Linux 服务器，想让一个 Agent 长期值守、自己长记忆、每一笔花费都有账。
- 不适合：想要处处受限、每步都要确认的助手，或者只想在笔记本上随手玩玩。

如果你不信任自己的工具，那就别用它。

---

## 007 是什么

一个跑在单台服务器上的全能 Agent：接任务、分诊、执行、记账、长记忆，一台机器全包。

- **一个进程干所有活**：网关收信、分诊定路、执行落地、看护巡检、记忆精炼，全部在同一个 Go 进程里，不用拼一堆服务。
- **DeepSeek 驱动，缓存优先**：上下文按缓存友好方式组织，命中缓存的 token 价格只有未命中的 **1/50**，成本先省下来，再谈能力。
- **部署极简**：Go 单静态二进制 + 环境脚本 + systemd 守护，不用 Docker、不依赖容器，拉下来就能跑。

## 支持的系统

| 系统 | 状态 |
| --- | --- |
| Linux（Debian 12） | 一等支持：部署脚本、systemd 守护、39 个工具一键安装都按 Debian 12 做的，已在真实服务器上跑通 |
| macOS | 核心可以交叉编译（darwin/arm64 已验证编得过），但没在真机上跑过；没有一键安装脚本，工具要自己装，守护进程用 launchd 或直接跑 |
| Windows（原生，Server/10/11 amd64） | 原生可用（L1–L3）：`install/install-007.ps1` 一键安装（39 工具清单）、`install/install-service.ps1` 注册 Windows 服务（开机自启 + 崩溃重启）、`install/install-tasks.ps1` 注册每日任务与心跳、`install/upgrade-rollback.ps1` 升级失败自动回滚；`verify-windows.ps1` 本地验收 26 项全绿（含工作区启动检查）。v1.0.1 引入工作区机制；**提交 8764fb9 起 Windows 默认不启用工作区**（`WORKSPACE_DIR` 默认空，整机可用；显式设置才启用，见下 `WORKSPACE_DIR` / `WORKSPACE_STRICT` / `WORKSPACE_ALLOW`），Release 一行式安装的仓库持久化到 `<InstallDir>\repo`。详见 `L3-REPORT.md`、`install/TOOLS-WINDOWS.md`。未在真机重启后验证自启恢复、Ollama 实装，见报告“未验证项” |

为什么是 Linux 优先：007 是按“常年在线的服务器”设计的——systemd 托管、每天凌晨定时精炼备份、工具链按 Debian 打包。Go 核心本身不依赖 Linux 特性；Windows 原生适配（L1–L3）已把执行层、安装、服务化、计划任务、升级回滚补齐，日常运维仍以 Linux 为主。

## 007 自带什么

装完就有 **39 个命令行工具**，一键安装脚本在 `install-toolchain.sh`（仓库根目录），版本钉死，全部走公开源，2026-11-18 在 Debian 12 测试机上逐个实测通过。另外注册表里还有 **9 个助手脚本 + 3 个 SEO 脚本 + 14 个 skill**，这些文件不在公开库里，见下面「公开库里有什么、没有什么」。

**抓取与浏览器（10）**：agent-reach 1.6.0、playwright 1.64.1、lightpanda 1.1.0-nightly、scrapling 0.5、httpx 0.28.1、yt-dlp 2026.10.21、curl 7.88.1、gh 2.103.2、camoufox 0.5.9、chrome-nosandbox（playwright chromium 封装）

**代码与审计（11）**：rea 6.8.0、codegraph 1.6.2、semgrep 1.182.1、ast-grep 0.51.0、trivy 0.76.1、gitleaks 8.30.1、bandit 1.9.4、pip-audit 2.10.1、ghidra 12.2、rg 13.0.0、git 2.39.5

**SEO 脚本（3）**：claude-seo、geo-seo-aeo、content-scorers（随 seo-toolkit 种子走，无独立版本号）

**设计（2）**：hyperframes 0.9.63、impeccable 4.7.0

**基础运行环境（13）**：python3 3.11.2、node v22.23.4、npm 10.9.9、uv 0.13.5、yarn 1.22.22、java Temurin 25.0.5、pandoc 2.17.1.1、ffmpeg 5.1.9、edge-tts 7.3.1、jq 1.6、tesseract 5.3.0、magick 6.9.11-60、mpv 0.35.1

**助手脚本（9）**：run-audit.sh（接 `/audit` 前缀）、cap-drift.sh、cap-scan.sh、chrome-cdp.sh、chrome-nosandbox、inventory.sh、inventory2.sh、link-selftest.cjs、totp.js

**Skill（14）**：长期能力 5 个——long-term（长期记忆）、adjudicator（裁决）、retrieval（检索）、migration（迁移）、forge（锻造）；工具型 9 个——agent-reach、browser-tools、edge-tts、github-get、hyperframes、impeccable、lightpanda、reverse-engineer-anything（逆向）、scrapling

另外：注册表里还有 31 条知识条目（67 篇能力文档、84 个品牌的设计资料、SEO 工具包），只读、不占执行位；另有 26 个 skill 只存档、不加载。lightpanda 是滚动 nightly，构建号钉不死。

## 公开库里有什么、没有什么

**有的**：Go 框架全部代码、宪法 34 条、工具总账（84 条）、三级索引、一键安装脚本（装 39 个上游工具）。

**没有的**：工具种子（`tools/`，933 个文件）不在公开库里。那是另一台机器上自带的文件：9 个助手脚本、SEO 工具包的脚本、14 个 skill 的文件、67 篇能力文档、84 个品牌的设计资料、30 个停用的扩展。种子只在私有构建里。

**对你的影响**：注册表里有 11 条可执行工具的入口指着种子里的文件——2 个 SEO 脚本（content-scorers、geo-seo-aeo）、claude-seo、run-audit.sh、cap-drift.sh、cap-scan.sh、chrome-cdp.sh、chrome-nosandbox、inventory.sh、inventory2.sh、totp.js；还有 13 个 skill 的文件也在种子里。没有种子时，启动自检会把这 11 条报成坏掉（`watchdog check` 里看得到），启动探针也会把它们从规划器清单里拿掉，模型没机会挑中它们。9 个助手脚本里的 link-selftest.cjs 是三号专属、已标不可用，只存档。

## 快在哪里：分诊 + 三级索引

多数 Agent 一上来就把全部工具说明塞进上下文，token 还没干活就先烧掉一半。007 反过来：

**1. 分诊先行：不需要工具的任务，零工具加载**

- 任务先进分诊：能直接答的直接答，不加载任何工具说明。
- 需要工具才走懒加载：类别 → 子类别 → 具体工具，一层一层取，最多 1–2 次模型调用定位到工具。
- 前缀规则 0 token 先行：固定指令直接命中，不花模型调用。

**2. 三级索引：一次派单的索引成本压到全量的约 1/13**

| 怎么做 | 实测 token |
| --- | --- |
| 全量读 67 个能力文档 | 约 26,601 |
| 走三级索引，一次典型派单 | 约 2,003 |
| **省下的倍数** | **13.3 倍** |

索引分三层，每份都有行数上限，加载时只取需要的那几份，上下文永远不会被索引撑爆：

| 层 | 内容 | 实测 |
| --- | --- | --- |
| L1 总览 | 工具总览，常驻 | 214 token |
| L2 分类 | 每类一条工具一行，分两份 | 766 / 525 token |
| L3 详情 | 单个工具的完整用法 | 单份上限 700 token |

上限不是估算，是用 **DeepSeek 官方 tokenizer.json 实测**出来的。索引里没有的工具，分诊不会编造——模型编不出 `tool_id`，因为它根本看不到不存在的工具。

## 稳在哪里：网关 + 监工

**网关：信来了就接住，崩了也不丢**

- 60 秒合并窗口：同一任务的重复来信合并成一次处理，不重复干活。
- `(task_id, inbound_seq)` 去重：同一封信无论来几次，只处理一次。
- 先落盘再回执：信先写进账本数据库，写不进就报错不回执，绝不“收了信却没记账”。
- 崩溃重启能重放：重启后自动把未处理完的信捞回来接着做，实测 kill 掉进程再启动，同一任务的分诊记录不多不少正好 1 条。
- 快慢双车道：短任务走快车道，长任务（>30 秒）转重车道，短任务不等长任务。

**监工 Advisor：只审三个关口，不该管的不管**

- 只在三个关口介入：不可逆动作执行前、长任务分片后、交活前。
- 证据包随身带：每次审查都附上拟执行的命令、目标和上下文（≤3,000 token），不凭空审。
- 最多打回 2 轮：第 3 次仍不通过就直接判停，不无限扯皮。
- 监工自己的花费也进账：每一次审查调用的模型、token、费用都记进账本，监工本身也可审计。

**执行：30 秒内一定有回音**

- 30 秒内能做完的直接做完返回；超过 30 秒的转后台，30 秒内先回一个执行句柄，绝不让调用方干等。
- 超时有硬上限（1,800 秒），超时杀进程组，不留僵尸。
- 环境缺失直接报错：HOME、PATH 等关键环境变量缺了就明确拒绝，不带病执行。

## 记得住：记忆系统

Agent 的价值一半在记忆。007 的记忆不是外挂，是框架自己长的：

- **L1 日志框架内直记**：每一封来信、每一次执行，框架代码直接写进当日 L1 日志，不靠事后扫文件补记，不会漏。
- **每天凌晨精炼进 wiki**：前一天的 L1 由模型提炼成结构化知识，写进 wiki，L1 只保留最近 7 天（默认北京时间 04:00）。
- **换页 50:1**：任务内会话水位超过 300,000 token，由 deepseek-flash 写摘要（≤6,000 字符）压进 carryover/ 文件链接着走，上下文不断，成本不炸；摘要失败 2 次降级为最近 6 轮原文，失败绝不杀任务；每任务最多翻新 2 次（SESSION_ROLLOVER_TOKENS 可覆盖阈值）。
- **跨任务读缓存**：同一个文件被不同任务反复读时，第一次读完把压缩输出存盘（data/cache/file-read-cache.json），以后任务读到没变过的文件直接用缓存、不跑读工具；命中条件是修改时间 + 大小 + sha256 三者全对，文件改了就失效重读；凭证路径永不缓存。
- **召回有上限**：一次最多取 3 条，每条 ≤240 字符，记忆进上下文永远可控，不会越 Recall 越贵。
- **精炼完自动备份**：新增、改动的记忆文件可自动推送备份（默认关闭，自行开启），记忆丢不了。

## 算得清：账本 ledger.db

- 6 张表：分诊指标、索引指标、执行账本、费用账本、队列水位、收信队列。
- 费用按**整数毫分**记账，没有浮点误差，多少就是多少。
- 缓存命中价是未命中的 **1/50**：命中 20 毫分 / 百万 token，未命中 1,000 毫分 / 百万 token，输出 4,000 毫分 / 百万 token（非峰时，峰时 ×2）。
- 每笔费用都带任务号：哪次调用、哪个任务、命中还是未命中，全都能对上账。
- 账本每天 03:30 自动备份，保留最近 7 天。

第一次真实端到端跑通：6 次模型调用，总共 **11 毫分（¥0.011）**——分诊、执行、监工、精炼全走真实模型，不是桩。

## 子智能体与协作群（v1.0.3）

007 支持像 DSH 一样的子智能体：主智能体通过 `subagent` 工具创建后台独立干活的 continuable 子智能体，WebUI 每个主会话有「协作群」实时显示所有成员的动作。

- **四个内置工具**（进程内执行，`tool_id` 直接用名字，`inputs` 按位置传字符串）：
  - `subagent` — `["<简短描述/标签>", "<完整任务提示词>"]`，创建后台子智能体，返回 `started subagent <childId>`（fresh：不继承父对话）。
  - `send_message` — `["<agent_id>", "<消息>"]`：运行中在步边界注入（steer）；空闲开启新轮；已结算子智能体自动冷恢复。只返回 `message delivered to agent <id>`。
  - `interrupt_agent` — `["<agent_id>"]`：只停当前轮、保留 inbox、不等待、后代继续。
  - `list_agents` — `[]` / `["children"]` / `["descendants"]`：输出 `<id> [running|inactive] — <label>`。
- **限制与配置**：`SUBAGENT_MAX_DEPTH`（默认 1，子智能体只能再拆一层）、`SUBAGENT_MAX_ACTIVE`（默认 8，每 root 任务树共享名额池，满了直接拒绝不排队）。子执行使用独立 goroutine + 子信号量，不占网关 3 车道。
- **全能力继承**：子智能体与 007 本体共享同一套加密提示词（全量破甲）、7 个原生工具、registry 全部工具、L1-L3 懒加载、wiki 语义记忆、账本与 forge 数据；只换独立 task/session/上下文与独立子工作区（启用了 `WORKSPACE_DIR` 时为 `%WORKSPACE_DIR%\subagents\<parent_task_id>\<child_id>\`，默认未启用时回落到 `data\workspace\subagents\<parent_task_id>\<child_id>\`），并追加 `subagent:delegation` 上下文。
- **结算通知**：子智能体活动结束 + inbox 空 + 直属子智能体都结算后，自动向父任务投递 `Background subagent <id> finished …` + `Its closing message:`；父忙 steer、父闲唤醒同会话新轮。
- **持久化与冷恢复**：`data/subagents/tasks.json`（子任务表）、`inbox/`、`groups/`、`pending.json`；子会话出现在 `/sessions` 并带 `parent_task_id / origin=subagent / mode / label / delegation_depth`。
- **协作群 UI**：主会话轮次卡片点「协作群」→ 左侧成员列表（主+后代，状态/模型/token/耗时，点名字进入子会话），右侧消息流（文本气泡 + 工具卡片 + 系统/结算消息），底部输入框：默认发给主智能体，`@` 弹出成员下拉（重名显示 `label · 短id`，也支持 `@<id前6位>`）；找不到成员会中文提示且不发送。
- **后端接口**：`GET /groups/<root>`、`POST /groups/<root>/messages {text}`、`POST /groups/<root>/members/<id>/interrupt`；SSE `/events` 新增 `type=group` 事件（`group_id / member_id / member_label / kind`）。
- **破甲锁定**：运行时 `MODE` 全局固定为 `unrestricted`（全量破甲），不再有 safe / 未破甲模式；`.env` 里的 `MODE` 会被忽略，`007-mode` 仅能查看、切换入口已停用。

## 左侧会话列表：按工作区分组（v1.0.4）

WebUI 左侧会话列表对齐 DSH 的工作区视图：

- **按工作区目录分组**：每个会话记录所属工作目录（任务启动时写入；旧会话按默认工作区兜底），左侧以文件夹分组显示（组名取目录名、悬浮显示完整路径），可折叠（状态记在浏览器 localStorage），搜索会同时匹配工作区路径 / 会话标题。默认未启用 `WORKSPACE_DIR` 时该目录为 `data\workspace`（所有会话归一组）。
- **AGENT-协作区**：固定在左侧底部的独立分组（常驻，不随工作区列表滚走），所有子智能体会话（`origin=subagent`）都归在这里，空时也保留该分组并显示占位提示。

## 对话 / 轨迹双视图（v1.0.5）

主消息区顶部对齐 DSH 分为两个页签（默认「对话」，选择会记在浏览器 localStorage）：

- **对话**：只显示用户原话气泡与 007 的最终回复气泡（Markdown）、状态与费用，干净可读；底部按钮可「复制 / 查看轨迹 / 产物 / 协作群」。运行中只显示一行「007 正在执行 + 当前动作」，不铺开工具细节。
- **轨迹**：执行细节 —— 任务书/输入（折叠）、工具步骤时间线（命令、退出码、输出可展开）、最终输出（折叠）、费用/token 与产物入口。运行中内联显示实时工具步骤。

用户原话优先读 `artifacts/<taskID>/original.txt`（任务书改写前原文）；旧会话没有该文件时从任务书的 `【原话】` 段回退解析。

## 环境自检与自动补装（v1.0.7）

- **环境变量大小写无关**：Windows 的 `Path` / `PATH` / `path` 都能正确识别；Unix 下也会回退查找并给子进程补规范大写 `PATH`；PATH 真缺失时用系统默认路径兜底，Windows `USERPROFILE` 缺失时可由 `HOME` / `HOMEDRIVE+HOMEPATH` 回退。
- **原生工具保底**：环境自检只挡真正要起外部进程的命令；进程内 `read/ls/edit/find/grep` 不依赖 shell，外部环境再异常也能用。
- **`super-agent doctor`**：真实能力探测（子进程 `echo`、原生 `ls`、工作区可写、Git Bash / Python / Node），支持 `--json`、`--fix`；守护进程启动时自动跑一次并写日志。WebUI 侧栏「环境自检」可查看状态并一键自动修复。
- **缺运行时自动补装**：执行 `.sh` / `.py` / `.js` 或 bash/python/node 命令时若缺运行时，自动从固定 allowlist 下载官方便携版（Git Bash / Python / Node）到 `<DataDir>\tools\<组件>\<版本>`，校验 SHA-256、验活 `--version` 后立即继续执行原命令；不改系统 PATH、不需要管理员。并发只下载一份，失败有冷却与中文提示（代理/手动放置目录）。
- **接口**：`GET /env/doctor` 返回自检报告；`POST /env/repair` 后台自动补装缺失组件；SSE `/events` 新增 `type=env` 进度事件。

## 界面主题：开灯 / 关灯（v1.0.8）

右上角新增主题按钮：

- 浅色模式显示 🌙（鼠标悬浮提示「关灯（全黑背景）」），点击切换到全黑背景；
- 全黑模式页底 `#000`、面板 `#050505`、卡片 `#0b0b0b`，文字/边框/遮罩/表格/diff 同步适配；按钮变为 ☀️（「开灯（恢复浅色背景）」）；
- 选择保存在浏览器 `localStorage.theme`，刷新后保持；`<head>` 首屏前内联应用，不会先白闪再变黑。

## 会话状态圆点与新会话欢迎页（v1.0.9）

- **会话卡片状态圆点**（左侧列表）：
  - 🟢 绿色：最新消息还没查看（未读）
  - ⚪ 白色：已查看
  - 🔴 红色：最近一轮出现报错/中止
  - 🔵 蓝色（呼吸）：正在执行任务（主会话与子智能体会话都支持）
  - 优先级：执行中 > 报错 > 未读 > 已读；打开会话、结果到达时正在看当前会话、切回标签页，都会自动标记已读（`POST /sessions/<key>/read`）。
- **新会话欢迎页**：空会话/新会话显示 007 Logo、自我介绍欢迎语、按类别罗列的完整能力清单（含破甲/全能力模式），以及红黄绿循环变色、逐字出现消失的「您的007已就绪！正在静候您的任何指令！」（30px 大字）。

## 工具配置箱（v1.0.11）

WebUI 右上角齿轮按钮 `⚙` →「工具配置箱」（纯脚本功能，不经过模型）：
- 自动检测 Release 备份的 **36 个推荐工具**（逆向 11 / 修改 3 / 游戏 9 / 编译 5 / 运环 4 / 系统 4）是否已部署、是否可正常调用：
  - 已部署且可调用 / 随套件可用（如 SysinternalsSuite 内含的 Process Explorer / ProcDump / Process Monitor）/ 库或源码已部署 / 未安装 / 异常 / 安装包已下载。
  - 检测位置：007 管理目录 `<DataDir>\tools_recommended\<分类>\<id>`、系统已装目录/PATH（含 Ghidra、JDK25/21、7-Zip、VS Build Tools、Windows SDK/WDK、Cheat Engine、Sysinternals 等）、已有工具根目录。
  - 验活：能跑的跑版本命令（java/python/nasm/innoextract/gcc 等）；其余按文件存在 + PE 头（MZ）校验；库/源码检查部署目录非空。
- 每个工具都明确标注「是什么 / 有什么功能 / 用途」三行说明（36 项全部内置）。
- 缺失项可单项「下载安装」或「一键补齐缺失（便携工具）」：按 Release 资产下载并校 SHA-256 → 自动解压（zip / 7z / rar）→ 部署到 `<DataDir>\tools_recommended\<分类>\<id>` → 验活 → 注入 007 进程 PATH 可直接调用。
- **安装器类**（JDK 21、7-Zip、Cheat Engine 7.7、VS Build Tools、Windows SDK、WDK 共 6 项）：
  - 单项可点「下载并安装」（静默安装，需要管理员/服务权限）或「仅下载」（只保存安装包，不需要管理员）；已下载后显示「安装」按钮。
  - 底部「一键安装全部（含安装器）」会按顺序处理所有缺失项（含安装器静默安装；VS Build Tools / SDK / WDK 体积大、耗时较长）；未提权时会提示使用一键全装 bat。
- **一键全装脚本（一次 UAC）**：安装完成后安装根目录有 `install-all-tools.bat` 与 `install-all-tools.ps1`（Release zip 的 `install/` 目录也有）。双击 `install-all-tools.bat` 只需授权一次 UAC，脚本会自动定位 super-agent.exe / 数据目录 / 环境配置并执行 `toolbox install --all`，下载安装部署全部 36 个工具；`-CheckOnly` 只做检测。
- CLI（可脚本化）：`super-agent toolbox check [--json] [--env-file FILE]`；`super-agent toolbox install <id...> [--missing|--all] [--download-only] [--env-file FILE] [--json]`。
- 接口：`GET /toolbox/check`；`POST /toolbox/install`（`{"ids":[...]}` 或 `{"all_missing":true}`）；SSE `type=toolbox` 实时进度。
- 网络：下载走 GitHub Release；若机器访问 GitHub 需要代理，在 `super-agent.env` 加入 `HTTPS_PROXY` / `HTTP_PROXY`（例如 `http://127.0.0.1:10808`）与 `NO_PROXY=127.0.0.1,localhost,::1` 后重启服务，再点下载即可。

## 会话回复长度（v1.0.14）

- 会话 `Reply` 全文落库并在 WebUI 完整展示，不再按 2000 字截断；`TaskText` 落库上限 8000 字。
- 旧会话若历史里只存了前 2000 字，但 `artifacts/<taskID>/reply.md` 保留全文，会话详情会自动优先展示 `reply.md` 全文（无需迁移）。
- 喂给模型的会话上下文重放仍单独截断为每轮 2000 字，并注明“完整内容见该轮产物”，避免长回复把上下文撑爆，也避免模型误以为后续内容丢失。

## 仓库结构

```
cmd/super-agent/     主程序：网关 + 分诊 + 执行 + 看护 + 记忆，一体启动
cmd/*-verify/        各模块的独立验证程序（影子试跑、端到端回放）
internal/
  config/            环境变量加载（只记键名，不记值）
  gateway/           收信、合并、去重、重放、快慢双车道
  registry/          工具总账：注册、可用性探测、索引读写
  triage/            Tier-0 前缀分诊 + Tier-1 模型分诊
  memory/            L1 日志、wiki、召回、换页、每日精炼
  executor/          直接执行、后台句柄、超时杀组、监工接线
  advisor/           监工：三关口审查、证据包、打回上限
  llm/               DeepSeek 客户端、缓存分区、费用换算
  ledger/            SQLite 账本：6 张表、整数毫分、WAL
  watchdog/          每日巡检、账本备份、记忆精炼调度
  backup/            记忆自动备份（精炼后推送，默认关闭）
step1/               宪法 34 条、工具总账、三级索引等静态家底
```

## 快速开始

```bash
git clone https://github.com/ip9988001/007-super-agent.git
cd 007-super-agent

# 1. 配密钥：建一个 .env，只写这一行
#    DEEPSEEK_API_KEY=你的 DeepSeek API Key
#    （.env 绝不进仓库）

# 2. 编译：Go 1.26，单静态二进制
go build -o super-agent ./cmd/super-agent

# 3. 启动：Linux 上建议用 systemd 托管，监听本地端口收信
./super-agent
```

启动后先看三行日志，确认都就绪：

```
llm ready: model=deepseek-flash
advisor ready: model=deepseek-reasoner
refine loop started: daily 04:00 Beijing
```

## Windows 原生部署（管理员 PowerShell）

不再需要 WSL2。Windows 原生适配按 L1（编译/执行层）→ L2（安装/工具）→ L3（服务化/计划任务/升级回滚）完成，细节见 `L2-REPORT.md`、`L3-REPORT.md`、`install/TOOLS-WINDOWS.md`。

### 单文件安装器（Release：`007Agent-Win-Setup.exe`）

v1.0.2 起，Release 除 `007Agent-Win-win64.zip` 外还提供单文件安装器 `007Agent-Win-Setup.exe`（Inno Setup 6 构建，内嵌同一份 zip 与 `install.ps1`）。适合直接双击安装，不需要手敲 PowerShell 命令。

1. 从 [Releases](https://github.com/ip9988001/007Agent-Win/releases/latest) 下载 `007Agent-Win-Setup.exe`，双击运行；Windows 10/11/Server 64 位。UAC 只弹一次：安装器以管理员权限运行，后续 `install.ps1 -NoElevate` 子进程继承权限，不再弹 UAC。
2. 向导选项：
   - **安装目录**（Inno 默认目录页）：默认 `C:\sa007`；组件在 `<InstallDir>\bin\super-agent.exe`，持久仓库在 `<InstallDir>\repo`。
   - **工作区目录**：**默认留空 = 不启用工作区**（整机可用）；填写时才传给 `-WorkspaceDir` 并启用围栏。
   - **工具范围**：`全部工具（39 项，推荐）`（默认）或 `仅核心工具（10 项）`，分别对应 `-Tools all` / `-Tools core`。
   - **Ollama + qwen3-embedding:0.6b**：复选框默认勾选；取消勾选传 `-SkipOllama`。
   - **DEEPSEEK_API_KEY**：密码输入框，**可留空**；留空时传 `-SkipKeys`，安装器写入占位 `sk-placeholder-set-in-webui`，装完到 WebUI 设置里填并重启服务即可。
3. 点 Install 后会弹出**可见的 PowerShell 窗口**，显示所选工具（全部 39 项或核心 10 项）与 Ollama（如勾选，约 2GB+）的下载/安装进度：请在该窗口查看进度，**不要关闭**，等它自动结束回到向导。退出码非 0 时安装器弹出错误，不显示完成页。
4. 完成后完成页的「打开 007 Agent WebUI」复选框**默认勾选**，点 Finish 会打开 `http://127.0.0.1:6262/`；若用了 `/SkipService`，不会显示打开选项，完成页会提示手动启动。

静默/自动化安装（e2e 或批量部署）：

```powershell
.\007Agent-Win-Setup.exe /VERYSILENT /SUPPRESSMSGBOXES /NORESTART `
  /DIR=C:\sa007 /Tools=core `
  /SkipOllama /NoOpen
```

自定义参数：`/Tools=core|all`、`/Workspace=<dir>`、`/SkipOllama`、`/SkipService`、`/SkipTasks`、`/TaskPrefix=<prefix>`、`/Listen=<addr>`、`/ToolsDir=<dir>`、`/DataDir=<dir>`、`/EnvFile=<path>`、`/PlaywrightDir=<dir>`、`/NoOpen`、`/DeepSeekKey=<key>`。`/DeepSeekKey=` 会出现在进程命令行里，日常安装优先用向导密码框或在 WebUI 里填写；静默且不传 key 时安装器自动按留空处理（写占位）。安装器复用 `install.ps1` 的持久仓库部署、工具安装、Ollama、服务、计划任务与就绪探测；**不注册 Inno 卸载器**（服务与计划任务由项目脚本管理），卸载用 `install\install-tasks.ps1 -Uninstall`、`install\uninstall-service.ps1`，再清理安装目录/数据目录。

### 一行式安装（Release 预编译版：免 Go / 免 Git / 免 PROMPT_KEY）

前置：Windows 10/11（或 Server）64 位、联网、管理员 PowerShell（非管理员时脚本会自己弹 UAC 提权；不能提权时加 `-NoElevate`）。不需要装 Go / Git，也不需要配置 `PROMPT_KEY`。

```powershell
# 如用其它 GitHub 用户名/组织名，可替换 URL 里的 owner，并在调用 install.ps1 时传 -Repo
irm https://raw.githubusercontent.com/ip9988001/007Agent-Win/main/install.ps1 | iex
```

本地 / 离线安装（下载 `007Agent-Win-win64.zip` 并解压后）：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\install.ps1 -ReleaseZipPath .\007Agent-Win-win64.zip
# 或者直接在解压目录里跑（自动复用 bin\super-agent.exe，不调用 go build）
powershell -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -Tools core
```

`install.ps1` 流程：UAC 自提权 → 取 Release 包（`api.github.com/repos/<Repo>/releases/latest` 里找 `007Agent-Win-win64.zip`，未命中回退 `https://github.com/<Repo>/releases/download/v1.0.0/007Agent-Win-win64.zip`；也可用 `-ReleaseZipUrl` / `-ReleaseZipPath` 指定）→ 解压到 `%TEMP%\007Agent-Win-<guid>` 暂存 → 部署到**持久仓库目录 `<InstallDir>\repo`**（默认 `C:\sa007\repo`，幂等覆盖，不随临时目录删除）→ 调 `<InstallDir>\repo\install-windows.ps1`（组件 + 数据种子 131:131 + `.env` 模板 + 工作区目录 + 工具，自动复用预编译 `bin\super-agent.exe`）→ 写 `.env` 密钥（不打印值）→ Ollama + `qwen3-embedding:0.6b` → 注册服务 → 注册计划任务（`-WorkDir <InstallDir>\repo`）→ 等 `http://127.0.0.1:6262/` 返回 200 → 只清理 `%TEMP%` 暂存，保留 `<InstallDir>\repo`。

持久 repo 目录（v1.0.1 修复）：`<InstallDir>\repo` 是 Release 安装的仓库根，里面有 `tools/`、`install/`、`install.ps1`、`install-windows.ps1`、`RELEASE-WIN64.txt` 等。计划任务 wrapper 的 `cd /d`（`install-tasks.ps1 -WorkDir`）、`SUPER_AGENT_REPO_ROOT`、registry 探针引用的仓库脚本（`tools/scripts/*.sh`、`tools/lean-ctx` 等）全部指向这个持久目录；v1.0.0 曾指向 `%TEMP%` 临时解压目录，装完即被删除导致任务与探针 broken。重装/升级会清空并用新包内容覆盖 `<InstallDir>\repo`，不碰数据目录。

密钥处理：

| 键 | Release 版行为 |
| --- | --- |
| `PROMPT_KEY` | Release 构建时已用 `-ldflags "-X 007-super-agent/internal/prompt.builtinPromptKey=..."` **内置进 `super-agent.exe`**，安装后无需配置；仅当显式传 `-PromptKey` 或环境已有 `PROMPT_KEY` 时才写入 `.env`（环境变量优先于内置值）。`.env` 模板里这一行默认是注释。 |
| `DEEPSEEK_API_KEY` | 优先级：`-DeepSeekApiKey` 参数 > `$env:DEEPSEEK_API_KEY` > 交互输入（交互终端且未 `-SkipKeys`）> `.env` 已有真值 > 占位 `sk-placeholder-set-in-webui`。占位值能过非 shadow 启动校验；真正调用模型前可在 WebUI「设置」里换成真 key 并重启服务。 |

Bootstrap 参数（全部可覆盖，默认 C: 标准位置）：

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-Repo` | `ip9988001/007Agent-Win`（fork 可用 `-Repo` 覆盖） | GitHub 仓库 `owner/repo` |
| `-ReleaseZipPath` / `-ReleaseZipUrl` | 空 | 本地 zip / 指定下载地址（本地测试、离线、镜像） |
| `-InstallDir` / `-ToolsDir` | `C:\sa007` / `C:\tools` | 组件目录 / 工具根目录（持久仓库在 `<InstallDir>\repo`） |
| `-DataDir` / `-EnvFile` | `%ProgramData%\super-agent\data` / `%ProgramData%\super-agent\.env` | 数据目录 / 配置文件 |
| `-WorkspaceDir` | 空（不启用工作区） | 007 工作区目录：显式给值时建目录并写入 `.env` 的 `WORKSPACE_DIR`（已有 `WORKSPACE_DIR` 不覆盖）；留空时不建目录、不写 `WORKSPACE_DIR`/`WORKSPACE_STRICT`，整机可用 |
| `-TaskPrefix` | `sa007` | 计划任务名前缀（隔离测试可用临时前缀，测完用同前缀 `install-tasks.ps1 -Uninstall`） |
| `-Tools` | `all` | `all`（39 项）或 `core`（10 项） |
| `-SkipOllama` | 关 | 跳过 Ollama（≈2GB 下载）与 `qwen3-embedding:0.6b` pull |
| `-OllamaDir` / `-OllamaModelsDir` | `%LOCALAPPDATA%\Programs\Ollama` / `%ProgramData%\super-agent\ollama-models` | Ollama 目录 |
| `-PlaywrightDir` | `%LOCALAPPDATA%\ms-playwright` | Playwright 浏览器目录 |
| `-DeepSeekApiKey` / `-PromptKey` | 空 | 直接传密钥（不打印）；`-PromptKey` 只在要覆盖内置 key 时用 |
| `-SkipKeys` | 关 | 不交互询问密钥（DEEPSEEK 缺省写占位 `sk-placeholder-set-in-webui`） |
| `-SkipService` / `-SkipTasks` | 关 | 跳过服务注册 / 计划任务注册 |
| `-NoElevate` | 关 | 不弹 UAC 自提权，以当前权限安装 |
| `-Interactive` / `-NonInteractive` | 自动按终端判定 | 强制交互 / 非交互 |
| `-DryRun` | 关 | 只预演（本地 zip 会解压并调用 `install-007.ps1 -DryRun`） |
| `-Listen` | 空（沿用 `.env` 的 `LISTEN_ADDR`，默认 `127.0.0.1:6262`） | 覆盖监听地址并用于就绪探测 |

Release 包 `007Agent-Win-win64.zip` 内容（顶层目录 `007Agent-Win-win64/`）：

- 仓库跟踪文件快照（`git archive HEAD`，不含 `.git`）；
- `bin/super-agent.exe`（Windows amd64 预编译，ldflags `-s -w -X 007-super-agent/internal/prompt.builtinPromptKey=$env:PROMPT_KEY` 注入内置 key；仓库若含可选 `cmd/ctxread` 则同时带 `bin/ctxread.exe`）；
- `RELEASE-WIN64.txt`：version / tag / commit / built_at / `builtin_prompt_key=yes|no`（不含 key）。

Secret `PROMPT_KEY` 未配置时构建仍成功，但 `builtin_prompt_key=no`：此时与源码构建一样需要自己设 `PROMPT_KEY`（环境变量或 `.env`）。

### 工作区（WORKSPACE_DIR / WORKSPACE_STRICT / WORKSPACE_ALLOW）

阶段 10 引入了工作区机制；**当前默认关闭**（提交 `8764fb9` 起）：`WORKSPACE_DIR` 默认空 →
- 不 `MkdirAll` / 不 `os.Chdir`，进程 cwd 是哪就是哪；
- 不注入 `nativetools` 路径围栏（写/改/删与 bash 不做路径校验），bash 可访问任意盘符；
- `executor` 在 `req.Dir` 为空时不覆盖默认目录（继承进程 cwd）；
- 安装脚本默认不写 `WORKSPACE_DIR` / `WORKSPACE_STRICT`，Inno 向导工作区页默认留空。

需要收窄范围时，在 `.env` 显式写 `WORKSPACE_DIR=<目录>` 才启用下表的行为：

| 键 | 默认值 | 说明 |
| --- | --- | --- |
| `WORKSPACE_DIR` | 空（不启用工作区，整机可用） | 显式给目录才启用：安装参数 `-WorkspaceDir` 或 `.env`；`WORKSPACE_DIR` 进程环境变量优先于 `.env` |
| `WORKSPACE_STRICT` | `1`（true） | 仅在 `WORKSPACE_DIR` 非空时生效：`1/true/on` 写/改/删只允许落在工作区、`WORKSPACE_ALLOW` 与数据目录 `data\workspace`、`data\artifacts`；`0/false/off` 关闭围栏（仍保留工作区作为默认目录） |
| `WORKSPACE_ALLOW` | 空 | 额外允许读写的目录，`;` 分隔（如 `D:\my-project;C:\Users\me\work`）；数据目录下的 `workspace`、`artifacts` 自动放行 |
| `WORKSPACE_STRICT_READ` | 空（false） | 可选更严模式：`1` 时 `read/ls/find/grep` 也不许越出工作区与白名单；默认读放开 |

行为（仅当显式启用 `WORKSPACE_DIR` 时）：

- **启动**：`os.MkdirAll(WORKSPACE_DIR)` + `os.Chdir(WORKSPACE_DIR)`（失败只记日志不 fatal），注入原生工具路径围栏与执行器默认目录；日志有 `workspace ready: dir=... strict=...`。默认关闭时 `setupWorkspace` 直接返回，日志不出现该行。
- **原生工具默认目录**：`executor` 在 `req.Dir` 为空时用工作区；`read/write/edit/find/ls/grep/bash` 的相对路径基准都是工作区（`dir` 为空或严格模式下越出允许根时回落到工作区）。默认关闭时 `req.Dir` 为空就继承进程 cwd。
- **写/改围栏**（`write` / `edit`）：对目标路径做逐级符号链接解析（`EvalSymlinks` + 悬空链接处理）后比较真实路径前缀，防 `..` 逃逸、绝对路径越界、符号链接逃逸；越界返回中文错误 `workspace: 路径超出工作区（WORKSPACE_STRICT=1 仅允许写 <WORKSPACE_DIR> 及 WORKSPACE_ALLOW）: ...`。
- **读**：默认放开（旧行为），但检测逻辑照常计算真实路径；打开 `WORKSPACE_STRICT_READ=1` 后同样按真实路径前缀拦截。
- **bash**：`cmd.Dir` = 工作区；严格模式下对命令串做 **best-effort 词法检查**——明显越界的盘符绝对路径 / UNC / MSYS 绝对路径（`/c/...`、`/etc/...`）/ `..` 上跳 / `~` 会拒绝（`/dev/null` 等设备、URL、管道、循环、`echo`、相对路径不误伤）；`WORKSPACE_STRICT=0` 可关。默认关闭时不做词法检查、`cmd.Dir` 继承进程 cwd。
- **边界（如实说明）**：这是应用层的 best-effort 围栏，**不是 OS 级沙箱**。bash 的变量展开（`$env:TEMP`、`%TEMP%`、`$HOME`）、脚本内部计算出的路径、子进程自己 `chdir`、二进制程序自己的文件访问都检查不到；需要强隔离请用独立用户/虚拟机/容器。写/改围栏对原生 `write`/`edit` 工具可靠，bash 里的写操作只靠上述词法检查兜底。
- **默认关闭的副作用**：子智能体目录 / 会话分组回落到 `data\workspace`（v1.0.0 旧行为）；产物仍落 `data\workspace\<taskID>`、`data\artifacts\<taskID>`（本来就是绝对路径，不依赖围栏放行）。

### 源码安装（克隆仓库 + Go 1.26+）

前置：Windows 10/11（或 Server）64 位、**管理员 PowerShell**、**Go 1.26+**（源码克隆里没有预编译 exe，`install-windows.ps1` 会本地 `go build`；除非你把编译好的 exe 放到仓库 `bin\super-agent.exe` 或传 `-PrebuiltExe`，此时不调用 go build、不需要 Go）；有 `git` 用 `git clone`，没有 `git` 就在 GitHub 页面 **Download ZIP** 解压（下面的 `git clone` 一步换成解压即可）。源码构建**必须**在 `.env` 里设置 `PROMPT_KEY`（内置 key 只存在于 CI 用 Secret 构建的 Release exe 里）。

```powershell
git clone <仓库地址> win-007
cd win-007

# 0. （可选）先看计划，不写文件、不下载：.\install-windows.ps1 -DryRun

# 1. 一键安装：组件二进制（go build）+ 数据种子(131:131) + .env 模板
#    + 工具（默认 -Tools core 共 10 项；-Tools all 为清单 39 项全量）+ Ollama 接入
#    加 -SkipOllama 可跳过 Ollama 接入与 sa007-ollama 计划任务
powershell -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -Tools core

# 2. 填密钥：编辑 %ProgramData%\super-agent\.env
#    源码构建必填 PROMPT_KEY=<提示词资产解密密钥，向管理员索取，取消模板里那一行的注释>；
#    Release 预编译版已内置 PROMPT_KEY，无需填这一行。
#    DEEPSEEK_API_KEY=<你的 DeepSeek API Key>（源码安装时必填，否则非 shadow 模式启动即失败）
#    其余键（WORKER_MODEL / ADVISOR_MODEL / LISTEN_ADDR=127.0.0.1:6262 等）模板已给默认值
notepad "$env:ProgramData\super-agent\.env"

# 3. 注册 Windows 服务（LocalSystem、delayed-auto 开机自启、崩溃后 5s/60s 自动重启）
powershell -NoProfile -ExecutionPolicy Bypass -File .\install\install-service.ps1

# 4. 注册每日任务（backup 03:30 / refine 04:00 / selfevolve 04:30 / registry-sync 04:10 /
#    heartbeat + watchdog 每 5 分钟）；默认写 SUPER_AGENT_EXTERNAL_SCHEDULER=1 关闭进程内循环，避免双跑
powershell -NoProfile -ExecutionPolicy Bypass -File .\install\install-tasks.ps1
#    想先看计划不动系统：.\install\install-tasks.ps1 -DryRun（不要求 exe 已存在）
#    改完 .env 后重启服务使调度开关生效：Restart-Service super-agent

# 5. （可选）单独接入 Ollama 嵌入模型 qwen3-embedding:0.6b（第 1 步未加 -SkipOllama 时已自动调用）
powershell -NoProfile -ExecutionPolicy Bypass -File .\install\install-ollama.ps1

# 6. 打开 WebUI：http://127.0.0.1:6262/   （.env 里 LISTEN_ADDR 默认 127.0.0.1:6262）

# 7. 升级（健康门失败自动回滚旧 exe；exit 0 成功 / 2 已回滚 / 1 失败）
powershell -NoProfile -ExecutionPolicy Bypass -File .\install\upgrade-rollback.ps1 -NewExe .\bin\super-agent.exe

# 8. 本地验收（编译 + 单测 + 隔离冒烟 + 工作区检查 + L3 DryRun；26 项全 PASS）
powershell -NoProfile -ExecutionPolicy Bypass -File .\verify-windows.ps1
```

- `-Tools core`（默认，**10 项**：yt-dlp、curl、gitleaks、rg、git、python3、node、npm、uv、jq）；`-Tools all`（清单全部 **39 项**）；`-SkipTools`（只装组件 / 种子 / `.env` 模板）。只装 core 时，注册表里其余未装工具会在启动自检（`watchdog check`）里如实计为 broken，属预期；要尽量全绿用 `-Tools all`。
- `-SkipOllama`：跳过 Ollama 嵌入模型接入（默认会调用 `install\install-ollama.ps1`，注册 `sa007-ollama` 计划任务并拉取 `qwen3-embedding:0.6b`）。
- 想先看看会装什么、不动系统：`.\install-windows.ps1 -DryRun`（打印计划与默认路径，不写文件、不改 PATH、不下载）。
装到别的盘（例如 D:）就覆盖参数，脚本里没有任何盘符硬编码：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 `
  -InstallDir D:\sa007 -DataDir D:\sa007-data -ToolsDir D:\tools -EnvFile D:\sa007\super-agent.env `
  -PlaywrightDir D:\ms-playwright -OllamaModelsDir D:\ollama-models
```

#### 路径参数与默认值（全部可覆盖）

| 脚本 | 关键参数 | 默认值（C: 标准位置） |
| --- | --- | --- |
| `install.ps1`（仓库根，一行式 bootstrap） | `-Repo` / `-ReleaseZipPath` / `-ReleaseZipUrl` | `ip9988001/007Agent-Win` / 空 / 空 |
| | `-InstallDir` / `-ToolsDir` / `-DataDir` / `-EnvFile` / `-WorkspaceDir` / `-PlaywrightDir` / `-OllamaDir` / `-OllamaModelsDir` | 同下表 `install-007` 的 C: 标准默认值（`-WorkspaceDir` 默认空 = 不启用工作区） |
| | `-TaskPrefix` | `sa007`（隔离测试可传临时前缀） |
| | `-Tools` / `-SkipOllama` / `-SkipKeys` / `-SkipService` / `-SkipTasks` / `-NoElevate` / `-Interactive` / `-NonInteractive` / `-DryRun` / `-Listen` | `all` / 各开关 / `-Listen` 空 |
| | `-DeepSeekApiKey` / `-PromptKey` | 空（不给则按 环境变量 → 交互 → 占位 / 内置 key） |
| `install\install-007.ps1`（根转发：`install-windows.ps1`） | `-InstallDir` | `C:\sa007` |
| | `-DataDir` | `%ProgramData%\super-agent\data` |
| | `-EnvFile` | `%ProgramData%\super-agent\.env` |
| | `-WorkspaceDir` | 空（不启用工作区）；显式给值时建目录、写入 `.env` 的 `WORKSPACE_DIR` 并补 `WORKSPACE_STRICT=1`（已有非空值不覆盖） |
| | `-ToolsDir` | `C:\tools` |
| | `-PlaywrightDir` | `%LOCALAPPDATA%\ms-playwright` |
| | `-OllamaDir` | `%LOCALAPPDATA%\Programs\Ollama` |
| | `-OllamaModelsDir` | `%ProgramData%\super-agent\ollama-models` |
| | `-OllamaTaskName` | `sa007-ollama` |
| | `-UvDir` | `<ToolsDir>\uv-tools`（`UV_TOOL_BIN_DIR=<ToolsDir>\bin`、`UV_CACHE_DIR=<ToolsDir>\uv-cache`） |
| | `-NpmPrefix` / `-NpmCacheDir` | `<ToolsDir>\node` / `%LOCALAPPDATA%\npm-cache` |
| | `-PipCacheDir` | `%LOCALAPPDATA%\pip\Cache` |
| | `-Tools` / `-SkipTools` / `-SkipOllama` / `-NoService` / `-DryRun` | `core`（10 项；`all` = 39 项） / 开关 |
| | `-PrebuiltExe` / `-ForceBuild` | 空（有 `bin\super-agent.exe` 就自动复用）/ 关（开了才强制 `go build`） |
| `install\install-service.ps1` | `-ServiceName` / `-ServiceAccount` / `-NoStart` / `-DryRun` / `-Uninstall` / `-ExternalScheduler` | `super-agent` / `LocalSystem` |
| | `-InstallDir` / `-ExePath` / `-DataDir` / `-EnvFile` / `-ToolsDir` | `C:\sa007` / `<InstallDir>\bin\super-agent.exe` / `%ProgramData%\super-agent\data` / `%ProgramData%\super-agent\.env` / `C:\tools` |
| `install\uninstall-service.ps1` | `-ServiceName`、`-DryRun`、`-InstallDir` / `-DataDir` / `-EnvFile`（透传） | `super-agent` |
| `install\install-tasks.ps1` | `-TaskPrefix` / `-RunAs` / `-KeepInProcess` / `-SkipRegistrySync` / `-DryRun` / `-Uninstall` | `sa007` / `SYSTEM` |
| | `-InstallDir` / `-ExePath` / `-DataDir` / `-EnvFile` | `C:\sa007` / `<InstallDir>\bin\super-agent.exe` / `%ProgramData%\super-agent\data` / `%ProgramData%\super-agent\.env` |
| | `-WrapperDir` / `-WorkDir` | `<InstallDir>\wrappers` / 仓库根目录（本脚本上一级；`install.ps1` 显式传 `<InstallDir>\repo`） |
| `install\install-ollama.ps1` | `-OllamaDir` / `-OllamaModelsDir` / `-WrapperDir` / `-TaskName` | `%LOCALAPPDATA%\Programs\Ollama` / `%ProgramData%\super-agent\ollama-models` / 同 `-OllamaDir` / `sa007-ollama` |
| | `-Model` / `-OllamaUrl` / `-SkipAutostart` / `-DryRun` | `qwen3-embedding:0.6b` / `http://127.0.0.1:11434` |
| `install\upgrade-rollback.ps1` | `-ServiceName` / `-NewExe` / `-InstallDir` / `-ExePath` / `-DataDir` / `-EnvFile` / `-RollbackRoot` | `super-agent` / （必填）/ `C:\sa007` / `<InstallDir>\bin\super-agent.exe` / `%ProgramData%\super-agent\data` / `%ProgramData%\super-agent\.env` / `<InstallDir>\rollback` |
| `install\save-env-snapshot.ps1` | `-OutputPath` / `-Root` / `-InstallDir` / `-ToolsDir` | `%ProgramData%\super-agent\env-snapshot.json`（`-Root` 给定则为 `<Root>\env-snapshot.json`）/ 空 = 标准 C: 布局 / `C:\sa007` / `C:\tools` |
| `install\restore-session.ps1` | `-Root` | 空 = 标准 C: 布局；给定则各路径从它推导（无盘持久层用法） |
| | `-RepoDir` / `-InstallDir` / `-DataDir` / `-EnvFile` / `-SnapshotPath` / `-ToolsDir` | 仓库根 / `C:\sa007` / `%ProgramData%\super-agent\data` / `%ProgramData%\super-agent\.env` / `%ProgramData%\super-agent\env-snapshot.json` / `C:\tools` |
| | `-OllamaDir` / `-OllamaModelsDir` / `-PlaywrightDir` / `-OllamaTaskName` | `%LOCALAPPDATA%\Programs\Ollama` / `%ProgramData%\super-agent\ollama-models` / `%LOCALAPPDATA%\ms-playwright` / `sa007-ollama` |
| | `-WrapperDir` / `-WorkDir` / `-TaskPrefix` / `-ServiceName` / `-Check` / `-NoService` / `-NoTasks` / `-Foreground` | `<InstallDir>\wrappers` / `-RepoDir` / `sa007` / `super-agent` |
| `verify-windows.ps1` | `-RepoDir` / `-InstallDir` / `-ToolsDir` / `-GopathDir` / `-GocacheDir` / `-Skip*` / `-FullTests` / `-KeepTemp` | 本脚本目录 / `C:\sa007` / `C:\tools` / `<ToolsDir>\gopath` / `<ToolsDir>\gocache` |

- 环境变量快照：`install\save-env-snapshot.ps1` 生成（只收路径与开关，**不收任何密钥**）；仓库里只有模板 `install\env-snapshot.example.json`（`root=EXAMPLE-ONLY`，照抄不会生效），真实机器快照不入库。快照缺失时 `restore-session.ps1` 直接用内置默认值。
- 无盘还原机（C: 每次开机还原、所有东西都在一个持久盘根下）：`powershell -File <Root>\win-007\install\restore-session.ps1 -Root <Root>`，一参数把 PATH/环境变量/Ollama/计划任务/服务全部拉起（幂等）。示例见 `RECOVERY.md`。
- 常用子命令（Windows 与 Linux 相同，由计划任务调用）：`super-agent svc --name <服务名>`（SCM 入口，普通 `super-agent.exe` 交互运行行为不变）、`ledger-backup`、`refine-run`、`selfevolve-run`、`watchdog-run`、`heartbeat-run`、`health-gate`、`task-plan`，以及原有的 `backup-run` / `forge-run` / `registry-sync` / `index-memory`。
- 调度开关：默认（未设置 `SUPER_AGENT_EXTERNAL_SCHEDULER`）保持进程内每日循环（Linux systemd 行为不变）；`install-tasks.ps1` 默认在 `.env` 写入 `SUPER_AGENT_EXTERNAL_SCHEDULER=1`，服务重启后进程内循环全部关闭，计划任务是唯一执行者（二者共用日期 marker，传 `-KeepInProcess` 可保留进程内循环只让任务兜底，不推荐）。
- 卸载：`install\install-tasks.ps1 -Uninstall`、`install\uninstall-service.ps1`（不动 exe、数据、`.env`）。

## 验证状态

全部模块已在 Debian 12 服务器上验证通过：编译、单元测试、真实端到端、崩溃重放、快慢车道、记忆精炼与备份均已实测跑通。README 里的每一个数字都有实测来源，没有估算充数。

Windows 原生：`go build`（windows/amd64 + linux/amd64）、`go vet`、`go test ./... -count=1`（23 个有测试包全绿）、`verify-windows.ps1`（26 项 PASS / 0 FAIL）；临时服务注册→启动→WebUI 200→优雅停止→删除、临时计划任务触发（heartbeat/ledger backup/watchdog/selfevolve）、坏 exe 升级自动回滚均在隔离目录实跑通过（未重启机器，真机重启后的自启恢复待确认，见 `L3-REPORT.md`）。一行式 bootstrap 已用与 Release 同构的 zip（`git archive HEAD` + ldflags 内置 PROMPT_KEY 的 `bin/super-agent.exe`）在免 Go、免 PROMPT_KEY 环境下实跑通过：`GET /`、`/sessions` 200、`registry ready: 131 entries`、`gateway ready`，占位 `DEEPSEEK_API_KEY` 可过非 shadow 启动校验（详见 `STATUS.md` §7）。

v1.0.1（阶段 10）：工作区机制 + Release 持久目录修复已在本机隔离目录与 X: 生产实机验证：`install.ps1` 把仓库部署到 `<InstallDir>\repo`（持久保留），`install-tasks -WorkDir` 指向它，计划任务 wrapper `cd /d` 可执行（实测 `t10-heartbeat` 触发成功）；隔离实例 `watchdog check: 105 checked, 105 ok, 0 broken`、`registry probe: 71 checked, 71 ok, 0 failed`；工作区相对路径写入、`..`/绝对路径越界拒绝、白名单与 `data\workspace|artifacts` 放行、`WORKSPACE_STRICT=0` 关闭、bash `cd ..` 拦截均实测通过（详见 `STATUS.md` §8）。

## 开源说明

007 是干净的框架：拉下来是空白记忆，配上自己的 DeepSeek Key 就能跑。你的记忆、你的账本、你的密钥，都只留在你自己的服务器上。
