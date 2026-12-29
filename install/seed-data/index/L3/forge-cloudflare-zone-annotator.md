# forge-cloudflare-zone-annotator

## 一句话
Probe Cloudflare API tokens in a local Markdown credential file and append each account's domains.

## 何时用
校验本地 Markdown 中的 Cloudflare API Token 并补充账号域名

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-22-005/cf_zone_annotator.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-22-005，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
