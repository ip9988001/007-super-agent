# cap-memory-memory-layers

## 一句话
Explains and locates the layered memory directories from L1 fragments to wiki knowledge.

## 何时用
查看记忆分层目录结构、各层内容与落盘位置时

## 怎么调
```
tree -L 2 /root/.pi/agent/memory        # 看结构
ls /root/.pi/agent/memory/l1/           # 碎片（按日期）
ls /root/.pi/agent/memory/agent/*/      # L3 长期
cat /root/.pi/agent/memory/wiki/index.md # wiki 目录页（自动维护）
```
层级职责：`l1/` 采集 → `candidates/` 待筛 → `agent/` L3 长期 → `wiki/` 结构化真值。
工具侧对应：`wiki_capture_candidate`（写候选）→ `wiki_upsert_page`（写 wiki）→ `recall_memory`（读）。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
