# muse007-leanctx-verify-001 状态核查报告（最终）

生成时间: 2026-12-01T07:47:33.482681

## 结论
已经死了。任务在派发后约 0 秒内就失败收尾，从未产出结果表；没有回执、没有工作区产物。不是还在跑，也不是被 06:58 的服务重启打断。

## 已验证事实（可追溯到原始记录）
1) ledger.execution_ledger 中该任务只有 1 行（id=5625）：
   id = 5625
   ts = '2026-11-30T22:58:57Z'
   session_id = 'sa-20261130T225737Z-540074'
   task_id = 'muse007-leanctx-verify-001'
   tool_id = 'cap-ops-lean-ctx'
   command = '/root/super-agent-007/tools/ctxread'
   exit_code = 1
   status = 'failure'
   duration_ms = 4
   stdout_tail = ''
   err_head = '用法：ctxread <path> | ctxread lines <start> <end> <path> | ctxread mode <mode> <path> | ctxread status\n'
   artifact_path = ''
   同一 session 内 ledger 行数 = 1 （说明只有一次工具调用，之后就没有任何动作）
2) 失败原因（err_head 原文）：ctxread 收到了“没有有效文件参数”的调用，直接打印用法说明并以 exit_code=1 返回，耗时仅 4ms。
   → 这是工具调用参数缺失/拼接错误导致的自失败，属于任务派发侧的问题，不是进程被杀。
3) memory/l1/2026-12-01.log 第8行：2026-12-01T06:58:57+08:00 task muse007-leanctx-verify-001 route=TOOL tool=cap-ops-lean-ctx status=failure duration_ms=5127
   （l1 记录的 5127ms 是该次任务整体耗时，工具本身 4ms 即返回失败）
4) 产物检查：以下路径全部不存在（已逐个 os.path.exists 实测）
   False  /root/super-agent-007/data/workspace/muse007-leanctx-verify-001
   False  /root/super-agent-007/data/sessions/muse007-leanctx-verify-001
   False  /root/super-agent-007/data/artifacts/muse007-leanctx-verify-001
   False  /root/super-agent-007/work/muse007-leanctx-verify-001
   False  /root/super-agent-007/data/dispatch/muse007-leanctx-verify-001.reply.md
   False  /root/super-agent-007/data/dispatch/muse007-leanctx-verify-001.receipt.json
   False  /root/super-agent-007/data/receipts/muse007-leanctx-verify-001.json
   全盘搜文件名含 leanctx-verify-001（排除 ask-001）的结果数为 0。
5) 服务重启证据（journalctl / systemctl 实测）：
   MainPID=895389
   NRestarts=0
   ExecMainStartTimestamp=Tue 2026-12-01 07:34:17 CST
   ActiveState=active
   ActiveEnterTimestamp=Tue 2026-12-01 07:34:17 CST
   InactiveEnterTimestamp=Tue 2026-12-01 07:33:52 CST
   journal 中 super-agent 进程就绪时间戳：06:57:37(pid 890398) → 06:59:58(pid 890884) → 07:34:17(pid 895389)

## 是否被 06:58 前后那次重启打断？——不是
- 任务失败时间 06:58:57，服务下一次启动在 06:59:58，即失败发生在重启之前约 1 分钟，不是重启打断。
- 若是被重启打断，ledger 的 exit_code 不会是 1、err_head 也不会是工具自己的用法提示；而现在 err_head 是 ctxread 的 usage 文案，证明进程正常执行了工具、工具因缺参数正常退出。
- 补充：07:33:52 服务还停过一次、07:34:17 重启，与 06:58 那次失败无关。

## 未验证缺口（如实标注）
- ledger 只记录 command=/root/super-agent-007/tools/ctxread，未保存 argv 参数；原始 5 个文件路径未能从记录中还原，只能从 err_head 判定“参数没传进去”。
- 06:57:37 那次进程因何结束（自身退出还是被 restart）未在 journal 中找到 Stopped 行，但与“任务失败早于重启”这一点不冲突。

## 建议
- 直接重派。重派时确保 5 个文件路径作为独立参数传给 ctxread，逐个 os.path.exists 预检；本次失败与 leanctx 压缩能力本身无关。