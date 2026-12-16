#!/bin/bash
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
# 能力目录保鲜体检：0 token 机械比对，只输出差异
# ★ 2026-11-16 修订：
#   1) 第 4 节 UNLISTED 排除依赖包自带的 console script（pip/uv 装的 python 脚本不算能力工具）
#   2) 第 5 节「待并入条目的报错」改指标：原来直接报文件行数（只写不读、只涨不跌，
#      129 条里绝大多数是早已被后续成功覆盖的历史失败）。现在改为：
#      · 7 天前的自动归档到 cap-errors.archive.jsonl（留证据，不算待办）
#      · 报「近 7 天 N 条 / 去重后 M 个问题」，M 才是真正要看的数
CAP="$ROOT/tools/capabilities"
STALE=${1:-7}
echo "## 1) 命令在位（MISSING = 目录可能过期）"
miss=0
for c in semgrep codegraph rea ghidra bandit pip-audit gitleaks trivy ast-grep sg gh jq ffmpeg pandoc tesseract magick lightpanda agent-reach lean-ctx llmtrim claude-seo rg git uv node python3; do
  command -v "$c" >/dev/null 2>&1 || { echo "  MISSING: $c"; miss=$((miss+1)); }
done
[ "$miss" = 0 ] && echo "  全部在位"
echo
echo "## 2) 条目时效"
total=$(find "$CAP" -name '*.md' 2>/dev/null | wc -l)
stale=$(find "$CAP" -name '*.md' -mtime +$STALE 2>/dev/null | wc -l)
echo "  共 $total 个 md，超过 ${STALE} 天未更新：$stale"
[ "$stale" -gt 0 ] && find "$CAP" -name '*.md' -mtime +$STALE 2>/dev/null | head -8 | sed 's|^|    |'
echo
echo "## 3) 版本快照"
for c in semgrep codegraph rea bandit gitleaks trivy ast-grep gh jq pandoc tesseract ffmpeg; do
  v=$($c --version 2>&1 | grep -oE "[0-9]+\.[0-9]+(\.[0-9]+)?" | head -1)
  printf "  %-11s %s\n" "$c" "$v"
done
echo
echo "## 4) 未收录命令（在 /usr/local/bin 但目录里搜不到名字；依赖包自带脚本不算）"
n=0
for f in /usr/local/bin/*; do
  b=$(basename "$f")
  case "$b" in node|nodejs|npm|npx|corepack|yarnpkg|python*|pi) continue;; esac
  # pip/uv 安装的 console script：首行 shebang 指向 python —— 属于依赖包附带，不是能力工具
  head -1 "$f" 2>/dev/null | grep -qi "python" && continue
  grep -rqs "$b" "$CAP" || { echo "  UNLISTED: $b"; n=$((n+1)); }
done
[ "$n" = 0 ] && echo "  无"
echo
echo "## 5) 失败回写记录（按问题指纹去重 + 7 天前自动归档）"
EF="$ROOT/data/state/cap-errors.jsonl"
EA="$ROOT/data/state/cap-errors.archive.jsonl"
if [ -s "$EF" ]; then
  python3 - "$EF" "$EA" "$STALE" <<'PY'
import json, sys, os, datetime, collections, hashlib
ef, ea, stale_days = sys.argv[1], sys.argv[2], int(sys.argv[3])
now = datetime.datetime.now(datetime.timezone.utc)
cut = now - datetime.timedelta(days=stale_days)
fresh, old = [], []
bad = 0
for line in open(ef, encoding='utf-8', errors='ignore'):
    line = line.strip()
    if not line:
        continue
    try:
        j = json.loads(line)
    except Exception:
        bad += 1
        continue
    ts = str(j.get('ts', ''))
    try:
        dt = datetime.datetime.fromisoformat(ts.replace('Z', '+00:00'))
    except Exception:
        old.append(line); continue
    (fresh if dt >= cut else old).append(line)
# 归档
if old:
    with open(ea, 'a', encoding='utf-8') as fh:
        for l in old:
            fh.write(l + '\n')
    with open(ef, 'w', encoding='utf-8') as fh:
        for l in fresh:
            fh.write(l + '\n')
def fp(j):
    cmd = str(j.get('cmd', ''))[:200]
    return hashlib.md5((str(j.get('action')) + '|' + cmd).encode()).hexdigest()[:8]
ACTIVE_H = 48   # 48 小时内没再复发 → 视为已解决，不计入「活跃问题」
active_cut = now - datetime.timedelta(hours=ACTIVE_H)
groups = {}   # fp -> {n, last_dt, last_j}
for l in fresh:
    try:
        j = json.loads(l)
    except Exception:
        continue
    k = fp(j)
    try:
        dt = datetime.datetime.fromisoformat(str(j.get('ts', '')).replace('Z', '+00:00'))
    except Exception:
        dt = None
    g = groups.setdefault(k, {'n': 0, 'last': None, 'j': j})
    g['n'] += 1
    if dt and (g['last'] is None or dt > g['last']):
        g['last'] = dt; g['j'] = j
active = [g for g in groups.values() if g['last'] and g['last'] >= active_cut]
print(f"  近 {stale_days} 天失败：{len(fresh)} 条 → 去重后 {len(groups)} 个不同问题，"
      f"其中 {ACTIVE_H} 小时内仍活跃 **{len(active)}** 个"
      + (f"；本次归档 {len(old)} 条历史（→ cap-errors.archive.jsonl）" if old else "")
      + (f"；无法解析 {bad} 条" if bad else ""))
for g in sorted(groups.values(), key=lambda x: -(x['n']))[:5]:
    tag = '活跃' if (g['last'] and g['last'] >= active_cut) else '已静默'
    when = g['last'].strftime('%m-%d %H:%M') if g['last'] else '?'
    j = g['j']
    print(f"    ×{g['n']} [{tag} 最后 {when}] [{j.get('action')}] {str(j.get('cmd', ''))[:80]}")
PY
else
  echo "  近 ${STALE} 天无失败"
fi
