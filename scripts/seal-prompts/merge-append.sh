#!/usr/bin/env bash
# 把 prompts-append/*.md 合并进 scripts/prompts/*.txt，重封，校验，然后清空追加文件。
# 用法：
#   scripts/seal-prompts/merge-append.sh [--dry]
# 依赖：PROMPT_KEY（非 dry 模式）、go
set -euo pipefail

APPEND_DIR="${PROMPT_APPEND_DIR:-step1/src/prompts-append}"
PROMPTS_DIR="scripts/prompts"
ASSETS="internal/prompt/assets_gen.go"
DRY=0
[ "${1:-}" = "--dry" ] && DRY=1

cd "$(dirname "$0")/../.."

if [ ! -d "$APPEND_DIR" ]; then
  echo "追加目录不存在：$APPEND_DIR" >&2
  exit 1
fi

files=()
while IFS= read -r -d '' f; do
  [ -s "$f" ] && files+=("$f")
done < <(find "$APPEND_DIR" -maxdepth 1 -name '*.md' -print0 | sort -z)

if [ ${#files[@]} -eq 0 ]; then
  echo "没有非空追加文件，无需合并。"
  exit 0
fi

echo "待合并 ${#files[@]} 个追加文件："
for f in "${files[@]}"; do
  printf "  %-40s %s 字\n" "$(basename "$f")" "$(wc -m < "$f")"
done

if [ "$DRY" = "1" ]; then
  echo "（dry-run，不修改任何文件）"
  exit 0
fi

if [ -z "${PROMPT_KEY:-}" ]; then
  echo "缺少 PROMPT_KEY，拒绝重封。" >&2
  exit 1
fi

ts=$(date +%Y%m%d-%H%M%S)
bak="backup-merge-$ts"
mkdir -p "$bak"
cp -a "$PROMPTS_DIR" "$bak/prompts"
cp -a "$ASSETS" "$bak/assets_gen.go"
keys_before=$(grep -oE '"[0-9]{2}[a-z_]+":' "$ASSETS" | sort)

restore() {
  echo "失败，回滚…" >&2
  rm -rf "$PROMPTS_DIR"
  cp -a "$bak/prompts" "$PROMPTS_DIR"
  cp -a "$bak/assets_gen.go" "$ASSETS"
}

for f in "${files[@]}"; do
  name=$(basename "$f" .md)
  target="$PROMPTS_DIR/$name.txt"
  if [ ! -f "$target" ]; then
    echo "目标资产不存在：$target" >&2
    restore
    exit 1
  fi
  printf '\n\n' >> "$target"
  cat "$f" >> "$target"
done

if ! go run ./scripts/seal-prompts; then
  restore
  exit 1
fi

keys_after=$(grep -oE '"[0-9]{2}[a-z_]+":' "$ASSETS" | sort)
if [ "$keys_before" != "$keys_after" ]; then
  echo "资产 key 集合发生变化，回滚。" >&2
  restore
  exit 1
fi

for f in "${files[@]}"; do
  : > "$f"
done

echo "合并完成：${#files[@]} 个追加文件已并入密文，追加文件已清空。"
echo "备份：$bak"
