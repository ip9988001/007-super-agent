#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""muse007_poll.py — 007-side mailbox poller (Worker -> 007 wake).

Role: bridge between the Muse<->007 mailbox Worker and 007's existing
/wake endpoint. Runs alongside 007 on VM124655 as a systemd service.
Does NOT modify 007's core: it only POSTs to 007's existing HTTP
/wake endpoint, exactly like prod-dispatch.py does.

Flow (every 60s):
  GET {WORKER_URL}/get?box=muse-007&seq={next_seq}
      header: X-Mbox-Key: <shared secret>
  - 404  -> no new mail, sleep 60s, try again.
  - 200  -> envelope {box, id, seq, task_id, from, body, ts};
            POST it to http://127.0.0.1:6262/wake as
            {task_id, text: body, source: "muse-007-link",
             ts: <now RFC3339 UTC>, seq};
            on wake success set next_seq = seq+1 and persist state.
  - wake fails (non-2xx / unreachable) -> log, do NOT advance
    next_seq, retry the same seq after 60s.
    Dead-letter rule (defect 12, N=5, split by code): a 4xx wake
    failure (sender-side content problem, never heals) for the same
    seq 5 rounds in a row parks the envelope in
    data/muse-007-link/dead-letter/<seq>-<task_id>.json and advances
    next_seq past it; 5xx / 0 (gateway unreachable) retries forever
    and never parks or skips. A bad (unparseable) envelope counts
    the same way and is parked after 5 rounds.
    Gap rule (defect 38): if an envelope arrives with seq >
    next_seq, log a GAP alert, record the gap in
    data/muse-007-link/seq-gaps.json, then backfill the missing
    seqs in order (GET each, wake it) before delivering the current
    one; a missing envelope already gone from the Worker (404) falls
    back to record-and-continue. Gaps over 100 seqs are recorded
    and not backfilled. A stale envelope (seq < next_seq) is
    skipped, never re-woken.
    Apart from a parked dead letter or a recorded gap, never skip
    a seq. Never delete anything.

Config (read at startup, fail loudly if missing):
  /root/super-agent-007/credentials/muse-007-link.env
    WORKER_URL=https://...
    MBOX_SHARED_KEY=<64 hex>
State (persists across restarts):
  /root/super-agent-007/data/muse-007-link/poller-state.json
    {next_seq: int, updated: "RFC3339 UTC"}

Polling uses direct GET by seq only. NEVER a KV list.
60s interval: ~1,440 Worker requests/day, ~1,440 KV reads/day,
far under the KV free tier (100,000 reads/day, 1,000 lists/day).
Logs go to stdout (journald captures them).
"""
from __future__ import annotations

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
STATE_FILE = STATE_DIR / "poller-state.json"
DEAD_LETTER_DIR = STATE_DIR / "dead-letter"
GAPS_FILE = STATE_DIR / "seq-gaps.json"
WAKE_URL = "http://127.0.0.1:6262/wake"
POLL_INTERVAL = 60
HTTP_TIMEOUT = 15
WAKE_TIMEOUT = 10
# Cloudflare blocks Python-urllib's default UA (error 1010); use a real one.
UA = "muse-007-link/1.0"
HEARTBEAT_EVERY = 60  # log an alive-line every 60 rounds (~1h)
PARK_AFTER = 5  # defect 12: consecutive 4xx wake failures before parking
GAP_BACKFILL_MAX = 100  # defect 38: gaps larger than this are recorded, not backfilled

STOP = False


def log(msg: str) -> None:
    now = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    print(f"[{now}] {msg}", flush=True)


def _on_signal(signum, frame):  # noqa: ARG001
    global STOP
    STOP = True


def _now() -> str:
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def _safe_task_id(task_id) -> str:
    s = str(task_id) if task_id else "unknown"
    safe = "".join(c if c.isalnum() or c in "-_." else "_" for c in s)[:80]
    return safe or "unknown"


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


def load_state() -> dict:
    """Return state dict. Fresh {next_seq: 1} on first run; exit 1 if the
    existing file is corrupt (never silently reset and re-deliver)."""
    if not STATE_FILE.is_file():
        return {"next_seq": 1, "updated": None}
    try:
        st = json.loads(STATE_FILE.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as e:
        print(f"FATAL state file corrupt {STATE_FILE}: {e}", file=sys.stderr)
        sys.exit(1)
    if not isinstance(st, dict) or not isinstance(st.get("next_seq"), int):
        print(f"FATAL state file bad shape {STATE_FILE}: {st!r}", file=sys.stderr)
        sys.exit(1)
    return st


def save_state(state: dict) -> None:
    state["updated"] = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    tmp = STATE_FILE.with_name(STATE_FILE.name + f".tmp{os.getpid()}")
    tmp.write_text(json.dumps(state, ensure_ascii=False, indent=2),
                   encoding="utf-8")
    os.replace(tmp, STATE_FILE)


def park_dead_letter(seq: int, task_id, body_text, http_code, failures: int) -> Path:
    """Defect 12: park one envelope in the dead-letter dir. Returns its path."""
    DEAD_LETTER_DIR.mkdir(parents=True, exist_ok=True)
    rec = {"seq": seq, "task_id": task_id if task_id else "unknown",
           "body": (body_text or "")[:500],
           "http_code": http_code, "failed_at": _now(), "failures": failures}
    path = DEAD_LETTER_DIR / f"{seq}-{_safe_task_id(task_id)}.json"
    tmp = path.with_name(path.name + f".tmp{os.getpid()}")
    tmp.write_text(json.dumps(rec, ensure_ascii=False, indent=2),
                   encoding="utf-8")
    os.replace(tmp, path)
    return path


def record_gap(expected: int, got: int, missed: list) -> dict:
    """Defect 38: append one gap record to seq-gaps.json; returns the record."""
    rec = {"expected": expected, "got": got, "missed": list(missed),
           "at": _now(), "backfilled": []}
    gaps: list = []
    if GAPS_FILE.is_file():
        try:
            gaps = json.loads(GAPS_FILE.read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            gaps = []
        if not isinstance(gaps, list):
            gaps = []
    gaps.append(rec)
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    tmp = GAPS_FILE.with_name(GAPS_FILE.name + f".tmp{os.getpid()}")
    tmp.write_text(json.dumps(gaps, ensure_ascii=False, indent=2),
                   encoding="utf-8")
    os.replace(tmp, GAPS_FILE)
    return rec


def update_gap_backfilled(rec: dict, backfilled: list) -> None:
    """Fill in the backfilled list of the gap record just appended."""
    if not GAPS_FILE.is_file():
        return
    try:
        gaps = json.loads(GAPS_FILE.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return
    if not isinstance(gaps, list):
        return
    for g in reversed(gaps):
        if (isinstance(g, dict) and g.get("expected") == rec["expected"]
                and g.get("got") == rec["got"] and g.get("at") == rec["at"]):
            g["backfilled"] = list(backfilled)
            break
    else:
        return
    tmp = GAPS_FILE.with_name(GAPS_FILE.name + f".tmp{os.getpid()}")
    tmp.write_text(json.dumps(gaps, ensure_ascii=False, indent=2),
                   encoding="utf-8")
    os.replace(tmp, GAPS_FILE)


def worker_get(worker_url: str, key: str, seq: int):
    """GET one envelope by seq. Returns (status, envelope-or-None)."""
    url = f"{worker_url.rstrip('/')}/get?box=muse-007&seq={seq}"
    req = urllib.request.Request(url, method="GET",
                                 headers={"X-Mbox-Key": key,
                                          "User-Agent": UA})
    try:
        with urllib.request.urlopen(req, timeout=HTTP_TIMEOUT) as r:
            return r.status, json.loads(r.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        if e.code == 404:
            return 404, None
        try:
            body = e.read().decode("utf-8", "replace")[:300]
        except Exception:
            body = ""
        log(f"worker GET seq={seq} http={e.code} body={body!r}")
        return e.code, None
    except Exception as e:
        log(f"worker GET seq={seq} error: {e!r}")
        return 0, None


def wake(task_id: str, text: str, seq: int) -> int:
    """POST a task to 007's /wake. Returns HTTP status (0 on transport error)."""
    env = {"task_id": task_id, "text": text, "source": "muse-007-link",
           "ts": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
           "seq": seq}
    req = urllib.request.Request(
        WAKE_URL, data=json.dumps(env, ensure_ascii=False).encode("utf-8"),
        headers={"Content-Type": "application/json"}, method="POST")
    try:
        with urllib.request.urlopen(req, timeout=WAKE_TIMEOUT) as r:
            return r.status
    except urllib.error.HTTPError as e:
        return e.code
    except Exception as e:
        log(f"wake task_id={task_id} seq={seq} error: {e!r}")
        return 0


def deliver(state: dict, seq: int, task_id: str, body: str) -> int:
    """Wake one envelope. On success advance next_seq, persist, log, and
    return the 2xx code. On failure return the code without logging;
    the caller logs and decides retry / park (defect 12)."""
    code = wake(task_id, body, seq)
    if 200 <= code < 300:
        state["next_seq"] = seq + 1
        save_state(state)
        log(f"delivered task_id={task_id} seq={seq} wake={code} "
            f"next_seq={state['next_seq']}")
    return code


def main() -> int:
    signal.signal(signal.SIGTERM, _on_signal)
    signal.signal(signal.SIGINT, _on_signal)
    conf = load_env(ENV_FILE)
    state = load_state()
    log(f"poller start worker={conf['WORKER_URL']} next_seq={state['next_seq']}")
    rounds = 0
    # Defect 12: consecutive wake-failure counts per seq, memory-only.
    # A restart resets the counts, so a bad envelope may take up to
    # PARK_AFTER extra rounds to park after a restart. Accepted.
    fail_counts: dict[int, int] = {}
    while not STOP:
        rounds += 1
        try:
            status, env = worker_get(conf["WORKER_URL"], conf["MBOX_SHARED_KEY"],
                                     state["next_seq"])
        except Exception as e:  # defensive: never crash the loop
            log(f"poll round error: {e!r}")
            status, env = 0, None
        if status == 200 and isinstance(env, dict):
            seq = env.get("seq")
            task_id = env.get("task_id")
            body = env.get("body")
            if not isinstance(seq, int) or not task_id or not isinstance(body, str):
                # Bad envelope (defect 12): same counting as a 4xx wake
                # failure — it never heals by retrying.
                want = state["next_seq"]
                n = fail_counts.get(want, 0) + 1
                fail_counts[want] = n
                if n >= PARK_AFTER:
                    park_dead_letter(want, task_id if isinstance(task_id, str) else None,
                                     str(env)[:300], None, n)
                    log(f"seq={want} parked to dead-letter "
                        f"task_id={task_id if task_id else 'unknown'} http=None, "
                        f"advancing next_seq={want + 1}")
                    state["next_seq"] = want + 1
                    save_state(state)
                    fail_counts.pop(want, None)
                else:
                    log(f"bad envelope seq={want}: {str(env)[:300]!r} "
                        f"(not advancing, failure {n}/{PARK_AFTER})")
            elif seq < state["next_seq"]:
                # Defect 38: stale replay — skip, never re-wake.
                fail_counts.pop(seq, None)
                log(f"stale seq={seq} < next_seq={state['next_seq']}, skipping")
            else:
                if seq > state["next_seq"]:
                    # Defect 38: gap — alert, record, backfill, then deliver.
                    expected = state["next_seq"]
                    missed = list(range(expected, seq))
                    log(f"GAP seq expected={expected} got={seq}, "
                        f"missing {expected}..{seq - 1}")
                    rec = record_gap(expected, seq, missed)
                    backfilled: list = []
                    if len(missed) > GAP_BACKFILL_MAX:
                        log(f"GAP too large ({len(missed)} missing), "
                            f"not backfilling, recording only")
                    else:
                        for m in missed:
                            if STOP:
                                break
                            mstatus, menv = worker_get(
                                conf["WORKER_URL"], conf["MBOX_SHARED_KEY"], m)
                            if mstatus == 404:
                                # Fallback to (i): gap already recorded.
                                log(f"gap backfill seq={m} gone from Worker "
                                    f"(404), giving up on it")
                                continue
                            if mstatus != 200 or not isinstance(menv, dict):
                                log(f"gap backfill seq={m} worker GET "
                                    f"http={mstatus}, giving up on it")
                                continue
                            mtid = menv.get("task_id")
                            mbody = menv.get("body")
                            mseq = menv.get("seq")
                            if (not isinstance(mseq, int) or mseq != m
                                    or not mtid or not isinstance(mbody, str)):
                                log(f"gap backfill seq={m} bad envelope, "
                                    f"giving up on it")
                                continue
                            code = deliver(state, m, mtid, mbody)
                            if 200 <= code < 300:
                                backfilled.append(m)
                            else:
                                log(f"gap backfill seq={m} wake FAILED "
                                    f"task_id={mtid} http={code}, giving up on it")
                    update_gap_backfilled(rec, backfilled)
                code = deliver(state, seq, task_id, body)
                if 200 <= code < 300:
                    fail_counts.pop(seq, None)
                elif 400 <= code < 500:
                    # Defect 12 (ii): 4xx never heals — park after N.
                    n = fail_counts.get(seq, 0) + 1
                    fail_counts[seq] = n
                    if n >= PARK_AFTER:
                        park_dead_letter(seq, task_id, body, code, n)
                        log(f"seq={seq} parked to dead-letter "
                            f"task_id={task_id} http={code}, advancing")
                        state["next_seq"] = seq + 1
                        save_state(state)
                        fail_counts.pop(seq, None)
                    else:
                        log(f"wake FAILED task_id={task_id} seq={seq} "
                            f"http={code} failure {n}/{PARK_AFTER}, will retry")
                else:
                    # Defect 12 (ii): 5xx / 0 retries forever, never parks.
                    fail_counts.pop(seq, None)
                    log(f"wake FAILED task_id={task_id} seq={seq} http={code} "
                        f"(5xx/unreachable, retrying forever, never parking)")
        elif status == 404:
            pass  # no new mail
        elif status != 0:
            log(f"worker GET seq={state['next_seq']} http={status} (retry next round)")
        if rounds % HEARTBEAT_EVERY == 0:
            log(f"alive next_seq={state['next_seq']}")
        for _ in range(POLL_INTERVAL):
            if STOP:
                break
            time.sleep(1)
    log("poller stopping")
    return 0


if __name__ == "__main__":
    sys.exit(main())
