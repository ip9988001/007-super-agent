# cap-ops-gitleaks

## 一句话
Scans directories or Git history for hardcoded secrets and credentials.

## 何时用
扫描代码或 Git 历史中的硬编码密钥和凭据

## 怎么调
```
gitleaks dir <path> --no-banner          # 扫目录（无 git 历史）
gitleaks git <repo> --no-banner -v       # 扫仓库历史（默认模式）
gitleaks dir . -f json -r leak.json      # 出 JSON 报告
gitleaks dir . --baseline-path base.json # 忽略已知存量
```
必加 `--no-banner`，否则先刷一大块 ASCII 头。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
