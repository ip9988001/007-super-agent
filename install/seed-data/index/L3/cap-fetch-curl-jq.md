# cap-fetch-curl-jq

## 一句话
Low-level HTTP fetching with curl for APIs and pages, with jq or Python for JSON handling.

## 何时用
底层 HTTP 请求、API 取数、网页抓取与 JSON 处理

## 怎么调
```bash
# 拿 JSON 并取字段（jq 的替代）
curl -s -H "Accept: application/json" "https://api.github.com/repos/torvalds/linux" \
  | python3 -c "import sys,json;d=json.load(sys.stdin);print(d['stargazers_count'],d['full_name'])"

# 漂亮打印 / 过滤键（等价 jq . / jq .a.b）
curl -s URL | python3 -m json.tool | head -40
curl -s URL | python3 -c "import sys,json;print(json.load(sys.stdin)['key'])"

# 只取状态码 + 计时，判活
curl -s -o /dev/null -w "%{http_code} %{time_total}s\n" URL

# 网页转干净 markdown（免 key，jina reader）
curl -s "https://r.jina.ai/https://target-page" | head -60

# 带 UA / cookie / 跟随跳转
curl -sL -A "Mozilla/5.0" -b "k=v" -H "Referer: https://x.com/" URL
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
