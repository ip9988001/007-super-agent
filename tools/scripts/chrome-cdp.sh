#!/usr/bin/env bash
# 启动带 CDP 的 Chromium（供 browser-tools 技能连 :9222）
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
PORT="${CDP_PORT:-9222}"
IS_WIN=0
case "$(uname -s 2>/dev/null || echo unknown)" in MINGW*|MSYS*|CYGWIN*) IS_WIN=1 ;; esac
CHROME="$(ls -d /root/.cache/ms-playwright/chromium-*/chrome-linux64/chrome 2>/dev/null | tail -1)"
if [ "$IS_WIN" = 1 ]; then
  # Windows（Git Bash）：优先 CHROME_EXE，其次 Playwright 的 chrome-win*/chrome.exe
  CHROME="${CHROME_EXE:-}"
  if [ -z "$CHROME" ] || [ ! -x "$CHROME" ]; then
    PWROOT="${PLAYWRIGHT_BROWSERS_PATH:-${LOCALAPPDATA:-$HOME/AppData/Local}/ms-playwright}"
    PWROOT_U="$PWROOT"
    if command -v cygpath >/dev/null 2>&1; then PWROOT_U="$(cygpath -u "$PWROOT" 2>/dev/null || echo "$PWROOT")"; fi
    CHROME="$(ls -d "$PWROOT_U"/chromium-*/chrome-win*/chrome.exe 2>/dev/null | tail -1)"
  fi
fi
[ -n "$CHROME" ] && [ -x "$CHROME" ] || { echo "ERR: chromium not found (playwright install chromium)" >&2; exit 3; }
if curl -s -m 2 "http://127.0.0.1:$PORT/json/version" >/dev/null 2>&1; then
  echo "OK: CDP already on :$PORT"; exit 0
fi
PROFILE="$ROOT/data/state/chrome-cdp/profile"
if [ "$IS_WIN" = 1 ] && command -v cygpath >/dev/null 2>&1; then PROFILE="$(cygpath -w "$PROFILE")"; fi
mkdir -p "$ROOT/data/state/chrome-cdp" "$ROOT/data/logs"
nohup "$CHROME" --headless=new --no-sandbox --disable-gpu --remote-debugging-port="$PORT" \
  --remote-debugging-address=127.0.0.1 --user-data-dir="$PROFILE" \
  --no-first-run --no-default-browser-check about:blank >"$ROOT/data/logs/chrome-cdp.log" 2>&1 &
echo "START: $CHROME (pid $!, cdp=127.0.0.1:$PORT)"
for i in $(seq 1 30); do sleep 1; curl -s -m 2 "http://127.0.0.1:$PORT/json/version" >/dev/null 2>&1 && { echo "OK: CDP ready on :$PORT"; exit 0; }; done
echo "ERR: CDP not ready in 30s (log $ROOT/data/logs/chrome-cdp.log)" >&2; exit 4
