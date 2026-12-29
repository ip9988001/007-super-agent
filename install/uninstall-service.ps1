#requires -Version 5.1
<#
.SYNOPSIS
  install/uninstall-service.ps1 —— 停止并删除 super-agent Windows 服务（L3）。

.DESCRIPTION
  转调 install/install-service.ps1 -Uninstall：sc stop → 等 STOPPED → sc delete →
  确认 sc query 返回 1060（服务不存在）。服务注册表键（含 Environment）随删除一并移除。
  不会删除 exe、数据目录、.env 或计划任务（计划任务用 install\install-tasks.ps1 -Uninstall 清）。

.PARAMETER ServiceName  服务名，默认 super-agent。
.PARAMETER InstallDir   组件目录（仅透传给 install-service.ps1 用于 DryRun 展示），默认 C:\sa007。
.PARAMETER DataDir      数据目录（同上），默认 %ProgramData%\super-agent\data。
.PARAMETER EnvFile      .env 路径（同上），默认 %ProgramData%\super-agent\.env。
.PARAMETER DryRun       只打印将执行的 sc 命令，不改系统。

.EXAMPLE
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\uninstall-service.ps1 -DryRun
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\uninstall-service.ps1 -ServiceName sa007-l3-test
#>
[CmdletBinding()]
param(
  [string]$ServiceName = 'super-agent',
  [string]$InstallDir = '',
  [string]$DataDir = '',
  [string]$EnvFile = '',
  [switch]$DryRun
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Continue'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

$script = Join-Path $PSScriptRoot 'install-service.ps1'
if (-not (Test-Path $script)) {
  Write-Host "[service RESULT] FAIL: 找不到 $script"
  exit 1
}
$ps = Join-Path $PSHOME 'powershell.exe'
if (-not (Test-Path $ps)) { $ps = 'powershell.exe' }
$fwdArgs = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $script, '-ServiceName', $ServiceName, '-Uninstall')
if ($InstallDir) { $fwdArgs += @('-InstallDir', $InstallDir) }
if ($DataDir) { $fwdArgs += @('-DataDir', $DataDir) }
if ($EnvFile) { $fwdArgs += @('-EnvFile', $EnvFile) }
if ($DryRun) { $fwdArgs += '-DryRun' }
& $ps @fwdArgs
exit $LASTEXITCODE
