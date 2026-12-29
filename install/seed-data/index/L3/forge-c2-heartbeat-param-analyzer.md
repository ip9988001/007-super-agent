# forge-c2-heartbeat-param-analyzer

## 一句话
Statically extracts heartbeat, keepalive, jitter, timeout, and reconnect/backoff parameters from local config and log files.

## 何时用
静态提取本地配置和日志中的心跳、保活、抖动、超时与重连参数

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-12-04-001/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-12-04-001，风险 low）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
