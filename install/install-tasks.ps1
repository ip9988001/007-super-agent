#requires -Version 5.1
<#
.SYNOPSIS
  install/install-tasks.ps1 —— 注册 007 每日/心跳 Windows 计划任务（L3）。

.DESCRIPTION
  任务清单（任务名 = <TaskPrefix>-<kind>，默认前缀 sa007）：
    sa007-backup         每日 03:30  super-agent.exe ledger-backup  --data-dir <data>
    sa007-refine         每日 04:00  super-agent.exe refine-run     --data-dir <data>
    sa007-selfevolve     每日 04:30  super-agent.exe selfevolve-run --data-dir <data>
    sa007-registry-sync  每日 04:10  super-agent.exe --data-dir <data> registry-sync --missing
    sa007-heartbeat      每 5 分钟   super-agent.exe heartbeat-run  --data-dir <data>（写 <data>\heartbeat.json）
    sa007-watchdog       每 5 分钟   super-agent.exe watchdog-run   --data-dir <data>（超时扫卡）
  任务定义（含 cmd 包装脚本内容与 schtasks 参数数组）由 `super-agent.exe task-plan`
  生成（internal/schedule 纯函数 + 单测）；本脚本负责落盘包装脚本、调 schtasks.exe
  /Create、写调度开关。包装脚本里 `cd /d <WorkDir>` 固定工作目录，
  `set SUPER_AGENT_ENV=<EnvFile>` 让一次性命令读到同一份配置，输出追加到
  <data>\logs\task-<kind>.log。

  双跑竞态：进程内循环（registry-sync 04:10 / refine 04:00 / selfevolve 04:30 /
  backup 03:30）用日期 marker 去重。默认本脚本会往 -EnvFile 写入
  SUPER_AGENT_EXTERNAL_SCHEDULER=1（若已有该键则改写为 1），守护进程读到后
  不再启动任何进程内每日循环，一次性任务成为唯一执行者（重启服务后生效）。
  传 -KeepInProcess 则不写该开关：进程内循环保留，计划任务只在同一天 marker
  命中时自动跳过（兜底口径）。两套同时启用时靠 marker 去重，相邻窗口内的极端
  并发仍可能各跑一次，不推荐。

  验证（管理员）：
    schtasks.exe /Query /TN <name> /V /FO LIST
    schtasks.exe /Run /TN <name>   # 手工触发一次
  -Uninstall：删除任务、包装脚本、并从 -EnvFile 移除 SUPER_AGENT_EXTERNAL_SCHEDULER 行。

.PARAMETER TaskPrefix        任务名前缀，默认 sa007（临时测试用 sa007-l3-test）。
.PARAMETER InstallDir        组件目录，默认 C:\sa007（包装脚本默认放 <InstallDir>\wrappers）。
.PARAMETER ExePath           super-agent.exe，默认 <InstallDir>\bin\super-agent.exe。
.PARAMETER DataDir           数据目录，默认 %ProgramData%\super-agent\data。
.PARAMETER EnvFile           .env 路径，默认 %ProgramData%\super-agent\.env。
.PARAMETER WrapperDir        cmd 包装脚本目录，默认 <InstallDir>\wrappers。
.PARAMETER WorkDir           包装脚本 cd /d 的工作目录，默认仓库根目录（本脚本上一级，源码安装）。
                              Release 一行式安装（install.ps1）显式传 -WorkDir <InstallDir>\repo
                              （持久仓库目录；不能指向 %TEMP% 临时解压目录，否则装完即失效）。
.PARAMETER RunAs             schtasks /RU，默认 SYSTEM。
.PARAMETER BackupTime        sa007-backup 时间 HH:MM，默认 03:30。
.PARAMETER RefineTime        sa007-refine 时间 HH:MM，默认 04:00。
.PARAMETER SelfEvolveTime    sa007-selfevolve 时间 HH:MM，默认 04:30。
.PARAMETER RegistrySyncTime  sa007-registry-sync 时间 HH:MM，默认 04:10。
.PARAMETER HeartbeatMinutes  sa007-heartbeat / sa007-watchdog 间隔分钟，默认 5。
.PARAMETER SkipRegistrySync  不创建 sa007-registry-sync。
.PARAMETER KeepInProcess     不写 SUPER_AGENT_EXTERNAL_SCHEDULER=1（保留进程内循环，任务只兜底）。
.PARAMETER DryRun            只打印任务与 schtasks 参数，不写文件、不改计划任务、不改 .env。
.PARAMETER Uninstall         删除任务与包装脚本，并移除调度开关。

.EXAMPLE
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-tasks.ps1 -DryRun
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-tasks.ps1
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-tasks.ps1 -Uninstall
#>
[CmdletBinding()]
param(
  [string]$TaskPrefix = 'sa007',
  [string]$InstallDir = 'C:\sa007',
  [string]$ExePath = '',
  [string]$DataDir = '',
  [string]$EnvFile = '',
  [string]$WrapperDir = '',
  [string]$WorkDir = '',
  [string]$RunAs = 'SYSTEM',
  [string]$BackupTime = '03:30',
  [string]$RefineTime = '04:00',
  [string]$SelfEvolveTime = '04:30',
  [string]$RegistrySyncTime = '04:10',
  [int]$HeartbeatMinutes = 5,
  [switch]$SkipRegistrySync,
  [switch]$KeepInProcess,
  [switch]$DryRun,
  [switch]$Uninstall
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Continue'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

function Write-Info([string]$m) { Write-Host "[tasks] $m" }
function Write-Warn([string]$m) { Write-Host "[tasks WARN] $m" }
function Write-Ok([string]$m) { Write-Host "[tasks OK] $m" }

# Set-SchedulerSwitch：在 .env 里写/移除 SUPER_AGENT_EXTERNAL_SCHEDULER 行（UTF-8 无 BOM，LF）。
function Set-SchedulerSwitch {
  param([string]$Path, [bool]$Enable)
  try {
    $lines = @()
    if (Test-Path $Path) { $lines = @(Get-Content -Path $Path -Encoding UTF8) }
    $found = $false
    $out = New-Object System.Collections.ArrayList
    foreach ($ln in $lines) {
      if ($ln -match '^\s*SUPER_AGENT_EXTERNAL_SCHEDULER\s*=') {
        $found = $true
        if ($Enable) { [void]$out.Add('SUPER_AGENT_EXTERNAL_SCHEDULER=1') }
      } else {
        [void]$out.Add($ln)
      }
    }
    if ($Enable -and -not $found) { [void]$out.Add('SUPER_AGENT_EXTERNAL_SCHEDULER=1') }
    if (-not (Test-Path $Path) -and -not $Enable) { return $true }
    if ($Enable -and -not (Test-Path $Path)) {
      $dir = Split-Path -Parent $Path
      if ($dir -and -not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
    }
    $text = ''
    if ($out.Count -gt 0) { $text = (($out -join "`n") + "`n") }
    [System.IO.File]::WriteAllText($Path, $text, (New-Object System.Text.UTF8Encoding($false)))
    return $true
  } catch {
    Write-Warn "写 $Path 失败：$($_.Exception.Message)"
    return $false
  }
}

if (-not $ExePath) { $ExePath = Join-Path $InstallDir 'bin\super-agent.exe' }
if (-not $DataDir) { $DataDir = Join-Path $env:ProgramData 'super-agent\data' }
if (-not $EnvFile) { $EnvFile = Join-Path $env:ProgramData 'super-agent\.env' }
if (-not $WrapperDir) { $WrapperDir = Join-Path $InstallDir 'wrappers' }
if (-not $WorkDir) { $WorkDir = Split-Path -Parent $PSScriptRoot }

$schtasks = Get-Command 'schtasks.exe' -ErrorAction SilentlyContinue | Select-Object -First 1
if ($schtasks) { $schtasksExe = $schtasks.Source } else { $schtasksExe = (Join-Path $env:SystemRoot 'System32\schtasks.exe') }

Write-Host '============================================================'
Write-Host (" install-tasks · prefix={0} DryRun={1} Uninstall={2}" -f $TaskPrefix, [bool]$DryRun, [bool]$Uninstall)
Write-Host (" exe={0}" -f $ExePath)
Write-Host (" data={0}  env={1}  wrappers={2}" -f $DataDir, $EnvFile, $WrapperDir)
Write-Host '============================================================'

$kindNames = @('backup', 'refine', 'selfevolve', 'registry-sync', 'heartbeat', 'watchdog')

# ---------- 卸载 ----------
if ($Uninstall) {
  if ($DryRun) {
    foreach ($k in $kindNames) {
      $n = "$TaskPrefix-$k"
      Write-Info ("DryRun: schtasks.exe /Delete /TN {0} /F；删除 {1}" -f $n, (Join-Path $WrapperDir ($n + '.cmd')))
    }
    Write-Info ("DryRun: 从 {0} 移除 SUPER_AGENT_EXTERNAL_SCHEDULER 行" -f $EnvFile)
    Write-Host '[tasks RESULT] DRYRUN'
    exit 0
  }
  foreach ($k in $kindNames) {
    $n = "$TaskPrefix-$k"
    $o = & $schtasksExe /Delete /TN $n /F 2>&1 | Out-String
    if ($LASTEXITCODE -eq 0) { Write-Ok ("已删除任务 {0}" -f $n) }
    else { Write-Info ("任务 {0} 不存在或已删除（exit={1}）" -f $n, $LASTEXITCODE) }
    $wf = Join-Path $WrapperDir ($n + '.cmd')
    if (Test-Path $wf) { Remove-Item -Path $wf -Force -ErrorAction SilentlyContinue }
  }
  if (Test-Path $EnvFile) {
    if (Set-SchedulerSwitch -Path $EnvFile -Enable $false) {
      Write-Ok ("已从 {0} 移除 SUPER_AGENT_EXTERNAL_SCHEDULER" -f $EnvFile)
    }
  }
  Write-Host '[tasks RESULT] UNINSTALLED'
  exit 0
}

# ---------- 生成任务计划（Go：super-agent.exe task-plan） ----------
# -DryRun 只做预览，不要求 exe 已存在：全新机器首次跑 -DryRun 看计划时，按传入
# 参数与默认路径合成任务清单（与 internal/schedule.Plan 的任务同名、同触发器、
# 同 schtasks 参数形状）；真正创建任务仍必须由 exe 的 task-plan 生成完整定义。
$tasks = @()
if (-not (Test-Path $ExePath)) {
  if (-not $DryRun) {
    Write-Host ("[tasks RESULT] FAIL: exe 不存在：{0}" -f $ExePath)
    exit 1
  }
  Write-Warn ("exe 不存在：{0}（DryRun 预览按当前参数与默认路径生成，不要求 exe 存在）" -f $ExePath)
  $daily = @(
    @('backup', $BackupTime),
    @('refine', $RefineTime),
    @('selfevolve', $SelfEvolveTime)
  )
  if (-not $SkipRegistrySync) { $daily += ,@('registry-sync', $RegistrySyncTime) }
  foreach ($d in $daily) {
    if ($d[1] -notmatch '^([01]\d|2[0-3]):[0-5]\d$') {
      Write-Host ("[tasks RESULT] FAIL: {0}-time={1} 不是 HH:MM（00:00-23:59）" -f $d[0], $d[1])
      exit 2
    }
  }
  if ($HeartbeatMinutes -lt 1 -or $HeartbeatMinutes -gt 1440) {
    Write-Host ("[tasks RESULT] FAIL: HeartbeatMinutes={0} 超出 1..1440" -f $HeartbeatMinutes)
    exit 2
  }
  foreach ($d in $daily) {
    $kind = [string]$d[0]; $at = [string]$d[1]
    $name = "$TaskPrefix-$kind"
    $wrapper = Join-Path $WrapperDir ($name + '.cmd')
    $tr = $wrapper
    if ($tr -match '\s') { $tr = '"' + $tr + '"' }
    $sa = @('/Create', '/TN', $name, '/SC', 'DAILY', '/ST', $at, '/TR', $tr, '/RU', $RunAs, '/RL', 'HIGHEST', '/F')
    $tasks += [pscustomobject]@{ name = $name; kind = $kind; trigger = 'DAILY'; time = $at; every_minutes = 0; wrapper = $wrapper; schtasks_args = $sa }
  }
  foreach ($kind in @('heartbeat', 'watchdog')) {
    $name = "$TaskPrefix-$kind"
    $wrapper = Join-Path $WrapperDir ($name + '.cmd')
    $tr = $wrapper
    if ($tr -match '\s') { $tr = '"' + $tr + '"' }
    $sa = @('/Create', '/TN', $name, '/SC', 'MINUTE', '/MO', "$HeartbeatMinutes", '/TR', $tr, '/RU', $RunAs, '/RL', 'HIGHEST', '/F')
    $tasks += [pscustomobject]@{ name = $name; kind = $kind; trigger = 'MINUTE'; time = ''; every_minutes = $HeartbeatMinutes; wrapper = $wrapper; schtasks_args = $sa }
  }
} else {
  $planArgs = @(
    'task-plan',
    '--exe', $ExePath,
    '--data-dir', $DataDir,
    '--env-file', $EnvFile,
    '--wrapper-dir', $WrapperDir,
    '--work-dir', $WorkDir,
    '--prefix', $TaskPrefix,
    '--run-as', $RunAs,
    '--backup-time', $BackupTime,
    '--refine-time', $RefineTime,
    '--selfevolve-time', $SelfEvolveTime,
    '--registry-sync-time', $RegistrySyncTime,
    '--heartbeat-minutes', "$HeartbeatMinutes"
  )
  if ($SkipRegistrySync) { $planArgs += '--skip-registry-sync' }
  $jsonLines = & $ExePath @planArgs 2>&1
  $planCode = $LASTEXITCODE
  if ($planCode -ne 0) {
    Write-Host ("[tasks RESULT] FAIL: task-plan 失败 exit={0}：{1}" -f $planCode, (($jsonLines | Out-String).Trim()))
    exit 2
  }
  try {
    $plan = (($jsonLines | Out-String) | ConvertFrom-Json)
  } catch {
    Write-Host ("[tasks RESULT] FAIL: task-plan 输出不是合法 JSON：{0}" -f $_.Exception.Message)
    exit 2
  }
  $tasks = @($plan.tasks)
  if ($tasks.Count -eq 0) {
    Write-Host '[tasks RESULT] FAIL: task-plan 返回 0 个任务'
    exit 2
  }
}

# ---------- DryRun ----------
if ($DryRun) {
  foreach ($t in $tasks) {
    $when = if ($t.trigger -eq 'DAILY') { "每日 $($t.time)" } else { "每 $($t.every_minutes) 分钟" }
    Write-Info ("DryRun: {0}  [{1} {2}]  包装脚本={3}" -f $t.name, $t.trigger, $when, $t.wrapper)
    $targs = @($t.schtasks_args)
    Write-Info ("DryRun:   schtasks.exe {0}" -f ($targs -join ' '))
  }
  if ($KeepInProcess) {
    Write-Info 'DryRun: -KeepInProcess：不写 SUPER_AGENT_EXTERNAL_SCHEDULER（进程内循环保留，任务仅作同 marker 兜底）'
  } else {
    Write-Info ("DryRun: 将在 {0} 写入 SUPER_AGENT_EXTERNAL_SCHEDULER=1（重启服务后关闭进程内每日循环，避免双跑）" -f $EnvFile)
  }
  Write-Host ("[tasks RESULT] DRYRUN（{0} 个任务）" -f $tasks.Count)
  exit 0
}

# ---------- 创建任务 ----------
if (-not (Test-Path $WrapperDir)) { New-Item -ItemType Directory -Path $WrapperDir -Force | Out-Null }
$failed = 0
foreach ($t in $tasks) {
  [System.IO.File]::WriteAllText([string]$t.wrapper, [string]$t.wrapper_content, (New-Object System.Text.ASCIIEncoding))
  $ta = @($t.schtasks_args)
  $o = & $schtasksExe @ta 2>&1 | Out-String
  $code = $LASTEXITCODE
  if ($code -eq 0) {
    $when = if ($t.trigger -eq 'DAILY') { "每日 $($t.time)" } else { "每 $($t.every_minutes) 分钟" }
    Write-Ok ("已创建任务 {0}（{1}，RU={2}）" -f $t.name, $when, $RunAs)
  } else {
    $failed++
    Write-Warn ("创建任务 {0} 失败 exit={1}：{2}" -f $t.name, $code, ($o.Trim()))
  }
}

if ($KeepInProcess) {
  Write-Warn '-KeepInProcess：保留进程内每日循环（计划任务仅作同 marker 兜底；不建议与默认模式混用）'
} else {
  if (Set-SchedulerSwitch -Path $EnvFile -Enable $true) {
    Write-Ok ("已在 {0} 写入 SUPER_AGENT_EXTERNAL_SCHEDULER=1（重启 super-agent 服务后进程内每日循环关闭）" -f $EnvFile)
  } else {
    $failed++
  }
}

Write-Info '复核：schtasks.exe /Query /TN <任务名> /V /FO LIST ；手工触发：schtasks.exe /Run /TN <任务名>'
if ($failed -gt 0) {
  Write-Host ("[tasks RESULT] FAIL（{0} 项失败）" -f $failed)
  exit 1
}
Write-Host ("[tasks RESULT] OK（{0} 个任务）" -f $tasks.Count)
exit 0
