# forge-cloudflare-email-routing-audit

## 一句话
Read-only Cloudflare Email Routing audit: lists rules, verifies forwarding target, checks Worker; dry-run only.

## 何时用
只读审计 Cloudflare 邮件路由规则与转发目标

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-22-007/cf_email_routing_audit.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-22-007，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
