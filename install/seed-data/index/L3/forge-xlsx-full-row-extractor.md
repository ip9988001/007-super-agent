# forge-xlsx-full-row-extractor

## 一句话
Reads all sheets and rows of an .xlsx with the Python standard library, dumps each cell verbatim with sheet and row numbers, and writes a review table whose purpose column comes from file fields only.

## 何时用
需要逐行读完 xlsx 全部工作表并生成产品用途说明表时用

## 怎么调
入口：`/root/super-agent-007/data/forge/staging/gap-2026-12-05-001/xlsx_full_dump.py`

## 来源
锻造注册（蓝图 bp-gap-2026-12-05-001，风险 medium）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
