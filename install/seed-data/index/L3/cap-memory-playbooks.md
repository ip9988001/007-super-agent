# cap-memory-playbooks

## 一句话
Documents that the playbooks memory wiki does not exist and how to plan it.

## 何时用
需要确认或规划剧本库时使用

## 怎么调
现在无可调。**要建的话**（本次不改，仅记为方案）：
```
mkdir -p /root/.pi/agent/memory/wiki/playbooks/<任务族>/     # 如 抓取/ 审计/ 交付/
# 每条剧本建议字段：outcome(ok|fail) · 触发指纹 · 步骤 · 武器 · 耗时 · 坑
```
读侧应走 `recall_memory`，命中后再打开具体剧本文件。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
