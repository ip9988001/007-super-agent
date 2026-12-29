# cap-design-design-write

## 一句话
Applies brand design style to target source and copies DESIGN.md; high-risk write mode, back up first.

## 何时用
把品牌设计风格写入目标项目源码并复制 DESIGN.md（高风险，先备份）

## 怎么调
（用前必做的手工兜底）
```bash
cd <目标项目>
git status --porcelain > /tmp/pre.txt          # 1) 先确认工作区状态，未提交的改动先 stash 或 commit
tar czf /tmp/snap-$(date +%s).tgz . -C .. 2>/dev/null || cp -a . /tmp/snap-$(date +%s)   # 2) 真快照，别信 .bak
# 3) 再发指令
/design stripe <目标路径> --write
# 4) 回来核对
git status --porcelain; git diff --stat; diff -r /tmp/snap-xxx <目标项目> | head
```
- 要"方案不落盘"就**不要加 `--write`**（默认只读，出代码块给人贴）
- 只想要 tokens：`/design stripe`（不给目标路径）→ 只出设计语言，零写盘风险
- 大项目分步：先 `/design <brand> <path>`（只读拿方案）→ 人工确认 → 再逐文件手工落盘（路径按空白 join，带空格会被截断）

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
