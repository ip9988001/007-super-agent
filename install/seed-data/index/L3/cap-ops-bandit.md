# cap-ops-bandit

## 一句话
Python AST-based security linter for insecure patterns like eval, subprocess(shell=True), and hardcoded passwords.

## 何时用
扫描 Python 源码中的 eval、shell=True、硬编码密码等安全风险。

## 怎么调
```
bandit -q t.py                       # 单文件
bandit -r src/ -q                    # 递归整目录（最常用）
bandit -r . -f json -o b.json        # 出 JSON
bandit -r . -ll                      # 只报 MEDIUM 以上（-lll = HIGH）
bandit -r . -s B101,B404             # 跳过指定规则
bandit -r . -c pyproject.toml        # 走配置文件
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
