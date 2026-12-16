#!/bin/sh
# cap-ops-lean-ctx 的包装器：lean-ctx 的 pathjail 要求显式 --root，
# 007 读的目标可能是任意绝对路径，这里按「目标文件父目录」设 root。
# 其它子命令（-c / grep / overview）原样透传。
set -e
LEAN=/root/.local/bin/lean-ctx
if [ "$1" = "read" ] && [ -n "$2" ]; then
  f="$2"; shift 2
  exec "$LEAN" read "$f" --root "$(dirname "$f")" "$@"
fi
exec "$LEAN" "$@"
