# auto-uvicorn

## 一句话
Run ASGI web applications with uvicorn, supporting auto-reload and multiple workers.

## 何时用
启动ASGI Web应用服务器，支持热重载与多进程

## 怎么调
入口：`uvicorn`（Windows：tools\bin\uvicorn.exe，uv tool）

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
