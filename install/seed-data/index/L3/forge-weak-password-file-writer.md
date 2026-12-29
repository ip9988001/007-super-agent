# forge-weak-password-file-writer

## 一句话
Writes a fixed five-entry list of common weak passwords to a caller-supplied file inside a given working directory, verifies the line count by reading it back, and echoes only that integer.

## 何时用
需要按定长清单写入本地口令文件并回显条数时

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-12-05-003/tool.py`

## 来源
锻造注册（蓝图 bp-gap-2026-12-05-003，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
