# cap-design-impeccable-skill

## 一句话
Design-director workflow prompts for auditing, critiquing, polishing, and improving UI quality.

## 何时用
审查、打磨和优化 UI 设计质量时使用

## 怎么调
```bash
S=/root/.pi/agent/skills/impeccable
sed -n '1,60p' $S/SKILL.md                 # 原则 + Modes（Persuade/Operate/Read/Experience）
sed -n '100,119p' $S/SKILL.md              # Commands 表：24 行，每条指向一个 reference
cat $S/reference/craft-floor.md            # 动 UI 前的质量地板与硬禁令
cat $S/reference/<命令>.md                  # 需要哪条命令就读哪篇（如 polish.md / audit.md）
$S/scripts/impeccable context              # 让引擎自己报项目状态与强制指令
```
- 在 pi 里直接用技能名触发即可（`/skill:impeccable`），由模型按 SKILL.md 的 Setup 三步走：`context` → 读对应 playbook → 读 `craft-floor.md` 再动手
- `/ui --deep` 分支就是"让 pi 多读 `reference/critique.md` + `craft-floor.md`"，其余完全一样（见 `G-ui-route.md`）

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
