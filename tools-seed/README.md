# tools-seed — 007 的工具种子（2026-11-18 自三号快照）

这是 007 部署时要用的工具与知识文件。来源原则：三号只当清单，
这次一次性快照进私密库，之后任何新部署都只从这里拿，不再靠三号。
公开工具的二进制不在这里（装机时走 GitHub / 官方源，见 install-toolchain.sh）；
这里只有三号自家的文件：技能文档、能力手册、品牌库、SEO 工具包、助手脚本、停放扩展。

## 目录

| 目录 | 内容 | 数量 |
|---|---|---|
| `skills/` | 技能目录（每个含 SKILL.md） | 40 个 |
| `capabilities/` | CAPABILITIES 能力手册 | 67 篇 md |
| `design-md/` | 品牌 DESIGN.md 库 | 84 个品牌 |
| `seo-toolkit/` | SEO 工具包（含 content_quality.py、audit.py、claude-seo） | 545 个文件 |
| `scripts/` | 助手脚本 + run-audit.sh | 9 个 |
| `parked-extensions/` | 停放的扩展（只存档，不加载） | 30 个 .ts |

## 技能：装 14 个，存档 26 个

- **装（进注册表、可调）**：long-term、adjudicator、retrieval、migration、forge、
  agent-reach、browser-tools、edge-tts、github-get、hyperframes、impeccable、
  lightpanda、reverse-engineer-anything、scrapling（共 14 个）
- **只存档（不注册、不计数）**：其余 24 个 steel-will skill（说明书，无运行证据，
  一部分功能已在 007 框架里）+ tavily-search（tvly 没 key）+ pi-web-restart（三号专属运维）

## 部署

首次部署跑 `scripts/seed-tools.sh`，把本目录按子目录拷进部署根目录的 `tools/`，
已存在的子目录跳过、不覆盖。部署根目录下的 `tools/` 布局与本目录一致，
注册表里种子脚本的 entry_point 用相对路径（`tools/...`，相对守护进程工作目录）。
