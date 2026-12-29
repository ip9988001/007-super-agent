# forge-cloudflare-verify-mail-extractor

## 一句话
Extract Cloudflare verification links and one-time codes from a local KV mailbox export into a 0600 JSON file.

## 何时用
从本地邮箱导出中提取 Cloudflare 验证链接与验证码

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-24-001/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-24-001，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
