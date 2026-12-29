# cap-fetch-agent-reach

## 一句话
Read-only CLI to fetch/search content from GitHub, YouTube, V2EX, web, Bilibili and other platforms as JSON.

## 何时用
读取各平台内容或做站内、网页搜索时使用

## 怎么调
```bash
agent-reach channels                          # 全频道+动作+参数的机器可读清单
agent-reach doctor --text                      # 装了什么、通不通（不发网络请求）
agent-reach check [channel]                    # 真联网测试（--search 只测搜索类）
agent-reach <channel> <action> [args] [--timeout 60]
agent-reach read <url>                         # 不知道走哪个频道时用它
```
典型：`agent-reach v2ex hot --limit 5` / `agent-reach web read <url>` / `agent-reach youtube subtitle <id> --lang zh-Hans,en`
失败用 `--backend public-web` 只走公开网页路由。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
