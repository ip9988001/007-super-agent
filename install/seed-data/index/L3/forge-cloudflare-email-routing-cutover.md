# forge-cloudflare-email-routing-cutover

## 一句话
Reads Cloudflare Email Routing snapshot and outputs an ordered, safe cutover plan from external forward to Worker+KV.

## 何时用
生成 Cloudflare 邮件路由切换计划并安全迁移转发地址

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-22-006/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-22-006，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
