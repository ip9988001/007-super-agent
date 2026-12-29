# cap-fetch-browser-stack

## 一句话
Real-browser fetch stack for rendered DOM, JS execution, screenshots, and Playwright interactions.

## 何时用
需要真实浏览器渲染、执行JS、截图或三内核交互抓取网页时用

## 怎么调
```bash
# 1) 最省事：渲染后直接吐 DOM，不用写脚本
/root/super-agent-007/tools/scripts/chrome-with-nosandbox --headless=new --dump-dom "https://target" | head -50

# 2) 要交互/截图/执行 JS：必须指定浏览器缓存目录
export PLAYWRIGHT_BROWSERS_PATH=/root/.cache/ms-playwright
/usr/local/bin/playwright -c '
from playwright.sync_api import sync_playwright
with sync_playwright() as p:
    b=p.chromium.launch(args=["--no-sandbox","--disable-dev-shm-usage"])
    pg=b.new_page(); pg.goto("https://example.com",timeout=30000)
    print(pg.title()); print(pg.inner_text("body")[:500])
    pg.screenshot(path="/tmp/s.png"); b.close()'
```
已装内核：chromium-1208 / chromium-1248 / chromium_headless_shell-1208+1248 / firefox-1555 / webkit-2370 / ffmpeg-1011+1013

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
