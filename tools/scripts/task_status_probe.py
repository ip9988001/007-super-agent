#!/usr/bin/env python3
"""task_status_probe.py -- 状态查询（“还没搞定？”类提问）的唯一入口。

查询顺序（硬规矩）：
  1) 进行中：plan_state.status in (QUEUED, PENDING, RUNNING, PLANNING, IN_PROGRESS)
  2) 最近终态且未投递：DONE/FAILED 且 data/artifacts/<task>/delivered.json 不存在
  3) 都没有 -> 才允许回“没有正在进行的任务”

用法：
  python3 task_status_probe.py                 # 只看（不写标记）
  python3 task_status_probe.py --peek 3        # 每类最多 3 条
  python3 task_status_probe.py --take          # 取一条未投递终态结果并打 delivered 标记
  python3 task_status_probe.py --take <task>   # 指定 task 打投递标记
  python3 task_status_probe.py --mark <task>   # 只打标记

输出 JSON：{in_progress:[...], done_undelivered:[...], reply_text: "...", verdict: "..."}
交付前必须把 reply_text 原文发出来（不总结、不改写）。
"""
import argparse
import glob
import json
import os
import sys
import time

DATA_DIR = os.environ.get('SA007_DATA_DIR', '/root/super-agent-007/data')
SESSIONS_DIR = os.path.join(DATA_DIR, 'sessions')
ARTIFACTS_DIR = os.path.join(DATA_DIR, 'artifacts')
IN_PROGRESS = ('QUEUED', 'PENDING', 'RUNNING', 'PLANNING', 'IN_PROGRESS', 'STARTED')
TERMINAL = ('DONE', 'FAILED')
DEFAULT_WINDOW_SECONDS = 7 * 24 * 3600

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
try:
    import finalize_reply as fr
except Exception:  # pragma: no cover
    fr = None


def load_plan(task_id):
    path = os.path.join(SESSIONS_DIR, task_id, 'plan_state.json')
    try:
        with open(path, encoding='utf-8') as fh:
            return json.load(fh)
    except (OSError, ValueError):
        return {}


def plan_ts(plan):
    for key in ('updated_ts', 'created_ts'):
        val = plan.get(key)
        if isinstance(val, (int, float)):
            return float(val)
        if isinstance(val, str) and val:
            try:
                return time.mktime(time.strptime(val[:19], '%Y-%m-%dT%H:%M:%S'))
            except ValueError:
                continue
    return 0.0


def delivered_flag(task_id):
    return os.path.join(ARTIFACTS_DIR, task_id, 'delivered.json')


def reply_body(task_id):
    path = os.path.join(ARTIFACTS_DIR, task_id, 'reply.md')
    try:
        with open(path, encoding='utf-8', errors='ignore') as fh:
            text = fh.read().strip()
    except OSError:
        text = ''
    if text and fr and not fr.is_placeholder(text):
        return text, path
    if fr:
        status, _plan = fr.task_status(task_id)
        if status in TERMINAL:
            action, path = fr.write_reply(task_id, fr.compose_reply(task_id, status, load_plan(task_id)))
            with open(path, encoding='utf-8', errors='ignore') as fh:
                return fh.read().strip(), path
    return text, path


def scan(peek=5, window=DEFAULT_WINDOW_SECONDS):
    now = time.time()
    running, finished = [], []
    for name in sorted(os.listdir(SESSIONS_DIR)) if os.path.isdir(SESSIONS_DIR) else []:
        if not os.path.isdir(os.path.join(SESSIONS_DIR, name)):
            continue
        plan = load_plan(name)
        status = (plan.get('status') or '').upper()
        row = {
            'task_id': name,
            'status': status,
            'phase': plan.get('phase') or '',
            'goal': (plan.get('goal') or plan.get('task') or '')[:200],
            'current_step': plan.get('current_step'),
            'total_steps': plan.get('total_steps'),
            'updated_ts': plan_ts(plan),
        }
        if status in IN_PROGRESS:
            running.append(row)
        elif status in TERMINAL and not os.path.exists(delivered_flag(name)):
            if window and now - plan_ts(plan) > window:
                continue
            body, path = reply_body(name)
            row['reply_path'] = path
            row['reply_chars'] = len(body)
            row['reply_text'] = body[:4000]
            finished.append(row)
    running.sort(key=lambda r: r['updated_ts'], reverse=True)
    finished.sort(key=lambda r: r['updated_ts'], reverse=True)
    return {'in_progress': running[:peek] if peek else running,
            'in_progress_total': len(running),
            'done_undelivered': finished[:peek] if peek else finished,
            'done_undelivered_total': len(finished)}


def mark(task_id, note='delivered'):
    path = delivered_flag(task_id)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = path + '.tmp'
    with open(tmp, 'w', encoding='utf-8') as fh:
        json.dump({'task_id': task_id, 'delivered_at': time.strftime('%Y-%m-%dT%H:%M:%S%z'),
                   'note': note}, fh, ensure_ascii=False)
    os.replace(tmp, path)
    return path


def main(argv):
    ap = argparse.ArgumentParser()
    ap.add_argument('--peek', type=int, default=5)
    ap.add_argument('--window-days', type=float, default=7.0)
    ap.add_argument('--take', nargs='?', const='__auto__')
    ap.add_argument('--mark')
    args = ap.parse_args(argv)
    if args.mark:
        print(json.dumps({'marked': mark(args.mark)}, ensure_ascii=False))
        return 0
    data = scan(peek=args.peek, window=args.window_days * 86400)
    if args.take:
        target = args.take
        rows = data['done_undelivered']
        pick = next((r for r in rows if r['task_id'] == target), None) if target != '__auto__' else (rows[0] if rows else None)
        if pick:
            pick['delivered_mark'] = mark(pick['task_id'])
            data['reply_text'] = pick['reply_text']
            data['verdict'] = 'deliver_done_task'
            data['delivered_task'] = pick['task_id']
        else:
            data['verdict'] = 'nothing_to_deliver'
    elif data['in_progress_total']:
        data['verdict'] = 'in_progress'
    elif data['done_undelivered_total']:
        data['verdict'] = 'done_undelivered'
        data['reply_text'] = data['done_undelivered'][0]['reply_text']
    else:
        data['verdict'] = 'none'
    print(json.dumps(data, ensure_ascii=False, indent=1))
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
