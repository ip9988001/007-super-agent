# cap-ops-dispatch-guard

## 一句话
Prevents duplicate GitHub batch dispatch by checking running/queued runs and fingerprints; records after dispatch.

## 何时用
GitHub 批量派单前查重防重复，成功后登记指纹。

## 怎么调
入口：`tools/dispatch-guard`（仓库相对路径；Windows 按仓库根解析后由 python 执行，SUPER_AGENT_REPO_ROOT 可配）

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
