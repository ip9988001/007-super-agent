#!/usr/bin/env python3
"""finalize_reply.py -- 任务终态（DONE/FAILED）统一回话收尾钩子。

任何入口（企微 / 邮箱 / HTTP / 网关收尾）在任务进入终态时调用同一个钩子：
    python3 finalize_reply.py <task_id>            # 单任务收尾
    python3 finalize_reply.py --backfill           # 存量补写（只补缺失/占位的）
    python3 finalize_reply.py --backfill --dry-run

规则：
  - 已有 reply.md 且内容非空、非占位 -> 不覆盖（除非 --force）。
  - 内容 = 结论正文（优先最后的 step-N-reply.md，其次 plan_state.summary/goal）
           + 成果文件绝对路径清单。
  - 原子写：先写 reply.md.tmp 再 os.replace。
退出码：0 已写或已存在；1 非终态/无 plan_state；2 参数错。
"""
import argparse
import glob
import json
import os
import re
import sys

DATA_DIR = os.environ.get('SA007_DATA_DIR', '/root/super-agent-007/data')
ARTIFACTS_DIR = os.path.join(DATA_DIR, 'artifacts')
SESSIONS_DIR = os.path.join(DATA_DIR, 'sessions')
WORKSPACE_DIR = os.path.join(DATA_DIR, 'workspace')
TERMINAL_STATUSES = ('DONE', 'FAILED')
PLACEHOLDER_MARKERS = (
    '还在处理', '稍等', '待补充', 'TODO',
    '请根据以上结果继续处理',
    '任务未完成，已跑步骤如下',
)
STEP_FILE_RE = re.compile(r'^step-\d+(-reply)?\.(md|txt)$')


def read_plan(task_id):
    path = os.path.join(SESSIONS_DIR, str(task_id), 'plan_state.json')
    if not os.path.isfile(path):
        return None
    try:
        with open(path, encoding='utf-8') as fh:
            return json.load(fh)
    except (OSError, ValueError):
        return None


def task_status(task_id):
    plan = read_plan(task_id) or {}
    return (plan.get('status') or '').upper(), plan


def is_placeholder(text):
    body = (text or '').strip()
    if not body:
        return True
    if len(body) < 40:
        return True
    return any(m in body for m in PLACEHOLDER_MARKERS)


def latest_step_reply(task_id):
    files = glob.glob(os.path.join(ARTIFACTS_DIR, str(task_id), 'step-*-reply.md'))

    def num(path):
        m = re.search(r'step-(\d+)-reply\.md$', path)
        return int(m.group(1)) if m else -1

    for path in sorted(files, key=num, reverse=True):
        try:
            with open(path, encoding='utf-8', errors='ignore') as fh:
                text = fh.read()
        except OSError:
            continue
        if not is_placeholder(text):
            return text.strip(), path
    return '', ''


def outcome_files(task_id):
    seen, out = set(), []
    roots = (os.path.join(ARTIFACTS_DIR, str(task_id)), os.path.join(WORKSPACE_DIR, str(task_id)))
    for root in roots:
        if not os.path.isdir(root):
            continue
        for dirpath, _dirnames, filenames in os.walk(root):
            for name in filenames:
                if STEP_FILE_RE.match(name) or name in ('reply.md', 'delivered.json'):
                    continue
                if name.endswith(('.pyc', '.log', '.tmp')):
                    continue
                path = os.path.join(dirpath, name)
                if path in seen:
                    continue
                seen.add(path)
                out.append(path)

    def rank(path):
        base = os.path.basename(path)
        for i, suf in enumerate(('.md', '.csv', '.json', '.xlsx', '.html')):
            if base.endswith(suf):
                return (0, i, path)
        return (1, 0, path)

    return sorted(out, key=rank)


def compose_reply(task_id, status, plan):
    body, src = latest_step_reply(task_id)
    if not body:
        body = (plan.get('summary') or '').strip()
    if not body:
        goal = (plan.get('goal') or plan.get('task') or '').strip()
        body = ('任务状态 %s。目标：%s' % (status, goal)) if goal else ('任务状态 %s。' % status)
    files = outcome_files(task_id)
    lines = [body.rstrip(), '', '**成果文件（绝对路径）**']
    if files:
        lines.extend('- `%s`' % path for path in files)
    else:
        lines.append('- 无（本任务没有落盘产物，结论见上）')
    lines.extend(['', '任务状态：%s；回话来源：%s' % (status, src or 'plan_state')])
    return '\n'.join(lines)


def write_reply(task_id, text, force=False):
    adir = os.path.join(ARTIFACTS_DIR, str(task_id))
    os.makedirs(adir, exist_ok=True)
    target = os.path.join(adir, 'reply.md')
    if os.path.isfile(target) and not force:
        try:
            with open(target, encoding='utf-8', errors='ignore') as fh:
                cur = fh.read()
        except OSError:
            cur = ''
        if not is_placeholder(cur):
            return 'kept', target
    tmp = target + '.tmp'
    with open(tmp, 'w', encoding='utf-8') as fh:
        fh.write(text if text.endswith('\n') else text + '\n')
    os.replace(tmp, target)
    return 'written', target


def finalize(task_id, force=False):
    status, plan = task_status(task_id)
    if not plan:
        return {'task_id': task_id, 'ok': False, 'reason': 'no plan_state.json'}
    if status not in TERMINAL_STATUSES:
        return {'task_id': task_id, 'ok': False, 'status': status, 'reason': 'not terminal'}
    action, path = write_reply(task_id, compose_reply(task_id, status, plan), force=force)
    return {'task_id': task_id, 'ok': True, 'status': status, 'action': action,
            'reply': path, 'bytes': os.path.getsize(path)}


def backfill(dry_run=False, force=False):
    rows = []
    for name in sorted(os.listdir(SESSIONS_DIR)):
        path = os.path.join(SESSIONS_DIR, name)
        if not os.path.isdir(path):
            continue
        status, plan = task_status(name)
        if status not in TERMINAL_STATUSES:
            continue
        target = os.path.join(ARTIFACTS_DIR, name, 'reply.md')
        cur = ''
        if os.path.isfile(target):
            try:
                with open(target, encoding='utf-8', errors='ignore') as fh:
                    cur = fh.read()
            except OSError:
                cur = ''
        if cur and not is_placeholder(cur) and not force:
            continue
        if dry_run:
            rows.append({'task_id': name, 'status': status, 'action': 'would-write', 'reply': target})
        else:
            rows.append(finalize(name, force=force))
    return rows


def main(argv):
    ap = argparse.ArgumentParser(description='terminal-state reply.md hook')
    ap.add_argument('task_id', nargs='?')
    ap.add_argument('--backfill', action='store_true')
    ap.add_argument('--dry-run', action='store_true')
    ap.add_argument('--force', action='store_true')
    args = ap.parse_args(argv)
    if args.backfill:
        rows = backfill(dry_run=args.dry_run, force=args.force)
        print(json.dumps({'mode': 'backfill', 'dry_run': args.dry_run, 'count': len(rows), 'rows': rows},
                         ensure_ascii=False, indent=1))
        return 0
    if not args.task_id:
        ap.error('task_id required (or --backfill)')
    res = finalize(args.task_id, force=args.force)
    print(json.dumps(res, ensure_ascii=False, indent=1))
    return 0 if res.get('ok') or res.get('reason') == 'not terminal' else 1


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
