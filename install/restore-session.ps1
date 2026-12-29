#requires -Version 5.1
<#
.SYNOPSIS
  install/restore-session.ps1 —— 一键恢复 007 运行会话（PATH/环境变量/Ollama/计划任务/服务）。

.DESCRIPTION
  两种用法共用同一份脚本：

  A. 标准 Windows 机器（默认 · C: 布局）：
       powershell -NoProfile -ExecutionPolicy Bypass -File .\install\restore-session.ps1
     默认路径：InstallDir=C:\sa007、DataDir=%ProgramData%\super-agent\data、
     EnvFile=%ProgramData%\super-agent\.env、ToolsDir=C:\tools、
     OllamaDir=%LOCALAPPDATA%\Programs\Ollama、OllamaModelsDir=%ProgramData%\super-agent\ollama-models、
     RepoDir=<本脚本所在仓库>、SnapshotPath=%ProgramData%\super-agent\env-snapshot.json。
     装完 install-007.ps1 后跑一遍即可把环境/任务/服务都拉起来（幂等）。

  B. 无盘还原机（C: 每次开机还原，所有东西都在一个持久盘根下）：
       powershell -NoProfile -ExecutionPolicy Bypass -File <Root>\win-007\install\restore-session.ps1 -Root <Root>
     给了 -Root 后，未显式指定的路径都从它推导：RepoDir=<Root>\win-007、
     InstallDir=<Root>\sa007、DataDir=<Root>\sa007-data、EnvFile=<Root>\super-agent.env、
     SnapshotPath=<Root>\env-snapshot.json、ToolsDir=<Root>\tools、OllamaDir=<Root>\Ollama、
     OllamaModelsDir=<Root>\ollama-models。

  执行顺序：
    1. 读环境快照（-SnapshotPath；缺失时回退到脚本同目录的 env-snapshot.json，再缺失
       直接用内置默认常量）→ 恢复 Machine/User PATH 条目 + 非密钥 Machine 环境变量
       （SUPER_AGENT_ENV / PYTHONUTF8 / PLAYWRIGHT_BROWSERS_PATH / UV_* / PIP_CACHE_DIR /
       npm_config_* / OLLAMA_* / JAVA_HOME / GHIDRA_INSTALL_DIR / CHROME_PATH）；
       快照里的 root 与本次布局不一致时忽略快照、按内置默认走。当前进程同步生效。
    2. Go 变量（GOPATH=<ToolsDir>\gopath、GOMODCACHE、GOCACHE=<ToolsDir>\gocache、
       GOPROXY 国内源、GOFLAGS=-mod=readonly）写入 Machine + 当前进程；127.0.0.1:10808
       在监听时给当前进程设置 HTTP_PROXY/HTTPS_PROXY + NO_PROXY。
    3. Ollama：确保 OLLAMA_MODELS/OLLAMA_HOST 已设；11434 没起则创建/运行 Ollama 计划任务
       （ONSTART / SYSTEM / HIGHEST）并轮询 /api/tags（≤30s）。
    4. 计划任务：调用仓库 install\install-tasks.ps1 安装 6 个任务
       （backup/refine/selfevolve/registry-sync/heartbeat/watchdog），
       wrapper 目录 <InstallDir>\wrappers，WorkDir=RepoDir；
       默认往 .env 写入 SUPER_AGENT_EXTERNAL_SCHEDULER=1 防双跑。
    5. super-agent 服务：不存在则调用 install\install-service.ps1 注册（delayed-auto，
       崩溃自动重启，服务 Environment PATH 取自恢复后的 Machine PATH）；已存在则
       确保处于 RUNNING。等待 http://127.0.0.1:6262/ 与 /sessions 返回 200。
    6. 打印服务 / 任务 / Ollama / WebUI 状态摘要。

  开关：
    -Check        只检查不修改（非管理员也可跑）；全部就绪 exit 0，否则 exit 1。
    -NoService    不注册服务，直接后台启动 super-agent.exe（配合 -Foreground 则前台阻塞运行）。
    -Foreground   只前台运行 exe（不注册服务），用于排障 / 调试。
    -NoTasks      不安装计划任务。
    -WaitSeconds  等待 HTTP 就绪的秒数（默认 30）。

  说明：
    * 脚本不读取、不打印 super-agent.env 里的密钥值（只按 LISTEN_ADDR 取监听地址）。
    * 不重启机器；不修改 git 状态。
    * 只支持 Windows PowerShell 5.1+（不使用 PS7 语法）。
    * 每个路径都有参数；省略时按上面 A/B 两种布局取默认值，示例见 env-snapshot.example.json。

.PARAMETER Root         单根持久层根目录（无盘机布局，如 <Root>，例 D:\sa007-root）；省略 = 标准 C: 布局
.PARAMETER RepoDir      源码仓库目录；默认 <Root>\win-007（单根）或本脚本所在仓库（标准）
.PARAMETER InstallDir   组件目录；默认 C:\sa007（单根：<Root>\sa007）
.PARAMETER DataDir      数据目录；默认 %ProgramData%\super-agent\data（单根：<Root>\sa007-data）
.PARAMETER EnvFile      .env 路径；默认 %ProgramData%\super-agent\.env（单根：<Root>\super-agent.env）
.PARAMETER SnapshotPath 环境快照；默认 %ProgramData%\super-agent\env-snapshot.json（单根：<Root>\env-snapshot.json）
.PARAMETER ToolsDir     工具根目录；默认 C:\tools（单根：<Root>\tools）
.PARAMETER OllamaDir    Ollama 目录；默认 %LOCALAPPDATA%\Programs\Ollama（单根：<Root>\Ollama）
.PARAMETER OllamaModelsDir  模型目录；默认 %ProgramData%\super-agent\ollama-models（单根：<Root>\ollama-models）
.PARAMETER OllamaTaskName   Ollama 计划任务名，默认 sa007-ollama
.PARAMETER OllamaHost   Ollama 地址，默认 127.0.0.1:11434
.PARAMETER PlaywrightDir    Playwright 浏览器目录；默认 %LOCALAPPDATA%\ms-playwright（单根：<Root>\ms-playwright）
.PARAMETER WrapperDir   计划任务 wrapper 目录；默认 <InstallDir>\wrappers
.PARAMETER WorkDir      计划任务工作目录；默认 RepoDir
.PARAMETER TaskPrefix   计划任务前缀，默认 sa007
.PARAMETER ServiceName  服务名，默认 super-agent
.PARAMETER Listen       监听地址（默认取 .env 的 LISTEN_ADDR，再默认 127.0.0.1:6262）
.PARAMETER WaitSeconds  HTTP 就绪等待秒数，默认 30

.EXAMPLE
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\restore-session.ps1
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\restore-session.ps1 -Check
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\restore-session.ps1 -Root D:\sa007-root
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\restore-session.ps1 -Root D:\sa007-root -Check
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\restore-session.ps1 -InstallDir D:\sa007 -DataDir D:\sa007-data -ToolsDir D:\tools -EnvFile D:\cfg\super-agent.env
#>
[CmdletBinding()]
param(
  [string]$Root = '',
  [string]$RepoDir = '',
  [string]$InstallDir = '',
  [string]$DataDir = '',
  [string]$EnvFile = '',
  [string]$SnapshotPath = '',
  [string]$ToolsDir = '',
  [string]$OllamaDir = '',
  [string]$OllamaModelsDir = '',
  [string]$OllamaTaskName = 'sa007-ollama',
  [string]$OllamaHost = '127.0.0.1:11434',
  [string]$PlaywrightDir = '',
  [string]$WrapperDir = '',
  [string]$WorkDir = '',
  [string]$TaskPrefix = 'sa007',
  [string]$ServiceName = 'super-agent',
  [string]$Listen = '',
  [int]$WaitSeconds = 30,
  [switch]$NoService,
  [switch]$NoTasks,
  [switch]$Foreground,
  [switch]$Check
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Continue'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

# ---------- 路径推导（参数 > 单根布局 > 标准 C: 布局） ----------
$localBase = $env:LOCALAPPDATA
if (-not $localBase) { $localBase = Join-Path $env:USERPROFILE 'AppData\Local' }
if ($Root) {
  if (-not $RepoDir) { $RepoDir = Join-Path $Root 'win-007' }
  if (-not $InstallDir) { $InstallDir = Join-Path $Root 'sa007' }
  if (-not $DataDir) { $DataDir = Join-Path $Root 'sa007-data' }
  if (-not $EnvFile) { $EnvFile = Join-Path $Root 'super-agent.env' }
  if (-not $SnapshotPath) { $SnapshotPath = Join-Path $Root 'env-snapshot.json' }
  if (-not $ToolsDir) { $ToolsDir = Join-Path $Root 'tools' }
  if (-not $OllamaDir) { $OllamaDir = Join-Path $Root 'Ollama' }
  if (-not $OllamaModelsDir) { $OllamaModelsDir = Join-Path $Root 'ollama-models' }
  if (-not $PlaywrightDir) { $PlaywrightDir = Join-Path $Root 'ms-playwright' }
  $PipCacheDir = Join-Path $Root 'pip-cache'
  $NpmCacheDir = Join-Path $Root 'npm-cache'
} else {
  if (-not $RepoDir) { $RepoDir = Split-Path -Parent $PSScriptRoot }
  if (-not $InstallDir) { $InstallDir = 'C:\sa007' }
  if (-not $DataDir) { $DataDir = Join-Path $env:ProgramData 'super-agent\data' }
  if (-not $EnvFile) { $EnvFile = Join-Path $env:ProgramData 'super-agent\.env' }
  if (-not $SnapshotPath) { $SnapshotPath = Join-Path $env:ProgramData 'super-agent\env-snapshot.json' }
  if (-not $ToolsDir) { $ToolsDir = 'C:\tools' }
  if (-not $OllamaDir) { $OllamaDir = Join-Path $localBase 'Programs\Ollama' }
  if (-not $OllamaModelsDir) { $OllamaModelsDir = Join-Path $env:ProgramData 'super-agent\ollama-models' }
  if (-not $PlaywrightDir) { $PlaywrightDir = Join-Path $localBase 'ms-playwright' }
  $PipCacheDir = Join-Path $localBase 'pip\Cache'
  $NpmCacheDir = Join-Path $localBase 'npm-cache'
}
if (-not $WrapperDir) { $WrapperDir = Join-Path $InstallDir 'wrappers' }
if (-not $WorkDir) { $WorkDir = $RepoDir }
$ExePath = Join-Path $InstallDir 'bin\super-agent.exe'
$OllamaWrapper = Join-Path $OllamaDir 'ollama-serve.cmd'
$OllamaModels = $OllamaModelsDir
$TaskNames = @("$TaskPrefix-backup", "$TaskPrefix-refine", "$TaskPrefix-selfevolve", "$TaskPrefix-registry-sync", "$TaskPrefix-heartbeat", "$TaskPrefix-watchdog")

$script:Failures = New-Object System.Collections.ArrayList
$script:CheckMissing = New-Object System.Collections.ArrayList

function Write-Info([string]$m) { Write-Host ("[restore] " + $m) }
function Write-Ok([string]$m) { Write-Host ("[restore OK] " + $m) }
function Write-Warn2([string]$m) { Write-Host ("[restore WARN] " + $m) }
function Add-Failure([string]$m) { [void]$script:Failures.Add($m); Write-Host ("[restore FAIL] " + $m) }
function Add-Missing([string]$m) { [void]$script:CheckMissing.Add($m); Write-Host ("[check MISSING] " + $m) }

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
$psExe = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
if (-not (Test-Path $psExe)) { $psExe = 'powershell.exe' }

# ---------- 小工具 ----------
function Test-TcpPort([string]$TargetHost, [int]$Port, [int]$TimeoutMs = 500) {
  $client = New-Object System.Net.Sockets.TcpClient
  try {
    $iar = $client.BeginConnect($TargetHost, $Port, $null, $null)
    if (-not $iar.AsyncWaitHandle.WaitOne($TimeoutMs, $false)) { return $false }
    $client.EndConnect($iar)
    return $true
  } catch {
    return $false
  } finally {
    try { $client.Close() } catch { }
  }
}

function Invoke-LocalHttp {
  param([string]$Url, [string]$Method = 'GET', [string]$Body = '', [int]$TimeoutMs = 2000)
  try {
    $req = [System.Net.HttpWebRequest]::Create($Url)
    $req.Method = $Method
    $req.Timeout = $TimeoutMs
    $req.ReadWriteTimeout = $TimeoutMs
    $req.Proxy = $null
    $req.KeepAlive = $false
    if ($Body) {
      $bytes = [System.Text.Encoding]::UTF8.GetBytes($Body)
      $req.ContentType = 'application/json'
      $req.ContentLength = $bytes.Length
      $s = $req.GetRequestStream(); $s.Write($bytes, 0, $bytes.Length); $s.Close()
    }
    $resp = $req.GetResponse()
    $sr = New-Object System.IO.StreamReader($resp.GetResponseStream(), [System.Text.Encoding]::UTF8)
    $txt = $sr.ReadToEnd(); $sr.Close()
    $code = [int]$resp.StatusCode; $resp.Close()
    return [pscustomobject]@{ Code = $code; Body = $txt; Error = '' }
  } catch [System.Net.WebException] {
    $code = 0
    if ($_.Exception.Response) {
      try { $code = [int]$_.Exception.Response.StatusCode } catch { }
    }
    return [pscustomobject]@{ Code = $code; Body = ''; Error = $_.Exception.Message }
  } catch {
    return [pscustomobject]@{ Code = 0; Body = ''; Error = $_.Exception.Message }
  }
}

function Get-DotEnvValue([string]$Path, [string]$Key) {
  if (-not (Test-Path $Path)) { return '' }
  $lines = @(Get-Content -Path $Path -Encoding UTF8 -ErrorAction SilentlyContinue)
  foreach ($ln in $lines) {
    if ($ln -match ('^\s*' + [regex]::Escape($Key) + '\s*=\s*(.*)$')) {
      $v = $Matches[1].Trim()
      return $v.Trim('"').Trim("'")
    }
  }
  return ''
}

function Invoke-ScQuery([string]$Name) {
  $out = (& sc.exe query $Name 2>&1 | Out-String)
  return [pscustomobject]@{ Code = $LASTEXITCODE; Out = $out }
}

function Get-ServiceState([string]$Name) {
  $r = Invoke-ScQuery $Name
  if ($r.Code -ne 0) { return '' }
  if ($r.Out -match 'STATE\s*:\s*\d+\s+(\w+)') { return $Matches[1].ToUpperInvariant() }
  return ''
}

function Test-TaskExists([string]$Name) {
  $null = & schtasks.exe /Query /TN $Name 2>&1 | Out-String
  return ($LASTEXITCODE -eq 0)
}

function Get-RedactedLogTail([string]$Path, [int]$Lines = 12) {
  if (-not (Test-Path $Path)) { return '' }
  $text = ''
  try {
    $fs = [System.IO.File]::Open($Path, [System.IO.FileMode]::Open, [System.IO.FileAccess]::Read, [System.IO.FileShare]::ReadWrite)
    $sr = New-Object System.IO.StreamReader($fs, [System.Text.Encoding]::UTF8)
    $text = $sr.ReadToEnd(); $sr.Close(); $fs.Close()
  } catch { return '' }
  $all = @($text -split "`r?`n" | Where-Object { $_ })
  $safe = @()
  foreach ($ln in @($all | Select-Object -Last $Lines)) {
    if ($ln -match '(?i)(sk-[A-Za-z0-9_-]{10,}|api[_-]?key\s*[:=]|token\s*[:=]\s*\S+|password\s*[:=])') { $safe += '<redacted line>' }
    else { $safe += $ln }
  }
  return ($safe -join "`n")
}

function Test-PathEntryMissing([string]$Scope, [string]$Dir) {
  $cur = [Environment]::GetEnvironmentVariable('Path', $Scope)
  if (-not $cur) { return $true }
  $want = $Dir.Trim().TrimEnd('\').ToLowerInvariant()
  foreach ($e in ($cur -split ';')) {
    if ($e.Trim().TrimEnd('\').ToLowerInvariant() -eq $want) { return $false }
  }
  return $true
}

function Add-PathEntries {
  param([string]$Scope, [string[]]$Entries, [switch]$Prepend)
  $wanted = @($Entries | Where-Object { $_ } | ForEach-Object { $_.Trim() } | Where-Object { $_ })
  if ($wanted.Count -eq 0) { return 0 }
  $cur = [Environment]::GetEnvironmentVariable('Path', $Scope)
  if (-not $cur) { $cur = '' }
  $list = @($cur -split ';' | Where-Object { $_ -and $_.Trim() } | ForEach-Object { $_.Trim() })
  $seen = @{}
  foreach ($e in $list) { $seen[$e.TrimEnd('\').ToLowerInvariant()] = $true }
  $missing = @()
  foreach ($w in $wanted) {
    $k = $w.TrimEnd('\').ToLowerInvariant()
    if (-not $seen.ContainsKey($k)) { $missing += $w; $seen[$k] = $true }
  }
  if ($missing.Count -eq 0) { return 0 }
  if ($Prepend) { $newList = @($missing) + @($list) } else { $newList = @($list) + @($missing) }
  [Environment]::SetEnvironmentVariable('Path', ($newList -join ';'), $Scope)
  return $missing.Count
}

function Set-ProcessEnv([string]$Name, [string]$Value) {
  [Environment]::SetEnvironmentVariable($Name, $Value, 'Process')
}

# 返回 $true 表示 Machine 值发生变化。
function Set-MachineEnv([string]$Name, [string]$Value) {
  $cur = [Environment]::GetEnvironmentVariable($Name, 'Machine')
  $changed = $false
  if ($cur -ne $Value) {
    [Environment]::SetEnvironmentVariable($Name, $Value, 'Machine')
    $changed = $true
  }
  [Environment]::SetEnvironmentVariable($Name, $Value, 'Process')
  return $changed
}

# ---------- 头 ----------
Write-Host '============================================================'
Write-Host (" 007 restore-session · Root={0} Check={1} NoService={2} NoTasks={3} Foreground={4}" -f $(if ($Root) { $Root } else { '(标准 C: 布局)' }), [bool]$Check, [bool]$NoService, [bool]$NoTasks, [bool]$Foreground)
Write-Host (" repo={0}" -f $RepoDir)
Write-Host (" install={0} data={1} env={2}" -f $InstallDir, $DataDir, $EnvFile)
Write-Host (" tools={0} snapshot={1}" -f $ToolsDir, $SnapshotPath)
Write-Host (" ollama={0} models={1} task={2} wrappers={3} workdir={4}" -f $OllamaDir, $OllamaModelsDir, $OllamaTaskName, $WrapperDir, $WorkDir)
Write-Host '============================================================'

if (-not $Check -and -not $isAdmin) {
  Write-Host '[restore RESULT] FAIL: 需要以管理员身份运行（只读检查请加 -Check）'
  exit 1
}

# ---------- 1. 环境快照 + 环境变量 / PATH ----------
$snap = $null
$snapFile = ''
if (Test-Path $SnapshotPath) { $snapFile = $SnapshotPath }
else {
  $altSnap = Join-Path $PSScriptRoot 'env-snapshot.json'
  if (Test-Path $altSnap) { $snapFile = $altSnap }
}
if ($snapFile) {
  try {
    $snap = ((Get-Content -Path $snapFile -Raw -Encoding UTF8) | ConvertFrom-Json)
  } catch {
    Write-Warn2 ("环境快照解析失败，改用内置默认：{0}" -f $snapFile)
    $snap = $null
  }
}
if (-not $snapFile) {
  Write-Warn2 ("未找到环境快照 {0}，使用内置默认常量" -f $SnapshotPath)
}

$snapRoot = ''
if ($snap -and $snap.PSObject.Properties['root']) { $snapRoot = [string]$snap.root }
# 快照 root 与本次布局根一致才用（都给空 = 标准 C: 布局；都给同一个根 = 单根持久层）。
$useSnap = ($null -ne $snap) -and ($snapRoot.TrimEnd('\') -ieq $Root.TrimEnd('\'))
if ($snap -and -not $useSnap) {
  Write-Warn2 ("快照 root={0} 与本次布局根={1} 不一致，改用内置默认" -f $(if ($snapRoot) { $snapRoot } else { '(标准 C: 布局)' }), $(if ($Root) { $Root } else { '(标准 C: 布局)' }))
}

# 版本化安装目录（jdk25\*、ghidra\*）取实际子目录，避免把版本号写死。
function Get-FirstSubDir([string]$Parent) {
  if (-not (Test-Path $Parent)) { return '' }
  $d = Get-ChildItem -Path $Parent -Directory -ErrorAction SilentlyContinue | Sort-Object Name -Descending | Select-Object -First 1
  if ($d) { return $d.FullName }
  return ''
}
$javaHome = Join-Path $ToolsDir 'jdk25'
$jdkSub = Get-FirstSubDir $javaHome
if ($jdkSub) { $javaHome = $jdkSub }
$ghidraHome = Join-Path $ToolsDir 'ghidra'
$ghSub = Get-FirstSubDir $ghidraHome
if ($ghSub) { $ghidraHome = $ghSub }

# 内置默认（快照缺失/不匹配时使用；路径全部来自参数推导，默认 = C: 标准布局）。
$defaultMachineEnv = [ordered]@{
  'SUPER_AGENT_ENV'          = $EnvFile
  'PYTHONUTF8'               = '1'
  'PLAYWRIGHT_BROWSERS_PATH' = $PlaywrightDir
  'UV_TOOL_DIR'              = (Join-Path $ToolsDir 'uv-tools')
  'UV_TOOL_BIN_DIR'          = (Join-Path $ToolsDir 'bin')
  'UV_CACHE_DIR'             = (Join-Path $ToolsDir 'uv-cache')
  'PIP_CACHE_DIR'            = $PipCacheDir
  'npm_config_prefix'        = (Join-Path $ToolsDir 'node')
  'npm_config_cache'         = $NpmCacheDir
  'OLLAMA_MODELS'            = $OllamaModels
  'OLLAMA_HOST'              = $OllamaHost
  'JAVA_HOME'                = $javaHome
  'GHIDRA_INSTALL_DIR'       = $ghidraHome
  'CHROME_PATH'              = (Join-Path $InstallDir 'bin\chrome-nosandbox.cmd')
}
$defaultMachinePath = @(
  (Join-Path $ToolsDir 'uv'),
  (Join-Path $javaHome 'bin'),
  (Join-Path $ToolsDir 'Tesseract-OCR'),
  (Join-Path $ghidraHome 'support'),
  (Join-Path $ToolsDir 'node'),
  (Join-Path $InstallDir 'bin'),
  (Join-Path $ToolsDir 'bin'),
  (Join-Path $ToolsDir 'PortableGit\cmd'),
  (Join-Path $ToolsDir 'python311'),
  (Join-Path $ToolsDir 'python311\Scripts'),
  (Join-Path $ToolsDir 'gh\bin'),
  (Join-Path $ToolsDir 'ast-grep'),
  (Join-Path $ToolsDir 'trivy'),
  (Join-Path $ToolsDir 'gitleaks'),
  (Join-Path $ToolsDir 'magick'),
  (Join-Path $ToolsDir 'mpv'),
  $OllamaDir,
  (Join-Path $ToolsDir 'go\bin')
)

$machineEnv = [ordered]@{}
foreach ($k in $defaultMachineEnv.Keys) { $machineEnv[$k] = $defaultMachineEnv[$k] }
if ($useSnap -and $snap.PSObject.Properties['machine_env'] -and $snap.machine_env) {
  foreach ($p in $snap.machine_env.PSObject.Properties) {
    if ($p.Name -match '(?i)(key|token|password|passwd|secret|credential)') { continue }
    $machineEnv[$p.Name] = [string]$p.Value
  }
}
$machineEnv['SUPER_AGENT_ENV'] = $EnvFile
$machineEnv['PYTHONUTF8'] = '1'
$machineEnv['OLLAMA_MODELS'] = $OllamaModels
$machineEnv['OLLAMA_HOST'] = $OllamaHost

$snapMachinePath = $null
$snapUserPath = $null
if ($useSnap) {
  # schema 2 的键是 machine_path/user_path；schema 1（旧快照）是 machine_path_x/user_path_x。
  if ($snap.PSObject.Properties['machine_path'] -and $snap.machine_path) { $snapMachinePath = @($snap.machine_path) }
  elseif ($snap.PSObject.Properties['machine_path_x'] -and $snap.machine_path_x) { $snapMachinePath = @($snap.machine_path_x) }
  if ($snap.PSObject.Properties['user_path'] -and $snap.user_path) { $snapUserPath = @($snap.user_path) }
  elseif ($snap.PSObject.Properties['user_path_x'] -and $snap.user_path_x) { $snapUserPath = @($snap.user_path_x) }
}

$machinePathX = @()
if ($snapMachinePath) { foreach ($p in $snapMachinePath) { if ($p) { $machinePathX += [string]$p } } }
if ($machinePathX.Count -eq 0) { $machinePathX = @($defaultMachinePath | Where-Object { Test-Path $_ }) }
foreach ($must in @((Join-Path $ToolsDir 'go\bin'), $OllamaDir, (Join-Path $InstallDir 'bin'))) {
  if (-not ($machinePathX -contains $must)) { $machinePathX += $must }
}

$userPathX = @()
if ($snapUserPath) { foreach ($p in $snapUserPath) { if ($p) { $userPathX += [string]$p } } }
if ($userPathX.Count -eq 0) { $userPathX = @($OllamaDir) }

# Go 变量：Machine + 当前进程（新开终端也能直接用 go；无盘机 C: 还原后由本脚本重建）。
$goVars = [ordered]@{
  'GOPATH'     = (Join-Path $ToolsDir 'gopath')
  'GOMODCACHE' = (Join-Path $ToolsDir 'gopath\pkg\mod')
  'GOCACHE'    = (Join-Path $ToolsDir 'gocache')
  'GOPROXY'    = 'https://goproxy.cn,direct'
  'GOFLAGS'    = '-mod=readonly'
}

if ($Check) {
  Write-Info '模式：-Check（只读检查，不修改任何配置/服务/任务）'
  foreach ($k in $machineEnv.Keys) {
    $cur = [Environment]::GetEnvironmentVariable($k, 'Machine')
    if ($cur -ne $machineEnv[$k]) { Add-Missing ("Machine 环境变量 {0}（当前={1}）" -f $k, $(if ($null -eq $cur) { '<unset>' } else { '<diff>' })) }
  }
  foreach ($p in $machinePathX) {
    if (Test-PathEntryMissing -Scope 'Machine' -Dir $p) { Add-Missing ("Machine PATH 缺 {0}" -f $p) }
  }
  foreach ($k in $goVars.Keys) {
    $cur = [Environment]::GetEnvironmentVariable($k, 'Machine')
    if ($cur -ne $goVars[$k]) { Add-Missing ("Machine Go 变量 {0}" -f $k) }
  }
  if ($script:CheckMissing.Count -eq 0) {
    Write-Ok ("环境变量/PATH 快照一致（{0} 项 env，{1} 项 PATH，快照={2}）" -f $machineEnv.Count, $machinePathX.Count, $(if ($snapFile) { $snapFile } else { '内置默认' }))
  }
} else {
  $changedEnv = @()
  foreach ($k in $machineEnv.Keys) {
    if (Set-MachineEnv -Name $k -Value $machineEnv[$k]) { $changedEnv += $k }
  }
  $changedGo = @()
  foreach ($k in $goVars.Keys) {
    if (Set-MachineEnv -Name $k -Value $goVars[$k]) { $changedGo += $k }
  }
  $addMachine = Add-PathEntries -Scope 'Machine' -Entries $machinePathX
  $addProcess = Add-PathEntries -Scope 'Process' -Entries $machinePathX -Prepend
  $addUser = Add-PathEntries -Scope 'User' -Entries $userPathX
  Write-Ok ("Machine env 已恢复（变更 {0} 项；Go 变量变更 {1} 项）" -f $changedEnv.Count, $changedGo.Count)
  Write-Ok ("PATH 已恢复：Machine +{0} 项，当前进程 +{1} 项，User +{2} 项" -f $addMachine, $addProcess, $addUser)
  Write-Info ("快照：{0}" -f $(if ($snapFile) { $snapFile } else { '内置默认常量' }))
}

# 代理：只有 10808 在监听才给当前进程设置 HTTP(S)_PROXY（本机 127.0.0.1 走 NO_PROXY）。
$proxyPort = 10808
$proxyUp = Test-TcpPort -TargetHost '127.0.0.1' -Port $proxyPort
if ($proxyUp) {
  if (-not $Check) {
    Set-ProcessEnv 'HTTP_PROXY' 'http://127.0.0.1:10808'
    Set-ProcessEnv 'HTTPS_PROXY' 'http://127.0.0.1:10808'
    Set-ProcessEnv 'NO_PROXY' '127.0.0.1,localhost,::1'
    Write-Ok '检测到 127.0.0.1:10808 监听 → 当前进程 HTTP_PROXY/HTTPS_PROXY 已设（NO_PROXY=127.0.0.1,localhost,::1）'
  } else {
    Write-Info '127.0.0.1:10808 在监听（-Check 不修改进程代理）'
  }
} else {
  Write-Warn2 '127.0.0.1:10808 未监听 → 跳过 HTTP(S)_PROXY（需要外网下载时先启动 V2Ray）'
}

# 监听地址：参数 > .env 的 LISTEN_ADDR > 127.0.0.1:6262。
# 只有显式传了 -Listen 才写进服务 binPath（默认由 .env 的 LISTEN_ADDR 决定，保持 binPath 干净）。
$listenExplicit = $PSBoundParameters.ContainsKey('Listen') -and $Listen
if (-not $Listen) {
  $Listen = Get-DotEnvValue -Path $EnvFile -Key 'LISTEN_ADDR'
  if (-not $Listen) { $Listen = '127.0.0.1:6262' }
}
if ($Listen -match '^:') { $Listen = '127.0.0.1' + $Listen }
$probeListen = $Listen -replace '^0\.0\.0\.0', '127.0.0.1' -replace '^\[::\]', '127.0.0.1'
$baseUrl = 'http://' + $probeListen

# ---------- 2. Ollama ----------
Write-Host '--- Ollama ---'
$ollamaOk = $false
$ollamaBase = 'http://' + ($OllamaHost -replace '^https?://', '')
$ollamaResp = Invoke-LocalHttp -Url ($ollamaBase + '/api/tags') -TimeoutMs 1500
if ($ollamaResp.Code -ne 200) {
  if ($Check) {
    Add-Missing ("Ollama {0}/api/tags 未就绪（code={1}）" -f $ollamaBase, $ollamaResp.Code)
  } else {
    Write-Info ("Ollama {0} 未就绪 → 确保 {1} 任务并启动" -f $OllamaHost, $OllamaTaskName)
    if (-not (Test-Path $OllamaWrapper)) {
      Add-Failure ("缺 Ollama wrapper：{0}" -f $OllamaWrapper)
    } else {
      if (-not (Test-TaskExists -Name $OllamaTaskName)) {
        $o = (& schtasks.exe /Create /TN $OllamaTaskName /TR $OllamaWrapper /SC ONSTART /RU 'SYSTEM' /RL HIGHEST /F 2>&1 | Out-String)
        if ($LASTEXITCODE -eq 0) { Write-Ok ("已创建计划任务 {0}（ONSTART / SYSTEM / HIGHEST）：{1}" -f $OllamaTaskName, $OllamaWrapper) }
        else { Write-Warn2 ("创建 " + $OllamaTaskName + " 失败：" + $o.Trim()) }
      }
      if (Test-TaskExists -Name $OllamaTaskName) {
        $null = & schtasks.exe /Run /TN $OllamaTaskName 2>&1 | Out-String
        Write-Info ("已触发 schtasks /Run /TN {0}，等待 /api/tags 200（≤30s）" -f $OllamaTaskName)
      }
      $deadline = (Get-Date).AddSeconds(30)
      while ((Get-Date) -lt $deadline) {
        $ollamaResp = Invoke-LocalHttp -Url ($ollamaBase + '/api/tags') -TimeoutMs 1500
        if ($ollamaResp.Code -eq 200) { break }
        Start-Sleep -Milliseconds 500
      }
      if ($ollamaResp.Code -ne 200) {
        # 兜底：直接起 wrapper（不阻塞当前脚本）
        Write-Warn2 '计划任务启动后仍不可达 → 直接启动 ollama-serve.cmd'
        Start-Process -FilePath $OllamaWrapper -WorkingDirectory $OllamaDir -WindowStyle Hidden
        $deadline2 = (Get-Date).AddSeconds(15)
        while ((Get-Date) -lt $deadline2) {
          $ollamaResp = Invoke-LocalHttp -Url ($ollamaBase + '/api/tags') -TimeoutMs 1500
          if ($ollamaResp.Code -eq 200) { break }
          Start-Sleep -Milliseconds 500
        }
      }
    }
  }
}
$ollamaModelsFound = @()
if ($ollamaResp.Code -eq 200) {
  $ollamaOk = $true
  try {
    $tags = ($ollamaResp.Body | ConvertFrom-Json)
    if ($tags.PSObject.Properties['models'] -and $tags.models) {
      $ollamaModelsFound = @($tags.models | ForEach-Object { [string]$_.name })
    }
  } catch { }
  $embedMatches = @($ollamaModelsFound | Where-Object { $_ -like 'qwen3-embedding*' })
  if ($embedMatches.Count -gt 0) { Write-Ok ("Ollama /api/tags 200，模型：" + ($ollamaModelsFound -join ', ')) }
  else { Write-Warn2 ("Ollama /api/tags 200，但未见 qwen3-embedding 模型（当前：" + ($ollamaModelsFound -join ', ') + "）") }
} elseif (-not $Check) {
  Add-Failure ("Ollama {0}/api/tags 未就绪（code={1}）" -f $ollamaBase, $ollamaResp.Code)
}

# ---------- 3. 计划任务（6 个） ----------
Write-Host '--- 计划任务 ---'
if (-not $NoTasks -and -not $Check) {
  $tasksScript = Join-Path $RepoDir 'install\install-tasks.ps1'
  if (-not (Test-Path $tasksScript)) {
    Add-Failure ("缺 install-tasks.ps1：{0}" -f $tasksScript)
  } else {
    $wrapperDir = $WrapperDir
    $targs = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $tasksScript,
      '-TaskPrefix', $TaskPrefix, '-InstallDir', $InstallDir, '-DataDir', $DataDir,
      '-EnvFile', $EnvFile, '-WrapperDir', $wrapperDir, '-WorkDir', $WorkDir)
    $tout = (& $psExe @targs 2>&1 | Out-String)
    $tcode = $LASTEXITCODE
    foreach ($ln in ($tout -split "`r?`n")) {
      if ($ln -match '^\[tasks (OK|WARN|RESULT)\]') { Write-Host $ln }
    }
    if ($tcode -ne 0 -or $tout -notmatch '\[tasks RESULT\] OK') {
      Add-Failure ("install-tasks.ps1 exit={0}" -f $tcode)
    } else {
      Write-Ok ("6 个计划任务已安装（wrapper={0}，WorkDir={1}，SUPER_AGENT_EXTERNAL_SCHEDULER=1）" -f $wrapperDir, $WorkDir)
    }
  }
}
$taskStatus = @()
foreach ($tn in $TaskNames) {
  $exists = Test-TaskExists -Name $tn
  $taskStatus += [pscustomobject]@{ Name = $tn; Exists = $exists }
  if (-not $exists) {
    if ($Check) { Add-Missing ("计划任务 {0}" -f $tn) }
    elseif (-not $NoTasks) { Add-Failure ("计划任务 {0} 未安装" -f $tn) }
    else { Write-Warn2 ("计划任务 {0} 未安装（-NoTasks）" -f $tn) }
  }
}
$ollamaTaskExists = Test-TaskExists -Name $OllamaTaskName
if (-not $ollamaTaskExists) {
  if ($Check) { Add-Missing ("计划任务 {0}" -f $OllamaTaskName) } else { Write-Warn2 ("计划任务 {0} 不存在" -f $OllamaTaskName) }
} else {
  Write-Ok ("计划任务 {0} 存在" -f $OllamaTaskName)
}
Write-Info ("6 任务状态：" + (@($taskStatus | ForEach-Object { if ($_.Exists) { $_.Name + '=OK' } else { $_.Name + '=MISSING' } }) -join ' '))

# ---------- 4. super-agent 服务 / exe ----------
Write-Host '--- super-agent ---'
$serviceState = ''
$manualPid = 0

if ($Foreground) {
  if (-not (Test-Path $ExePath)) {
    Add-Failure ("exe 不存在：{0}" -f $ExePath)
  } else {
    Write-Host ("[restore] Foreground 模式：{0} --data-dir {1}" -f $ExePath, $DataDir)
    Write-Host ("[restore] WebUI: {0}  （Ctrl+C 结束；本模式不注册服务）" -f $baseUrl)
    $fargs = @('--data-dir', $DataDir)
    if ($listenExplicit) { $fargs += @('--listen', $Listen) }
    & $ExePath @fargs
    exit $LASTEXITCODE
  }
} elseif ($Check) {
  $serviceState = Get-ServiceState -Name $ServiceName
  if (-not $serviceState) { Add-Missing ("服务 {0} 未注册" -f $ServiceName) }
  elseif ($serviceState -ne 'RUNNING') { Add-Missing ("服务 {0} 状态 {1}" -f $ServiceName, $serviceState) }
  else { Write-Ok ("服务 {0} RUNNING" -f $ServiceName) }
} elseif ($NoService) {
  $probe = Invoke-LocalHttp -Url $baseUrl -TimeoutMs 1500
  if ($probe.Code -eq 200) {
    Write-Info ("{0} 已返回 200（已有实例在跑），不重复启动 exe" -f $baseUrl)
  } elseif (-not (Test-Path $ExePath)) {
    Add-Failure ("exe 不存在：{0}" -f $ExePath)
  } else {
    $margs = @('--data-dir', $DataDir)
    if ($listenExplicit) { $margs += @('--listen', $Listen) }
    $p = Start-Process -FilePath $ExePath -ArgumentList $margs -WorkingDirectory $RepoDir -WindowStyle Hidden -PassThru
    $manualPid = $p.Id
    Write-Ok ("-NoService：已后台启动 super-agent.exe pid={0}" -f $manualPid)
  }
} else {
  $svcExists = ((Invoke-ScQuery -Name $ServiceName).Code -eq 0)
  if (-not $svcExists) {
    $svcScript = Join-Path $RepoDir 'install\install-service.ps1'
    if (-not (Test-Path $svcScript)) {
      Add-Failure ("缺 install-service.ps1：{0}" -f $svcScript)
    } elseif (-not (Test-Path $ExePath)) {
      Add-Failure ("exe 不存在：{0}" -f $ExePath)
    } else {
      $svcArgs = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $svcScript,
        '-ServiceName', $ServiceName, '-InstallDir', $InstallDir, '-DataDir', $DataDir, '-EnvFile', $EnvFile, '-ToolsDir', $ToolsDir)
      if ($listenExplicit) { $svcArgs += @('-Listen', $Listen) }
      $sout = (& $psExe @svcArgs 2>&1 | Out-String)
      $scode = $LASTEXITCODE
      foreach ($ln in ($sout -split "`r?`n")) {
        if ($ln -match '^\[service (OK|WARN|RESULT)\]') { Write-Host $ln }
      }
      if ($scode -ne 0 -or $sout -notmatch '\[service RESULT\] OK') {
        $res = (@($sout -split "`r?`n") | Where-Object { $_ -match '\[service RESULT\]' } | Select-Object -First 1) -join ' '
        Add-Failure ("install-service.ps1 失败 exit={0} {1}" -f $scode, $res)
      } else {
        Write-Ok ("服务 {0} 已注册并启动（delayed-auto / LocalSystem / 崩溃重启）" -f $ServiceName)
      }
    }
  } else {
    $serviceState = Get-ServiceState -Name $ServiceName
    if ($serviceState -ne 'RUNNING') {
      Write-Info ("服务 {0} 当前 {1} → 启动" -f $ServiceName, $serviceState)
      $null = & sc.exe start $ServiceName 2>&1 | Out-String
      $deadline = (Get-Date).AddSeconds(30)
      while ((Get-Date) -lt $deadline) {
        $serviceState = Get-ServiceState -Name $ServiceName
        if ($serviceState -eq 'RUNNING') { break }
        Start-Sleep -Milliseconds 400
      }
      if ($serviceState -eq 'RUNNING') { Write-Ok ("服务 {0} 已启动" -f $ServiceName) }
      else { Add-Failure ("服务 {0} 启动失败（state={1}）" -f $ServiceName, $serviceState) }
    } else {
      Write-Ok ("服务 {0} 已在运行（不重建）" -f $ServiceName)
    }
  }
}

# ---------- 5. 等待 HTTP 就绪 ----------
$rootCode = 0
$sessionsCode = 0
if (-not $Foreground) {
  $deadline = (Get-Date).AddSeconds($WaitSeconds)
  $ready = $false
  while ((Get-Date) -lt $deadline) {
    $r1 = Invoke-LocalHttp -Url ($baseUrl + '/') -TimeoutMs 1500
    $rootCode = $r1.Code
    if ($rootCode -eq 200) {
      $r2 = Invoke-LocalHttp -Url ($baseUrl + '/sessions') -TimeoutMs 1500
      $sessionsCode = $r2.Code
      if ($sessionsCode -eq 200) { $ready = $true; break }
    }
    Start-Sleep -Milliseconds 500
  }
  if ($ready) {
    Write-Ok ("WebUI 就绪：GET / 200，GET /sessions 200（{0}）" -f $baseUrl)
  } else {
    if ($Check) {
      Add-Missing ("HTTP {0} 未就绪（/ code={1}, /sessions code={2}）" -f $baseUrl, $rootCode, $sessionsCode)
    } else {
      Add-Failure ("HTTP {0} 未在 {1}s 内就绪（/ code={2}, /sessions code={3}）" -f $baseUrl, $WaitSeconds, $rootCode, $sessionsCode)
      $tail = Get-RedactedLogTail -Path (Join-Path $DataDir 'logs\super-agent.log') -Lines 12
      if ($tail) { Write-Host '--- super-agent.log (tail) ---'; Write-Host $tail }
    }
  }
} else {
  $rootCode = 200
  $sessionsCode = 200
}

# ---------- 6. 摘要 ----------
$finalSvcState = Get-ServiceState -Name $ServiceName
if (-not $finalSvcState) { $finalSvcState = 'not-installed' }
$taskSummaryParts = @()
foreach ($ts in $taskStatus) {
  if ($ts.Exists) { $taskSummaryParts += ($ts.Name + '=OK') } else { $taskSummaryParts += ($ts.Name + '=MISSING') }
}
$taskSummary = $taskSummaryParts -join ' '
$ollamaModelText = '-'
if ($ollamaModelsFound.Count -gt 0) { $ollamaModelText = $ollamaModelsFound -join ', ' }
$ollamaStateText = 'DOWN'
if ($ollamaOk) { $ollamaStateText = 'OK' }
Write-Host '============================================================'
Write-Host ' restore-session 摘要'
Write-Host '============================================================'
Write-Host (" WebUI        : {0}  (GET / {1}, GET /sessions {2})" -f $baseUrl, $rootCode, $sessionsCode)
if ($Foreground) { Write-Host ' super-agent  : Foreground 模式（前台进程）' }
elseif ($NoService) { Write-Host (" super-agent  : manual（-NoService{0}）" -f $(if ($manualPid -gt 0) { "，pid=$manualPid" } else { '' })) }
else { Write-Host (" super-agent  : service={0} state={1}" -f $ServiceName, $finalSvcState) }
Write-Host (" Ollama       : {0}  (models: {1})" -f $ollamaStateText, $ollamaModelText)
Write-Host (" Tasks        : {0}" -f $taskSummary)
Write-Host (" {0} : {1}" -f $OllamaTaskName, $(if ($ollamaTaskExists) { 'OK' } else { 'MISSING' }))
Write-Host (" Proxy 10808  : {0}" -f $(if ($proxyUp) { 'listening' } else { 'down' }))
if ($Check) {
  if ($script:CheckMissing.Count -eq 0 -and $script:Failures.Count -eq 0) {
    Write-Host '[restore RESULT] CHECK_OK'
    exit 0
  }
  Write-Host ("[restore RESULT] CHECK_FAIL（缺失 {0} 项）" -f ($script:CheckMissing.Count + $script:Failures.Count))
  exit 1
}
if ($script:Failures.Count -eq 0) {
  Write-Host '[restore RESULT] OK'
  exit 0
}
Write-Host ("[restore RESULT] FAIL（{0} 项：{1}）" -f $script:Failures.Count, ($script:Failures -join '; '))
exit 1
