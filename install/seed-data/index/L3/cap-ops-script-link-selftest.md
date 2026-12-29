# cap-ops-script-link-selftest

## 一句话
Run a six-probe self-test of the link relay on host 3 and print a status-code comparison.

## 何时用
在三号上自测 link 中继认证与重放防护

## 怎么调
入口：`node tools/scripts/link-selftest.cjs`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
