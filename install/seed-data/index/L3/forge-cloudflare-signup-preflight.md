# forge-cloudflare-signup-preflight

## 一句话
Offline read-only preflight checks Cloudflare signup permissions, credentials, mailbox env, keys, and email format.

## 何时用
在 Cloudflare 注册前离线检查权限、凭据、邮箱和密钥。

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-25-001/cloudflare_signup_preflight.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-25-001，风险 low）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
