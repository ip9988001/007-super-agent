# cap-memory-extensions-overview

## 一句话
Overview of 37 steel-will extensions grouped by memory, retrieval, autonomy, promotion, experience, tools, and logging.

## 何时用
查询记忆扩展系统总览与分组功能时使用

## 怎么调
```
ls /root/.pi/agent/extensions/*.ts | wc -l          # 37
grep -l 'name: "' /root/.pi/agent/extensions/*.ts    # 哪些扩展暴露工具
grep -o 'on(.[a-z_]*' <file>.ts | sort -u            # 该扩展挂的事件钩子
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
