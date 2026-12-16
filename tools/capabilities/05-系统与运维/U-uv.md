> 路径校准 2026-12-04：本文里的路径已按 007 本机（/root/super-agent-007）改过；标注 ⟨本机无: …⟩ 的是三号专有、本机没有的组件。
> 「实际效果／坑」段落里的进程名、行号、耗时来自三号实测，**尚未在 007 重测**，引用时以本机实跑为准。

# uv 0.13.5

> **一句话**：装 Python 命令行工具的唯一入口（`uv tool install`），工具落 `/data` 持久卷。

## 实际效果（实测）
- `uv --version` = `0.13.5 (x86_64-unknown-linux-gnu)`，软链 `/usr/local/bin/uv` → `/usr/local/bin`。
- `uv tool list` 实测列出 `bandit v1.9.4` / `pip-audit v2.10.1`（含各自子命令）。
- `/root/.local/share/uv/tools` 占 41MB（bandit 13M + pip-audit 28M）。

## 怎么调
```
export UV_TOOL_DIR=/root/.local/share/uv/tools     # start.sh 2i 段的口径
export UV_TOOL_BIN_DIR=/usr/local/bin
uv tool install <pkg>     # 装 CLI（自动建隔离 venv）
uv tool list              # 已装清单
uv tool upgrade <pkg>
uv venv && uv pip install # 项目级虚拟环境（比 venv+pip 快）
```

## 坑
- **同一个变量被 start.sh 设了两次**：第 46 行 `UV_TOOL_DIR=/root/.local/share/uv/tools`（agent-reach 用），
  2i 段又改成 `/root/.local/share/uv/tools`（审计工具用）→ **后设的赢**。
- **工具存在两份**：`/root/.local/share/uv/tools` 还有一份 47MB 副本（容器重建即丢）。
  不导出环境变量时 `uv tool list` 认的是 `/root` 那份 —— 命令能用，但**不是持久的那份**。
  实际可用性靠 `/usr/local/bin/{bandit,pip-audit}` → `/usr/local/bin*` 软链兜底。
- `uv venv` 造的 venv **默认不带 pip**，需要 `UV_VENV_SEED=1`（agent-reach 的渠道依赖靠 venv 内 pip）。
- 别把 `pip install --break-system-packages` 和 uv 混着用来装同一个工具。
