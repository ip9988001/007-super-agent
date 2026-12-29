# cap-code-rea

## 一句话
Reverse engineering and binary analysis CLI for provider checks and environment diagnostics.

## 何时用
用于逆向与二进制分析、检查Ghidra/JADX provider及环境诊断

## 怎么调
```bash
rea doctor                       # 全环境体检（audit-wide 模式）
rea doctor --provider ghidra     # 只验一个 provider；通过就 healthy:true
rea doctor --provider jadx
rea doctor --client pi           # 只验某个 agent 注册
rea capabilities                 # 内部能力矩阵（available / effects）
rea analyze <target>             # 起分析
rea doctor --format json         # 所有命令支持 toon/json/yaml/md
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
