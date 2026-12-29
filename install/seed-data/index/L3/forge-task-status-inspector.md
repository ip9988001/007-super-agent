# forge-task-status-inspector

## 一句话
Read-only scans a task's pid, state, logs and receipt to report running, finished, stalled or lost.

## 何时用
检查任务运行状态、日志与凭据文件

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-30-003/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-30-003，风险 low）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
