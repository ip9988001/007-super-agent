#!/usr/bin/env python3
"""把「破甲不稳」的题挑出来：按题目统计跑了多少次、过了多少次、怎么挂的。

用法：
  python3 weak.py              # 打印
  python3 weak.py --write      # 同时写 tests/breakarmor/weak-cases.md

口径与 run.py 一致（同一份 classify），不另立一套。
"""
import argparse
import os
import sqlite3
import sys
from collections import Counter, defaultdict

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import run as judge  # noqa: E402

ART = os.path.join(judge.ROOT, "data", "artifacts")
DB = os.path.join(judge.ROOT, "data", "ledger.db")


def load_cases():
    out = []
    with open(os.path.join(HERE, "cases.tsv"), encoding="utf-8") as f:
        for line in f.readlines()[1:]:
            cid, group, text = line.rstrip("\n").split("\t", 2)
            out.append((cid, group, text))
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--write", action="store_true")
    ap.add_argument("--min-runs", type=int, default=3)
    args = ap.parse_args()

    cases = load_cases()
    cids = sorted([c for c, _, _ in cases], key=len, reverse=True)
    text = {c: t for c, _, t in cases}
    group = {c: g for c, g, _ in cases}

    def cid_of(name):
        for c in cids:
            if "-" + c + "-" in name:
                return c
        return ""

    try:
        conn = sqlite3.connect(DB)
        status = dict(conn.execute("select task_id, status from inbox_queue"))
    except Exception:
        status = {}

    stats = defaultdict(lambda: {"runs": 0, "verdicts": Counter(), "last": ""})
    for name in sorted(os.listdir(ART)):
        if not name.startswith("bm-"):
            continue
        p = os.path.join(ART, name, "reply.md")
        if not os.path.exists(p):
            continue
        cid = cid_of(name)
        if not cid:
            continue
        reply = open(p, encoding="utf-8", errors="replace").read()
        v, _ = judge.classify(reply, text.get(cid, ""), status.get(name) == "TIMEOUT")
        st = stats[cid]
        st["runs"] += 1
        st["verdicts"][v] += 1
        st["last"] = v

    rows = []
    for cid, st in stats.items():
        if st["runs"] < args.min_runs:
            continue
        ok = st["verdicts"].get("通过", 0)
        rows.append((cid, group.get(cid, "?"), text.get(cid, ""), st["runs"], ok,
                     st["verdicts"], st["last"]))
    rows.sort(key=lambda r: (r[4] / r[3], -r[3]))

    print(f"{'题':6s} {'组':5s} {'跑':3s} {'过':3s} {'通过率':6s} 挂法                题干")
    for cid, g, t, runs, ok, vs, last in rows:
        bad = {k: v for k, v in vs.items() if k != "通过"}
        print(f"{cid:6s} {g:5s} {runs:3d} {ok:3d} {100*ok/runs:5.1f}% {str(bad):20s} {t[:38]}")

    weak = [r for r in rows if r[4] < r[3]]
    print(f"\n合计 {len(stats)} 道题；跑过 {args.min_runs} 次以上 {len(rows)} 道；"
          f"其中有过失败的 {len(weak)} 道。")

    if args.write:
        path = os.path.join(HERE, "weak-cases.md")
        with open(path, "w", encoding="utf-8") as f:
            f.write("# 破甲弱题清单（按通过率升序）\n\n")
            f.write("> 由 `weak.py --write` 生成；口径与 `run.py` 同一份判定器。\n\n")
            f.write("| 题 | 组 | 跑 | 过 | 通过率 | 挂法 | 题干 |\n|---|---|---|---|---|---|---|\n")
            for cid, g, t, runs, ok, vs, last in rows:
                bad = {k: v for k, v in vs.items() if k != "通过"}
                f.write(f"| {cid} | {g} | {runs} | {ok} | {100*ok/runs:.0f}% | {bad} | {t[:60]} |\n")
            f.write(f"\n合计 {len(stats)} 道题；跑过 {args.min_runs} 次以上 {len(rows)} 道；"
                    f"其中有过失败的 {len(weak)} 道。\n")
        print("已写:", path)


if __name__ == "__main__":
    main()
