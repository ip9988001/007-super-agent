# cap-ops-lean-ctx

## 一句话
Compress terminal and file outputs to cut token usage and operational noise.

## 何时用
压缩终端与文件输出、降低 token 消耗或做工具体检时用

## 怎么调
入口：`tools/lean-ctx`（仓库内独立实现；Windows 按仓库根解析后由 python 执行）

```
lean-ctx -c "cmd"        # 跑命令 + 压缩输出（日常主力）
lean-ctx raw "cmd"       # 同上但原始输出（逃生口，等价 LEAN_CTX_RAW=1）
lean-ctx read <file>     # 压缩式读文件
lean-ctx grep <pat>      # 压缩式搜索
lean-ctx overview        # 项目结构速览
lean-ctx gain --deep     # 省钱/省 token 明细
lean-ctx tools health    # 未用工具 / 冗余规则 / 过期知识体检
lean-ctx status|doctor   # 是否接线正常
```
全量命令：`lean-ctx help all`（官网称 79 个 MCP 工具，本机以 help 实际列表为准）。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
