# cap-ops-script-inventory2

## 一句话
Run full environment inventory script to collect routes, skills, and tool versions.

## 何时用
需要完整盘点环境、路由、skills 和工具版本时使用。

## 怎么调
入口：`tools/scripts/inventory2.sh`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
