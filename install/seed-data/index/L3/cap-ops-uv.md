# cap-ops-uv

## 一句话
Install and manage Python CLI tools and virtual environments with uv.

## 何时用
安装管理 Python CLI 工具与虚拟环境

## 怎么调
```
export UV_TOOL_DIR=/root/.local/share/uv/tools     # start.sh 2i 段的口径
export UV_TOOL_BIN_DIR=/usr/local/bin
uv tool install <pkg>     # 装 CLI（自动建隔离 venv）
uv tool list              # 已装清单
uv tool upgrade <pkg>
uv venv && uv pip install # 项目级虚拟环境（比 venv+pip 快）
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
