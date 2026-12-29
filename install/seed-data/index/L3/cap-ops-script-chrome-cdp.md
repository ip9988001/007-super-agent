# cap-ops-script-chrome-cdp

## 一句话
Start Chromium with CDP on 127.0.0.1:9222 for browser-tools connectivity.

## 何时用
需要让 browser-tools 连接 Chromium 的 CDP 调试端口时使用。

## 怎么调
入口：`tools/scripts/chrome-cdp.sh`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
