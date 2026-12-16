#!/usr/bin/env bash
# 启动带 CDP 的 Chromium（供 browser-tools 技能连 :9222）
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
PORT="${CDP_PORT:-9222}"
CHROME="$(ls -d /root/.cache/ms-playwright/chromium-*/chrome-linux64/chrome 2>/dev/null | tail -1)"
[ -x "$CHROME" ] || { echo "ERR: chromium not found (playwright install chromium)" >&2; exit 3; }
if curl -s -m 2 "http://127.0.0.1:$PORT/json/version" >/dev/null 2>&1; then
  echo "OK: CDP already on :$PORT"; exit 0
fi
mkdir -p "$ROOT/data/state/chrome-cdp"
nohup "$CHROME" --headless=new --no-sandbox --disable-gpu --remote-debugging-port="$PORT" \
  --remote-debugging-address=127.0.0.1 --user-data-dir="$ROOT/data/state/chrome-cdp/profile" \
  --no-first-run --no-default-browser-check about:blank >"$ROOT/data/logs/chrome-cdp.log" 2>&1 &
echo "START: $CHROME (pid $!, cdp=127.0.0.1:$PORT)"
for i in $(seq 1 30); do sleep 1; curl -s -m 2 "http://127.0.0.1:$PORT/json/version" >/dev/null 2>&1 && { echo "OK: CDP ready on :$PORT"; exit 0; }; done
echo "ERR: CDP not ready in 30s (log $ROOT/data/logs/chrome-cdp.log)" >&2; exit 4
