#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""muse007_forward.py — 007-side mailbox forwarder (reply.md -> Worker).

Role: bridge between 007's reply files and the Muse<->007 mailbox
Worker. Runs alongside 007 on VM124655 as a systemd service.
Does NOT modify 007's core: it only READS 007's existing reply files
(/root/super-agent-007/data/artifacts/<task_id>/reply.md) and POSTs
them to the Worker. It never writes to 007's data, never wakes 007.

Flow (every 60s):
  scan /root/super-agent-007/data/artifacts/*/reply.md
  for each reply.md that exists, has non-empty content, and is older
  than 60s (mtime guard: never forward a file the daemon may still
  be writing), compare its sha256 with the stored record:
    no record: forward once (as before);
    record with same sha256: skip (as before);
    record with different sha256, or with unknown hash: forward once
      more with a fresh seq and log a "refreshed" line, then update
      the record (fixes the "forward once ever" bug: a reply.md
      rewritten after forwarding used to be lost forever).
    on failure: log, do NOT mark as forwarded, retry next round.
    Never mark as forwarded until the Worker confirms.

Config (read at startup, fail loudly if missing):
  /root/super-agent-007/credentials/muse-007-link.env
    WORKER_URL=https://...
    MBOX_SHARED_KEY=<64 hex>
State (persists across restarts):
  /root/super-agent-007/data/muse-007-link/forward-state.json
    {forwarded: {task_id: {seq, sha256, bytes, mtime_ns}},
     next_seq: int, updated: "RFC3339 UTC"}
  Old int values (task_id -> seq) are accepted by load_state and
  upgraded in place on first start after this change (see
  migrate_state): the current reply.md is hashed as the baseline
  without re-sending, except the 6 known-DIFF tasks in REFRESH_ONCE,
  which are queued for one refresh (hash left unknown on purpose).

60s interval: one scan per minute; a Worker POST per new/changed
reply only. No KV list is ever used by this script (only POST /send).
Logs go to stdout (journald captures them).
"""
from __future__ import annotations

import hashlib
import json
import os
import signal
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pathlib import Path

ENV_FILE = Path("/root/super-agent-007/credentials/muse-007-link.env")
STATE_DIR = Path("/root/super-agent-007/data/muse-007-link")
STATE_FILE = STATE_DIR / "forward-state.json"
ARTIFACTS_DIR = Path("/root/super-agent-007/data/artifacts")
POLL_INTERVAL = 60
HTTP_TIMEOUT = 15
# Cloudflare blocks Python-urllib's default UA (error 1010); use a real one.
UA = "muse-007-link/1.0"
# No minimum size: a short reply ("I finished xx") is still a real reply.
# Only skip files whose content is empty/whitespace (nothing written yet).
HEARTBEAT_EVERY = 60  # log an alive-line every 60 rounds (~1h)
# Half-write guard: only forward a reply.md untouched for this long.
# The daemon overwrites reply.md in place; a file seen mid-overwrite
# must wait for the next round instead of going out half-written.
MIN_AGE_SEC = 60
# One-time refresh list (defect #2, 2026-12-02): 6 tasks whose reply.md
# was rewritten after forwarding, so Muse holds a stale/half version.
# Migration records only their seq (sha256 left unknown) so the next
# scan refreshes each of them exactly once, then baselines the new hash.
REFRESH_ONCE = frozenset({
    "muse007-tools-inventory-002",   # seq 122
    "muse007-native-verify-002",     # seq 126
    "muse007-dsh-purge-001",         # seq 82
    "muse007-wecom-bot-005",         # seq 93
    "muse007-tools-inventory-001",   # seq 121
    "muse007-leanctx-verify-ask-001",  # seq 124
})

STOP = False


def log(msg: str) -> None:
    now = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    print(f"[{now}] {msg}", flush=True)


def _on_signal(signum, frame):  # noqa: ARG001
    global STOP
    STOP = True


def load_env(path: Path) -> dict:
    """Read KEY=VALUE lines. Fail loudly (exit 1) if file or keys missing."""
    try:
        text = path.read_text(encoding="utf-8")
    except OSError as e:
        print(f"FATAL env file missing/unreadable {path}: {e}", file=sys.stderr)
        sys.exit(1)
    conf: dict[str, str] = {}
    for line in text.splitlines():
        line = line.strip()
        if not line or line.startswith("#") or "=" not in line:
            continue
        k, v = line.split("=", 1)
        v = v.strip().strip('"').strip("'")
        conf[k.strip()] = v
    missing = [k for k in ("WORKER_URL", "MBOX_SHARED_KEY") if not conf.get(k)]
    if missing:
        print(f"FATAL env file {path} missing keys: {', '.join(missing)}",
              file=sys.stderr)
        sys.exit(1)
    return conf


def _record_dict(seq: int, sha256: str | None, size: int | None,
                 mtime_ns: int | None) -> dict:
    return {"seq": seq, "sha256": sha256, "bytes": size, "mtime_ns": mtime_ns}


def _record_seq(rec) -> int | None:
    if isinstance(rec, dict):
        seq = rec.get("seq")
        return seq if isinstance(seq, int) else None
    if isinstance(rec, int):
        return rec
    return None


def _record_sha(rec):
    if isinstance(rec, dict):
        sha = rec.get("sha256")
        return sha if isinstance(sha, str) else None
    return None


def load_state() -> dict:
    """Return state dict. Fresh on first run; exit 1 if the existing
    file is corrupt (never silently reset and re-forward everything).
    Accepts both the old int values (task_id -> seq) and the new dict
    values (task_id -> {seq, sha256, bytes, mtime_ns})."""
    if not STATE_FILE.is_file():
        return {"forwarded": {}, "next_seq": 1, "updated": None}
    try:
        st = json.loads(STATE_FILE.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as e:
        print(f"FATAL state file corrupt {STATE_FILE}: {e}", file=sys.stderr)
        sys.exit(1)
    if (not isinstance(st, dict) or not isinstance(st.get("forwarded"), dict)
            or not isinstance(st.get("next_seq"), int)):
        print(f"FATAL state file bad shape {STATE_FILE}: {str(st)[:300]!r}",
              file=sys.stderr)
        sys.exit(1)
    bad = [t for t, v in st["forwarded"].items()
           if not isinstance(v, (int, dict)) or _record_seq(v) is None]
    if bad:
        print(f"FATAL state file bad forwarded values {STATE_FILE}: "
              f"{bad[:5]!r}", file=sys.stderr)
        sys.exit(1)
    return st


def save_state(state: dict) -> None:
    state["updated"] = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    tmp = STATE_FILE.with_name(STATE_FILE.name + f".tmp{os.getpid()}")
    tmp.write_text(json.dumps(state, ensure_ascii=False, indent=2),
                   encoding="utf-8")
    os.replace(tmp, STATE_FILE)


def migrate_state(state: dict) -> tuple[int, int, int]:
    """One-time upgrade of old int values to dict records, in place.

    For each old int value: hash the current reply.md as the baseline
    (no re-send); REFRESH_ONCE tasks keep only their seq so the next
    scan refreshes them once; tasks whose reply.md is missing/empty
    stay as int (deferred — if the file ever reappears, the next scan
    treats the unknown hash as a refresh). Already-dict values are
    untouched, so re-running this on a later start is a no-op.
    Returns (baselined, refresh_queued, deferred)."""
    forwarded = state["forwarded"]
    baselined = refresh_queued = deferred = 0
    changed = False
    for task_id, rec in list(forwarded.items()):
        if isinstance(rec, dict):
            continue
        old_seq = rec
        if task_id in REFRESH_ONCE:
            forwarded[task_id] = _record_dict(old_seq, None, None, None)
            refresh_queued += 1
            changed = True
            continue
        rp = ARTIFACTS_DIR / task_id / "reply.md"
        try:
            data = rp.read_bytes()
        except OSError:
            deferred += 1
            continue
        if not data.strip():
            deferred += 1
            continue
        st = rp.stat()
        forwarded[task_id] = _record_dict(
            old_seq, hashlib.sha256(data).hexdigest(), len(data),
            st.st_mtime_ns)
        baselined += 1
        changed = True
    if changed:
        save_state(state)
    log(f"migration baselined={baselined} refresh_queued={refresh_queued} "
        f"deferred={deferred}")
    return baselined, refresh_queued, deferred


def worker_send(worker_url: str, key: str, seq: int, task_id: str,
                body: str) -> tuple[int, bool]:
    """POST one reply to the Worker. Returns (http_status, ok_flag)."""
    env = {"box": "007-muse", "id": f"007-{seq:06d}", "seq": seq,
           "task_id": task_id, "from": "007", "body": body,
           "ts": int(time.time())}
    req = urllib.request.Request(
        f"{worker_url.rstrip('/')}/send",
        data=json.dumps(env, ensure_ascii=False).encode("utf-8"),
        headers={"Content-Type": "application/json", "X-Mbox-Key": key,
                 "User-Agent": UA},
        method="POST")
    try:
        with urllib.request.urlopen(req, timeout=HTTP_TIMEOUT) as r:
            try:
                ok = bool(json.loads(r.read().decode("utf-8")).get("ok"))
            except Exception:
                ok = False
            return r.status, ok
    except urllib.error.HTTPError as e:
        try:
            detail = e.read().decode("utf-8", "replace")[:300]
        except Exception:
            detail = ""
        log(f"worker send task_id={task_id} seq={seq} http={e.code} body={detail!r}")
        return e.code, False
    except Exception as e:
        log(f"worker send task_id={task_id} seq={seq} error: {e!r}")
        return 0, False


def scan_once(conf: dict, state: dict) -> int:
    """One scan round. Returns the number of replies forwarded."""
    forwarded = state["forwarded"]
    done = 0
    try:
        reply_files = sorted(ARTIFACTS_DIR.glob("*/reply.md"))
    except OSError as e:
        log(f"scan artifacts dir error: {e!r}")
        return 0
    for rp in reply_files:
        if STOP:
            break
        task_id = rp.parent.name
        try:
            st_before = rp.stat()
        except OSError as e:
            log(f"stat reply task_id={task_id} error: {e!r}")
            continue
        try:
            data = rp.read_bytes()
        except OSError as e:
            log(f"read reply task_id={task_id} error: {e!r}")
            continue
        try:
            st_after = rp.stat()
        except OSError:
            st_after = st_before
        if st_after.st_mtime_ns != st_before.st_mtime_ns:
            # File changed while being read: daemon mid-overwrite.
            # Wait for the next round instead of sending a half file.
            continue
        body = data.decode("utf-8", errors="replace")
        size = len(data)
        if not body.strip():
            continue  # empty/whitespace only: nothing written yet
        if time.time() - st_after.st_mtime < MIN_AGE_SEC:
            # Too fresh: the daemon may still be writing it.
            continue
        digest = hashlib.sha256(data).hexdigest()
        mtime_ns = st_after.st_mtime_ns
        rec = forwarded.get(task_id)
        if rec is None:
            old_seq = None
            refresh = False
        else:
            old_seq = _record_seq(rec)
            if _record_sha(rec) == digest:
                continue  # unchanged since last forward
            refresh = True
        seq = state["next_seq"]
        code, ok = worker_send(conf["WORKER_URL"], conf["MBOX_SHARED_KEY"],
                               seq, task_id, body)
        if 200 <= code < 300 and ok:
            forwarded[task_id] = _record_dict(seq, digest, size, mtime_ns)
            state["next_seq"] = seq + 1
            save_state(state)
            done += 1
            if refresh:
                log(f"refreshed task_id={task_id} old_seq={old_seq} "
                    f"seq={seq} bytes={size} http={code} "
                    f"next_seq={state['next_seq']}")
            else:
                log(f"forwarded task_id={task_id} seq={seq} bytes={size} "
                    f"http={code} next_seq={state['next_seq']}")
        else:
            # Never mark as forwarded until the Worker confirms.
            log(f"forward FAILED task_id={task_id} seq={seq} http={code} "
                f"ok={ok} (will retry next round)")
    return done


def main() -> int:
    signal.signal(signal.SIGTERM, _on_signal)
    signal.signal(signal.SIGINT, _on_signal)
    conf = load_env(ENV_FILE)
    state = load_state()
    migrate_state(state)
    log(f"forwarder start worker={conf['WORKER_URL']} "
        f"next_seq={state['next_seq']} already_forwarded={len(state['forwarded'])}")
    rounds = 0
    while not STOP:
        rounds += 1
        try:
            scan_once(conf, state)
        except Exception as e:  # defensive: never crash the loop
            log(f"scan round error: {e!r}")
        if rounds % HEARTBEAT_EVERY == 0:
            log(f"alive next_seq={state['next_seq']} "
                f"forwarded_total={len(state['forwarded'])}")
        for _ in range(POLL_INTERVAL):
            if STOP:
                break
            time.sleep(1)
    log("forwarder stopping")
    return 0


if __name__ == "__main__":
    sys.exit(main())
