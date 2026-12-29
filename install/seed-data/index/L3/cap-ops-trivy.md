# cap-ops-trivy

## 一句话
Dependency vulnerability and misconfiguration scanner with CVE DB and policy.

## 何时用
扫描依赖漏洞与配置错误

## 怎么调
```
trivy fs --download-db-only .                       # 首次/更新库（要通 ghcr.io）
trivy fs --scanners vuln --quiet <path>             # 只查依赖漏洞
trivy fs --scanners misconfig --quiet <path>        # 只查 IaC/Dockerfile/k8s 配置
trivy fs --severity HIGH,CRITICAL -f json -o r.json .
trivy config <dir>                                  # 配置体检（不需要 DB）
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
