# cap-ops-edit

## 一句话
Replace the first occurrence of old text with new text in a file; returns 1 if not found.

## 何时用
替换文件中首次出现的指定文字，适合小范围精准编辑。

## 怎么调
入口：`native:edit`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
