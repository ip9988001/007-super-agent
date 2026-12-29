#requires -Version 5.1
<#
.SYNOPSIS
  install/install-ollama.ps1 —— Ollama for Windows + qwen3-embedding:0.6b 本地接入（L2）。

.DESCRIPTION
  internal/memory/semantic.go 固定走 http://127.0.0.1:11434 的 /api/embed，
  默认模型 qwen3-embedding:0.6b（1024 维）。本脚本：
    1. 检测 ollama 是否已安装（PATH / %LOCALAPPDATA%\Programs\Ollama / %ProgramFiles%\Ollama）；
    2. 未安装时安装：winget Ollama.Ollama 优先；无 winget 时官方直链
       https://ollama.com/download/OllamaSetup.exe 静默安装（/VERYSILENT）；
    3. 若 127.0.0.1:11434 没在监听，后台启动 `ollama serve`；
    4. `ollama pull qwen3-embedding:0.6b`；
    5. 开机自启（无登录也要可用）：管理员下建计划任务 sa007-ollama
       （ONSTART，SYSTEM 运行 ollama serve）；非管理员降级为当前用户登录自启
       （Ollama 安装器默认行为）并提示；
    6. 验证：POST /api/embed，检查返回 embeddings[0] 非空并打印维度。

  注意：安装包约 1GB（OllamaSetup.exe），本机未实装时 -DryRun 只验脚本路径；
  L3 服务化会把这个计划任务并入统一服务管理。

.PARAMETER Model
  嵌入模型，默认 qwen3-embedding:0.6b。

.PARAMETER OllamaUrl
  Ollama 地址，默认 http://127.0.0.1:11434。

.PARAMETER DryRun
  只检测与打印计划，不下载、不安装、不改计划任务。

.PARAMETER SkipAutostart
  不创建开机计划任务/自启配置。

.PARAMETER InstallDir
  组件安装目录（用于寻找已有工具/写辅助文件），默认 C:\sa007。

.PARAMETER OllamaDir
  Ollama 安装目录（优先在此找 ollama.exe）。默认 %LOCALAPPDATA%\Programs\Ollama。

.PARAMETER OllamaModelsDir
  共享模型目录（写入 OLLAMA_MODELS，并烘进 ollama-serve.cmd）。
  默认 %ProgramData%\super-agent\ollama-models。

.PARAMETER TaskName
  开机自启计划任务名，默认 sa007-ollama。

.PARAMETER WrapperDir
  ollama-serve.cmd 所在目录，默认与 -OllamaDir 相同。
#>
[CmdletBinding()]
param(
  [string]$Model = 'qwen3-embedding:0.6b',
  [string]$OllamaUrl = 'http://127.0.0.1:11434',
  [switch]$DryRun,
  [switch]$SkipAutostart,
  [string]$InstallDir = 'C:\sa007',
  [string]$OllamaDir = '',
  [string]$OllamaModelsDir = '',
  [string]$TaskName = 'sa007-ollama',
  [string]$WrapperDir = ''
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

$OllamaUrl = $OllamaUrl.TrimEnd('/')
# 默认值 = Windows 标准 C: 位置；全部可由参数覆盖。
$localBase = $env:LOCALAPPDATA
if (-not $localBase) { $localBase = Join-Path $env:USERPROFILE 'AppData\Local' }
if (-not $OllamaDir) { $OllamaDir = Join-Path $localBase 'Programs\Ollama' }
if (-not $OllamaModelsDir) { $OllamaModelsDir = Join-Path $env:ProgramData 'super-agent\ollama-models' }
if (-not $WrapperDir) { $WrapperDir = $OllamaDir }
$script:IsAdmin = $false
try { $script:IsAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator) } catch { }

function Write-Info2([string]$m) { Write-Host "[ollama] $m" }
function Write-Ok2([string]$m) { Write-Host "[ollama OK] $m" }
function Write-Warn3([string]$m) { Write-Host "[ollama WARN] $m" }

function Invoke-Proc2 {
  param([string]$FilePath, [string[]]$Arguments = @(), [int]$TimeoutSec = 600)
  $isBatch = $FilePath -match '\.(cmd|bat)$'
  $exe = $FilePath; $argLine = ''
  $q = { param($a) if ($a -match '[\s"]') { return '"' + ($a -replace '"', '\"') + '"' } return $a }
  if ($isBatch) {
    $inner = '"' + $FilePath + '"'
    foreach ($a in $Arguments) { $inner += ' ' + (& $q $a) }
    $exe = $env:ComSpec; $argLine = '/d /s /c "' + $inner + '"'
  } else {
    $parts = @(); foreach ($a in $Arguments) { $parts += (& $q $a) }; $argLine = ($parts -join ' ')
  }
  $psi = New-Object System.Diagnostics.ProcessStartInfo
  $psi.FileName = $exe; $psi.Arguments = $argLine; $psi.UseShellExecute = $false; $psi.CreateNoWindow = $true
  $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true
  try { $p = [System.Diagnostics.Process]::Start($psi) } catch { return [pscustomobject]@{ ExitCode = -1; Out = ''; Err = $_.Exception.Message } }
  $errTask = $p.StandardError.ReadToEndAsync()
  $out = $p.StandardOutput.ReadToEnd()
  if (-not $p.WaitForExit($TimeoutSec * 1000)) { try { $p.Kill() } catch { } }
  $err = ''; try { $err = $errTask.Result } catch { }
  $code = -1; try { $code = $p.ExitCode } catch { }
  return [pscustomobject]@{ ExitCode = $code; Out = $out; Err = $err }
}

function Get-OllamaExe {
  # 先看 -OllamaDir（默认 %LOCALAPPDATA%\Programs\Ollama）里是否已有 ollama.exe。
  $explicit = Join-Path $OllamaDir 'ollama.exe'
  if (Test-Path $explicit) { return $explicit }
  $c = Get-Command 'ollama' -All -ErrorAction SilentlyContinue | Where-Object { $_.Source -and ($_.Source -notmatch '\\WindowsApps\\') } | Select-Object -First 1
  if ($c) { return $c.Source }
  $cands = @()
  if ($env:LOCALAPPDATA) { $cands += (Join-Path $env:LOCALAPPDATA 'Programs\Ollama\ollama.exe') }
  if ($env:ProgramFiles) { $cands += (Join-Path $env:ProgramFiles 'Ollama\ollama.exe') }
  foreach ($p in $cands) { if (Test-Path $p) { return $p } }
  return $null
}

function Test-OllamaUp {
  try {
    $r = Invoke-WebRequest -Uri ($OllamaUrl + '/api/tags') -UseBasicParsing -TimeoutSec 3
    return ($r.StatusCode -eq 200)
  } catch { return $false }
}

function Get-EmbedSmoke {
  param([string]$M)
  $body = @{ model = $M; input = @('007 windows embedding smoke') } | ConvertTo-Json -Depth 4
  $bytes = [System.Text.Encoding]::UTF8.GetBytes($body)
  $req = [System.Net.HttpWebRequest]::Create($OllamaUrl + '/api/embed')
  $req.Method = 'POST'; $req.ContentType = 'application/json'; $req.Timeout = 120000
  $req.ContentLength = $bytes.Length
  $s = $req.GetRequestStream(); $s.Write($bytes, 0, $bytes.Length); $s.Close()
  try {
    $resp = $req.GetResponse()
    $sr = New-Object System.IO.StreamReader($resp.GetResponseStream(), [System.Text.Encoding]::UTF8)
    $txt = $sr.ReadToEnd(); $sr.Close(); $resp.Close()
    return $txt
  } catch {
    return ''
  }
}

Write-Host '============================================================'
Write-Host (" Ollama 本地 embedding 接入 · model={0} url={1} DryRun={2}" -f $Model, $OllamaUrl, [bool]$DryRun)
Write-Host (" OllamaDir={0}  OllamaModelsDir={1}  Task={2}  WrapperDir={3}" -f $OllamaDir, $OllamaModelsDir, $TaskName, $WrapperDir)
Write-Host '============================================================'

$exe = Get-OllamaExe
$up = Test-OllamaUp
Write-Info2 ("当前状态：ollama.exe={0}  /api/tags 可达={1}" -f $(if ($exe) { $exe } else { '(未安装)' }), $up)

if ($DryRun) {
  if ($exe) { Write-Info2 "DryRun: 已安装 ollama（$exe），将执行 pull $Model 并验证 /api/embed" }
  else { Write-Info2 "DryRun: 将安装 Ollama（winget Ollama.Ollama 优先；否则下载 https://ollama.com/download/OllamaSetup.exe 静默安装 /VERYSILENT /SUPPRESSMSGBOXES /NORESTART）" }
  Write-Info2 ("DryRun: 若服务未监听，将启动 `ollama serve` 并等待 {0}/api/tags" -f $OllamaUrl)
  Write-Info2 ("DryRun: 将执行 ollama pull {0}" -f $Model)
  if (-not $SkipAutostart) {
    if ($script:IsAdmin) { Write-Info2 ("DryRun: 将创建计划任务 {0}（ONSTART / RU SYSTEM）运行 {1}\ollama-serve.cmd（OLLAMA_MODELS={2}）" -f $TaskName, $WrapperDir, $OllamaModelsDir) }
    else { Write-Info2 "DryRun: 非管理员，无法建 ONSTART SYSTEM 任务；将依赖 Ollama 的当前用户登录自启并提示" }
  }
  Write-Info2 ("DryRun: 将 POST {0}/api/embed 验证 embeddings[0] 非空并打印维度" -f $OllamaUrl)
  if ($script:IsAdmin) { Write-Info2 'DryRun: 将把 ollama.exe 所在目录幂等写入 Machine PATH（安装器只写 User PATH）' }
  Write-Host '[ollama RESULT] DRYRUN'
  exit 0
}

# 1. 安装 Ollama
if (-not $exe) {
  $winget = Get-Command 'winget' -ErrorAction SilentlyContinue
  $installed = $false
  if ($winget) {
    Write-Info2 '通过 winget 安装 Ollama.Ollama ...'
    $r = Invoke-Proc2 -FilePath $winget.Source -Arguments @('install', '--id', 'Ollama.Ollama', '-e', '--silent', '--accept-package-agreements', '--accept-source-agreements') -TimeoutSec 1800
    if ($r.ExitCode -eq 0) { $installed = $true } else { Write-Warn3 "winget 安装失败 exit=$($r.ExitCode)：$($r.Err.Trim())" }
  }
  if (-not $installed) {
    $dl = Join-Path $env:TEMP 'sa007-dl\OllamaSetup.exe'
    $dir = Split-Path -Parent $dl
    if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
    $url = 'https://ollama.com/download/OllamaSetup.exe'
    Write-Info2 "下载官方安装器 $url ..."
    $dlOk = $false
    # 统一用 .NET/IWR 下载（部分机器上 curl -o 写盘报 exit 23）。
    try {
      [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
      Invoke-WebRequest -Uri $url -OutFile $dl -UseBasicParsing -TimeoutSec 3000
      if ((Test-Path $dl) -and ((Get-Item $dl).Length -gt 0)) { $dlOk = $true }
    } catch { Write-Warn3 "下载失败：$($_.Exception.Message)" }
    if ($dlOk) {
      Write-Info2 '静默安装 OllamaSetup.exe ...'
      $r = Invoke-Proc2 -FilePath $dl -Arguments @('/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART', '/SP-') -TimeoutSec 1800
      if ($r.ExitCode -eq 0) { $installed = $true } else { Write-Warn3 "安装器 exit=$($r.ExitCode)：$($r.Err.Trim())" }
      Remove-Item -Force $dl -ErrorAction SilentlyContinue
    }
  }
  $exe = Get-OllamaExe
  if (-not $exe) {
    Write-Host '[ollama RESULT] FAIL：未安装成功（无 winget 且官方安装器下载/安装失败）。可手动安装后重跑本脚本。'
    exit 1
  }
  Write-Ok2 "Ollama 已安装：$exe"
}

# 1.5 PATH：Ollama 安装器只写当前用户的 User PATH；这里幂等补进 Machine PATH，
# 让 SYSTEM 计划任务之外的其它账户/新进程也能直接解析 `ollama`。
if ($script:IsAdmin -and $exe) {
  $ollamaDir = Split-Path -Parent $exe
  try {
    $oldPath = [Environment]::GetEnvironmentVariable('Path', 'Machine')
    if ($null -eq $oldPath) { $oldPath = '' }
    $has = $false
    foreach ($p in ($oldPath -split ';')) {
      if ($p.Trim().TrimEnd('\').ToLowerInvariant() -eq $ollamaDir.TrimEnd('\').ToLowerInvariant()) { $has = $true }
    }
    if (-not $has) {
      [Environment]::SetEnvironmentVariable('Path', (($ollamaDir + ';' + $oldPath).TrimEnd(';')), 'Machine')
      Write-Ok2 "已把 Ollama 目录写入 Machine PATH：$ollamaDir"
    } else {
      Write-Info2 "Machine PATH 已含 Ollama 目录：$ollamaDir"
    }
    if ($env:Path -notlike "*$ollamaDir*") { $env:Path = $ollamaDir + ';' + $env:Path }
  } catch { Write-Warn3 "写 Machine PATH 失败：$($_.Exception.Message)" }
}

# 2. 共享模型目录（计划任务以 SYSTEM 跑时也能用到同一份模型）
$modelsDir = $OllamaModelsDir
if ($script:IsAdmin) {
  try {
    if (-not (Test-Path $modelsDir)) { New-Item -ItemType Directory -Path $modelsDir -Force | Out-Null }
    [Environment]::SetEnvironmentVariable('OLLAMA_MODELS', $modelsDir, 'Machine')
    $env:OLLAMA_MODELS = $modelsDir
  } catch { Write-Warn3 "设置 OLLAMA_MODELS 失败：$($_.Exception.Message)" }
}

# 3. 确保服务在监听
if (-not (Test-OllamaUp)) {
  Write-Info2 '服务未监听，后台启动 ollama serve ...'
  try {
    Start-Process -FilePath $exe -ArgumentList 'serve' -WindowStyle Hidden | Out-Null
  } catch { Write-Warn3 "启动 ollama serve 失败：$($_.Exception.Message)" }
  $deadline = (Get-Date).AddSeconds(45)
  $upNow = $false
  while ((Get-Date) -lt $deadline) {
    Start-Sleep -Seconds 2
    if (Test-OllamaUp) { $upNow = $true; break }
  }
  if (-not $upNow) { Write-Host '[ollama RESULT] FAIL：ollama serve 启动后 45 秒内 /api/tags 仍不可达'; exit 1 }
}
Write-Ok2 "服务可达：$OllamaUrl"

# 4. 拉模型
Write-Info2 "ollama pull $Model ..."
$r = Invoke-Proc2 -FilePath $exe -Arguments @('pull', $Model) -TimeoutSec 3600
if ($r.ExitCode -ne 0) {
  Write-Host ("[ollama RESULT] FAIL：ollama pull 失败 exit={0}：{1}" -f $r.ExitCode, ($r.Err + ' ' + $r.Out).Trim())
  exit 1
}

# 5. 开机自启（无登录可用）
if (-not $SkipAutostart) {
  if ($script:IsAdmin) {
    $taskCmd = Join-Path $WrapperDir 'ollama-serve.cmd'
    $taskCmdDir = Split-Path -Parent $taskCmd
    if (-not (Test-Path $taskCmdDir)) { New-Item -ItemType Directory -Path $taskCmdDir -Force | Out-Null }
    $cmdBody = "@echo off`r`nset `"OLLAMA_HOST=127.0.0.1:11434`"`r`nset `"OLLAMA_MODELS=$modelsDir`"`r`n`"$exe`" serve`r`n"
    [System.IO.File]::WriteAllText($taskCmd, $cmdBody, (New-Object System.Text.ASCIIEncoding))
    $sc = Get-Command 'schtasks.exe' -ErrorAction SilentlyContinue
    if ($sc) {
      $tr = '"' + $taskCmd + '"'
      $r = Invoke-Proc2 -FilePath $sc.Source -Arguments @('/Create', '/TN', $TaskName, '/TR', $tr, '/SC', 'ONSTART', '/RU', 'SYSTEM', '/RL', 'HIGHEST', '/F') -TimeoutSec 60
      if ($r.ExitCode -eq 0) { Write-Ok2 ("已创建计划任务 {0}（ONSTART / SYSTEM，无登录也运行）：{1}" -f $TaskName, $taskCmd) }
      else { Write-Warn3 "创建计划任务失败 exit=$($r.ExitCode)：$($r.Err.Trim())；依赖 Ollama 自身登录自启" }
    }
  } else {
    Write-Warn3 '非管理员：无法创建 ONSTART/SYSTEM 计划任务；Ollama 安装器默认“当前用户登录自启”，无登录时服务不会启动（L3 服务化处理）。'
  }
} else {
  Write-Info2 '-SkipAutostart：跳过自启配置'
}

# 6. 验证 /api/embed
Write-Info2 "/api/embed 冒烟验证（模型 $Model）..."
$dim = 0
$smokeOk = $false
for ($i = 1; $i -le 5; $i++) {
  $txt = Get-EmbedSmoke -M $Model
  if ($txt) {
    try {
      $obj = $txt | ConvertFrom-Json
      if ($obj.embeddings -and @($obj.embeddings).Count -ge 1) {
        $vec = @($obj.embeddings[0])
        $dim = $vec.Count
        if ($dim -gt 0) { $smokeOk = $true; break }
      }
    } catch { }
  }
  Start-Sleep -Seconds 2
}
if (-not $smokeOk) {
  Write-Host '[ollama RESULT] FAIL：/api/embed 未返回非空向量（模型未就绪或服务异常）'
  exit 1
}
Write-Host ("[ollama RESULT] OK：model={0} embeddings=1 dim={1} url={2}" -f $Model, $dim, $OllamaUrl)
exit 0
