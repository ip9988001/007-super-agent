# cap-ops-find

## 一句话
Recursively find files or directories by name/glob, with Unix-style -name, -type, -maxdepth.

## 何时用
按文件名或通配模式在目录中递归查找文件或目录。

## 怎么调
入口：`native:find`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
