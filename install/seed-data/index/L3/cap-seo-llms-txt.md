# cap-seo-llms-txt

## 一句话
Check for and draft an llms.txt file that summarizes a site for LLM crawlers.

## 何时用
检测或编写站点 llms.txt，供 LLM 读取摘要

## 怎么调
```bash
# 查别人有没有、长什么样
python3 /root/super-agent-007/tools/seo-toolkit/geo-seo-aeo-skill/scripts/audit.py <url> \
  | python3 -c "import json,sys;print(json.load(sys.stdin)['geo']['llms_txt'])"
curl -sS https://target/llms.txt | head -20      # exists=true 时直接看正文

# 自己写：抄模板填 5 段 → 放站点根 → 自检
cp /root/super-agent-007/tools/seo-toolkit/geo-seo-aeo-skill/assets/llms-txt-template.md ./llms.txt
# 规程细节按需读（别全读）
sed -n '1,80p' /root/super-agent-007/tools/seo-toolkit/claude-seo/skills/seo-geo/references/llmstxt-evidence.md
```

## 来源
锻造注册（蓝图 ，风险 ）。

## 验收
退出码 0 为成功；失败返回 code 与 stderr 头 600 字。
