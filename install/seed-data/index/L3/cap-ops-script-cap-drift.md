# cap-ops-script-cap-drift

## 一句话
Mechanical capability catalog drift check for command presence, entry freshness, and version snapshots.

## 何时用
检查能力目录命令在位、条目时效和版本快照差异

## 怎么调
入口：`tools/scripts/cap-drift.sh`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
