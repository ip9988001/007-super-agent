# cap-fetch-tvly

## 一句话
Tavily CLI for web search, page extraction, crawling and research, with JSON output for agents.

## 何时用
需要网页搜索、正文抽取或站点爬取时作补充与交叉验证

## 怎么调
```bash
export PATH=/usr/local/bin:$PATH
tvly --status                      # 看是否已登录
tvly search "关键词" --json --max-results 10          # 结构化搜索结果（url/title/content）
tvly search "AI" --json --topic news --time-range week --depth advanced
tvly search "AI" --json --include-raw-content markdown  # 带网页正文
tvly extract <url> [<url>...]      # 正文抽取，最多 20 个 URL，可 --query 重排
tvly crawl <url>                   # 站内爬取
tvly map <url>                     # 列站点 URL
tvly research "课题"                # 多步研究汇总
# 认证（当前未做）：tvly login  或  tvly login --api-key tvly-xxx  或 export TAVILY_API_KEY=...
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
