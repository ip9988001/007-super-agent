# auto-jsonschema

## 一句话
CLI for validating JSON instances against a JSON Schema.

## 何时用
验证 JSON 数据是否符合指定 JSON Schema

## 怎么调
入口：`jsonschema`（Windows：tools\bin\jsonschema.exe，uv tool）

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
