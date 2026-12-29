# forge-venv-tool-probe

## 一句话
Probes yt-dlp, Playwright, SEO scorer and Scrapling MCP in a virtualenv, printing pass/fail receipt.

## 何时用
在虚拟环境内探测工具是否可用

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-23-002/venv-tool-probe.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-23-002，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
