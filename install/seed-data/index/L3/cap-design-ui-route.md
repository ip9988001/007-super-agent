# cap-design-ui-route

## 一句话
Run a read-only UI visual audit, aggregate findings, and produce a fix package.

## 何时用
对网页或本地项目做 UI 视觉体检并给出修复建议

## 怎么调
```bash
# 等价的手工复跑（先只跑第 1 段，省钱省时）
export IMPECCABLE_BROWSER=/usr/local/bin/chrome-nosandbox
/root/.pi/agent/skills/impeccable/scripts/impeccable detect --json "https://example.com" | tail -c 2000
# 只读体检（本地项目）
/ui /root/super-agent-007/work/mysite
# 深度：多读 critique.md + craft-floor.md，时间预算翻倍，检测规则不变
/ui --deep https://example.com
# 写盘（危险，见下）
/ui --write /root/super-agent-007/work/mysite
```
- 想改超时/加参数（`--viewport`、`--scope`）→ 改 `bot-gateway.js:493-494`，改完 `node -c` 校验再重启网关
- 判定"到底是规则命中还是模型臆测"：只看回复头 `命中 N 条`，与第 1 段手工 detect 的条数对账

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
