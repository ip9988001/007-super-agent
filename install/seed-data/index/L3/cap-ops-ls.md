# cap-ops-ls

## 一句话
List directory contents with type, size, and name, sorted by name, non-recursive.

## 何时用
列一层目录内容，查看类型、大小和名称

## 怎么调
入口：`native:ls`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
