# auto-lean-ctx

## 一句话
Context gateway CLI for AI agents: compress output, manage MCP tools, and set up integrations.

## 何时用
压缩AI代理上下文并管理MCP工具

## 怎么调
入口：`tools/lean-ctx`（仓库内独立实现；Windows 按仓库根解析后由 python 执行）

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
