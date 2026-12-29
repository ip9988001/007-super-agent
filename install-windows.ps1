#requires -Version 5.1
<#
.SYNOPSIS
  install-windows.ps1 —— 一键安装入口（转发到 install\install-007.ps1，参数原样透传）。

.DESCRIPTION
  在 Windows 上 clone 仓库后直接跑：

    powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1

  默认安装到标准 C: 位置（不传任何参数即可）：
    InstallDir        C:\sa007
    DataDir           %ProgramData%\super-agent\data
    EnvFile           %ProgramData%\super-agent\.env
    WorkspaceDir      空（默认不启用工作区；不切 cwd、不做路径围栏。显式指定才写入 .env 的 WORKSPACE_DIR）
    ToolsDir          C:\tools
    PlaywrightDir     %LOCALAPPDATA%\ms-playwright
    OllamaDir         %LOCALAPPDATA%\Programs\Ollama
    OllamaModelsDir   %ProgramData%\super-agent\ollama-models
    UvDir             <ToolsDir>\uv-tools
    NpmPrefix         <ToolsDir>\node
    NpmCacheDir       %LOCALAPPDATA%\npm-cache
    PipCacheDir       %LOCALAPPDATA%\pip\Cache

  所有路径都能用同名参数覆盖，例如装到 D:：
    .\install-windows.ps1 -InstallDir D:\sa007 -DataDir D:\sa007-data -ToolsDir D:\tools -EnvFile D:\sa007\super-agent.env

  预编译 exe（免 Go；Release 包解压目录里直接跑本脚本即可自动复用 bin\super-agent.exe）：
    .\install-windows.ps1                       # 脚本目录下若有 bin\super-agent.exe 直接复制，不调用 go build
    .\install-windows.ps1 -PrebuiltExe D:\x\super-agent.exe   # 显式指定预编译 exe
    .\install-windows.ps1 -ForceBuild           # 忽略预编译 exe，强制 go build

  完整参数表见 install\install-007.ps1 的注释帮助（Get-Help .\install\install-007.ps1 -Detailed）。

.EXAMPLE
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -DryRun
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -Tools core
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -Tools all
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -InstallDir D:\sa007 -ToolsDir D:\tools
#>
[CmdletBinding()]
param(
  [string]$InstallDir = 'C:\sa007',
  [string]$DataDir = '',
  [string]$Tools = 'core',
  [switch]$DryRun,
  [switch]$SkipTools,
  [switch]$NoService,
  [string]$ToolsDir = 'C:\tools',
  [switch]$SkipOllama,
  [string]$EnvFile = '',
  [string]$WorkspaceDir = '',
  [string]$PlaywrightDir = '',
  [string]$OllamaDir = '',
  [string]$OllamaModelsDir = '',
  [string]$OllamaTaskName = 'sa007-ollama',
  [string]$UvDir = '',
  [string]$PipCacheDir = '',
  [string]$NpmPrefix = '',
  [string]$NpmCacheDir = '',
  [string]$PrebuiltExe = '',
  [switch]$ForceBuild
)

$ErrorActionPreference = 'Stop'
$target = Join-Path $PSScriptRoot 'install\install-007.ps1'
if (-not (Test-Path $target)) {
  Write-Host "[FAIL] 找不到 $target"
  exit 2
}

# 只透传显式给出的参数，其余交给 install-007.ps1 用它自己的默认值。
$fwd = @{}
foreach ($k in $PSBoundParameters.Keys) { $fwd[$k] = $PSBoundParameters[$k] }
& $target @fwd
if ($null -ne $LASTEXITCODE) { exit $LASTEXITCODE }
exit 0
