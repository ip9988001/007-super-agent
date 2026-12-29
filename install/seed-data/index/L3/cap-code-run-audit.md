# cap-code-run-audit

## 一句话
Run layered Semgrep security audit on code files or directories and output candidate findings.

## 何时用
对代码文件或目录执行安全审计并输出候选发现

## 怎么调
入口：`tools/scripts/run-audit.sh`

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
