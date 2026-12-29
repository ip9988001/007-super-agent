# cap-fetch-httpx

## 一句话
HTTP/HTTPS CLI client for API requests and downloads; use trust_env=False to bypass proxies.

## 何时用
用 HTTP/HTTPS 发请求、下载或调试 API，需绕开环境代理

## 怎么调
```bash
httpx https://api/x                                 # 头+体全打，看连通性
httpx -j '{"a":1}' https://api/x                     # 有 body 就默认 POST
httpx -h X-Token abc -p page 2 -m GET https://api/x  # 空格分参，别用冒号
httpx --download /tmp/o.html https://x               # 要纯净 body 就落盘再读
httpx --follow-redirects --timeout 10 https://x      # 超时默认只有 5s
httpx https://httpbin.org/get | sed -n '/^{/,$p' | jq .   # 管道里剥头
```
**什么时候用它而不是 curl**：① JSON/表单/多文件免引号地狱（`-j -d -f --auth` 全空格分参）——这是它唯一真优势；② 要 curl 那样的 `-w` 模板、纯 body 管道、HTTP/2 —— **回 curl**（本机 curl 的 h2 正常）。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
