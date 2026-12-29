# cap-fetch-scrapling-mcp

## 一句话
MCP gateway for Scrapling web fetch, bulk fetch, and stealth browser scraping.

## 何时用
需要网页抓取、批量抓取或 stealth 浏览器抓取时用

## 怎么调
```bash
scrapling-mcp                                  # stdio（agent 就是这样挂的，手动别在前台跑）
scrapling-mcp --http --port 8000               # 改 streamable-http，便于远程/多客户端/自测
scrapling-mcp --http --auth-token xxx --allowed-host example.com   # 对外开放时加门
```
Agent 内直接用工具名：`mcp__scrapling__fetch` / `stealthy_fetch` / `bulk_fetch` / `open_session`（见 `S-scrapling.md` 的引擎差异，CLI 与 MCP 调的是同一批 fetcher）。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
