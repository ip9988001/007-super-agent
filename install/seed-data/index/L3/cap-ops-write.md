# cap-ops-write

## 一句话
Writes content to an absolute file path, creating parent directories and overwriting existing files.

## 何时用
需要覆盖写入指定绝对路径文件时使用

## 怎么调
入口：`native:write`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
