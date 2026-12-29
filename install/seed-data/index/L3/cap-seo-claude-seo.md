# cap-seo-claude-seo

## 一句话
Run SEO audits, page diagnostics, and content/schema optimization with bundled skills and scripts.

## 何时用
执行全站或单页SEO审计、内容诊断与结构化优化。

## 怎么调
```bash
export CLAUDE_SEO_DATA_DIR=/root/super-agent-007/tools/seo-toolkit/claude-seo-data    # 硬前提，不设永远 setup required
cd /root/super-agent-007/tools/seo-toolkit/claude-seo
python3 scripts/runtime.py doctor                     # 51ms
python3 scripts/runtime.py run fetch_page.py <url> --json
python3 scripts/runtime.py run portability_check.py    # 校验 26 个 SKILL.md 跨 harness 合规
# 想恢复常规入口（本次未做，因要求不改配置）：git show HEAD:scripts/claude-seo > scripts/claude-seo && chmod +x scripts/claude-seo
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
