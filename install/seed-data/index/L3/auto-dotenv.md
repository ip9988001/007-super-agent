# auto-dotenv

## 一句话
Manage .env files: get, set, unset, list keys, and run commands with loaded environment variables.

## 何时用
管理 .env 文件的读写、删除与带环境变量运行命令

## 怎么调
入口：`dotenv`（Windows：tools\bin\dotenv.exe，uv tool）

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
