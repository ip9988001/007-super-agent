# cap-fetch-playwright-cli

## 一句话
Playwright CLI for browser screenshots, PDFs, MCP, traces, and headed automation.

## 何时用
需要浏览器截图、存PDF或运行Playwright命令行时用

## 怎么调
```bash
export PLAYWRIGHT_BROWSERS_PATH=/root/.cache/ms-playwright   # 不设就找不到内核
playwright screenshot --viewport-size=390,844 https://x /tmp/a.png  # headless，无需 xvfb
playwright pdf https://x /tmp/a.pdf                         # 仅 chromium
xvfb-run -a playwright codegen -o /tmp/rec.py https://x     # 录制脚本（headed）
xvfb-run -a playwright open https://x                       # 手动看页面
xvfb-run -a playwright cr https://x                         # 指定内核 headed
```
**规则一条**：headed 类（`open/codegen/cr/ff/wk`）必须 `xvfb-run -a`；`screenshot/pdf/install/show-trace/mcp` 不用。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
