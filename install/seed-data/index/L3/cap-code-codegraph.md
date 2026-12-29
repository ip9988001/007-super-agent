# cap-code-codegraph

## 一句话
Code graph CLI to query symbols, call paths, and blast radius before editing code.

## 何时用
查询代码符号、调用图和改动影响面时用

## 怎么调
```bash
# 先确认有没有索引，别浪费一轮
codegraph status -p /usr/local/bin/rea

# 找符号 / 按 kind 过滤
codegraph query "hydrateSession" -p /usr/local/bin/rea -l 20
codegraph query "doctor" -k method -p /usr/local/bin/rea

# 改代码前首选：相关源码 + 调用路径 + 影响面
codegraph explore "how doctor assembles checks" -p /usr/local/bin/rea

# 按任务组上下文
codegraph context "add a new provider" -p /usr/local/bin/rea

# 重建（555MB 库，慢，别随手跑）
codegraph index -p /path -v
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
