# forge-tool-registry-inventory

## 一句话
Read-only audit of a local tool registry, verifying programs and reporting usable counts and failures.

## 何时用
审计本地工具注册表，检查可用性并生成清单

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-30-001/inventory_tool_registry.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-30-001，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
