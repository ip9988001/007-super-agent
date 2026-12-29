# cap-ops-script-cap-scan

## 一句话
Scans filesystem executables to produce a capability candidate inventory for ops.

## 何时用
需要盘点系统可执行文件、生成能力候选清单时使用

## 怎么调
入口：`tools/scripts/cap-scan.sh`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
