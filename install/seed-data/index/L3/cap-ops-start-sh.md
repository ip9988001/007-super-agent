# cap-ops-start-sh

## 一句话
Container bootstrap script for self-healing, launching resident processes, and foreground gateway.

## 何时用
容器引导脚本自检、段号排障与常驻进程拉起

## 怎么调
```
bash -n ⟨本机无: /data/start.sh⟩          # 语法自检（改完必做）
grep -nE '^# [0-9]' ⟨本机无: /data/start.sh⟩   # 列出所有编号段
tail -40 ⟨本机无: /data/logs/boot.log⟩    # 看上次引导的真实动作与结果
```
纯 bash，无框架；每段自带「命令存在性检查 → 缺失才装/才拉」。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
