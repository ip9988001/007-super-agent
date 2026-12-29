#requires -Version 5.1
<#
.SYNOPSIS
  install/install-service.ps1 —— 把 super-agent 注册为 Windows 服务（SCM，L3）。

.DESCRIPTION
  用 sc.exe 注册服务并配置崩溃重启与开机自启：
    sc create <name> binPath= "\"<exe>\" svc --name <name> --data-dir \"<data>\" [--listen <addr>]"
            start= delayed-auto DisplayName= "007 super-agent" obj= LocalSystem
    sc failure <name> reset= 86400 actions= restart/5000/restart/5000/restart/5000/restart/60000
    sc failureflag <name> 1
  服务专属 Environment（HKLM\SYSTEM\CurrentControlSet\Services\<name>\Environment，REG_MULTI_SZ）：
    SUPER_AGENT_ENV / SUPER_AGENT_ENV_FILE = <EnvFile>
    PATH = <机器级 PATH（补 System32；保证 LocalSystem 能看见 node/python/git bash 等）>
    SUPER_AGENT_SHELL / SUPER_AGENT_BASH = <探测到的 Git Bash bash.exe>
    SUPER_AGENT_EXTERNAL_SCHEDULER=1（-ExternalScheduler 时；默认由 install-tasks.ps1 写进 .env）
  服务进程的 WorkingDirectory 不是 SCM 可配项：binPath 显式带 --data-dir，服务内
  runDaemon 的 registry 加载与工具执行都按绝对路径 / cwd 无关方式工作；任务包装脚本
  里用 `cd /d <InstallDir>` 固定工作目录（见 internal/schedule）。

  普通前台运行 super-agent.exe 的行为不变；本脚本只负责注册/删除服务与启动验证。

.PARAMETER ServiceName    服务名，默认 super-agent（临时测试用 sa007-l3-test 之类）。
.PARAMETER InstallDir     组件目录，默认 C:\sa007。
.PARAMETER ExePath        exe 路径，默认 <InstallDir>\bin\super-agent.exe。
.PARAMETER DataDir        数据目录，默认 %ProgramData%\super-agent\data（写进 binPath 的 --data-dir）。
.PARAMETER EnvFile        .env 路径，默认 %ProgramData%\super-agent\.env（写进服务 Environment SUPER_AGENT_ENV）。
.PARAMETER ToolsDir       工具根目录（用于探测 Git Bash：<ToolsDir>\PortableGit），默认 C:\tools。
.PARAMETER Listen         可选 --listen 监听地址（覆盖配置）。
.PARAMETER ServiceAccount LocalSystem（默认）/ LocalService / NetworkService / 自定义账户。
.PARAMETER ServicePassword 自定义账户密码。
.PARAMETER ExternalScheduler 在服务 Environment 里加 SUPER_AGENT_EXTERNAL_SCHEDULER=1（关闭进程内循环）。
.PARAMETER NoStart        只注册不启动。
.PARAMETER FailureResetSeconds 崩溃计数重置秒数，默认 86400。
.PARAMETER FailureActions 恢复动作串，默认 4 次 restart/5000 + 1 次 restart/60000。
.PARAMETER DryRun         只打印计划（不写注册表、不建服务、不启动）。
.PARAMETER Uninstall      停止并删除服务（uninstall-service.ps1 转调）。

.EXAMPLE
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-service.ps1 -DryRun
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-service.ps1 -ServiceName sa007-l3-test -ExePath C:\sa007-l3-test\inst\bin\super-agent.exe -DataDir C:\sa007-l3-test\data -EnvFile C:\sa007-l3-test\super-agent.env -Listen 127.0.0.1:46262
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\uninstall-service.ps1 -ServiceName sa007-l3-test
#>
[CmdletBinding()]
param(
  [string]$ServiceName = 'super-agent',
  [string]$InstallDir = 'C:\sa007',
  [string]$ExePath = '',
  [string]$DataDir = '',
  [string]$EnvFile = '',
  [string]$ToolsDir = 'C:\tools',
  [string]$Listen = '',
  [string]$ServiceAccount = 'LocalSystem',
  [string]$ServicePassword = '',
  [switch]$ExternalScheduler,
  [switch]$NoStart,
  [int]$FailureResetSeconds = 86400,
  [string]$FailureActions = 'restart/5000/restart/5000/restart/5000/restart/60000',
  [switch]$DryRun,
  [switch]$Uninstall
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Continue'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

function Write-Info([string]$m) { Write-Host "[service] $m" }
function Write-Warn([string]$m) { Write-Host "[service WARN] $m" }
function Write-Ok([string]$m) { Write-Host "[service OK] $m" }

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

function Wait-ServiceState {
  param([string]$Name, [string]$Want, [int]$TimeoutSec)
  $deadline = (Get-Date).AddSeconds($TimeoutSec)
  while ((Get-Date) -lt $deadline) {
    if ((Get-ServiceState $Name) -eq $Want) { return $true }
    Start-Sleep -Milliseconds 400
  }
  return ((Get-ServiceState $Name) -eq $Want)
}

# Find-GitBash：探测 Git Bash 的 bash.exe（服务 Environment 写入 SUPER_AGENT_SHELL，
# 保证 LocalSystem 下 .sh 工具可执行；也写进 SUPER_AGENT_BASH 供 registry 探针使用）。
function Find-GitBash {
  $cands = @()
  $cmd = Get-Command 'git.exe' -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($cmd -and $cmd.Source) {
    $gitRoot = Split-Path -Parent (Split-Path -Parent $cmd.Source)
    $cands += (Join-Path $gitRoot 'bin\bash.exe')
    $cands += (Join-Path $gitRoot 'usr\bin\bash.exe')
  }
  if ($env:ProgramFiles) { $cands += (Join-Path $env:ProgramFiles 'Git\bin\bash.exe') }
  # 可移植 Git Bash：<ToolsDir>\PortableGit（ToolsDir 默认 C:\tools，可 -ToolsDir 覆盖）。
  if ($ToolsDir) { $cands += (Join-Path $ToolsDir 'PortableGit\bin\bash.exe') }
  foreach ($c in $cands) {
    if ($c -and (Test-Path $c)) { return $c }
  }
  return ''
}

if (-not $ExePath) { $ExePath = Join-Path $InstallDir 'bin\super-agent.exe' }
if (-not $DataDir) { $DataDir = Join-Path $env:ProgramData 'super-agent\data' }
if (-not $EnvFile) { $EnvFile = Join-Path $env:ProgramData 'super-agent\.env' }

$accountMap = @{
  'LocalSystem'    = 'LocalSystem'
  'SYSTEM'         = 'LocalSystem'
  'LocalService'   = 'NT AUTHORITY\LocalService'
  'NetworkService' = 'NT AUTHORITY\NetworkService'
}
$obj = $ServiceAccount
if ($accountMap.ContainsKey($ServiceAccount)) { $obj = $accountMap[$ServiceAccount] }
$isSystemAccount = ($obj -in @('LocalSystem', 'NT AUTHORITY\LocalService', 'NT AUTHORITY\NetworkService'))
$displayName = '007 super-agent'

$binParts = @(('"' + $ExePath + '"'), 'svc', '--name', $ServiceName, '--data-dir', ('"' + $DataDir + '"'))
if ($Listen) { $binParts += @('--listen', $Listen) }
$binPath = $binParts -join ' '

$createArgs = @('create', $ServiceName, 'binPath=', $binPath, 'start=', 'delayed-auto', 'DisplayName=', $displayName, 'obj=', $obj)
if ((-not $isSystemAccount) -and $ServicePassword) { $createArgs += @('password=', $ServicePassword) }

Write-Host '============================================================'
Write-Host (" install-service · name={0} DryRun={1} Uninstall={2}" -f $ServiceName, [bool]$DryRun, [bool]$Uninstall)
Write-Host (" exe={0}" -f $ExePath)
Write-Host (" data={0}  env={1}" -f $DataDir, $EnvFile)
Write-Host '============================================================'

# ---------- 卸载 ----------
if ($Uninstall) {
  if ($DryRun) {
    Write-Info "DryRun: sc.exe stop $ServiceName（若在运行）→ 等 STATE=STOPPED（30s）"
    Write-Info "DryRun: sc.exe delete $ServiceName（注册表键 HKLM\SYSTEM\CurrentControlSet\Services\$ServiceName 及其 Environment 一并删除）"
    Write-Info "DryRun: sc.exe query $ServiceName 应返回 1060（服务不存在）"
    Write-Host '[service RESULT] DRYRUN'
    exit 0
  }
  if (-not (Test-ServiceExists -Name $ServiceName)) {
    Write-Info "服务 $ServiceName 不存在，无需卸载"
    Write-Host '[service RESULT] UNINSTALLED'
    exit 0
  }
  $st = Get-ServiceState -Name $ServiceName
  if ($st -and $st -ne 'STOPPED') {
    $null = Invoke-Sc @('stop', $ServiceName)
    if (-not (Wait-ServiceState -Name $ServiceName -Want 'STOPPED' -TimeoutSec 30)) {
      Write-Warn ("等待服务停止超时（当前 {0}）" -f (Get-ServiceState -Name $ServiceName))
    }
  }
  $r = Invoke-Sc @('delete', $ServiceName)
  $deadline = (Get-Date).AddSeconds(15)
  while ((Get-Date) -lt $deadline -and (Test-ServiceExists -Name $ServiceName)) { Start-Sleep -Milliseconds 400 }
  if (Test-ServiceExists -Name $ServiceName) {
    Write-Host ("[service RESULT] FAIL: sc delete 失败：{0}" -f $r.Out)
    exit 1
  }
  Write-Ok "服务 $ServiceName 已删除"
  Write-Host '[service RESULT] UNINSTALLED'
  exit 0
}

# ---------- DryRun ----------
if ($DryRun) {
  Write-Info ("DryRun: sc.exe " + ($createArgs -join ' '))
  Write-Info ("DryRun: sc.exe failure {0} reset= {1} actions= {2}" -f $ServiceName, $FailureResetSeconds, $FailureActions)
  Write-Info ("DryRun: sc.exe failureflag {0} 1" -f $ServiceName)
  Write-Info ("DryRun: 服务 Environment（HKLM\SYSTEM\CurrentControlSet\Services\{0}\Environment）: SUPER_AGENT_ENV={1}; SUPER_AGENT_ENV_FILE={1}; PATH=<机器级 PATH + System32>; SUPER_AGENT_SHELL=<Git Bash 若探测到>" -f $ServiceName, $EnvFile)
  if ($ExternalScheduler) { Write-Info 'DryRun: 服务 Environment 追加 SUPER_AGENT_EXTERNAL_SCHEDULER=1' }
  if ($NoStart) { Write-Info 'DryRun: -NoStart：只注册不启动' }
  else { Write-Info ("DryRun: sc.exe start {0} → 轮询 STATE=RUNNING（30s）→ sc.exe qc / qfailure 复核" -f $ServiceName) }
  Write-Host '[service RESULT] DRYRUN'
  exit 0
}

# ---------- 安装 ----------
if (-not (Test-Path $ExePath)) {
  Write-Host ("[service RESULT] FAIL: exe 不存在：{0}" -f $ExePath)
  exit 1
}
if (-not (Test-Path $EnvFile)) {
  Write-Warn ".env 不存在：$EnvFile（服务启动后 config.Load 走默认值；PROMPT_KEY 缺失会 fatal 退出并由恢复动作重启）"
}

# 幂等：已存在则先停 + 删 + 等消失，再重建。
if (Test-ServiceExists -Name $ServiceName) {
  Write-Info "服务 $ServiceName 已存在，先停用并删除后重建（幂等）"
  $st = Get-ServiceState -Name $ServiceName
  if ($st -and $st -ne 'STOPPED') {
    $null = Invoke-Sc @('stop', $ServiceName)
    $null = Wait-ServiceState -Name $ServiceName -Want 'STOPPED' -TimeoutSec 30
  }
  $null = Invoke-Sc @('delete', $ServiceName)
  $deadline = (Get-Date).AddSeconds(15)
  while ((Get-Date) -lt $deadline -and (Test-ServiceExists -Name $ServiceName)) { Start-Sleep -Milliseconds 400 }
  if (Test-ServiceExists -Name $ServiceName) {
    Write-Host "[service RESULT] FAIL: 旧服务无法删除（可能仍有进程占用服务名）"
    exit 1
  }
}

$r = Invoke-Sc $createArgs
if ($r.Code -ne 0) {
  Write-Host ("[service RESULT] FAIL: sc create 失败 exit={0}：{1}" -f $r.Code, $r.Out)
  exit 1
}
Write-Ok ("sc create {0} OK（start= delayed-auto, obj= {1}）" -f $ServiceName, $obj)

$r = Invoke-Sc @('failure', $ServiceName, 'reset=', "$FailureResetSeconds", 'actions=', $FailureActions)
if ($r.Code -ne 0) { Write-Warn "sc failure 设置失败：$($r.Out)" }
else { Write-Ok ("崩溃恢复动作已设置：reset={0}s actions={1}" -f $FailureResetSeconds, $FailureActions) }
$r = Invoke-Sc @('failureflag', $ServiceName, '1')
if ($r.Code -ne 0) { Write-Warn "sc failureflag 设置失败：$($r.Out)" }

# 服务专属 Environment：LocalSystem 的 PATH 是机器级 PATH + System32，不读用户 PATH。
$envValues = New-Object System.Collections.Generic.List[string]
$envValues.Add("SUPER_AGENT_ENV=$EnvFile")
$envValues.Add("SUPER_AGENT_ENV_FILE=$EnvFile")
$machinePath = [Environment]::GetEnvironmentVariable('Path', 'Machine')
if (-not $machinePath) { $machinePath = '' }
foreach ($need in @("$env:SystemRoot\System32", "$env:SystemRoot")) {
  if ($machinePath -notmatch ('(?i)' + [regex]::Escape($need) + '(\\|;|$)')) { $machinePath = $need + ';' + $machinePath }
}
if ($machinePath) { $envValues.Add("PATH=$machinePath") }
$bash = Find-GitBash
if ($bash) {
  $envValues.Add("SUPER_AGENT_SHELL=$bash")
  $envValues.Add("SUPER_AGENT_BASH=$bash")
}
if ($ExternalScheduler) { $envValues.Add('SUPER_AGENT_EXTERNAL_SCHEDULER=1') }
$svcKey = "HKLM:\SYSTEM\CurrentControlSet\Services\$ServiceName"
try {
  New-ItemProperty -Path $svcKey -Name 'Environment' -PropertyType MultiString -Value ([string[]]$envValues) -Force | Out-Null
  Write-Ok ("服务 Environment 已写入（{0} 项；PATH 长度 {1}；GitBash={2}）" -f $envValues.Count, $machinePath.Length, $(if ($bash) { $bash } else { '(未探测到)' }))
} catch {
  Write-Warn "写服务 Environment 失败：$($_.Exception.Message)"
}

$started = 'skipped'
if (-not $NoStart) {
  $r = Invoke-Sc @('start', $ServiceName)
  if (Wait-ServiceState -Name $ServiceName -Want 'RUNNING' -TimeoutSec 30) {
    $started = 'running'
    Write-Ok "服务已启动：$ServiceName"
  } else {
    $started = 'not-running'
    Write-Warn ("服务未在 30 秒内进入 RUNNING（当前状态：{0}）；sc start 输出：{1}" -f (Get-ServiceState -Name $ServiceName), $r.Out)
  }
}

Write-Info ("--- sc qc {0} ---" -f $ServiceName)
$qc = Invoke-Sc @('qc', $ServiceName)
Write-Host $qc.Out
Write-Info ("--- sc qfailure {0} ---" -f $ServiceName)
$qf = Invoke-Sc @('qfailure', $ServiceName)
Write-Host $qf.Out

if ($started -eq 'not-running') {
  Write-Host ("[service RESULT] INSTALLED_NOT_RUNNING（注册已成功；启动未进入 RUNNING）")
  exit 0
}
Write-Host ("[service RESULT] OK（started={0}）" -f $started)
exit 0
