# cap-design-design-md-self

## 一句话
Generate a project-specific DESIGN.md from source code as the canonical design-system spec.

## 何时用
从项目代码反推并维护 DESIGN.md 设计规范

## 怎么调
```bash
# 自产：让 pi 按 impeccable 的 document 流程产出（需要模型，不是 CLI）
/skill:impeccable   # 然后说"document 这个项目"，它会读 reference/document.md 走 scan 模式
grep -n "^## " DESIGN.md            # 应为 8 节规范名的子集，顺序不乱
sed -n '1,30p' DESIGN.md            # frontmatter 必须能被 YAML 解析
/root/.pi/agent/skills/impeccable/scripts/impeccable context   # designPath 应指向它
# 参照：先读摘要再读原文
grep -n "stripe" /root/super-agent-007/tools/DESIGN-MD-INDEX.md
sed -n '1,80p' /root/super-agent-007/tools/design-md/stripe/DESIGN.md
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
