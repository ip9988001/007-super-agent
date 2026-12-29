# cap-fetch-camoufox

## 一句话
Anti-detection Firefox browser for scraping pages that need rendering or bot bypass.

## 何时用
用于需浏览器渲染或反检测抓取的网页

## 怎么调
```bash
# 管理（不启动浏览器）
camoufox version | path | active | list
camoufox set official/stable          # 切版本并下载
camoufox sync                          # 同步远端可用版本

# 真抓取：必须用 camoufox 自己的 venv python
/usr/local/bin/camoufox -c '
from camoufox.sync_api import Camoufox
with Camoufox(headless=True) as b:
    p = b.new_page(); p.goto("https://target", timeout=60000)
    print(p.title()); print(p.content()[:300])'
```
CF/Turnstile 场景定位：**先试 scrapling 的 stealthy**（Chromium 系，自带 `solve_cloudflare` 专解 Turnstile/Interstitial）；被 Cloudflare 判定"Chromium 指纹可疑"时，再换 camoufox 用 Gecko 指纹过一遍——两者是**互补的第二身份**，不是替代。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
