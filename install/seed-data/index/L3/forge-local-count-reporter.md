# forge-local-count-reporter

## 一句话
Runs wc -l on a given file and counts entries in a given directory, then writes a result.md that records each command verbatim alongside its raw stdout so both numbers can be re-verified by re-running the same commands.

## 何时用
需要对本地文件行数或目录条目数取真实数字并留证时

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-12-05-002/local_count_reporter.py`

## 来源
锻造注册（蓝图 bp-gap-2026-12-05-002，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
