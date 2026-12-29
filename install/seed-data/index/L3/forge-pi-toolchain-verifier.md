# forge-pi-toolchain-verifier

## 一句话
Verifies sandbox basic toolchain and file operations, emitting a JSON used/ok/error report.

## 何时用
验证沙箱基础工具链和文件操作是否正常

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-11-30-002/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-11-30-002，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
