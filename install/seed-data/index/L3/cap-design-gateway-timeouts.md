# cap-design-gateway-timeouts

## 一句话
Gateway route timeout budget matrix for diagnosing silent truncation and SIGKILL cutoffs.

## 何时用
排查网关路由超时、静默截断与预算配置时用

## 怎么调
```bash
cd /data && node -c bot-gateway.js            # 改完先语法校验
grep -n "timeoutMs" bot-gateway.js            # 一眼看全部预算点
# 单独给 /stats 的工具链加余量：把 :307 的 20000 提到 40000（一行改动）
```
- 排查"某段消失"：看 `code` 与 `out.length`。SIGKILL 时 `code=-9` 且 `out` 是**截断的**、不含错误行 —— 这是唯一判据。更稳的做法：把工具链从复合 for 循环拆成 N 条 `sh()`，单条失败只丢一行。 想让失败可见：`/stats` 组装 text 只取 `toolR.out`、**不看 code**，加一句 `if (toolR.code !== 0) …` 才会显形。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
