# forge-test-nope-sequential-runner

## 一句话
Runs five fixed test-nope queries sequentially, continues after failures, and writes a final report.

## 何时用
按序运行固定测试查询并在失败后继续生成报告

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-12-02-002/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-12-02-002，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
