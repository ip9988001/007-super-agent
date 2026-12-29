# forge-native-tool-verify-harness

## 一句话
Generates fixtures, runs a batched seven-tool check, and audits JSONL results into per-tool correctness.

## 何时用
验证七个原生工具调用与输出正确性时使用

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-12-01-001/native_verify.py`

## 来源
锻造注册（蓝图 bp-gap-2026-12-01-001，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
