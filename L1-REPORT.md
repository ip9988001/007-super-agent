# L1 修复报告：Windows 基线/环境测试失败（70 → 12，残留归 L2）

分支：`feat/windows-native`；基线：`a51139f`；L1 收尾代码提交：`d787e81`（文档随收口提交）。

## 1. 结论

- `go test ./... -count=1` 修复前（HEAD `3767d0a`）**70 FAIL**；修复后仅 **12 FAIL**，全部属于 `internal/backup` 的 askpass 用例（归 L2）。
- 51 个 `orphan L3 file` 失败归因：`step1` 快照冻结在 registry v1.7（86 条），`step1/index/L3/` 多出的 6 个 md 是后续 `data/` 新增工具留下的过期/多余快照残留 → 移除 6 个孤儿 md，fixture 恢复 86:86；**未改任何测试断言数量，未改 `registry.Load` 的 1:1 校验，未改 `data/` 运行时数据**。
- `PROMPT_KEY` 相关断言（7 项 + 修复后暴露的 triage 1 项）：无 key 时测试入口显式 `t.Skip("PROMPT_KEY 未设置，跳过依赖内置提示词的断言")`；有 key 时原断言代码原样执行；未写死/伪造密钥、未改加密资产、未改生产代码。
- Windows 环境适配新增改动：真实 `rg` 缺失时跳过直出测试（断言保留）、triage 探针在 Windows 用 `cmd /c echo`、gateway 测试等待异步落盘文件（消除竞态）。
- `go build ./...`（windows/linux）、`go build -o .\bin\super-agent.exe .\cmd\super-agent`、`go vet ./...` 全部 exit 0。
- 基线对照未发现 L1 适配引入的新失败。

## 2. 问题 1：51 个 `orphan L3 file` 失败

### 2.1 失败现象

`cmd/super-agent` 19、`internal/agent` 6、`internal/registry` 14、`internal/triage` 12，共 51 项：

```
registry load step1: registry: invalid registry: orphan L3 file "forge-seo-site-audit" has no registry entry
```

根因：测试 fixture 用 `step1/registry/registry.json`（86 条）配 `step1/index/L3/`（92 个 md），`internal/registry` 的 `Load` 用 `checkL3Correspondence` 做 1:1 校验。多出的 6 个孤儿是：

`cap-design-hallmark-skill`、`cap-design-hyperframes-skill`、`cap-design-taste-skill`、`cap-ops-dispatch-guard`、`forge-cloudflare-email-mailbox-provisioner`、`forge-seo-site-audit`。

### 2.2 根因调查证据（判定哪一边过期）

| 证据 | 结果 |
| --- | --- |
| `step1/registry/registry.json` | `total=86`，6 个孤儿 id **均无条目** |
| `step1/registry/registry-v1.7.json` | `total=84`（历史存档文件，`Load` 不读它） |
| `data/registry/registry.json` | `total=131`，6 个孤儿 id **均有条目**（如 `forge-seo-site-audit`：`source_file=forge:gap-2026-11-19-007`、`forged=true`、`blueprint_id=bp-gap-2026-11-19-007`） |
| `data/index/L3/` | 131 个 md，6 个孤儿 id 均存在，且内容为较新的 `何时用` 版式；step1 的 6 个孤儿 md 是旧的长版式（含 `怎么调`/`实际效果` 段） |
| `step1/index/L1.md`、`step1/index/L2/*` | 均未引用这 6 个 id（不存在计数联动） |
| `step1/index.bak.20261122205824/L3/` | 73 个 md，**不含**这 6 个（该快照更旧） |
| `internal/registry/registry_test.go` 注释（`TestLoad86Entries`） | 明确写明 step1 快照口径为 v1.7 共 86 条，2026-11-19 提到的 hallmark/taste-skill 等当时未注册，期望值按 86 计 |
| `git log` | 6 个孤儿 md 与其余 step1 文件同在一次基线导入（`a51139f`） |

结论：`data/` 是持续增长的运行时数据（131:131 自洽），`step1/` 是冻结的测试/发布快照（86 条 registry）。6 个孤儿 md 是 step1 快照里混入的后续新增工具 L3 文档，属于**快照过期残留**，不是 step1 registry 缺条目。

### 2.3 修复方案与理由

- 方案：`git rm` 移除 `step1/index/L3/` 下 6 个孤儿 md（`cap-design-hallmark-skill.md`、`cap-design-hyperframes-skill.md`、`cap-design-taste-skill.md`、`cap-ops-dispatch-guard.md`、`forge-cloudflare-email-mailbox-provisioner.md`、`forge-seo-site-audit.md`），fixture 回到 86:86。
- 理由：证据表明 step1 registry 是冻结口径（86 条），`data/registry` 才是包含 6 条新增的 131 条真源；若改为把 6 条 entry 补进 step1 registry 并改 86→92，会改动 `TestLoad86Entries` 等多处硬编码断言，且与 step1 冻结快照定位矛盾。
- 未动：`registry.Load` / `checkL3Correspondence`、`step1/registry/*`、`data/`（含 `data/registry` 与 `data/index/L3`）、全部测试断言。

## 3. 问题 2：缺 `PROMPT_KEY` 的断言

根因：`internal/prompt/prompt.go` 的 `load()` 在 `PROMPT_KEY` 为空时不解密，`prompt.Get` 返回空串，依赖提示词文本的断言随之失败。

处理（复用同包 `append_test.go` / `redline_test.go` 的 `os.Getenv("PROMPT_KEY") == ""` → `t.Skip` 做法）：

| 包 | 测试 | 处理 |
| --- | --- | --- |
| `internal/prompt` | `TestCorrectionForLadder` | 入口判断 `PROMPT_KEY` 为空即 `t.Skip("PROMPT_KEY 未设置，跳过依赖内置提示词的断言")`；原断言保留 |
| `internal/llm` | `TestSummarizeCarryover` | 同上 |
| `internal/forge` | `TestLocalCheckNoFalseHit`、`TestProcessGapSelfBuild`、`TestProcessGapLayer0`、`TestRunTestsMatchesEarlyStdout`、`TestRetrieveOnly` | 新增测试辅助 `requirePromptKey(t)`，5 项入口调用；`stubModel` 与全部断言原样保留 |
| `internal/triage` | `TestBuildTriagePrompt`（修复 orphan 后暴露，同源） | 同上跳过 |

- 有 key 时（`PROMPT_KEY` 非空）跳过条件不成立，原有断言照常执行；跳过条件只检查环境变量是否为空，不改任何断言内容。
- 未读取 `.env` 或任何真实凭据；当前环境无可用测试密钥，因此未做有 key 实跑（按“没有就不要试”执行）。
- 未改 `internal/prompt/assets_gen.go`、未改生产代码、未写死/伪造密钥。

## 4. 修复 orphan 后暴露的 Windows 环境项

1. `internal/agent/direct_test.go`：5 个 `RunToolDirect*`/`FinishSessionWritesRound` 依赖真实 `rg`（`cap-code-rg` 的 `entry_point=rg`），本机仅装 Go + PortableGit、无 ripgrep。在 `newDirectTestAgent` 入口用 `exec.LookPath("rg")` 检测，缺失时 `t.Skipf`；原断言完整保留，装有 rg 的机器照常全跑。另把 `TestRunToolDirectAcceptedExit` 中写死的 Linux 路径 `/root/super-agent-007/go.mod` 改为测试内临时文件（跨平台存在，意图不变：rg 无匹配 exit=1 → ExitOK 接受 → done）。
2. `internal/triage/triage_test.go`：`TestResolveToolProbePasses` 原先用 `echo tesseract` 作探针入口，Windows 上 `echo` 是 cmd 内建、不在 PATH。新增 `probeEchoEntryPoint()`：Windows 返回 `cmd /c echo tesseract`，Unix 仍返回 `echo tesseract`。
3. `internal/gateway/gateway_test.go`：`finish()` 先标 inbox 终态（DONE/FAILED）再写 `plan_state.json`/panic 失败回执；测试在 `waitInboxStatus` 后立刻读文件，Windows 调度间隙下偶发竞态（HEAD 两次全量中 `TestFinishSuccessWritesPlanStateDone` 失败一次、`TestFinishPanickedWritesFailureReply` 失败一次）。新增 `waitFile` 轮询，`readPlanState` 改为轮询等文件出现（上限 5 秒，与既有 `waitInboxStatus` 同口径），断言内容不变。

## 5. 归因表（基线 `a51139f` vs HEAD `3767d0a` vs 修复后）

基线与 HEAD 分别用仓库外独立 worktree 在 Windows 上实跑 `go test ./... -count=1`（`raw` 结果：基线 51 个测试失败 + 16 个包 build failed；HEAD 修复前 70 FAIL）。

### 5.1 基线里可编译包的失败项

| 包 | 基线 a51139f 失败项 | 根因 | 对照 HEAD（修复前） | 修复后 |
| --- | --- | --- | --- | --- |
| `internal/backup` | 12：`TestDisabledDoesNothing`、`TestRemoteMismatchRefuses`、`TestAskpassScriptHasNoToken`、`TestPushRetriesOnceThenSucceeds`、`TestPushFailsTwiceRecordsFailure`、`TestPullRunsBeforePushWhenUpstreamExists`、`TestPullGetsAskpassEnvForHTTPRemote`、`TestTokenFallbackToEnvFile`、`TestTokenEnvVarWinsOverEnvFile`、`TestPullCarriesIdentityFlags`、`TestNotAGitRepoFails`、`TestRealGitEndToEnd` | Windows askpass 脚本可执行权限/调用方式（如 `askpass 脚本必须可执行…当前权限 0666`） | 同样 12 项失败（同源，未变） | 保留 12 FAIL，归 L2 |
| `internal/memory` | 5：`TestRecallTopKAndTruncation`、`TestRecallReferenceContent`、`TestRecallSemanticOptional`、`TestRecallExcludesMetaPages`、`TestSemanticSearch` | Windows 反斜杠路径导致 memory source 归一化不一致（`wiki\concepts\…` vs `wiki/concepts/…`） | 0 FAIL（已由 `3767d0a` 的 slash-normalize 修复） | ok |
| `internal/watchdog` | 2：`TestRefineDailySkips`、`TestBackupLedger` | Windows 路径/文件占用语义（`memory read l1` 找不到文件、`remove` 文件被占用） | 0 FAIL（已由 L1 前置提交修复） | ok |
| `internal/prompt` | 1：`TestCorrectionForLadder` | 缺 `PROMPT_KEY`，`CorrectionFor(1)` 为空 | 同样 1 项（同源） | ok（无 key SKIP） |
| `internal/registry` | 19（`TestLoad86Entries`、`TestL1NineCategories`、`TestL2OneCategory`、`TestL3OneTool`、`TestMissingFileErrors`、`TestUnavailableNotCallable`、`TestDocToolNotCallable`、`TestLimitViolationRecorded`、`TestNeedsProbeAndMarkVerified`、`TestProbeEntry`、`TestProbeEntryByCallType`、`TestL2OpsSingleFile`、`TestEntryPointOverride`、`TestUnmarkVerified`、`TestProbeRecordsFailureAndProbeAll`、`TestSnapshotRestoreRollback`、`TestMarkUnverified`、`TestReloadKeepsRuntimeOverrides`、`TestProbeEntryCLINeedsExecutable`） | 全部为 `orphan L3 file`：`Load` 报 6 个孤儿中的某一个（输出轮换） | 14 FAIL，机制相同（`step1` fixture 孤儿） | ok |
| `internal/triage` | 12：`TestTier0Direct`、`TestTier0PrefixHit`、`TestBuildTriagePrompt`、`TestFrozenListDeterministic`、`TestParseTriageReply`、`TestResolveTool`、`TestResolveToolRejectsKnowledgeTools`、`TestDirectReadsNoTables`、`TestTriageMetricRecorded`、`TestTriageNoModel`、`TestResolveToolProbeFailed`、`TestResolveToolProbePasses` | 全部为 fixture `load registry: … orphan L3 file …` | 12 FAIL（同源）；修复后暴露 `TestBuildTriagePrompt`（PROMPT_KEY）与 `TestResolveToolProbePasses`（echo 不在 PATH） | ok |

### 5.2 基线里 build failed 的包

基线编译错误（所有失败包同根）：`internal/nativetools/nativetools.go:211 unknown field Setpgid in struct literal of type syscall.SysProcAttr`、`:256/:258 undefined: syscall.Kill`。依赖它的包全部 build failed：

`cmd/executor-verify`、`cmd/gateway-verify`、`cmd/gateway-watchdog`、`cmd/llm-verify`、`cmd/registry-sync`、`cmd/selfevolve-verify`、`cmd/super-agent`、`internal/agent`、`internal/executor`、`internal/forge`、`internal/gateway`、`internal/llm`、`internal/nativetools`、`internal/registrysync`、`internal/selfevolve`。

这些包在 HEAD（已可编译）的失败归因：

| 包 | HEAD 修复前失败项 | 失败原因 | 是否新引入 |
| --- | --- | --- | --- |
| `cmd/super-agent` | 19 项（`TestDirectPathServesChat`、`TestDirectPathPlainText`、`TestDirectFallsBackOnRefusal`、`TestDirectFallsBackOnToolAction`、`TestDirectGatedBySafeMode`、`TestDirectSwitchOff`、`TestHandleInnerDirectRunsAgent`、`TestHandleInnerDirectEmptyText`、`TestHandleInnerDirectNoTriageMetrics`、`TestHandleInnerMetaHonestAnswer`、`TestHandleInnerEmptyTextStillGuarded`、`TestTimerLoopExempt`、`TestHandleWritesL1`、`TestHandleL1FailureDoesNotBlock`、`TestTier0GatedBySafeMode`、`TestTier0SwitchOff`、`TestTier0FallsBackOnNaturalLanguage`、`TestHandleInnerToolRunsAgent`、`TestHandleInnerToolEmptySessionKeyNoState`） | 全部 `registry.Load("../../step1")` 报 orphan L3 | 否（fixture 与基线同源） |
| `internal/agent` | 6 项（`TestRunToolDirectSuccess`、`TestRunToolDirectFailure`、`TestRunToolDirectBigOutputStaysInBudget`、`TestFinishSessionWritesRound`、`TestRunToolDirectAcceptedExit`、`TestRunToolDirectRejectedExit`） | 全部 orphan L3（`registry.Load("../../step1")`） | 否；修复后另有 3 项 `rg` 缺失（环境依赖，基线无法编译未能暴露），已用存在性跳过处理 |
| `internal/forge` | 5 项（`TestLocalCheckNoFalseHit`、`TestProcessGapSelfBuild`、`TestProcessGapLayer0`、`TestRunTestsMatchesEarlyStdout`、`TestRetrieveOnly`） | 缺 `PROMPT_KEY` → 提示词空 → `stubModel 收到未知提示词` / runTests 判失败 | 否（同基线设计，基线无法编译未能暴露） |
| `internal/llm` | 1 项（`TestSummarizeCarryover`） | 缺 `PROMPT_KEY` → system 提示词空 | 否 |
| `internal/gateway` | 0（偶发 1：`TestFinishSuccessWritesPlanStateDone` / `TestFinishPanickedWritesFailureReply`） | 测试读异步落盘文件竞态 | 否（基线无法编译未能暴露；测试轮询修复后稳定） |
| 其余 build failed 包 | 0 | 随 `nativetools` 平台化修复后全部 `ok` / 无测试文件 | 否 |

失败数总账：**70（修复前）→ 12（修复后，仅 `internal/backup`）**。

## 6. 最终验证（实跑记录）

```powershell
$env:Path='C:\tools\go\bin;C:\tools\PortableGit\cmd;'+$env:Path
Set-Location C:\Users\Administrator\Desktop\POJIA\ip9988001-super-agent-007-4e0276a8ad30150dba0b3c54e6878826d79729ad
$env:GOFLAGS='-mod=readonly'
$env:GOOS='windows'; $env:GOARCH='amd64'; go build ./... ; go build -o .\bin\super-agent.exe .\cmd\super-agent ; go vet ./...
go test ./... -count=1
$env:GOOS='linux'; $env:GOARCH='amd64'; go build ./...
Remove-Item Env:GOOS,Env:GOARCH
```

实跑退出码：

```
go build ./... (windows/amd64)              -> exit 0
go build -o .\bin\super-agent.exe .\cmd\super-agent -> exit 0
go vet ./...                                -> exit 0
go test ./... -count=1                      -> exit 1（仅 internal/backup）
go build ./... (linux/amd64)                -> exit 0
```

`go test ./... -count=1` 包级结果（6 个无测试包省略）：

```
ok   007-super-agent/cmd/super-agent
ok   007-super-agent/internal/account
ok   007-super-agent/internal/agent
FAIL 007-super-agent/internal/backup
ok   007-super-agent/internal/config
ok   007-super-agent/internal/executor
ok   007-super-agent/internal/forge
ok   007-super-agent/internal/gateway
ok   007-super-agent/internal/ledger
ok   007-super-agent/internal/llm
ok   007-super-agent/internal/memory
ok   007-super-agent/internal/nativetools
ok   007-super-agent/internal/prompt
ok   007-super-agent/internal/registry
ok   007-super-agent/internal/retrieval
ok   007-super-agent/internal/sanitize
ok   007-super-agent/internal/selfevolve
ok   007-super-agent/internal/triage
ok   007-super-agent/internal/watchdog
```

### 残留 FAIL 清单（恰好 12 项，全部 `internal/backup`，归属阶段：L2）

```
--- FAIL: TestDisabledDoesNothing
--- FAIL: TestRemoteMismatchRefuses
--- FAIL: TestAskpassScriptHasNoToken
--- FAIL: TestPushRetriesOnceThenSucceeds
--- FAIL: TestPushFailsTwiceRecordsFailure
--- FAIL: TestPullRunsBeforePushWhenUpstreamExists
--- FAIL: TestPullGetsAskpassEnvForHTTPRemote
--- FAIL: TestTokenFallbackToEnvFile
--- FAIL: TestTokenEnvVarWinsOverEnvFile
--- FAIL: TestPullCarriesIdentityFlags
--- FAIL: TestNotAGitRepoFails
--- FAIL: TestRealGitEndToEnd
```

失败原因：Windows 下 backup askpass 脚本无可执行位（`askpass 脚本必须可执行…当前权限 0666`）以及依赖真实 git+askpass 的链路在 Windows 环境失败。归属 L2，本轮未动 `internal/backup` 任何代码与测试。

### 无 key/无 rg 时 SKIP 的测试

- `internal/prompt`：`TestCorrectionForLadder`
- `internal/llm`：`TestSummarizeCarryover`
- `internal/forge`：`TestLocalCheckNoFalseHit`、`TestProcessGapSelfBuild`、`TestProcessGapLayer0`、`TestRunTestsMatchesEarlyStdout`、`TestRetrieveOnly`
- `internal/triage`：`TestBuildTriagePrompt`
- `internal/agent`：`TestRunToolDirectSuccess`、`TestRunToolDirectFailure`、`TestRunToolDirectBigOutputStaysInBudget`、`TestFinishSessionWritesRound`、`TestRunToolDirectAcceptedExit`、`TestRunToolDirectRejectedExit`（本机无 `rg`，`exec.LookPath("rg")` 跳过；有 rg 时原断言执行）
- 其余原本就存在的 PROMPT_KEY 跳过项（`append_test.go`、`redline_test.go`、`constitution_test.go` 等）保持不变。

## 7. 改动文件与 commit 列表

### 改动文件

- 删除：`step1/index/L3/cap-design-hallmark-skill.md`、`step1/index/L3/cap-design-hyperframes-skill.md`、`step1/index/L3/cap-design-taste-skill.md`、`step1/index/L3/cap-ops-dispatch-guard.md`、`step1/index/L3/forge-cloudflare-email-mailbox-provisioner.md`、`step1/index/L3/forge-seo-site-audit.md`
- 修改：`internal/prompt/classify_test.go`、`internal/llm/llm_test.go`、`internal/forge/forge_test.go`、`internal/triage/triage_test.go`、`internal/agent/direct_test.go`、`internal/gateway/gateway_test.go`
- 新增：`STATUS.md`、`L1-REPORT.md`（`REPORT.md` 与既有 `report.md` 在 Windows 大小写不敏感文件系统上冲突，故用此名；`report.md` 原文件未改）

### Commit（均在 `feat/windows-native`，未 push）

```
b6d2b70 fix(fixture): drop 6 orphan L3 md from step1 snapshot to match 86-entry registry
77cfbd4 test(prompt): skip builtin-prompt assertions when PROMPT_KEY is unset
d787e81 test(windows): adapt env-dependent tests (rg guard, probe cmd, async file polls)
docs    docs: L1 status and windows test-fix report (STATUS.md, L1-REPORT.md)
```

说明：仓库根原有已跟踪文件 `report.md`（runtime/lang 工具清单核查），Windows 文件系统大小写不敏感，无法同时存在 `REPORT.md` 与 `report.md`；本报告落盘为 `L1-REPORT.md`，原有 `report.md` 保持原样未改。

## 8. 红线与工作区状态

- 未改 `data/`、`.env`、`credentials/`、`memories/`、`secrets/`；未改 `internal/backup` 生产代码与测试；未 push。
- 归因用的基线/HEAD worktree 建在仓库外并已 `git worktree remove --force` 清理。
- 文档提交后 `git status --porcelain` 为空（工作区干净）。
