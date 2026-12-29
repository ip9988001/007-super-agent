# cap-memory-wiki-upsert-page

## 一句话
Create or update structured wiki pages for stable, reusable knowledge across entities, concepts, sources, or synthesis.

## 何时用
将稳定可复用的结论写入或更新为结构化 wiki 页面

## 怎么调
```
wiki_upsert_page({title, category:"concepts"|"entities"|"sources"|"synthesis", content, summary, tags})
wiki_capture_candidate({text, source_session})   # 碎片先入 pending，别直接写 wiki
wiki_lint({})                                    # 写完体检（会落 lint-report.md）
recall_memory({query})                           # 验证能不能召回
```
分类口径：**entity**=人/工具/服务；**concept**=方法/阶梯/原则；**source**=外部资料出处；**synthesis**=跨源综合结论。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
