# cap-ops-script-totp

## 一句话
Zero-dependency Node TOTP library for xinxin-link; call current(secret, unixSeconds) to get a time-based code.

## 何时用
生成 xinxin-link 的 TOTP 动态验证码

## 怎么调
入口：`tools/scripts/totp.js`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
