# cap-code-semgrep

## 一句话
Offline semgrep static rule scanning of local code to find security and code issues.

## 何时用
对本地代码做静态规则扫描，查安全与代码问题

## 怎么调
```bash
# 单语言扫（最常用）
semgrep scan --config ⟨本机无: /data/workspace/semgrep-rules/python⟩ ./src

# 全部规则族一起扫
semgrep scan --config ⟨本机无: /data/workspace/semgrep-rules⟩ ./src

# 机器可读，喂自己的脚本
semgrep scan --config ⟨本机无: /data/workspace/semgrep-rules/python⟩ --json ./src > out.json

# 带过滤
semgrep scan --config ⟨本机无: /data/workspace/semgrep-rules⟩ ./src --severity ERROR --exclude 'tests/*'
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
