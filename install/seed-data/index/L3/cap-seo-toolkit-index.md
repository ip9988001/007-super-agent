# cap-seo-toolkit-index

## 一句话
SEO toolkit index for locating skill/script paths and calibrating broken entry commands.

## 何时用
定位 SEO 技能/脚本路径，或校准失效入口命令时使用。

## 怎么调
```bash
sed -n '1,140p' /root/super-agent-007/tools/seo-toolkit/TOOLKIT-INDEX.md   # 85 行，一次读完正好
grep -n "seo-geo\|seo-technical" /root/super-agent-007/tools/seo-toolkit/TOOLKIT-INDEX.md  # 找 skill 的 SKILL.md 路径
```
照抄入口命令前替换成可用形式（详见 `S-claude-seo.md`）：
```bash
export CLAUDE_SEO_DATA_DIR=/root/super-agent-007/tools/seo-toolkit/claude-seo-data
cd /root/super-agent-007/tools/seo-toolkit/claude-seo
python3 scripts/runtime.py doctor        # 替代 scripts/claude-seo doctor
python3 scripts/runtime.py run <x>.py    # 替代 scripts/claude-seo run <x>.py
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
