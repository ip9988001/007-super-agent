# forge-ops-health-check-report

## 一句话
Linux host health check: services, ports, venv packages, registry tools, backups, audit timer; writes pass/fail Markdown

## 何时用
对Linux主机做只读健康检查并生成通过/失败报告

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-23-003/health_check.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-23-003，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
