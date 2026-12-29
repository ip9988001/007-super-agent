#requires -Version 5.1
<#
.SYNOPSIS
  install/upgrade-rollback.ps1 —— super-agent 升级 + 健康门 + 失败自动回滚（Windows 服务，L3）。

.DESCRIPTION
  前置：服务已由 install/install-service.ps1 注册（默认 super-agent）。
  流程：
    1. sc stop <ServiceName>，等 STATE=STOPPED
    2. 备份当前 exe 与关键 data 到带时间戳的回滚目录：
       <RollbackRoot>\<yyyyMMdd-HHmmss>\exe\super-agent.exe
       <RollbackRoot>\<yyyyMMdd-HHmmss>\data\{ledger.db*,registry\,index\,memory\,session-state.json}
       （.env 不入包、不改动，只在 meta.json 记 sha256）
    3. 替换 exe：Copy -NewExe → <ExePath>
    4. sc start → 健康门：GET <HealthUrl>/sessions 与 GET <HealthUrl>/ 均 200
       （优先调 `<ExePath> health-gate --url ... --timeout ...`，退出码 0=健康/3=不健康；
         子命令不可用或新 exe 起不来时回落 PowerShell HTTP 探测）
    5. 健康门通过 → commit（exit 0）
       失败 → 停服务 → 还原旧 exe（-RestoreData 时一并还原 data 关键文件）→ 启服务 →
       再健康门 → rolled-back（exit 2）/ rollback-failed（exit 1）
    6. 保留最近 -Keep 份回滚包，更旧的删除
  回滚边界：SQLite 迁移只做 ALTER TABLE ADD COLUMN（L1/L2 已确认幂等、旧版 exe 兼容新库），
  因此默认只回滚 exe、data 保留；需要恢复 data 时显式传 -RestoreData（停服务后整文件还原）。
  退出码：0 升级成功；2 升级失败但已回滚成功；1 失败（回滚失败 / 前置条件不满足）。
  参数：-DryRun 只打印计划（不改服务/文件）；-SelfTest 只跑回滚决策纯函数自检（不碰系统）。

.PARAMETER ServiceName       服务名，默认 super-agent。
.PARAMETER InstallDir        组件目录，默认 C:\sa007。
.PARAMETER ExePath           当前部署的 exe，默认 <InstallDir>\bin\super-agent.exe。
.PARAMETER NewExe            新版本 exe（必填；-DryRun/-SelfTest 可省）。
.PARAMETER DataDir           数据目录，默认 %ProgramData%\super-agent\data。
.PARAMETER EnvFile           .env 路径，默认 %ProgramData%\super-agent\.env（只读 LISTEN_ADDR 推导健康 URL）。
.PARAMETER HealthUrl         健康门地址，默认按 EnvFile 的 LISTEN_ADDR 推导，否则 http://127.0.0.1:6262。
.PARAMETER RollbackRoot      回滚包根目录，默认 <InstallDir>\rollback。
.PARAMETER Keep              保留最近多少份回滚包，默认 5。
.PARAMETER HealthTimeoutSec  健康门等待秒数，默认 30。
.PARAMETER RestoreData       回滚时一并还原 data 关键文件（默认不回滚 data）。
.PARAMETER DryRun            只打印计划。
.PARAMETER SelfTest          只跑回滚决策自检（新版本健康失败→rollback 等 4 个分支）。

.EXAMPLE
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\upgrade-rollback.ps1 -DryRun -NewExe C:\sa007\bin\super-agent.exe
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\upgrade-rollback.ps1 -SelfTest
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\upgrade-rollback.ps1 -ServiceName sa007-l3-test -NewExe C:\sa007-l3-test\new\super-agent.exe -DataDir C:\sa007-l3-test\data -HealthUrl http://127.0.0.1:46262
#>
[CmdletBinding()]
param(
  [string]$ServiceName = 'super-agent',
  [string]$InstallDir = 'C:\sa007',
  [string]$ExePath = '',
  [string]$NewExe = '',
  [string]$DataDir = '',
  [string]$EnvFile = '',
  [string]$HealthUrl = '',
  [string]$RollbackRoot = '',
  [int]$Keep = 5,
  [int]$HealthTimeoutSec = 30,
  [switch]$RestoreData,
  [switch]$DryRun,
  [switch]$SelfTest
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Continue'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

function Write-Info([string]$m) { Write-Host "[upgrade] $m" }
function Write-Warn([string]$m) { Write-Host "[upgrade WARN] $m" }
function Write-Ok([string]$m) { Write-Host "[upgrade OK] $m" }

# Resolve-UpgradeStep 是升级回滚的纯决策函数（-SelfTest 覆盖）：
#   Phase=new      ：新版本健康 → commit；不健康 → rollback
#   Phase=rollback ：回滚后健康 → rolled-back；仍不健康 → rollback-failed
function Resolve-UpgradeStep {
  param([string]$Phase, [bool]$HealthOk)
  if ($Phase -eq 'new') {
    if ($HealthOk) { return 'commit' } else { return 'rollback' }
  }
  if ($HealthOk) { return 'rolled-back' }
  return 'rollback-failed'
}

# ---------- 自检（纯函数，不碰系统） ----------
if ($SelfTest) {
  $fail = 0
  $cases = @(
    @{ Phase = 'new'; HealthOk = $false; Want = 'rollback' },
    @{ Phase = 'new'; HealthOk = $true; Want = 'commit' },
    @{ Phase = 'rollback'; HealthOk = $true; Want = 'rolled-back' },
    @{ Phase = 'rollback'; HealthOk = $false; Want = 'rollback-failed' }
  )
  foreach ($c in $cases) {
    $got = Resolve-UpgradeStep -Phase $c.Phase -HealthOk $c.HealthOk
    if ($got -ne $c.Want) {
      Write-Host ("[upgrade SELFTEST] FAIL: phase={0} health_ok={1} got={2} want={3}" -f $c.Phase, $c.HealthOk, $got, $c.Want)
      $fail++
    } else {
      Write-Info ("SelfTest: phase={0} health_ok={1} → {2}" -f $c.Phase, $c.HealthOk, $got)
    }
  }
  if ($fail -gt 0) {
    Write-Host '[upgrade RESULT] SELFTEST_FAIL'
    exit 1
  }
  Write-Host '[upgrade RESULT] SELFTEST_PASS'
  exit 0
}

# ---------- 默认路径 ----------
if (-not $ExePath) { $ExePath = Join-Path $InstallDir 'bin\super-agent.exe' }
if (-not $DataDir) { $DataDir = Join-Path $env:ProgramData 'super-agent\data' }
if (-not $EnvFile) { $EnvFile = Join-Path $env:ProgramData 'super-agent\.env' }
if (-not $RollbackRoot) { $RollbackRoot = Join-Path $InstallDir 'rollback' }
if (-not $HealthUrl) {
  $listen = ''
  if (Test-Path $EnvFile) {
    try {
      $m = Select-String -Path $EnvFile -Pattern '^\s*LISTEN_ADDR\s*=\s*(.+)$' -Encoding UTF8 | Select-Object -First 1
      if ($m) { $listen = $m.Matches[0].Groups[1].Value.Trim() }
    } catch { }
  }
  if (-not $listen) { $listen = '127.0.0.1:6262' }
  if ($listen -match '^(0\.0\.0\.0|\[::\]|::):') { $listen = $listen -replace '^(0\.0\.0\.0|\[::\]|::):', '127.0.0.1:' }
  if ($listen -notmatch '^https?://') { $listen = 'http://' + $listen }
  $HealthUrl = $listen.TrimEnd('/')
}
if ($Keep -lt 1) { $Keep = 1 }
if ($HealthTimeoutSec -lt 1) { $HealthTimeoutSec = 1 }

function Invoke-Sc {
  param([string[]]$ScArgs)
  $out = & sc.exe @ScArgs 2>&1 | Out-String
  $code = $LASTEXITCODE
  return [pscustomobject]@{ Code = $code; Out = ($out.Trim()) }
}

function Test-ServiceExists {
  param([string]$Name)
  $r = Invoke-Sc @('query', $Name)
  return ($r.Code -eq 0)
}

function Get-ServiceState {
  param([string]$Name)
  $r = Invoke-Sc @('query', $Name)
  if ($r.Code -ne 0) { return '' }
  if ($r.Out -match 'STATE\s*:\s*\d+\s+(\w+)') { return $Matches[1].ToUpperInvariant() }
  return ''
}

# Run-Native：不依赖 shell 的原生进程调用（PS 5.1 下避免 stderr 重定向变成终止错误）。
function Run-Native {
  param([string]$File, [string[]]$Arguments = @(), [int]$TimeoutSec = 60)
  $q = { param($a) if ($a -match '[\s"]') { return '"' + ($a -replace '"', '\"') + '"' } return $a }
  $parts = @(); foreach ($a in $Arguments) { $parts += (& $q $a) }
  $psi = New-Object System.Diagnostics.ProcessStartInfo
  $psi.FileName = $File
  $psi.Arguments = ($parts -join ' ')
  $psi.UseShellExecute = $false; $psi.CreateNoWindow = $true
  $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true
  try {
    $p = [System.Diagnostics.Process]::Start($psi)
  } catch {
    return [pscustomobject]@{ Code = -1; Out = ''; Err = $_.Exception.Message }
  }
  $errTask = $p.StandardError.ReadToEndAsync()
  $out = $p.StandardOutput.ReadToEnd()
  if (-not $p.WaitForExit($TimeoutSec * 1000)) { try { $p.Kill() } catch { }; $out += "`n[TIMEOUT]" }
  $err = ''
  try { $err = $errTask.Result } catch { }
  $code = -1
  try { $code = $p.ExitCode } catch { }
  return [pscustomobject]@{ Code = $code; Out = $out; Err = $err }
}

function Test-HttpHealth {
  param([string]$BaseUrl)
  $base = $BaseUrl.TrimEnd('/')
  foreach ($path in @('/sessions', '/')) {
    try {
      $req = [System.Net.HttpWebRequest]::Create($base + $path)
      $req.Method = 'GET'; $req.Timeout = 4000; $req.ReadWriteTimeout = 4000; $req.Proxy = $null
      $resp = $req.GetResponse()
      $code = [int]$resp.StatusCode
      $resp.Close()
      if ($code -ne 200) { return $false }
    } catch {
      return $false
    }
  }
  return $true
}

# Test-Health：健康门。优先用当前 exe 的 health-gate 子命令（与 internal/winservice.DecideUpgrade
# 同一套判定：GET /sessions 与 / 均 200，超时内轮询）；不可用时回落 PowerShell HTTP 探测。
function Test-Health {
  param([string]$BaseUrl, [int]$TimeoutSec)
  if (Test-Path $ExePath) {
    $gate = Run-Native -File $ExePath -Arguments @('health-gate', '--url', $BaseUrl, '--timeout', "$TimeoutSec") -TimeoutSec ($TimeoutSec + 20)
    if ($gate.Code -eq 0) { return $true }
    if ($gate.Code -eq 3) { return $false }
    Write-Info ("health-gate 不可用（exit={0}：{1}），回落 PowerShell HTTP 探测" -f $gate.Code, (($gate.Err + ' ' + $gate.Out).Trim()))
  }
  $deadline = (Get-Date).AddSeconds($TimeoutSec)
  while ((Get-Date) -lt $deadline) {
    if (Test-HttpHealth -BaseUrl $BaseUrl) { return $true }
    if ((Get-ServiceState -Name $ServiceName) -eq 'STOPPED') { return $false }
    Start-Sleep -Milliseconds 700
  }
  return $false
}

function Stop-SaService {
  $st = Get-ServiceState -Name $ServiceName
  if (-not $st) { return $false }
  if ($st -eq 'STOPPED') { return $true }
  $null = Invoke-Sc @('stop', $ServiceName)
  $deadline = (Get-Date).AddSeconds(30)
  while ((Get-Date) -lt $deadline) {
    if ((Get-ServiceState -Name $ServiceName) -eq 'STOPPED') { return $true }
    Start-Sleep -Milliseconds 400
  }
  Write-Warn ("服务 {0} 30 秒内未停止（当前 {1}）" -f $ServiceName, (Get-ServiceState -Name $ServiceName))
  return $false
}

function Start-SaService {
  $t0 = Get-Date
  $r = Invoke-Sc @('start', $ServiceName)
  $deadline = (Get-Date).AddSeconds(30)
  while ((Get-Date) -lt $deadline) {
    $st = Get-ServiceState -Name $ServiceName
    if ($st -eq 'RUNNING') { return $true }
    # 启动失败快速失败：1.5 秒后仍是 STOPPED 认为起不来（坏 exe / 配置 fatal 退出）。
    if ($st -eq 'STOPPED' -and ((Get-Date) - $t0).TotalSeconds -gt 1.5) { break }
    Start-Sleep -Milliseconds 400
  }
  Write-Warn ("服务未进入 RUNNING（当前 {0}）：{1}" -f (Get-ServiceState -Name $ServiceName), $r.Out)
  return $false
}

function Backup-DataFiles {
  param([string]$Source, [string]$Dest)
  $items = New-Object System.Collections.ArrayList
  if (-not (Test-Path $Source)) { return ,$items }
  foreach ($f in @('ledger.db', 'ledger.db-wal', 'ledger.db-shm', 'session-state.json')) {
    $p = Join-Path $Source $f
    if (Test-Path $p) {
      Copy-Item -Path $p -Destination (Join-Path $Dest $f) -Force
      [void]$items.Add($f)
    }
  }
  foreach ($d in @('registry', 'index', 'memory')) {
    $p = Join-Path $Source $d
    if (Test-Path $p) {
      Copy-Item -Path $p -Destination (Join-Path $Dest $d) -Recurse -Force
      [void]$items.Add($d + '\')
    }
  }
  return ,$items
}

function Restore-DataFiles {
  param([string]$Source, [string]$Dest)
  if (-not (Test-Path $Source)) { return }
  foreach ($f in @('ledger.db', 'ledger.db-wal', 'ledger.db-shm', 'session-state.json')) {
    $p = Join-Path $Source $f
    if (Test-Path $p) {
      $target = Join-Path $Dest $f
      if (Test-Path $target) { Remove-Item -Path $target -Force -ErrorAction SilentlyContinue }
      Copy-Item -Path $p -Destination $target -Force
    }
  }
  foreach ($d in @('registry', 'index', 'memory')) {
    $p = Join-Path $Source $d
    if (Test-Path $p) {
      $target = Join-Path $Dest $d
      if (Test-Path $target) { Remove-Item -Path $target -Recurse -Force -ErrorAction SilentlyContinue }
      Copy-Item -Path $p -Destination $target -Recurse -Force
    }
  }
}

function Remove-OldRollbacks {
  param([string]$Root, [int]$KeepCount)
  if (-not (Test-Path $Root)) { return }
  $dirs = @(Get-ChildItem -Path $Root -Directory -ErrorAction SilentlyContinue | Sort-Object Name -Descending)
  if ($dirs.Count -le $KeepCount) { return }
  foreach ($d in ($dirs | Select-Object -Skip $KeepCount)) {
    try {
      Remove-Item -Path $d.FullName -Recurse -Force -ErrorAction Stop
      Write-Info ("已清理旧回滚包 {0}" -f $d.Name)
    } catch {
      Write-Warn ("清理旧回滚包失败 {0}: {1}" -f $d.Name, $_.Exception.Message)
    }
  }
}

Write-Host '============================================================'
Write-Host (" upgrade-rollback · service={0} DryRun={1} RestoreData={2}" -f $ServiceName, [bool]$DryRun, [bool]$RestoreData)
Write-Host (" exe={0}" -f $ExePath)
Write-Host (" new={0}" -f $(if ($NewExe) { $NewExe } else { '(未指定)' }))
Write-Host (" data={0}  health={1}  rollback_root={2}  keep={3}" -f $DataDir, $HealthUrl, $RollbackRoot, $Keep)
Write-Host '============================================================'

# ---------- DryRun ----------
if ($DryRun) {
  $stamp = '<yyyyMMdd-HHmmss>'
  Write-Info "DryRun: 1) sc.exe stop $ServiceName → 等 STATE=STOPPED（30s）"
  Write-Info ("DryRun: 2) 备份 exe {0} → {1}\{2}\exe\super-agent.exe；data 关键文件（ledger.db*、registry、index、memory、session-state.json）→ {1}\{2}\data\" -f $ExePath, $RollbackRoot, $stamp)
  Write-Info ("DryRun: 3) 替换 exe：{0} → {1}" -f $(if ($NewExe) { $NewExe } else { '<NewExe>' }), $ExePath)
  Write-Info ("DryRun: 4) sc.exe start $ServiceName → 健康门：GET {0}/sessions 与 GET {0}/ 均 200（≤{1}s；优先 health-gate，回落 PowerShell HTTP）" -f $HealthUrl, $HealthTimeoutSec)
  Write-Info ("DryRun: 5) 健康门通过 → commit；失败 → 停服务 → 还原 exe（-RestoreData={0} 时还原 data）→ 启服务 → 健康门 → rolled-back(exit 2) / rollback-failed(exit 1)" -f [bool]$RestoreData)
  Write-Info ("DryRun: 6) 回滚包保留最近 {0} 份（{1}），旧的删除；.env 不入包、不改动（只记 sha256）" -f $Keep, $RollbackRoot)
  Write-Host '[upgrade RESULT] DRYRUN'
  exit 0
}

# ---------- 前置检查 ----------
if (-not $NewExe) { Write-Host '[upgrade RESULT] FAIL: 未指定 -NewExe'; exit 1 }
if (-not (Test-Path $NewExe)) { Write-Host ("[upgrade RESULT] FAIL: -NewExe 不存在：{0}" -f $NewExe); exit 1 }
if (-not (Test-Path $ExePath)) { Write-Host ("[upgrade RESULT] FAIL: 当前 exe 不存在：{0}" -f $ExePath); exit 1 }
if (-not (Test-ServiceExists -Name $ServiceName)) {
  Write-Host ("[upgrade RESULT] FAIL: 服务 {0} 不存在（先用 install-service.ps1 注册）" -f $ServiceName)
  exit 1
}

$stamp = Get-Date -Format 'yyyyMMdd-HHmmss'
$rbDir = Join-Path $RollbackRoot $stamp
$suffix = 1
while (Test-Path $rbDir) {
  $suffix++
  $rbDir = Join-Path $RollbackRoot ($stamp + '-' + $suffix)
}
$rbExeDir = Join-Path $rbDir 'exe'
$rbDataDir = Join-Path $rbDir 'data'
New-Item -ItemType Directory -Path $rbExeDir, $rbDataDir -Force | Out-Null

# 1) 停服务
Write-Info ("1) 停服务 {0} ..." -f $ServiceName)
if (-not (Stop-SaService)) {
  Write-Host ("[upgrade RESULT] FAIL: 无法停止服务 {0}（未做任何替换）" -f $ServiceName)
  exit 1
}

# 2) 备份 exe + data 关键文件
Write-Info '2) 备份当前 exe 与 data 关键文件 ...'
$oldHash = (Get-FileHash -Path $ExePath -Algorithm SHA256).Hash
$newHash = (Get-FileHash -Path $NewExe -Algorithm SHA256).Hash
Copy-Item -Path $ExePath -Destination (Join-Path $rbExeDir 'super-agent.exe') -Force
$dataBacked = Backup-DataFiles -Source $DataDir -Dest $rbDataDir
$envHash = ''
if (Test-Path $EnvFile) { try { $envHash = (Get-FileHash -Path $EnvFile -Algorithm SHA256).Hash } catch { } }
$meta = [pscustomobject]@{
  timestamp       = $stamp
  service         = $ServiceName
  exe_path        = $ExePath
  exe_before      = $oldHash
  exe_new         = $newHash
  data_dir        = $DataDir
  data_backed     = $dataBacked
  env_file        = $EnvFile
  env_sha256      = $envHash
  restore_data    = [bool]$RestoreData
}
[System.IO.File]::WriteAllText((Join-Path $rbDir 'meta.json'), ($meta | ConvertTo-Json -Depth 5), (New-Object System.Text.UTF8Encoding($false)))
Write-Ok ("回滚包：{0}（exe sha256={1}，data 备份项={2}）" -f $rbDir, $oldHash, ($dataBacked -join ','))

# 3) 替换 exe
Write-Info ("3) 替换 exe：{0} → {1}" -f $NewExe, $ExePath)
Copy-Item -Path $NewExe -Destination $ExePath -Force

# 4) 启动 + 健康门
Write-Info ("4) 启服务并健康门（≤{0}s）..." -f $HealthTimeoutSec)
$startOk = Start-SaService
$healthOk = $false
if ($startOk) { $healthOk = Test-Health -BaseUrl $HealthUrl -TimeoutSec $HealthTimeoutSec }
$step = Resolve-UpgradeStep -Phase 'new' -HealthOk $healthOk

if ($step -eq 'commit') {
  $afterHash = (Get-FileHash -Path $ExePath -Algorithm SHA256).Hash
  Write-Ok ("升级成功：新版本健康（{0}；exe sha256={1}）" -f $HealthUrl, $afterHash)
  Remove-OldRollbacks -Root $RollbackRoot -KeepCount $Keep
  Write-Host ("[upgrade RESULT] OK（rollback_pkg={0}）" -f $rbDir)
  exit 0
}

# 5) 自动回滚
Write-Warn ("新版本健康门未通过（startOk={0} healthOk={1}），开始自动回滚 ..." -f $startOk, $healthOk)
$null = Stop-SaService
try {
  Copy-Item -Path (Join-Path $rbExeDir 'super-agent.exe') -Destination $ExePath -Force
} catch {
  Write-Host ("[upgrade RESULT] ROLLBACK_FAILED: 还原 exe 失败：{0}（回滚包 {1}）" -f $_.Exception.Message, $rbDir)
  exit 1
}
if ($RestoreData) {
  Write-Info '按 -RestoreData 还原 data 关键文件 ...'
  Restore-DataFiles -Source $rbDataDir -Dest $DataDir
}
$rbStartOk = Start-SaService
$rbHealthOk = $false
if ($rbStartOk) { $rbHealthOk = Test-Health -BaseUrl $HealthUrl -TimeoutSec $HealthTimeoutSec }
$rbStep = Resolve-UpgradeStep -Phase 'rollback' -HealthOk $rbHealthOk
$afterHash = ''
try { $afterHash = (Get-FileHash -Path $ExePath -Algorithm SHA256).Hash } catch { }
Remove-OldRollbacks -Root $RollbackRoot -KeepCount $Keep

if ($rbStep -eq 'rolled-back') {
  Write-Ok ("回滚成功：旧版本 exe 已还原并在运行（{0}；exe sha256={1}；data 是否还原={2}）" -f $HealthUrl, $afterHash, [bool]$RestoreData)
  Write-Host ("[upgrade RESULT] ROLLED_BACK（rollback_pkg={0}）" -f $rbDir)
  exit 2
}
Write-Host ("[upgrade RESULT] ROLLBACK_FAILED（startOk={0} healthOk={1} exe_sha256={2}；回滚包 {3}；-RestoreData={4}）" -f $rbStartOk, $rbHealthOk, $afterHash, $rbDir, [bool]$RestoreData)
exit 1
