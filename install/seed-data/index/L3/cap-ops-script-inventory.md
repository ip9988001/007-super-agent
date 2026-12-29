# cap-ops-script-inventory

## 一句话
Create a timestamped environment inventory report covering system, routes, tools, and CLI availability.

## 何时用
生成环境盘点快照，记录系统、路由、工具和 CLI 状态

## 怎么调
入口：`tools/scripts/inventory.sh`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
