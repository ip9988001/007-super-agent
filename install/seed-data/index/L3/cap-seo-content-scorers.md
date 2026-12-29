# cap-seo-content-scorers

## 一句话
Score draft content quality, humanize AI-style text, and verify claims and citations.

## 何时用
对草稿做内容质量评分、去AI腔并核查引用缺口

## 怎么调
```bash
export CLAUDE_SEO_DATA_DIR=/root/super-agent-007/tools/seo-toolkit/claude-seo-data      # 不设会 Runtime not ready
cd /root/super-agent-007/tools/seo-toolkit/claude-seo
python3 scripts/runtime.py run content_quality.py draft.md                # 人读版
python3 scripts/runtime.py run content_quality.py draft.md --json --threshold 70
python3 scripts/runtime.py run content_humanize.py draft.md -o clean.md   # 去 AI 腔，不覆盖原文件
python3 scripts/runtime.py run content_verify.py draft.md --json
echo "要打分的文本" | python3 scripts/runtime.py run content_quality.py -
```
顺序建议：`content_quality` 先看分与 flags → `content_humanize` 洗稿 → `content_verify` 补引用 → 再跑一次 quality 看回升。

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
