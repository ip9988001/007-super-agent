# forge-cloudflare-signup-runbook

## 一句话
Offline helper for manual Cloudflare signup: generates password, writes runbook, stores credentials securely.

## 何时用
辅助手动注册Cloudflare并安全保存API凭证

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-25-002/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-25-002，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
