# 007 一键下载/安装/部署全部 36 个推荐工具（纯脚本，不经过模型）
# 用法：双击 install-all-tools.bat（会申请一次 UAC），或管理员 PowerShell：
#   powershell -NoProfile -ExecutionPolicy Bypass -File install-all-tools.ps1
# 可选参数：-InstallDir <安装目录> -DataDir <数据目录> -EnvFile <环境文件> -Exe <super-agent.exe 路径> -CheckOnly
param(
  [string]$InstallDir = '',
  [string]$DataDir = '',
  [string]$EnvFile = '',
  [string]$Exe = '',
  [switch]$CheckOnly
)
$ErrorActionPreference = 'Stop'

function Find-007Exe {
  param([string]$Hint)
  $cands = @()
  if ($Hint) { $cands += $Hint }
  if ($PSScriptRoot) {
    $cands += (Join-Path $PSScriptRoot 'bin\super-agent.exe')
    $cands += (Join-Path $PSScriptRoot '..\bin\super-agent.exe')
    $cands += (Join-Path $PSScriptRoot 'super-agent.exe')
  }
  if ($InstallDir) { $cands += (Join-Path $InstallDir 'bin\super-agent.exe') }
  $cmd = Get-Command 'super-agent.exe' -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($cmd) { $cands += $cmd.Source }
  foreach ($c in $cands) {
    if ($c -and (Test-Path -LiteralPath $c)) { return (Resolve-Path -LiteralPath $c).Path }
  }
  return ''
}

function Find-007DataDir {
  param([string]$Hint)
  if ($Hint) { return $Hint }
  try {
    $svc = Get-CimInstance Win32_Service -Filter "Name='super-agent'" -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($svc -and ($svc.PathName -match '--data-dir\s+"?([^"\s]+)"?')) { return $Matches[1].TrimEnd('"') }
  } catch { }
  $pd = $env:ProgramData
  if (-not $pd) { $pd = 'C:\ProgramData' }
  return (Join-Path $pd 'super-agent\data')
}

function Find-007EnvFile {
  param([string]$DataDirPath, [string]$Hint)
  if ($Hint) { return $Hint }
  $cands = @()
  if ($env:SUPER_AGENT_ENV) { $cands += $env:SUPER_AGENT_ENV }
  if ($DataDirPath) {
    $parent = Split-Path -Parent $DataDirPath
    if ($parent) {
      $cands += (Join-Path $parent '.env')
      $cands += (Join-Path $parent 'super-agent.env')
    }
  }
  if ($PSScriptRoot) {
    $cands += (Join-Path $PSScriptRoot 'super-agent.env')
    $cands += (Join-Path (Split-Path -Parent $PSScriptRoot) 'super-agent.env')
  }
  foreach ($c in $cands) {
    if ($c -and (Test-Path -LiteralPath $c)) { return $c }
  }
  return ''
}

if (-not $Exe) { $Exe = Find-007Exe -Hint '' }
if (-not $Exe) {
  Write-Host '[007] 找不到 super-agent.exe，请确认 007 已正确安装，或用 -Exe 指定路径。'
  exit 2
}
if (-not $DataDir) { $DataDir = Find-007DataDir -Hint '' }
if (-not $EnvFile) { $EnvFile = Find-007EnvFile -DataDirPath $DataDir -Hint '' }

Write-Host "[007] super-agent.exe : $Exe"
Write-Host "[007] 数据目录         : $DataDir"
if ($EnvFile) { Write-Host "[007] 环境配置文件     : $EnvFile" }

$argList = @('toolbox')
if ($CheckOnly) {
  $argList += @('check', '--data-dir', $DataDir)
} else {
  $argList += @('install', '--all', '--yes', '--data-dir', $DataDir)
}
if ($EnvFile) { $argList += @('--env-file', $EnvFile) }

& $Exe @argList
$rc = $LASTEXITCODE
if ($CheckOnly) { exit $rc }
if ($rc -eq 0) {
  Write-Host ''
  Write-Host '[007] 全部工具已安装/部署完成（或已就绪）。'
} else {
  Write-Host ''
  Write-Host "[007] 部分工具安装失败（退出码 $rc）；可重新运行本脚本补装，或查看上方日志。"
}
exit $rc
