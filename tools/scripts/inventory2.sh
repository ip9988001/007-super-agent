#!/bin/bash
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
out="$ROOT/data/state/inventory"
mkdir -p "$out"
f="$out/raw-full-$(date +%Y%m%d-%H%M).txt"
{
echo "## 路由（真实）"
grep -oE "(startsWith|===)\(?'/[a-z-]+'" /root/wecom-aibot-conn/bridge.py | grep -oE "/[a-z-]+" | sort -u | tr '\n' ' '
echo; echo
echo "## skills 真描述"
python3 - <<'PY'
import os,re,glob
for d in glob.glob('/root/.agents/skills/*') + glob.glob('/root/.pi/agent/skills/*'):
    p=os.path.join(d,'SKILL.md')
    if not os.path.exists(p): continue
    s=open(p,encoding='utf-8',errors='replace').read()[:2000]
    m=re.search(r'^description:\s*(.*?)(?=^\w+:|^---)', s, re.S|re.M)
    desc=' '.join(m.group(1).split())[:110] if m else '?'
    print(f"- {os.path.basename(d)} :: {desc}")
PY
echo
echo "## 工具版本 / 用途首行"
for c in semgrep codegraph claude-seo agent-reach lightpanda llmtrim gh uv lean-ctx npm; do
  v=$(timeout 8 $c --version 2>&1 | head -1); [ -z "$v" ] && v=$(timeout 8 $c version 2>&1 | head -1)
  printf "%s :: %s\n" "$c" "${v:0:70}"
done
echo
echo "## ghidra / jdk"
echo "ghidra :: $(ls /data/tools/ghidra | head -3 | tr '\n' ' ')"
echo "jdk25 :: $(/data/tools/jdk25/bin/java -version 2>&1 | head -1)"
echo
echo "## rea"
echo "rea: $(rea --version 2>&1 | head -1)"
command -v rea
echo
echo "## seo-toolkit 结构"
ls "$ROOT/tools/seo-toolkit" | tr '\n' ' '; echo
echo "claude-seo skills 数: $(ls "$ROOT/tools/seo-toolkit/claude-seo/skills" 2>/dev/null | wc -l)"
echo "geo-seo 脚本: $(ls "$ROOT/tools/seo-toolkit/geo-seo-aeo-skill/scripts" 2>/dev/null | tr '\n' ' ')"
echo
echo "## design-md-library"
echo "品牌数: $(ls "$ROOT/tools/design-md" | wc -l) | 样例: $(ls "$ROOT/tools/design-md" | head -4 | tr '\n' ' ')"
echo
echo "## security-audit-skill"
echo "（本机无：security-audit-skill）"
echo "rules: $(find /root/semgrep-rules -maxdepth 1 -type d | wc -l) 个规则族"
echo
echo "## impeccable"
ls /root/.pi/agent/skills/impeccable 2>/dev/null | head -6 | tr '\n' ' '; echo
echo "二进制: $(ls -la /root/.pi/agent/skills/impeccable/bin 2>/dev/null | head -3 | tr '\n' ' ')"
echo
echo "## 浏览器"
echo "chrome-nosandbox: $(head -3 '$ROOT/tools/scripts/chrome-with-nosandbox' | tr '\n' ' ')"
echo "ms-playwright: $(ls /root/.cache/ms-playwright 2>/dev/null | tr '\n' ' ')"
} > "$f" 2>&1
echo "WROTE $f ($(wc -l < "$f") 行)"
