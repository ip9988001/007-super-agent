-- ledger.db 建表（设计方案 v1.5：五张表，全部由框架代码自动落盘）
-- 字段出处：triage_metrics / index_metrics / execution_ledger / expense_ledger /
-- queue_watermarks 五张表的用途见设计方案“可观测”一节；
-- execution_ledger 的命令/退出码/stdout 末尾 20 行/err_head_600 见第 7 轮证据包；
-- 水位未确认告警口径见第 4 轮
-- （seen>acked 且最久未确认 >1800 秒）。成本用整数毫分（0.001 元）存，杜绝浮点误差。

CREATE TABLE IF NOT EXISTS triage_metrics (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ts          TEXT    NOT NULL,  -- RFC3339 UTC，分诊发生时间
    session_id  TEXT    NOT NULL,
    task_id     TEXT    NOT NULL,
    route       TEXT    NOT NULL,  -- DIRECT / TOOL / META
    tier        INTEGER NOT NULL,  -- 0=规则直出，1=模型分诊
    tool_id     TEXT    NOT NULL DEFAULT '',
    tokens_in   INTEGER NOT NULL DEFAULT 0,
    tokens_out  INTEGER NOT NULL DEFAULT 0,
    latency_ms  INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS index_metrics (
    id                    INTEGER PRIMARY KEY AUTOINCREMENT,
    ts                    TEXT    NOT NULL,
    session_id            TEXT    NOT NULL,
    task_id               TEXT    NOT NULL,
    level                 TEXT    NOT NULL,  -- L1 / L2 / L3
    tool_id               TEXT    NOT NULL DEFAULT '',
    hit                   INTEGER NOT NULL DEFAULT 0,  -- 1=命中，0=未命中
    tokens_injected       INTEGER NOT NULL DEFAULT 0,
    tokens_saved_vs_full  INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS execution_ledger (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    ts                  TEXT    NOT NULL,
    session_id          TEXT    NOT NULL,
    task_id             TEXT    NOT NULL,
    tool_id             TEXT    NOT NULL DEFAULT '',
    command             TEXT    NOT NULL,  -- 实际跑过的命令
    exit_code           INTEGER NOT NULL,
    stdout_tail         TEXT    NOT NULL DEFAULT '',  -- 标准输出末尾 20 行
    err_head            TEXT    NOT NULL DEFAULT '',  -- 错误头 600 字（按字符截断）
    duration_ms         INTEGER NOT NULL DEFAULT 0,
    status              TEXT    NOT NULL,  -- success / failure
    parent_task_id      TEXT    NOT NULL DEFAULT ''  -- 子智能体任务行携带的父任务号（空=主任务）
);

CREATE TABLE IF NOT EXISTS expense_ledger (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    ts                  TEXT    NOT NULL,
    session_id          TEXT    NOT NULL,
    task_id             TEXT    NOT NULL,
    model               TEXT    NOT NULL,
    prompt_tokens       INTEGER NOT NULL DEFAULT 0,
    cache_hit_tokens    INTEGER NOT NULL DEFAULT 0,
    cache_miss_tokens   INTEGER NOT NULL DEFAULT 0,
    completion_tokens   INTEGER NOT NULL DEFAULT 0,
    cost_cny_milli      INTEGER NOT NULL DEFAULT 0,  -- 费用，单位 0.001 元
    parent_task_id      TEXT    NOT NULL DEFAULT ''  -- 子智能体任务行携带的父任务号（空=主任务）
);

CREATE TABLE IF NOT EXISTS queue_watermarks (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    ts                  TEXT    NOT NULL,
    box                 TEXT    NOT NULL,  -- 如 muse-link / pi-link
    seen_seq            INTEGER NOT NULL,
    acked_seq           INTEGER NOT NULL,
    oldest_unacked_age_s INTEGER NOT NULL DEFAULT 0,
    unacked_alert       INTEGER NOT NULL DEFAULT 0  -- 1=触发未确认告警
);

-- inbox_queue 是网关的持久化入队队列表（第 14 步 B-02）：收信先落盘
-- 再回执，进程崩溃也不丢任务；启动时重放 PENDING/RUNNING 行。
-- status：PENDING 待处理 / RUNNING 已取走未确认 / DONE 已确认 / FAILED 已失败。
-- (task_id, inbound_seq) 只在 seq>0 时唯一（发信方给了序号才防重放；
-- seq=0 表示发信方没给序号，每条都是独立投递，不做去重）。
CREATE TABLE IF NOT EXISTS inbox_queue (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ts          TEXT    NOT NULL,  -- RFC3339 UTC，入队时间
    session_id  TEXT    NOT NULL,
    session_key TEXT    NOT NULL DEFAULT '',  -- 跨任务会话 key；空表示全新会话
    task_id     TEXT    NOT NULL,
    inbound_seq INTEGER NOT NULL DEFAULT 0,
    source      TEXT    NOT NULL DEFAULT '',
    text        TEXT    NOT NULL,
    status      TEXT    NOT NULL,  -- PENDING / RUNNING / DONE / FAILED
    retry_count INTEGER NOT NULL DEFAULT 0,
    created_ts  TEXT    NOT NULL,
    updated_ts  TEXT    NOT NULL,
    deadline    TEXT    NOT NULL DEFAULT ''  -- RFC3339 UTC，RUNNING 行的终结期限；空表示旧行未设
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_inbox_dedup ON inbox_queue(task_id, inbound_seq) WHERE inbound_seq > 0;
CREATE INDEX IF NOT EXISTS idx_inbox_status ON inbox_queue(status, updated_ts);

-- dispatch_events 是派单预算事件表（线 A）：R 批 37 号补回——
-- 树里 RecordDispatchEvent 早被移除，表也不在 schema.sql 里，生产库的表是
-- 旧版本建的；新库不补就写不进 watchdog_timeout 事件。
CREATE TABLE IF NOT EXISTS dispatch_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ts          TEXT    NOT NULL,  -- RFC3339 UTC
    session_id  TEXT    NOT NULL,
    task_id     TEXT    NOT NULL,
    dispatch_id TEXT    NOT NULL DEFAULT '',
    kind        TEXT    NOT NULL,  -- soft_alert / trimmed / overflow_rejected / watchdog_timeout
    dispatch_est_tokens INTEGER NOT NULL DEFAULT 0,
    detail      TEXT    NOT NULL DEFAULT ''  -- 人话摘要（截断 ≤600 字）
);

CREATE INDEX IF NOT EXISTS idx_dispatch_events_task ON dispatch_events(task_id);

-- selfevolve_proposals 是自进化闭环（第 20 步）的提议表：同一问题签名
-- 7 天内出现 3 次及以上才产生一条提议；status：pending 待人批 /
-- applied 已应用 / rejected 应用失败。只记提议内容与状态，不记任何密钥。
CREATE TABLE IF NOT EXISTS selfevolve_proposals (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    proposal_id    TEXT    NOT NULL,  -- se-YYYY-MM-DD-NNN，全局唯一
    date           TEXT    NOT NULL,  -- 自查日期（北京时间 YYYY-MM-DD）
    signature      TEXT    NOT NULL,  -- 问题签名，如 exec_fail:cap-code-run-audit
    evidence_count INTEGER NOT NULL DEFAULT 0,  -- 7 天内该签名的出现次数
    proposal_text  TEXT    NOT NULL,  -- 提议内容（模型原文，截断 ≤2000 字）
    status         TEXT    NOT NULL DEFAULT 'pending',  -- pending / applied / rejected
    created_ts     TEXT    NOT NULL   -- RFC3339 UTC，创建时间
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_proposal_id ON selfevolve_proposals(proposal_id);
CREATE INDEX IF NOT EXISTS idx_proposal_sig ON selfevolve_proposals(signature, created_ts);

-- plan_runs 是多步骤规划器（第 21 步）的计划表：一次 PlanAndVerify
-- 记一行（规划器输出的步骤表原文、核验结论、修改轮数、预估费用）。
-- verdict：APPROVE / REVISE / REJECT；plan_id 全局唯一 pl-YYYY-MM-DD-NNN。
CREATE TABLE IF NOT EXISTS plan_runs (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    plan_id              TEXT    NOT NULL,  -- pl-YYYY-MM-DD-NNN，全局唯一
    task_id              TEXT    NOT NULL,
    task_text            TEXT    NOT NULL,  -- 任务原话（截断 ≤2000 字）
    steps                INTEGER NOT NULL DEFAULT 0,
    plan_json            TEXT    NOT NULL DEFAULT '',  -- 规划器输出的步骤表原文
    verdict              TEXT    NOT NULL DEFAULT '',  -- APPROVE / REVISE / REJECT
    revise_rounds        INTEGER NOT NULL DEFAULT 0,
    estimated_cost_milli INTEGER NOT NULL DEFAULT 0,  -- 预估费用（毫分，上限口径）
    created_ts           TEXT    NOT NULL   -- RFC3339 UTC，创建时间
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_plan_id ON plan_runs(plan_id);
CREATE INDEX IF NOT EXISTS idx_plan_task ON plan_runs(task_id);

CREATE INDEX IF NOT EXISTS idx_execution_task ON execution_ledger(task_id);
CREATE INDEX IF NOT EXISTS idx_expense_session ON expense_ledger(session_id);
CREATE INDEX IF NOT EXISTS idx_triage_task ON triage_metrics(task_id);
