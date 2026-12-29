# forge-registry-tool-lookup

## 一句话
Read-only registry introspection to print JSON fields and verify tool name existence with retry variants.

## 何时用
查询注册表字段或检查工具是否已注册时使用

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-12-02-001/registry_tool_lookup.py`

## 来源
锻造注册（蓝图 bp-gap-2026-12-02-001，风险 low）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
