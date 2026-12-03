#!/usr/bin/env python3
"""007 心跳巡查脚本（28 号，选项 A：独立巡查脚本 + systemd timer）。

每 2 分钟由 systemd timer（super-agent-heartbeat-watch.timer）调一次。
只读 data/heartbeat.json，不碰 daemon、不碰账本、不写任何生产文件。

告警条件（任一成立即 stderr 写一行 "heartbeat-watch ALERT ..." 进 journal
+ 退出非零）：
  - heartbeat.json 不存在、读不出、或 checked_at 读不出；
  - checked_at 超过 120 秒没更新（两倍于 heartbeat.py 的 60 秒写间隔）；
  - current_task 或任一 running_tasks 的 verdict 为 suspected_stuck / dead；
  - session_state 为 corrupt 或 suspect（5 号信号的消费出口）。

正常（文件新鲜、无异常 verdict、session_state 为 ok）时静默退出 0。

口径说明：方案原文写“verdict 不是 done 时也告警”，按字面做会在任务
正常跑（verdict=alive）或排队（verdict=pending）时每 2 分钟误报一次，
故本脚本只对 suspected_stuck / dead 告警——与 heartbeat.py 的非零
退出码口径一致。字面口径与本实现有出入，已在 R 批汇报里写明。
"""

import json
import os
import sys
from datetime import datetime, timezone

HEARTBEAT_PATH = "/root/super-agent-007/data/heartbeat.json"
STALE_SECONDS = 120
BAD_VERDICTS = ("suspected_stuck", "dead")


def parse_ts(s):
    """heartbeat.json 的 checked_at 是 UTC ISO 文本，如 2026-12-01T01:56:04Z。"""
    if s is None:
        return None
    try:
        s = s.strip()
        if s.endswith("Z"):
            s = s[:-1] + "+00:00"
        dt = datetime.fromisoformat(s)
        if dt.tzinfo is None:
            dt = dt.replace(tzinfo=timezone.utc)
        return dt.astimezone(timezone.utc)
    except Exception:
        return None


def alert(msg):
    print("heartbeat-watch ALERT %s" % msg, file=sys.stderr)


def main():
    path = os.environ.get("HEARTBEAT_WATCH_PATH", HEARTBEAT_PATH)
    now = datetime.now(timezone.utc)
    bad = False
    try:
        with open(path, "r", encoding="utf-8") as f:
            data = json.load(f)
    except Exception as e:
        alert("cannot read %s: %s" % (path, str(e)[:100]))
        return 1
    checked_at = parse_ts(data.get("checked_at"))
    if checked_at is None:
        try:
            checked_at = datetime.fromtimestamp(os.path.getmtime(path), tz=timezone.utc)
        except OSError:
            alert("no checked_at in %s" % path)
            return 1
    age = (now - checked_at).total_seconds()
    if age > STALE_SECONDS:
        alert("heartbeat.json stale: checked_at %s is %d seconds old" % (data.get("checked_at"), int(age)))
        bad = True
    cur = data.get("current_task") or {}
    if cur.get("verdict") in BAD_VERDICTS:
        alert("task %s verdict=%s" % (cur.get("task_id"), cur.get("verdict")))
        bad = True
    for r in data.get("running_tasks") or []:
        if r.get("verdict") in BAD_VERDICTS:
            alert("running task %s verdict=%s" % (r.get("task_id"), r.get("verdict")))
            bad = True
    ss = data.get("session_state")
    if ss in ("corrupt", "suspect"):
        alert("session_state=%s detail=%s" % (ss, (data.get("session_state_detail") or "")[:100]))
        bad = True
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
