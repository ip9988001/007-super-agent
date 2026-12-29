# forge-cloudflare-email-mailbox-provisioner

## 一句话
Render Cloudflare Email Worker routing plans and parse KV mail dumps into text, HTML, links, and codes.

## 何时用
配置Cloudflare邮件邮箱路由并解析KV邮件为文本、链接和验证码

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-22-003/cf-mailbox-plan.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-22-003，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
