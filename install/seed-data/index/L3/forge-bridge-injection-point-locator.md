# forge-bridge-injection-point-locator

## 一句话
Read-only static scanner locating three patch-point line numbers in a WeCom bridge.py.

## 何时用
定位WeCom bridge.py中三处补丁注入点的精确行号

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-28-002/locate_bridge_points.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-28-002，风险 low）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
