# cap-seo-design-md

## 一句话
Look up 84 brand DESIGN.md files for design tokens/rules or to restyle a project.

## 何时用
按品牌查 DESIGN.md 的设计tokens与规则，或改造项目UI

## 怎么调
```bash
L=/root/super-agent-007/tools
ls $L/design-md | wc -l                                  # 84
grep -n "stripe" $L/DESIGN-MD-INDEX.md                  # 先看一行摘要再决定读不读
sed -n '1,80p' $L/design-md/stripe/DESIGN.md            # frontmatter tokens（最值钱的一段）
grep -n "^## " $L/design-md/stripe/DESIGN.md            # Overview/Components/Shapes… 按需跳读
python3 -c "import json;d=json.load(open('$L/design-md-index.json'));print([x['brand'] for x in d][:10])"
# TG 侧：/design list · /design stripe · /design stripe <项目路径> [--write]
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
