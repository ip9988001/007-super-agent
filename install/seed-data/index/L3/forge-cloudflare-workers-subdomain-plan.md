# forge-cloudflare-workers-subdomain-plan

## 一句话
Validate a workers.dev subdomain offline and generate a curl API plan to create it.

## 何时用
离线校验Cloudflare Workers子域名并生成创建用curl计划

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-26-001/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-26-001，风险 low）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
