# cap-ops-read

## 一句话
Read text files: full for small; head/tail plus structure for large; skips binaries.

## 何时用
读取文本文件，小文件全文，大文件头尾加结构

## 怎么调
入口：`native:read`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
