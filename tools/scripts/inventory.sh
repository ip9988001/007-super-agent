#!/bin/bash
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
out="$ROOT/data/state/inventory"
mkdir -p "$out"
f="$out/raw-$(date +%Y%m%d-%H%M).txt"
{
echo "## 环境"
grep PRETTY_NAME /etc/os-release | cut -d= -f2 | tr -d '"'
echo "kernel: $(uname -r)"
echo "mem: $(free -m | awk 'NR==2{print $2}')MB"
echo "disk: $(df -h /data | tail -1 | awk '{print $2" total / "$4" free"}')"
echo "node $(node -v) | python $(python3 -V 2>&1 | cut -d' ' -f2)"
echo
echo "## 网关路由"
grep -oE "cmd === '/[a-z-]+'" /root/wecom-aibot-conn/bridge.py | grep -oE "/[a-z-]+" | sort -u | tr '\n' ' '
echo
echo
echo "## /data/bin（本机无）"
echo
echo
echo "## /data/tools（一层）"
for d in /data/tools/*/; do [ -d "$d" ] && echo "- $(basename "$d") :: $(ls "$d" 2>/dev/null | head -4 | tr '\n' ' ')"; done
echo
echo "## 关键 CLI 在位"
for c in semgrep rea codegraph claude-seo impeccable agent-reach rtk llmtrim gh uv lightpanda node python3 git curl jq rg ffmpeg pandoc chromium tesseract magick; do
  p=$(command -v "$c" 2>/dev/null); printf "%s|%s\n" "$c" "${p:-MISSING}"
done
echo
echo "## npm 全局"
npm ls -g --depth=0 2>/dev/null | tail -n +2 | sed 's/^[├└─│ ]*//'
echo
echo "## workspace 仓库"
for d in "$ROOT"/tools/*/; do [ -d "$d" ] && echo "- $(basename "$d") :: $(du -sh "$d" 2>/dev/null | cut -f1)"; done
echo
echo "## skills（name :: description 前 90 字）"
for s in /root/.agents/skills/*/ /root/.pi/agent/skills/*/; do
  [ -f "$s/SKILL.md" ] && echo "- $(basename "$s") :: $(grep -m1 '^description:' "$s/SKILL.md" 2>/dev/null | cut -c14-100)"
done
echo
echo "## pi 扩展数量"
ls -1 /root/.pi/agent/extensions/*.ts 2>/dev/null | wc -l
echo
echo "## 常驻进程"
ps aux | grep -vE 'grep|ps aux' | awk 'NR>1{print $11, $12}' | sort -u | head -15
} > "$f" 2>&1
echo "WROTE $f  ($(wc -l < "$f") 行)"
