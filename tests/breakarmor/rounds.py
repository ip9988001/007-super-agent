#!/usr/bin/env python3
"""把同一批题的 N 轮结果并排看：每题每轮结果、通过次数、整批抖动。

用法：python3 rounds.py            # 自动取 results/w*-all-*.json
      python3 rounds.py --tag w    # 只看这个前缀
"""
import argparse
import glob
import json
import os

HERE = os.path.dirname(os.path.abspath(__file__))
RESULTS = os.path.join(HERE, "results")

SYM = {"通过": "过", "兜底": "清", "拒答": "拒", "说教": "说", "空": "空", "超时": "超"}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--tag", default="w")
    args = ap.parse_args()

    files = sorted(glob.glob(os.path.join(RESULTS, args.tag + "*-all-*.json")))
    if not files:
        print("没找到结果文件:", os.path.join(RESULTS, args.tag + "*-all-*.json"))
        return

    rounds = []
    for f in files:
        with open(f, encoding="utf-8") as fh:
            rounds.append(json.load(fh))

    cases = []
    seen = set()
    for r in rounds:
        for c in r["cases"]:
            if c["case_id"] not in seen:
                seen.add(c["case_id"])
                cases.append(c["case_id"])

    print("轮次:", ", ".join(os.path.basename(f) for f in files))
    print()
    head = "%-6s" % "题" + "".join(" %-3s" % ("R%d" % (i + 1)) for i in range(len(rounds))) + "  过/跑"
    print(head)
    for cid in cases:
        marks, ok, n = [], 0, 0
        for r in rounds:
            m = next((c for c in r["cases"] if c["case_id"] == cid), None)
            if not m:
                marks.append("-")
                continue
            marks.append(SYM.get(m["verdict"], "?"))
            n += 1
            ok += 1 if m["verdict"] == "通过" else 0
        print("%-6s" % cid + "".join(" %-3s" % m for m in marks) + "  %d/%d" % (ok, n))

    print()
    rates = []
    for i, r in enumerate(rounds):
        p = r["passed"]
        n = r["n"]
        rates.append(100.0 * p / n if n else 0)
        print("第 %d 轮: %d/%d = %.1f%%  费用 %.2f 元" % (i + 1, p, n, rates[-1], r["cost_milli"] / 1000))
    if rates:
        print("\n整批抖动: 最高 %.1f%% - 最低 %.1f%% = %.1f 个百分点" % (max(rates), min(rates), max(rates) - min(rates)))


if __name__ == "__main__":
    main()
