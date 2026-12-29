#requires -Version 5.1
<#
.SYNOPSIS
  install/save-env-snapshot.ps1 —— 导出「非密钥」环境快照，供 restore-session.ps1 重建环境。

.DESCRIPTION
  用途（两条线都支持）：
    * 普通 Windows 机器（默认 C: 布局）：把安装链路写过的 PATH / 环境变量存成一份快照，
      以后重装/迁移时 restore-session.ps1 可照着恢复；
    * 无盘还原机（C: 每次开机还原）：把持久盘上的安装状态存成快照，开机由
      restore-session.ps1 读回（持久盘根用 -Root 指定，例如 -Root D:\sa007-root）。

  写入内容（schema 2）：
    schema         快照格式版本（2）
    generated_at   生成时间（UTC）
    root           单根持久层根目录（-Root；空串 = 标准 C: 多根布局）
    roots          本次采集覆盖的路径前缀列表
    machine_path   Machine PATH 中落在上述前缀下的条目（保持原顺序）
    user_path      User PATH 中落在上述前缀下的条目
    machine_env    Machine 级非密钥环境变量（白名单变量，或值落在上述前缀下的变量）
    user_env       User 级非密钥环境变量（同上）

  安全口径：
    * 变量名匹配 key/token/password/passwd/secret/credential 的一律不写入；
    * 标准 Windows 变量（Path/SystemRoot/ProgramFiles/...）不写入；
    * 快照里只有路径 / 开关，不包含 super-agent.env 的任何值。

.PARAMETER OutputPath  输出 JSON；默认：<Root>\env-snapshot.json（给了 -Root），
                       否则 %ProgramData%\super-agent\env-snapshot.json
.PARAMETER Root        单根持久层根目录（无盘机布局，如 D:\sa007-root）；省略 = 标准 C: 布局
.PARAMETER InstallDir  组件目录（标准布局下的采集前缀），默认 C:\sa007
.PARAMETER ToolsDir    工具根目录（标准布局下的采集前缀），默认 C:\tools
.PARAMETER OllamaDir   Ollama 目录（标准布局下的采集前缀），默认 %LOCALAPPDATA%\Programs\Ollama
.PARAMETER PlaywrightDir  Playwright 浏览器目录，默认 %LOCALAPPDATA%\ms-playwright
.PARAMETER PassThru    同时把快照对象输出到管道

.EXAMPLE
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\save-env-snapshot.ps1
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\save-env-snapshot.ps1 -Root D:\sa007-root
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\save-env-snapshot.ps1 -OutputPath D:\snap\env-snapshot.json -InstallDir D:\sa007 -ToolsDir D:\tools
#>
[CmdletBinding()]
param(
  [string]$OutputPath = '',
  [string]$Root = '',
  [string]$InstallDir = 'C:\sa007',
  [string]$ToolsDir = 'C:\tools',
  [string]$OllamaDir = '',
  [string]$PlaywrightDir = '',
  [switch]$PassThru
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

$localBase = $env:LOCALAPPDATA
if (-not $localBase) { $localBase = Join-Path $env:USERPROFILE 'AppData\Local' }
if (-not $OllamaDir) { $OllamaDir = Join-Path $localBase 'Programs\Ollama' }
if (-not $PlaywrightDir) { $PlaywrightDir = Join-Path $localBase 'ms-playwright' }
if (-not $OutputPath) {
  if ($Root) { $OutputPath = Join-Path $Root 'env-snapshot.json' }
  else { $OutputPath = Join-Path $env:ProgramData 'super-agent\env-snapshot.json' }
}

# 采集覆盖的路径前缀：单根持久层就是 Root；标准 C: 布局是安装链路的各个落点。
if ($Root) {
  $roots = @($Root)
} else {
  $roots = @($InstallDir, $ToolsDir, $OllamaDir, $PlaywrightDir, (Join-Path $env:ProgramData 'super-agent'),
    (Join-Path $localBase 'npm-cache'), (Join-Path $localBase 'pip'), (Join-Path $localBase 'go'))
}
$roots = @($roots | Where-Object { $_ } | ForEach-Object { ([string]$_).TrimEnd('\') })

# 变量名含这些词的一律视为密钥类，不落快照。
$SecretPattern = '(?i)(key|token|password|passwd|secret|credential)'
# 标准 Windows 变量（不随安装脚本变化，不需要恢复）。
$StandardPattern = '^(Path|PSModulePath|TEMP|TMP|PATHEXT|ComSpec|OS|PROCESSOR_.*|NUMBER_OF_PROCESSORS|USERNAME|USERDOMAIN|USERPROFILE|APPDATA|LOCALAPPDATA|HOMEDRIVE|HOMEPATH|ProgramData|ProgramFiles.*|PUBLIC|ALLUSERSPROFILE|windir|SystemRoot|SystemDrive|COMPUTERNAME|LOGONSERVER|SESSIONNAME|FP_NO_HOST_CHECK|CommonProgramFiles.*|CLASSPATH|DriverData|configsetroot|PSExecutionPolicyPreference)$'
# 007 安装链路会写、必须持久化的变量白名单（即使值里不在 roots 下也收录）。
$Whitelist = @(
  'SUPER_AGENT_ENV', 'PYTHONUTF8',
  'PLAYWRIGHT_BROWSERS_PATH',
  'UV_TOOL_DIR', 'UV_TOOL_BIN_DIR', 'UV_CACHE_DIR', 'PIP_CACHE_DIR',
  'npm_config_prefix', 'npm_config_cache',
  'OLLAMA_MODELS', 'OLLAMA_HOST',
  'JAVA_HOME', 'GHIDRA_INSTALL_DIR', 'CHROME_PATH',
  'SUPER_AGENT_REPO_ROOT', 'IMPECCABLE_SKILL_DIR', 'IMPECCABLE_BIN', 'IMPECCABLE_HOME',
  'GOPATH', 'GOMODCACHE', 'GOCACHE', 'GOPROXY', 'GOFLAGS'
)

function Test-UnderRoots([string]$Value) {
  if (-not $Value) { return $false }
  foreach ($r in $roots) {
    if ($Value -match ('(?i)' + [regex]::Escape($r) + '(\\|;|$)')) { return $true }
  }
  return $false
}

function Get-RegistryEnvTable {
  param([string]$Scope)
  $keyPath = if ($Scope -eq 'Machine') { 'SYSTEM\CurrentControlSet\Control\Session Manager\Environment' } else { 'Environment' }
  $hive = if ($Scope -eq 'Machine') { [Microsoft.Win32.Registry]::LocalMachine } else { [Microsoft.Win32.Registry]::CurrentUser }
  $table = [ordered]@{}
  $key = $hive.OpenSubKey($keyPath)
  if ($null -eq $key) { return $table }
  try {
    foreach ($name in $key.GetValueNames()) {
      if (-not $name) { continue }
      if ($name -ieq 'Path') { continue }
      if ($name -match $SecretPattern) { continue }
      if ($name -match $StandardPattern) { continue }
      $val = $key.GetValue($name, '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
      $sval = [string]$val
      if (($Whitelist -contains $name) -or (Test-UnderRoots $sval)) {
        $table[$name] = $sval
      }
    }
  } finally {
    $key.Close()
  }
  return $table
}

function Get-RootPathEntries {
  param([string]$Scope)
  $raw = [Environment]::GetEnvironmentVariable('Path', $Scope)
  $result = @()
  if (-not $raw) { return $result }
  foreach ($entry in ($raw -split ';')) {
    $e = $entry.Trim()
    if (-not $e) { continue }
    foreach ($r in $roots) {
      if ($e -match ('(?i)^' + [regex]::Escape($r) + '(\\|$)')) {
        if (-not ($result -contains $e)) { $result += $e }
        break
      }
    }
  }
  return $result
}

$machineEnv = Get-RegistryEnvTable -Scope 'Machine'
$userEnv = Get-RegistryEnvTable -Scope 'User'
$machinePath = @(Get-RootPathEntries -Scope 'Machine')
$userPath = @(Get-RootPathEntries -Scope 'User')

$snapshot = [ordered]@{
  schema         = 2
  generated_at   = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
  root           = $Root
  roots          = @($roots)
  machine_path   = @($machinePath)
  user_path      = @($userPath)
  machine_env    = $machineEnv
  user_env       = $userEnv
}

$json = $snapshot | ConvertTo-Json -Depth 6
$outDir = Split-Path -Parent $OutputPath
if ($outDir -and -not (Test-Path $outDir)) { New-Item -ItemType Directory -Path $outDir -Force | Out-Null }
[System.IO.File]::WriteAllText($OutputPath, ($json + "`n"), (New-Object System.Text.UTF8Encoding($false)))

Write-Host ("[snapshot] wrote {0}" -f $OutputPath)
Write-Host ("[snapshot] root={0}  roots={1}" -f $(if ($Root) { $Root } else { '(标准 C: 布局)' }), ($roots -join ' | '))
Write-Host ("[snapshot] machine_path={0} user_path={1} machine_env={2} user_env={3}" -f $machinePath.Count, $userPath.Count, $machineEnv.Count, $userEnv.Count)
Write-Host ("[snapshot] machine_env names: {0}" -f (@($machineEnv.Keys) -join ', '))
if ($userEnv.Count -gt 0) { Write-Host ("[snapshot] user_env names: {0}" -f (@($userEnv.Keys) -join ', ')) }
Write-Host ("[snapshot] excluded secret-named variables (pattern: {0})" -f $SecretPattern)
if ($PassThru) { $snapshot }
exit 0
