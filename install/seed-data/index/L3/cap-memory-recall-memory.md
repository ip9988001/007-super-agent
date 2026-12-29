# cap-memory-recall-memory

## 一句话
Unified recall entry across L1/L3/wiki with semantic, lexical, or hybrid search.

## 何时用
需要跨L1/L3/wiki检索历史记忆或模糊召回时使用。

## 怎么调
```
recall_memory({query:"任务指纹或问题原文", search_mode:"hybrid", top_k:3})
recall_memory({query:"模糊探索型问题", search_mode:"hybrid", top_k:5})   # 模糊查询放大到 5
recall_memory({query:"精确文件/符号名", search_mode:"lexical"})          # 求准不求全
recall_memory({query:"意思相近但用词不同", search_mode:"semantic"})      # 需要向量库有料
```
铁律（写在 AGENTS.md）：**没有 recall 就不许引用历史，也不许断言"没有相关记忆"**。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
