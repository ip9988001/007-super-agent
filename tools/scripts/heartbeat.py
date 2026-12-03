#!/usr/bin/env python3
"""007 长活心跳轮询脚本（方案 A：外面做，不改 007 本体）。

每 60 秒由 systemd timer（super-agent-heartbeat.timer）调一次。
只读账本，写心跳文件 /root/super-agent-007/data/heartbeat.json。

只读红线：对 ledger.db 只用 SQLite 只读方式打开（mode=ro），全是 SELECT，
没有任何 INSERT/UPDATE/DELETE；不改 inbox_queue 的行；不派任务、不调工具。

判定规矩（先看终态，再看动静）：
  - inbox 状态 DONE/FAILED -> 已结束，verdict=done，正常等下一轮，不告警。
  - inbox 状态 PENDING     -> 还没开始跑，verdict=pending。
  - inbox 状态 RUNNING：
      idle < 900 秒         -> alive（活着）
      900 <= idle < 1800 秒 -> suspected_stuck（疑似卡住）
      idle >= 1800 秒       -> 先查 super-agent 进程：
                              进程在  -> suspected_stuck（只是疑似；单次工具调用
                                         最长可 1800 秒无行，不能直接判死）
                              进程不在 -> dead（判死）
  阈值 900/1800 与报告一致（900=二号判死线，1800=网关重排线）。

心跳文件每次轮询原子重写（写临时文件再 os.replace）。
文件里的 checked_at 就是本脚本自己的心跳——文件超过 2 分钟没更新，
说明轮询脚本死了。

28 号改动（2026-12-02，R 批）：
  - watcher_alive 不再写死 True，填本轮实测的 daemon_alive() 返回值。
  - main() 按 verdict 返回：当前任务或任一 running_tasks 的 verdict 为
    suspected_stuck / dead 时返回 1，其余返回 0（返回非零不会停掉 timer，
    下一次 60 秒照常跑；systemd 会在 journal 里留下失败记录）。
  - 消费者见 tools/scripts/heartbeat-watch.py（独立巡查脚本 + 2 分钟 timer）。

5 号巡查（2026-12-02，R 批，与 28 号同文件一次改完）：
  - 每次轮询加三项 session-state 检查：① session-state.json 做一次
    json.load，非法 JSON 即 corrupt；② ls session-state.json.corrupt.*，
    存在即 corrupt；③ session-state.json 的 mtime 超过 24 小时没变、且
    上一份 heartbeat.json 里最新任务是 RUNNING 态时记 suspect（闲时不变
    是正常的，所以第 ③ 条只记可疑、不判死；上一份 heartbeat.json 不存在
    时跳过第 ③ 条）。
  - 任一异常时 heartbeat.json 里加 "session_state"（corrupt/suspect/ok）
    与 "session_state_detail"（坏文件名或报错前 100 字）两个字段，同时
    stderr 打一行固定关键词进 journal：corrupt 用 "session-state ALERT ..."，
    suspect 用 "session-state SUSPECT ..."。
  - 口径说明：G3 的 5 号原文说 main() 无论 verdict 都 return 0 这一点不动，
    但 28 号（同批）明确要求 verdict 为 suspected_stuck/dead 时返回非零——
    以 28 号为准：退出码只由 verdict 决定，session-state 异常本身不改变
    退出码（只加字段 + journal 行）。

演练专用环境变量（timer 里不设，只供手工演练）：
  HEARTBEAT_TASK=muse007-find-unix-verify-001   只评这个 task_id（默认取 inbox 最新一行）
  HEARTBEAT_NOW=2026-12-01T01:57:00Z            把“现在”钉在指定时间
  HEARTBEAT_FORCE_STATUS=RUNNING                假装该任务是这个 inbox 状态
  HEARTBEAT_SUSPECT_SECONDS=60                  疑似阈值（默认 900）
  HEARTBEAT_DEAD_SECONDS=120                    判死阈值（默认 1800）
  HEARTBEAT_ASSUME_DAEMON_DEAD=1                假装 super-agent 进程已死
  HEARTBEAT_OUT=/tmp/hb-drill.json              写到别处，不动正式心跳文件
"""

import glob
import json
import os
import sqlite3
import subprocess
import sys
import tempfile
from datetime import datetime, timezone

DB_PATH = "/root/super-agent-007/data/ledger.db"
OUT_PATH = "/root/super-agent-007/data/heartbeat.json"
SUSPECT_SECONDS = 900
DEAD_SECONDS = 1800
SESSION_STATE_FILENAME = "session-state.json"
SESSION_STATE_STALE_SECONDS = 24 * 3600


def parse_ts(s):
    """账本 ts 是 UTC ISO 文本，如 2026-12-01T01:56:04Z。"""
    if s is None:
        return None
    s = s.strip()
    if s.endswith("Z"):
        s = s[:-1] + "+00:00"
    dt = datetime.fromisoformat(s)
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt.astimezone(timezone.utc)


def fmt_ts(dt):
    return dt.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def daemon_alive():
    """super-agent 服务活着吗。先问 systemctl，问不到再用 pgrep 兜底。"""
    if os.environ.get("HEARTBEAT_ASSUME_DAEMON_DEAD") == "1":
        return False
    try:
        r = subprocess.run(
            ["systemctl", "is-active", "--quiet", "super-agent"],
            timeout=10,
        )
        return r.returncode == 0
    except Exception:
        pass
    try:
        r = subprocess.run(
            ["pgrep", "-f", "/root/super-agent-007/super-agent"],
            capture_output=True,
            timeout=10,
        )
        return r.returncode == 0 and bool(r.stdout.strip())
    except Exception:
        return False


def judge(status, idle_seconds, is_daemon_alive, suspect_s, dead_s):
    """先看终态，再看动静。返回 (verdict, note)。"""
    if status in ("DONE", "FAILED"):
        return "done", "终态（%s），正常等下一轮，不告警" % status
    if status == "PENDING":
        return "pending", "还没开始跑，在排队等取走"
    if status != "RUNNING":
        return "alive", "未知状态 %s，按正常处理" % status
    if idle_seconds is None:
        return "suspected_stuck", "RUNNING 但账本里没有任何活动时间戳，无法判断，按疑似处理"
    if idle_seconds < suspect_s:
        return "alive", "正在跑，最近 %d 秒内有活动" % idle_seconds
    if idle_seconds < dead_s:
        return "suspected_stuck", "RUNNING 且 %d 秒无新活动（阈值 %d 秒），疑似卡住" % (
            idle_seconds,
            suspect_s,
        )
    if is_daemon_alive:
        return "suspected_stuck", (
            "RUNNING 且 %d 秒无新活动，已过判死线 %d 秒，但 super-agent 进程还在，"
            "只算疑似（单次工具调用最长可 1800 秒无行），不能直接判死"
            % (idle_seconds, dead_s)
        )
    return "dead", "RUNNING 且 %d 秒无新活动，super-agent 进程已不在，判死" % idle_seconds


def check_session_state(data_dir, prev_heartbeat_path, now):
    """5 号巡查：三项 session-state 检查。

    返回 (state, detail)：state 为 ok/suspect/corrupt；detail 为坏文件名
    或报错前 100 字，ok 时为空串。异常只写字段 + journal 行，不改变
    退出码（退出码只由 verdict 决定，见 28 号）。
    session-state.json 与 heartbeat.json 在同一数据目录下（data_dir 由
    HEARTBEAT_OUT 所在目录推导，生产与隔离测试都适用）。
    """
    state_path = os.path.join(data_dir, SESSION_STATE_FILENAME)
    # ① 读一次 json.load，非法 JSON 即异常（含文件不存在）。
    try:
        with open(state_path, "r", encoding="utf-8") as f:
            json.load(f)
    except Exception as e:
        detail = str(e)[:100]
        print("session-state ALERT %s invalid JSON: %s" % (SESSION_STATE_FILENAME, detail), file=sys.stderr)
        return "corrupt", detail
    # ② .corrupt.* 留证文件存在即异常。
    corrupt = sorted(glob.glob(state_path + ".corrupt.*"))
    if corrupt:
        detail = os.path.basename(corrupt[0])
        print("session-state ALERT corrupt file present: %s" % detail, file=sys.stderr)
        return "corrupt", detail
    # ③ mtime 超过 24 小时没变，且上一份 heartbeat.json 里最新任务是 RUNNING。
    try:
        mtime = os.path.getmtime(state_path)
    except OSError:
        return "ok", ""
    age = (now - datetime.fromtimestamp(mtime, tz=timezone.utc)).total_seconds()
    if age <= SESSION_STATE_STALE_SECONDS:
        return "ok", ""
    try:
        with open(prev_heartbeat_path, "r", encoding="utf-8") as f:
            prev = json.load(f)
    except Exception:
        return "ok", ""
    cur = (prev or {}).get("current_task") or {}
    if cur.get("status") != "RUNNING":
        return "ok", ""
    detail = "%s unchanged for %d seconds while task %s RUNNING" % (
        SESSION_STATE_FILENAME,
        int(age),
        cur.get("task_id"),
    )
    print("session-state SUSPECT %s" % detail, file=sys.stderr)
    return "suspect", detail


def exit_code_for(verdict, running):
    """28 号：按 verdict 返回。当前任务或任一 running 任务的 verdict 为
    suspected_stuck / dead 时返回 1，其余返回 0。"""
    if verdict in ("suspected_stuck", "dead"):
        return 1
    for r in running or []:
        if r.get("verdict") in ("suspected_stuck", "dead"):
            return 1
    return 0


def main():
    suspect_s = int(os.environ.get("HEARTBEAT_SUSPECT_SECONDS", SUSPECT_SECONDS))
    dead_s = int(os.environ.get("HEARTBEAT_DEAD_SECONDS", DEAD_SECONDS))
    out_path = os.environ.get("HEARTBEAT_OUT", OUT_PATH)
    data_dir = os.path.dirname(out_path) or "."
    now = datetime.now(timezone.utc)
    if os.environ.get("HEARTBEAT_NOW"):
        now = parse_ts(os.environ["HEARTBEAT_NOW"])
    task_override = os.environ.get("HEARTBEAT_TASK")
    force_status = os.environ.get("HEARTBEAT_FORCE_STATUS")

    # 只读打开账本。mode=ro 由 SQLite 强制执行：任何写操作都会直接报错，
    # 脚本里也没有任何 INSERT/UPDATE/DELETE 语句。
    con = sqlite3.connect("file:%s?mode=ro" % DB_PATH, uri=True)
    try:
        if task_override:
            row = con.execute(
                "SELECT id, task_id, status, created_ts, updated_ts"
                " FROM inbox_queue WHERE task_id=? ORDER BY id DESC LIMIT 1",
                (task_override,),
            ).fetchone()
            if row is None:
                print("heartbeat: inbox 里没有任务 %s" % task_override, file=sys.stderr)
                return 1
        else:
            row = con.execute(
                "SELECT id, task_id, status, created_ts, updated_ts"
                " FROM inbox_queue ORDER BY id DESC LIMIT 1"
            ).fetchone()
            if row is None:
                alive = daemon_alive()
                ss_state, ss_detail = check_session_state(data_dir, out_path, now)
                result = {
                    "checked_at": fmt_ts(now),
                    "watcher_alive": alive,
                    "thresholds": {"suspect_seconds": suspect_s, "dead_seconds": dead_s},
                    "daemon_alive": alive,
                    "current_task": None,
                    "running_tasks": [],
                    "session_state": ss_state,
                    "session_state_detail": ss_detail,
                    "note": "收件箱是空的，没有任务",
                }
                write_out(out_path, result)
                print("heartbeat: inbox empty, verdict=alive")
                return exit_code_for("alive", [])

        inbox_id, task_id, status, created_ts, updated_ts = row
        if force_status:
            status = force_status
        last = con.execute(
            "SELECT MAX(ts) FROM ("
            " SELECT ts FROM execution_ledger WHERE task_id=?"
            " UNION ALL SELECT ts FROM expense_ledger WHERE task_id=?)",
            (task_id, task_id),
        ).fetchone()[0]
        last_dt = parse_ts(last) or parse_ts(updated_ts) or parse_ts(created_ts)
        idle = None
        if last_dt is not None:
            idle = max(0, int((now - last_dt).total_seconds()))
        alive = daemon_alive()
        verdict, note = judge(status, idle, alive, suspect_s, dead_s)
        current = {
            "task_id": task_id,
            "inbox_id": inbox_id,
            "status": status,
            "last_activity": fmt_ts(last_dt) if last_dt else None,
            "idle_seconds": idle,
            "verdict": verdict,
            "note": note,
        }

        running = []
        for r in con.execute(
            "SELECT task_id, status FROM inbox_queue WHERE status='RUNNING'"
            " ORDER BY id DESC"
        ).fetchall():
            t_status = r[1]
            t_last = con.execute(
                "SELECT MAX(ts) FROM ("
                " SELECT ts FROM execution_ledger WHERE task_id=?"
                " UNION ALL SELECT ts FROM expense_ledger WHERE task_id=?)",
                (r[0], r[0]),
            ).fetchone()[0]
            t_dt = parse_ts(t_last)
            t_idle = max(0, int((now - t_dt).total_seconds())) if t_dt else None
            v, n = judge(t_status, t_idle, alive, suspect_s, dead_s)
            running.append(
                {
                    "task_id": r[0],
                    "status": t_status,
                    "last_activity": fmt_ts(t_dt) if t_dt else None,
                    "idle_seconds": t_idle,
                    "verdict": v,
                    "note": n,
                }
            )
    finally:
        con.close()

    # 5 号巡查在写出之前跑：第 ③ 条要读上一份 heartbeat.json。
    ss_state, ss_detail = check_session_state(data_dir, out_path, now)
    result = {
        "checked_at": fmt_ts(now),
        "watcher_alive": alive,
        "thresholds": {"suspect_seconds": suspect_s, "dead_seconds": dead_s},
        "daemon_alive": alive,
        "current_task": current,
        "running_tasks": running,
        "session_state": ss_state,
        "session_state_detail": ss_detail,
    }
    write_out(out_path, result)
    print(
        "heartbeat: task=%s status=%s idle=%s verdict=%s"
        % (task_id, status, idle, verdict)
    )
    return exit_code_for(verdict, running)


def write_out(out_path, result):
    """原子写：写临时文件再 rename，读的一方永远拿到完整文件。"""
    d = os.path.dirname(out_path)
    fd, tmp = tempfile.mkstemp(dir=d, prefix=".heartbeat-", suffix=".tmp")
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            json.dump(result, f, ensure_ascii=False, indent=2)
            f.write("\n")
        os.replace(tmp, out_path)
    except Exception:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise


if __name__ == "__main__":
    sys.exit(main())
