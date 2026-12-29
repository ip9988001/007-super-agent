# cap-ops-pip-audit

## 一句话
Audit Python dependencies for known CVEs via PyPI/OSV advisories.

## 何时用
审计 Python 项目依赖的已知 CVE 漏洞

## 怎么调
```
pip-audit -r requirements.txt --desc on     # 审清单（推荐，不碰环境）
pip-audit --desc on                          # 审当前环境
pip-audit -r req.txt -f json -o a.json       # 出 JSON
pip-audit -r req.txt --fix                   # 尝试自动升级修复（会改文件，慎用）
pip-audit --skip-editable                    # 跳过本地可编辑包
```
要联网查 OSV；离线环境基本不可用。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
