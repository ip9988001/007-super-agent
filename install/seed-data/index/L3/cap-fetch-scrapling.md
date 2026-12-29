# cap-fetch-scrapling

## 一句话
Scraping framework with HTTP and stealth browser channels for anti-bot and session-based fetches.

## 何时用
需要反爬、JS渲染或会话保持的网页抓取

## 怎么调
```bash
# CLI：get=普通 HTTP，fetch=stealthy 浏览器，post/put/delete 同理
scrapling extract get  <url> out.md            # .md/.html/.txt 由后缀决定格式
scrapling extract fetch <url> out.md           # 渲染 + 反爬（慢但强）
scrapling extract get <url> out.txt -s "article" --impersonate chrome  # 只取 CSS 选中内容
scrapling extract get <url> out.md -H "Referer: https://x.com/" --timeout 60 --proxy http://ip:port
scrapling mcp                                   # 自己起 MCP server
```
MCP 调用（在 pi 里直接调）：
```
scrapling_browser_fetch_once(url=..., extraction_type="markdown", solve_cloudflare=true)
scrapling_make_request(method="GET", url=...)   # 不起浏览器，先走这个
scrapling_browser_open(...) → 拿到 session_id → browser_fetch / browser_actions / browser_screenshot
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
