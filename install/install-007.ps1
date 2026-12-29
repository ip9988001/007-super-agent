#requires -Version 5.1
<#
.SYNOPSIS
  install/install-007.ps1 —— 007 超级 Agent Windows 一键安装（L2）。

.DESCRIPTION
  兼容 Windows PowerShell 5.1 与 PowerShell 7；不依赖 winget/scoop/choco。
  winget 可用时优先；缺失时按 install/windows-tools.json 的官方直链下载解压到
  ToolsDir（默认 C:\tools\<tool>）并写 PATH。

  安装内容：组件二进制（super-agent.exe / ctxread.exe）→ 数据目录种子
  （install\seed-data，registry:index/L3 = 131:131 一致快照）→
  %ProgramData%\super-agent\.env 模板（已存在不覆盖）→ 39 工具清单按
  -Tools 选择安装 → python3 / chrome-nosandbox / ghidra shim → PATH 写入 →
  脚本末尾逐项自检 + 汇总报告（InstallDir\install-report.json）。

  非交互、幂等（已装且自检通过则跳过）、单个工具失败不影响其余项，
  失败项在汇总里列出。服务化（Windows Service / 计划任务）留 L3，由
  -NoService 占位（当前 L2 不安装任何常驻服务）。

.PARAMETER InstallDir
  组件安装目录。默认 C:\sa007（短路径，避开 MAX_PATH）。

.PARAMETER DataDir
  数据目录（registry / index / ledger.db / memory）。默认 %ProgramData%\super-agent\data。

.PARAMETER Tools
  all | core | 指定列表（逗号或空格分隔，如 "rg,jq,node"）。默认 core。

.PARAMETER DryRun
  只检查与打印计划，不写文件、不改 PATH/环境变量、不下载。

.PARAMETER SkipTools
  跳过 39 工具安装（只装组件 / 数据种子 / .env 模板 / PATH）。

.PARAMETER NoService
  服务化留 L3（L2 默认即不装服务；显式传入仅作前向兼容）。

.PARAMETER ToolsDir
  工具安装根目录。默认 C:\tools。

.PARAMETER SkipOllama
  跳过 Ollama qwen3-embedding:0.6b 接入（install\install-ollama.ps1）。

.PARAMETER EnvFile
  .env 路径。默认 %ProgramData%\super-agent\.env。

.PARAMETER WorkspaceDir
  007 工作区目录（写入 .env 的 WORKSPACE_DIR，并创建目录）。**默认空 = 不启用工作区**
  （不切 cwd、不做路径围栏，整机可用）。显式指定时才建目录并写入 WORKSPACE_DIR；
  .env 已存在时不覆盖已有 WORKSPACE_DIR；不存在该键时补写 WORKSPACE_DIR 与
  WORKSPACE_STRICT=1。可随时改 .env 的 WORKSPACE_DIR / WORKSPACE_ALLOW。

.PARAMETER PlaywrightDir
  Playwright 浏览器目录（写入 PLAYWRIGHT_BROWSERS_PATH，并烘进 chrome-nosandbox.cmd）。
  默认 %LOCALAPPDATA%\ms-playwright。

.PARAMETER OllamaDir
  Ollama 安装目录（传给 install-ollama.ps1）。默认 %LOCALAPPDATA%\Programs\Ollama。

.PARAMETER OllamaModelsDir
  Ollama 模型目录（写入 OLLAMA_MODELS）。默认 %ProgramData%\super-agent\ollama-models。

.PARAMETER OllamaTaskName
  Ollama 开机自启计划任务名。默认 sa007-ollama。

.PARAMETER UvDir
  uv tool 的安装目录（写入 UV_TOOL_DIR；UV_TOOL_BIN_DIR 固定为 <ToolsDir>\bin，
  UV_CACHE_DIR 为 <ToolsDir>\uv-cache）。默认 <ToolsDir>\uv-tools。

.PARAMETER PipCacheDir
  pip 缓存目录（写入 PIP_CACHE_DIR）。默认 %LOCALAPPDATA%\pip\Cache。

.PARAMETER NpmPrefix
  npm -g 全局前缀（写入 npm_config_prefix）。默认 <ToolsDir>\node。

.PARAMETER NpmCacheDir
  npm 缓存目录（写入 npm_config_cache）。默认 %LOCALAPPDATA%\npm-cache。

.PARAMETER PrebuiltExe
  预编译的 super-agent.exe 路径（Release 包 / 离线机用）。给了就直接复制到
  <InstallDir>\bin\super-agent.exe，跳过 go build；不给时若脚本目录下存在
  bin\super-agent.exe（Release 包解压目录）也会自动复用。

.PARAMETER ForceBuild
  忽略预编译 exe，强制用 go build 重新构建（源码开发 / 改代码后重装用）。

.EXAMPLE
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-007.ps1 -DryRun
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-007.ps1 -Tools core
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install-windows.ps1 -Tools all
  # 所有路径都可覆盖（例：装到非默认盘）
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install\install-007.ps1 -InstallDir D:\sa007 -DataDir D:\sa007-data -ToolsDir D:\tools -EnvFile D:\sa007\super-agent.env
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

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
if (-not $env:GOFLAGS) { $env:GOFLAGS = '-mod=readonly' }
# Python CLI（uv tool 装的 httpx 等）在中文 Windows 的 GBK 管道/控制台里打印 emoji
# 会 UnicodeEncodeError 退出 1（实测 `httpx --help`）。统一开启 UTF-8 模式，下面落盘到机器级环境变量。
if (-not $env:PYTHONUTF8) { $env:PYTHONUTF8 = '1' }

# ---------- 0. 基础环境 ----------
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

$script:RepoRoot = Split-Path -Parent $PSScriptRoot
if (-not $DataDir) { $DataDir = Join-Path $env:ProgramData 'super-agent\data' }
if (-not $EnvFile) { $EnvFile = Join-Path $env:ProgramData 'super-agent\.env' }
if ($WorkspaceDir) { $WorkspaceDir = [System.IO.Path]::GetFullPath($WorkspaceDir) }
# 所有会被写进环境变量的目录都来自参数；默认值是 Windows 标准 C: 位置（见上 .PARAMETER）。
if (-not $PlaywrightDir) {
  $localBase = $env:LOCALAPPDATA
  if (-not $localBase) { $localBase = Join-Path $env:USERPROFILE 'AppData\Local' }
  $PlaywrightDir = Join-Path $localBase 'ms-playwright'
}
if (-not $OllamaDir) {
  $localBase = $env:LOCALAPPDATA
  if (-not $localBase) { $localBase = Join-Path $env:USERPROFILE 'AppData\Local' }
  $OllamaDir = Join-Path $localBase 'Programs\Ollama'
}
if (-not $OllamaModelsDir) { $OllamaModelsDir = Join-Path $env:ProgramData 'super-agent\ollama-models' }
if (-not $UvDir) { $UvDir = Join-Path $ToolsDir 'uv-tools' }
if (-not $PipCacheDir) {
  $localBase = $env:LOCALAPPDATA
  if (-not $localBase) { $localBase = Join-Path $env:USERPROFILE 'AppData\Local' }
  $PipCacheDir = Join-Path $localBase 'pip\Cache'
}
if (-not $NpmPrefix) { $NpmPrefix = Join-Path $ToolsDir 'node' }
if (-not $NpmCacheDir) {
  $localBase = $env:LOCALAPPDATA
  if (-not $localBase) { $localBase = Join-Path $env:USERPROFILE 'AppData\Local' }
  $NpmCacheDir = Join-Path $localBase 'npm-cache'
}
$script:EnvDir = Split-Path -Parent $EnvFile
$script:ManifestPath = Join-Path $PSScriptRoot 'windows-tools.json'
$script:SeedDir = Join-Path $PSScriptRoot 'seed-data'
$script:IsAdmin = $false
try {
  $script:IsAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
} catch { $script:IsAdmin = $false }
$script:PathScope = if ($script:IsAdmin) { 'Machine' } else { 'User' }

$script:Report = New-Object System.Collections.ArrayList
$script:PathDirs = New-Object System.Collections.ArrayList

function Write-Info([string]$msg) { Write-Host "[007] $msg" }
function Write-Ok([string]$msg) { Write-Host "[ OK ] $msg" }
function Write-Warn2([string]$msg) { Write-Host "[WARN] $msg" }

function Add-ReportEntry {
  param([string]$Name, [string]$Category, [string]$Method, [string]$Status, [string]$Version = '', [string]$Detail = '')
  $null = $script:Report.Add([pscustomobject]@{
    name = $Name; category = $Category; method = $Method; status = $Status; version = $Version; detail = $Detail
  })
  $line = "  {0,-20} {1,-12} {2}" -f $Name, $Status, ($(if ($Version) { "$Version " } else { '' }) + $Detail)
  Write-Host $line
}

function Add-PathDir([string]$dir) {
  if (-not $dir) { return }
  $dir = [System.IO.Path]::GetFullPath($dir).TrimEnd('\')
  if (-not $dir) { return }
  foreach ($d in $script:PathDirs) {
    if ($d.ToLowerInvariant() -eq $dir.ToLowerInvariant()) { return }
  }
  $null = $script:PathDirs.Add($dir)
}

function Test-IsAdmin {
  return $script:IsAdmin
}

function Test-PathHasDir([string]$pathValue, [string]$dir) {
  if (-not $pathValue) { return $false }
  $want = $dir.TrimEnd('\').ToLowerInvariant()
  foreach ($p in ($pathValue -split ';')) {
    if ($p.Trim().TrimEnd('\').ToLowerInvariant() -eq $want) { return $true }
  }
  return $false
}

# 把收集到的目录写进 PATH（管理员写 Machine，非管理员降级 User 并提示）；
# 当前进程也前置更新，便于后续自检立即生效。
function Apply-PathDirs {
  param([switch]$LocalOnly)
  if ($script:PathDirs.Count -eq 0) { return }
  $dirs = @($script:PathDirs)
  if ($DryRun -or $LocalOnly) {
    $prefix = ($dirs -join ';')
    if ($prefix) { $env:Path = $prefix + ';' + $env:Path }
    return
  }
  $scope = $script:PathScope
  $old = [Environment]::GetEnvironmentVariable('Path', $scope)
  if ($null -eq $old) { $old = '' }
  $missing = @()
  foreach ($d in $dirs) {
    if (-not (Test-PathHasDir $old $d)) { $missing += $d }
  }
  if ($missing.Count -gt 0) {
    $newValue = (($missing -join ';') + ';' + $old).TrimEnd(';')
    try {
      [Environment]::SetEnvironmentVariable('Path', $newValue, $scope)
      Write-Ok "PATH($scope) 前置追加 $($missing.Count) 个目录"
    } catch {
      Write-Warn2 "写 $scope PATH 失败（$($_.Exception.Message)），降级写 User PATH"
      $oldUser = [Environment]::GetEnvironmentVariable('Path', 'User')
      if ($null -eq $oldUser) { $oldUser = '' }
      [Environment]::SetEnvironmentVariable('Path', (($missing -join ';') + ';' + $oldUser).TrimEnd(';'), 'User')
      $script:PathScope = 'User'
    }
  }
  $prefix = ($dirs -join ';')
  $env:Path = $prefix + ';' + $env:Path
}

function Set-EnvVar([string]$name, [string]$value) {
  if ($DryRun) { Write-Info "DryRun: 将设置环境变量 $name=$value"; return }
  try {
    [Environment]::SetEnvironmentVariable($name, $value, $script:PathScope)
    [Environment]::SetEnvironmentVariable($name, $value, 'Process')
  } catch {
    Write-Warn2 "设置环境变量 $name 失败: $($_.Exception.Message)"
  }
}

# 运行外部程序并捕获输出（.cmd/.bat 经 cmd.exe /d /s /c 包装）；返回 ExitCode/Out/Err/TimedOut。
function Invoke-Proc {
  param(
    [string]$FilePath,
    [string[]]$Arguments = @(),
    [int]$TimeoutSec = 600
  )
  $isBatch = $FilePath -match '\.(cmd|bat)$'
  $exe = $FilePath
  $argLine = ''
  $q = {
    param($a)
    if ($a -match '[\s"]') { return '"' + ($a -replace '"', '\"') + '"' }
    return $a
  }
  if ($isBatch) {
    $inner = '"' + $FilePath + '"'
    foreach ($a in $Arguments) { $inner += ' ' + (& $q $a) }
    $exe = $env:ComSpec
    $argLine = '/d /s /c "' + $inner + '"'
  } else {
    $parts = @()
    foreach ($a in $Arguments) { $parts += (& $q $a) }
    $argLine = ($parts -join ' ')
  }
  $psi = New-Object System.Diagnostics.ProcessStartInfo
  $psi.FileName = $exe
  $psi.Arguments = $argLine
  $psi.UseShellExecute = $false
  $psi.CreateNoWindow = $true
  $psi.RedirectStandardOutput = $true
  $psi.RedirectStandardError = $true
  try {
    $p = [System.Diagnostics.Process]::Start($psi)
  } catch {
    return [pscustomobject]@{ ExitCode = -1; Out = ''; Err = $_.Exception.Message; TimedOut = $false }
  }
  $errTask = $p.StandardError.ReadToEndAsync()
  $out = $p.StandardOutput.ReadToEnd()
  $exited = $p.WaitForExit($TimeoutSec * 1000)
  $timedOut = $false
  if (-not $exited) {
    $timedOut = $true
    try { $p.Kill() } catch { }
    try { $p.WaitForExit(3000) | Out-Null } catch { }
  }
  $err = ''
  try { $err = $errTask.Result } catch { }
  $code = -1
  try { $code = $p.ExitCode } catch { }
  return [pscustomobject]@{ ExitCode = $code; Out = $out; Err = $err; TimedOut = $timedOut }
}

# 下载统一走 .NET HttpWebRequest 流式（1MB buffer，写 .part 后原子改名，最多 4 次重试）。
# 不用 curl -o：部分 Windows 机器上 curl 写盘报 exit 23；IWR 在 PS 5.1 下整包进内存且慢。
function Download-File {
  param([string]$Url, [string]$OutFile, [string]$Name)
  $dir = Split-Path -Parent $OutFile
  if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  if ((Test-Path $OutFile) -and ((Get-Item $OutFile).Length -gt 0)) { return $true }
  $part = $OutFile + '.part'
  try { [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 } catch { }
  $maxAttempts = 4
  for ($attempt = 1; $attempt -le $maxAttempts; $attempt++) {
    $sw = [System.Diagnostics.Stopwatch]::StartNew()
    $resp = $null; $in = $null; $fs = $null
    try {
      Write-Info "下载 $Name : $Url（第 $attempt 次）"
      $req = [System.Net.HttpWebRequest]::Create($Url)
      $req.Method = 'GET'
      $req.Timeout = 60000
      $req.ReadWriteTimeout = 60000
      $req.AllowAutoRedirect = $true
      $req.UserAgent = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) sa007-installer'
      $req.Proxy = [System.Net.WebRequest]::DefaultWebProxy
      $resp = $req.GetResponse()
      $total = $resp.ContentLength
      $in = $resp.GetResponseStream()
      $fs = [System.IO.File]::Open($part, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
      $buf = New-Object byte[] (1024 * 1024)
      $done = [long]0
      $last = [System.Diagnostics.Stopwatch]::StartNew()
      while (($n = $in.Read($buf, 0, $buf.Length)) -gt 0) {
        $fs.Write($buf, 0, $n)
        $done += $n
        if ($last.ElapsedMilliseconds -ge 15000) {
          $sp = $done / [Math]::Max(0.1, $sw.Elapsed.TotalSeconds) / 1MB
          if ($total -gt 0) {
            Write-Info ("  {0}: {1:N1}/{2:N1} MB ({3}%) {4:N2} MB/s" -f $Name, ($done / 1MB), ($total / 1MB), [int](100 * $done / $total), $sp)
          } else {
            Write-Info ("  {0}: {1:N1} MB {2:N2} MB/s" -f $Name, ($done / 1MB), $sp)
          }
          $last.Restart()
        }
      }
      $fs.Close(); $fs = $null
      $in.Close(); $in = $null
      $resp.Close(); $resp = $null
      if ($done -le 0) { throw '空响应' }
      if ($total -gt 0 -and $done -ne $total) { throw "短读：$done / $total" }
      if (Test-Path $OutFile) { Remove-Item -Force $OutFile -ErrorAction SilentlyContinue }
      Move-Item -Path $part -Destination $OutFile -Force
      $sp = $done / [Math]::Max(0.1, $sw.Elapsed.TotalSeconds) / 1MB
      Write-Ok ("下载完成 {0}: {1:N1} MB，耗时 {2:N1}s，平均 {3:N2} MB/s" -f $Name, ($done / 1MB), $sw.Elapsed.TotalSeconds, $sp)
      return $true
    } catch {
      Write-Warn2 "下载 $Name 失败（第 $attempt/$maxAttempts 次）：$($_.Exception.Message)"
      try { if ($fs) { $fs.Close() } } catch { }
      try { if ($in) { $in.Close() } } catch { }
      try { if ($resp) { $resp.Close() } } catch { }
      Remove-Item -Force $part -ErrorAction SilentlyContinue
      if ($attempt -lt $maxAttempts) { Start-Sleep -Seconds (2 * $attempt) }
    }
  }
  return $false
}

# 快速解压 zip（覆盖已存在文件），比 PS 5.1 的 Expand-Archive 快一个数量级。
function Expand-ZipFast {
  param([string]$ZipPath, [string]$Dest)
  if (-not (Test-Path $Dest)) { New-Item -ItemType Directory -Path $Dest -Force | Out-Null }
  $ok = $false
  try {
    try { Add-Type -AssemblyName System.IO.Compression.FileSystem } catch { }
    $zip = [System.IO.Compression.ZipFile]::OpenRead($ZipPath)
    try {
      foreach ($e in $zip.Entries) {
        $full = $e.FullName
        if (-not $full) { continue }
        $target = Join-Path $Dest ($full -replace '/', '\')
        if ($full.EndsWith('/') -or $full.EndsWith('\')) {
          if (-not (Test-Path $target)) { New-Item -ItemType Directory -Path $target -Force | Out-Null }
        } else {
          $tdir = Split-Path -Parent $target
          if (-not (Test-Path $tdir)) { New-Item -ItemType Directory -Path $tdir -Force | Out-Null }
          [System.IO.Compression.ZipFileExtensions]::ExtractToFile($e, $target, $true)
        }
      }
    } finally { $zip.Dispose() }
    $ok = $true
  } catch {
    # 部分机器上 .NET ZipFile 对特大 zip 报 "Insufficient system resources"（实测 JDK zip）→ 回退系统 tar.exe(bsdtar)
    Write-Warn2 "ZipFile 解压失败（$($_.Exception.Message)），回退系统 tar.exe"
  }
  if (-not $ok) {
    $tar = Join-Path $env:WINDIR 'System32\tar.exe'
    if (-not (Test-Path $tar)) { throw 'ZipFile 解压失败，且系统无 tar.exe 可回退' }
    $r = Invoke-Proc -FilePath $tar -Arguments @('-xf', $ZipPath, '-C', $Dest) -TimeoutSec 1800
    if ($r.ExitCode -ne 0) { throw "tar.exe 解压失败 exit=$($r.ExitCode): $(Get-FirstLine ($r.Err + ' ' + $r.Out))" }
  }
}

# 7z 解压用独立的 7zr.exe（放 ToolsDir\bin，随 PATH）；系统 tar.exe 的 libarchive 不支持 7z LZMA。
function Get-SevenZipr {
  $z = Join-Path $toolsBin '7zr.exe'
  if ((Test-Path $z) -and ((Get-Item $z).Length -gt 100000)) { return $z }
  Add-PathDir $toolsBin
  if (Download-File -Url 'https://www.7-zip.org/a/7zr.exe' -OutFile $z -Name '7zr') { return $z }
  return $null
}

function Expand-7zFile {
  param([string]$Archive, [string]$Dest)
  $z = Get-SevenZipr
  if (-not $z) { throw '7zr.exe 获取失败（无法解压 7z）' }
  if (-not (Test-Path $Dest)) { New-Item -ItemType Directory -Path $Dest -Force | Out-Null }
  $r = Invoke-Proc -FilePath $z -Arguments @('x', ("-o" + $Dest), '-y', $Archive) -TimeoutSec 1800
  if ($r.ExitCode -ne 0) { throw "7zr 解压失败 exit=$($r.ExitCode): $(Get-FirstLine ($r.Err + ' ' + $r.Out))" }
}

function Find-FirstFile {
  param([string]$Root, [string]$Name)
  if (-not (Test-Path $Root)) { return $null }
  $f = Get-ChildItem -Path $Root -Filter $Name -File -Recurse -ErrorAction SilentlyContinue | Select-Object -First 1
  if ($f) { return $f.FullName }
  return $null
}

function Resolve-CommandPath {
  param([string]$Name)
  # 排除 WindowsApps 的 Store 占位（python3.exe/python.exe 本机就是占位）与 .ps1 脚本
  # （npm/npx 等 npm 全局命令同时带 .ps1/.cmd，Process 直接启动 .ps1 会挂；统一选 .cmd/.exe）。
  $cmds = @(Get-Command -Name $Name -All -ErrorAction SilentlyContinue | Where-Object {
    $_.CommandType -ne 'Alias' -and $_.Source -and ($_.Source -notmatch '\\WindowsApps\\') -and ($_.Source -notmatch '\.ps1$')
  })
  $app = $cmds | Where-Object { $_.Source -match '\.(exe|cmd|bat|com)$' } | Select-Object -First 1
  if ($app) { return $app.Source }
  if ($cmds.Count -gt 0) { return $cmds[0].Source }
  return $null
}

function Invoke-Verify {
  param([string]$CommandLine, [int]$TimeoutSec = 30)
  if (-not $CommandLine) { return [pscustomobject]@{ Ok = $true; Out = ''; Code = 0 } }
  $parts = @($CommandLine.Trim() -split '\s+', 2)
  $name = $parts[0]
  $argStr = ''
  if ($parts.Count -gt 1) { $argStr = $parts[1] }
  $src = Resolve-CommandPath $name
  if (-not $src) { return [pscustomobject]@{ Ok = $false; Out = "$name 不在 PATH（或仅 WindowsApps 占位）"; Code = -1 } }
  if ($src -match '\.(cmd|bat)$') { $r = Invoke-Proc -FilePath $src -Arguments ($argStr -split '\s+' | Where-Object { $_ }) -TimeoutSec $TimeoutSec }
  else { $r = Invoke-Proc -FilePath $src -Arguments ($argStr -split '\s+' | Where-Object { $_ }) -TimeoutSec $TimeoutSec }
  $text = (($r.Out + "`n" + $r.Err) -replace "`r", '').Trim()
  if ($r.TimedOut) { return [pscustomobject]@{ Ok = $false; Out = '验证超时'; Code = -1 } }
  $ok = ($r.ExitCode -eq 0)
  return [pscustomobject]@{ Ok = $ok; Out = $text; Code = $r.ExitCode }
}

function Get-FirstLine([string]$s) {
  if (-not $s) { return '' }
  $line = ($s -split "`n" | Where-Object { $_.Trim() } | Select-Object -First 1)
  if (-not $line) { return '' }
  $line = $line.Trim()
  if ($line.Length -gt 120) { $line = $line.Substring(0, 120) + '...' }
  return $line
}

# ---------- 1. 参数与清单校验 ----------
Write-Host '============================================================'
Write-Host ' 007 super-agent · Windows 安装（L2）'
Write-Host (" InstallDir={0}  DataDir={1}  ToolsDir={2}  Tools={3}  DryRun={4}" -f $InstallDir, $DataDir, $ToolsDir, $(if ($SkipTools) { '(skip)' } else { $Tools }), [bool]$DryRun)
Write-Host (" EnvFile={0}  PlaywrightDir={1}" -f $EnvFile, $PlaywrightDir)
Write-Host (" WorkspaceDir={0}  RepoRoot={1}" -f $WorkspaceDir, $script:RepoRoot)
Write-Host (" Ollama={0}  OllamaModels={1}  OllamaTask={2}" -f $OllamaDir, $OllamaModelsDir, $OllamaTaskName)
Write-Host (" UvDir={0}  NpmPrefix={1}  NpmCache={2}  PipCache={3}" -f $UvDir, $NpmPrefix, $NpmCacheDir, $PipCacheDir)
Write-Host (" Admin={0}  PATH scope={1}  PS={2}" -f $script:IsAdmin, $script:PathScope, $PSVersionTable.PSVersion.ToString())
Write-Host '============================================================'

if (-not (Test-Path $script:ManifestPath)) { Write-Host "[FAIL] 缺清单 $($script:ManifestPath)"; exit 2 }
$manifest = Get-Content -Path $script:ManifestPath -Raw -Encoding UTF8 | ConvertFrom-Json
$allTools = @($manifest.tools)
$counts = $allTools | Group-Object category | ForEach-Object { "$($_.Name):$($_.Count)" }
Write-Info ("工具清单：{0} 项（{1}）" -f $allTools.Count, ($counts -join ' '))
if ($allTools.Count -ne 39) { Write-Warn2 "清单工具数为 $($allTools.Count)，与 README 的 39 项口径不一致（继续执行，报告会标注）" }

# 选中的工具集合
$selected = @()
if (-not $SkipTools) {
  $want = $Tools.Trim().ToLowerInvariant()
  if ($want -eq 'core') {
    $selected = @($allTools | Where-Object { $_.core })
  } elseif ($want -eq 'all' -or $want -eq '') {
    $selected = @($allTools)
  } else {
    $names = $want -split '[,\s;]+' | Where-Object { $_ }
    foreach ($n in $names) {
      $hit = @($allTools | Where-Object { $_.name.ToLowerInvariant() -eq $n -or $_.title.ToLowerInvariant() -eq $n })
      if ($hit.Count -eq 0) { Write-Warn2 "指定工具不在清单里：$n" } else { $selected += $hit }
    }
  }
  # 去重并固定处理顺序：bootstrap（git/curl/python3/node/uv）→ 普通 → 带 needs 的（如 ghidra 依赖 java）
  $seen = @{}
  $uniq = @()
  foreach ($t in $selected) { if (-not $seen.ContainsKey($t.name)) { $seen[$t.name] = $true; $uniq += $t } }
  $bootstrap = @('git', 'curl', 'python3', 'node', 'uv')
  $phase0 = @($uniq | Where-Object { $bootstrap -contains $_.name })
  $hasNeeds = { param($x) ($null -ne $x.PSObject.Properties['needs']) -and (@($x.needs).Count -gt 0) }
  $phase2 = @($uniq | Where-Object { ($bootstrap -notcontains $_.name) -and (& $hasNeeds $_) })
  $phase1 = @($uniq | Where-Object { ($bootstrap -notcontains $_.name) -and -not (& $hasNeeds $_) })
  $selected = @($phase0 + $phase1 + $phase2)
}
Write-Info ("本次选中工具：{0} 项" -f $selected.Count)

# ---------- 2. 数据种子一致性校验（131:131） ----------
$seedReg = Join-Path $script:SeedDir 'registry\registry.json'
$seedL3 = Join-Path $script:SeedDir 'index\L3'
$seedCountOk = $false
if (-not (Test-Path $seedReg)) {
  Write-Host "[FAIL] 缺数据种子 $seedReg"
  exit 2
}
$seedJson = Get-Content -Path $seedReg -Raw -Encoding UTF8 | ConvertFrom-Json
$seedTotal = [int]$seedJson.total
$seedEntries = @($seedJson.entries).Count
$seedL3Count = 0
if (Test-Path $seedL3) { $seedL3Count = @(Get-ChildItem -Path $seedL3 -Filter '*.md' -File).Count }
Write-Info ("数据种子：registry total={0} entries={1}，index/L3 md={2}" -f $seedTotal, $seedEntries, $seedL3Count)
if ($seedTotal -eq $seedEntries -and $seedEntries -eq $seedL3Count -and $seedEntries -gt 0) {
  $seedCountOk = $true
  Write-Ok "种子一致（$seedEntries`:$seedL3Count），registry.Load 的 1:1 校验可过"
} else {
  Write-Host "[FAIL] 数据种子不一致（registry=$seedEntries, L3=$seedL3Count）：registry.Load 会拒绝，先修种子"
  exit 2
}
if ($seedEntries -lt 100) { Write-Warn2 "种子条目 $seedEntries 偏少（预期 131，来自 data/ 构建时快照而非 step1 的 86 条）" }

# ---------- 3. 目录 / 组件二进制 / 数据种子 / .env ----------
$bindir = Join-Path $InstallDir 'bin'
$toolsBin = Join-Path $ToolsDir 'bin'
Add-PathDir $bindir
Add-PathDir $toolsBin
# 立即把已存在的 bin 目录前置进当前进程 PATH，便于幂等重跑时自检已装命令。
foreach ($d in @($bindir, $toolsBin)) {
  if ((Test-Path $d) -and ($env:Path -notlike "*$d*")) { $env:Path = $d + ';' + $env:Path }
}

if ($DryRun) {
  Write-Info "DryRun: 将创建目录 $InstallDir、$bindir、$DataDir、$ToolsDir、$toolsBin、$($script:EnvDir)、$WorkspaceDir"
} else {
  $mkDirs = @($InstallDir, $bindir, $DataDir, $ToolsDir, $toolsBin, $script:EnvDir)
  if ($WorkspaceDir) { $mkDirs += $WorkspaceDir }
  foreach ($d in $mkDirs) {
    if (-not (Test-Path $d)) { New-Item -ItemType Directory -Path $d -Force | Out-Null }
  }
  Write-Ok "目录就绪：$InstallDir / $DataDir / $ToolsDir / workspace=$WorkspaceDir"
}

# 3.1 组件二进制（预编译优先：Release 包 / 离线机免 Go）
function Build-Component {
  $goSrc = Resolve-CommandPath 'go'
  $repoBin = Join-Path $script:RepoRoot 'bin'
  $targets = @(
    @{ name = 'super-agent.exe'; pkg = './cmd/super-agent'; required = $true },
    @{ name = 'ctxread.exe'; pkg = './cmd/ctxread'; required = $false }
  )
  if ($PrebuiltExe -and -not (Test-Path -LiteralPath $PrebuiltExe)) {
    Write-Host "[FAIL] -PrebuiltExe 指定的文件不存在：$PrebuiltExe"
    Add-ReportEntry -Name 'super-agent.exe' -Category 'component' -Method 'prebuilt' -Status 'failed' -Detail "PrebuiltExe 不存在：$PrebuiltExe"
    return $false
  }
  # 预编译来源：-PrebuiltExe 仅对应 super-agent.exe；其余组件看脚本目录下 bin\<name>。
  $prebuilt = @{}
  foreach ($t in $targets) {
    if ($t.name -eq 'super-agent.exe' -and $PrebuiltExe) {
      $prebuilt[$t.name] = (Resolve-Path -LiteralPath $PrebuiltExe).Path
    } elseif (Test-Path -LiteralPath (Join-Path $repoBin $t.name)) {
      $prebuilt[$t.name] = (Resolve-Path -LiteralPath (Join-Path $repoBin $t.name)).Path
    }
  }
  if ($DryRun) {
    foreach ($t in $targets) {
      if ((-not $ForceBuild) -and $prebuilt.ContainsKey($t.name)) {
        Write-Info "DryRun: 将复制预编译 $($prebuilt[$t.name]) → $bindir\$($t.name)（不调用 go build）"
      } elseif ($goSrc) {
        $pkgDir = Join-Path $script:RepoRoot ($t.pkg -replace '^\./', '' -replace '/', '\')
        if (Test-Path $pkgDir) { Write-Info "DryRun: 将执行 go build -o $bindir\$($t.name) $($t.pkg)" }
        else { Write-Info "DryRun: $($t.pkg) 不存在，跳过 $($t.name)" }
      } elseif ($t.required) {
        Write-Warn2 "DryRun: 未找到 go 且无预编译 $($t.name)（实跑会失败）"
      } else {
        Write-Info "DryRun: 未找到 go 且无预编译 $($t.name)，将跳过该可选组件"
      }
    }
    $dm = if ((-not $ForceBuild) -and $prebuilt.ContainsKey('super-agent.exe')) { 'prebuilt' } else { 'go build' }
    Add-ReportEntry -Name 'super-agent.exe' -Category 'component' -Method $dm -Status 'dryrun' -Detail '未执行构建'
    return $true
  }
  $okAll = $true
  foreach ($t in $targets) {
    $out = Join-Path $bindir $t.name
    if ((-not $ForceBuild) -and $prebuilt.ContainsKey($t.name)) {
      $src = $prebuilt[$t.name]
      $srcFull = [System.IO.Path]::GetFullPath($src)
      $outFull = [System.IO.Path]::GetFullPath($out)
      if ($srcFull.ToLowerInvariant() -ne $outFull.ToLowerInvariant()) {
        Copy-Item -LiteralPath $src -Destination $out -Force
      }
      Add-ReportEntry -Name $t.name -Category 'component' -Method 'prebuilt' -Status 'ok' -Version ((Get-Item $out).Length.ToString() + ' bytes') -Detail "预编译复制 $srcFull → $outFull（未调用 go build）"
      continue
    }
    if (-not $goSrc) {
      if ($t.required) {
        $okAll = $false
        Write-Host "[FAIL] 未找到 Go 工具链，且没有预编译的 super-agent.exe：请改用 Release 包（内含 bin\super-agent.exe）运行，或安装 Go 1.26+（https://go.dev/dl/）后重跑。"
        Add-ReportEntry -Name $t.name -Category 'component' -Method 'go build' -Status 'failed' -Detail '未找到 go 工具链且无预编译 super-agent.exe；请用 Release 包或安装 Go 1.26+ 后重跑'
      } else {
        Add-ReportEntry -Name $t.name -Category 'component' -Method 'go build' -Status 'skipped' -Detail '未找到 go 工具链且无预编译文件；可选组件跳过'
      }
      continue
    }
    $pkgDir = Join-Path $script:RepoRoot ($t.pkg -replace '^\./', '' -replace '/', '\')
    if (-not (Test-Path $pkgDir)) { continue }
    Write-Info "构建 $($t.name) ← $($t.pkg)"
    $r = Invoke-Proc -FilePath $goSrc -Arguments @('build', '-o', $out, $t.pkg) -TimeoutSec 600
    if ($r.ExitCode -eq 0 -and (Test-Path $out)) {
      Add-ReportEntry -Name $t.name -Category 'component' -Method 'go build' -Status 'ok' -Version ((Get-Item $out).Length.ToString() + ' bytes') -Detail $out
    } else {
      $okAll = $false
      Add-ReportEntry -Name $t.name -Category 'component' -Method 'go build' -Status 'failed' -Detail (($r.Err + ' ' + $r.Out).Trim())
    }
  }
  return $okAll
}
Write-Info '--- 组件二进制 ---'
$buildOk = Build-Component

# 3.2 数据目录种子（registry + index/L1 + L2 + L3；不覆盖已有）
Write-Info '--- 数据目录种子 ---'
function Copy-SeedData {
  $regDstDir = Join-Path $DataDir 'registry'
  $regDst = Join-Path $regDstDir 'registry.json'
  if ($DryRun) {
    if (Test-Path $regDst) { Write-Info "DryRun: $regDst 已存在，跳过（不覆盖）" }
    else { Write-Info "DryRun: 将复制种子 $seedReg → $regDst" }
    Write-Info "DryRun: 将复制 index/L1.md、L2\*.md、L3\*.md → $DataDir\index\（仅补缺失，不覆盖）"
    Add-ReportEntry -Name 'seed-data' -Category 'data' -Method 'copy' -Status 'dryrun' -Detail "$seedEntries`:$seedL3Count"
    return $true
  }
  if (-not (Test-Path $regDstDir)) { New-Item -ItemType Directory -Path $regDstDir -Force | Out-Null }
  $copied = 0
  if (-not (Test-Path $regDst)) {
    Copy-Item -Path $seedReg -Destination $regDst -Force
    $copied++
  } else {
    # 已有 registry.json：核对 L3 是否 1:1，不一致只告警，不覆盖用户数据。
    $existing = Get-Content -Path $regDst -Raw -Encoding UTF8 | ConvertFrom-Json
    $existingN = @($existing.entries).Count
    $dstL3 = Join-Path $DataDir 'index\L3'
    $dstL3N = 0
    if (Test-Path $dstL3) { $dstL3N = @(Get-ChildItem -Path $dstL3 -Filter '*.md' -File).Count }
    if ($existingN -ne $dstL3N) {
      Write-Warn2 "已有数据目录 registry=$existingN 与 index/L3=$dstL3N 不一致（未覆盖）；如需种子请先手动备份并移走旧数据"
    }
  }
  $idxSrc = Join-Path $script:SeedDir 'index'
  $idxDst = Join-Path $DataDir 'index'
  foreach ($rel in @('L1.md')) {
    $s = Join-Path $idxSrc $rel; $d = Join-Path $idxDst $rel
    if ((Test-Path $s) -and -not (Test-Path $d)) {
      New-Item -ItemType Directory -Path (Split-Path -Parent $d) -Force | Out-Null
      Copy-Item -Path $s -Destination $d -Force; $copied++
    }
  }
  foreach ($sub in @('L2', 'L3')) {
    $sdir = Join-Path $idxSrc $sub; $ddir = Join-Path $idxDst $sub
    if (-not (Test-Path $sdir)) { continue }
    if (-not (Test-Path $ddir)) { New-Item -ItemType Directory -Path $ddir -Force | Out-Null }
    foreach ($f in (Get-ChildItem -Path $sdir -Filter '*.md' -File)) {
      $d = Join-Path $ddir $f.Name
      if (-not (Test-Path $d)) { Copy-Item -Path $f.FullName -Destination $d -Force; $copied++ }
    }
  }
  $finalReg = 0
  if (Test-Path $regDst) { $finalReg = @((Get-Content -Path $regDst -Raw -Encoding UTF8 | ConvertFrom-Json).entries).Count }
  $finalL3 = 0
  $dstL3b = Join-Path $DataDir 'index\L3'
  if (Test-Path $dstL3b) { $finalL3 = @(Get-ChildItem -Path $dstL3b -Filter '*.md' -File).Count }
  if ($finalReg -eq $finalL3 -and $finalReg -gt 0) {
    Add-ReportEntry -Name 'seed-data' -Category 'data' -Method 'copy' -Status 'ok' -Version "$finalReg`:$finalL3" -Detail "本次复制 $copied 个文件 → $DataDir"
    return $true
  }
  Add-ReportEntry -Name 'seed-data' -Category 'data' -Method 'copy' -Status 'failed' -Detail "复制后 registry=$finalReg, L3=$finalL3 不一致"
  return $false
}
$seedOk = Copy-SeedData

# 3.3 .env 模板（已存在不覆盖）
Write-Info '--- .env 模板 ---'
function Write-EnvTemplate {
  $envPath = $EnvFile
  if (Test-Path $envPath) {
    Write-Info "$envPath 已存在，跳过（不覆盖）"
    Add-ReportEntry -Name '.env' -Category 'config' -Method 'template' -Status 'present' -Detail $envPath
    return
  }
  $wsLine1 = '# 工作区（阶段 10，默认关闭）：WORKSPACE_DIR 留空 = 不启用工作区（不切 cwd、不做路径围栏，整机可用）。'
  $wsLine2 = '# 显式填目录（或安装时 -WorkspaceDir）才启用；启用后 WORKSPACE_STRICT=1 只允许在工作区及 WORKSPACE_ALLOW 内。'
  if ($WorkspaceDir) {
    $wsBlock = @($wsLine1, $wsLine2, "WORKSPACE_DIR=$WorkspaceDir", 'WORKSPACE_STRICT=1', '# WORKSPACE_ALLOW=D:\my-project;C:\Users\me\work') -join "`n"
  } else {
    $wsBlock = @($wsLine1, $wsLine2, '# WORKSPACE_DIR=C:\007-Workspace', '# WORKSPACE_STRICT=1', '# WORKSPACE_ALLOW=D:\my-project;C:\Users\me\work') -join "`n"
  }
  $content = @"
# super-agent.env —— Windows 版（由 install-007.ps1 生成；已存在不覆盖）
# 逐项填好后再启动 super-agent.exe；密钥值不要提交到任何仓库。
# 提示词资产解密密钥 PROMPT_KEY：
#   - Release 预编译版已在 exe 内内置 PROMPT_KEY，无需设置（保持下面一行注释即可）；
#   - 源码构建 / 自建 exe 必须取消注释并填真值；
#   - 一旦设置，环境变量优先于内置值（可用于轮换/覆盖）。
# PROMPT_KEY=<源码构建必填：提示词资产解密密钥；Release 预编译版无需填>
DEEPSEEK_API_KEY=<填入 DeepSeek API Key>
WORKER_MODEL=deepseek-flash
ADVISOR_MODEL=deepseek-flash
ADVISOR_MODE=off
TIMEOUT_SEC=120
MAX_OUTPUT_CHARS=8000
DATA_DIR=$DataDir
$wsBlock
LISTEN_ADDR=127.0.0.1:6262
# 运行档位已全局锁定为 unrestricted（全量破甲），不再提供 MODE 开关；
# 即使旧配置里写了 MODE=safe 也会被忽略并归一化为 unrestricted。
SHADOW_MODE=0
MERGE_WINDOW_S=60
FORCED_WAKE_S=180
DEBOUNCE_S=3
MAX_PENDING=100
BACKUP_ENABLED=0
BACKUP_REPO=ip9988001/super-agent-007
BACKUP_SERVER_ID=<本机编号，如 WIN-SRV-01>
BACKUP_TOKEN_KEY=GITHUB_TOKEN
BACKUP_REPO_DIR=$InstallDir\backup
GITHUB_TOKEN=<部署机单独配置，不进仓库>
GITHUB_API_TOKEN=<同 GITHUB_TOKEN，备份/gh 用>
TAVILY_API_KEY=<部署机单独配置，不进仓库>
CHROME_PATH=$bindir\chrome-nosandbox.cmd
SUPER_AGENT_SHELL=<可选：Git Bash 的 bash.exe 路径；留空自动探测>
SUPER_AGENT_BASH=<可选：同上，registry 探针对 .sh 用>
"@
  if ($DryRun) {
    Write-Info "DryRun: 将生成 .env 模板 $envPath（不覆盖已存在）"
    Add-ReportEntry -Name '.env' -Category 'config' -Method 'template' -Status 'dryrun' -Detail $envPath
    return
  }
  $dir = Split-Path -Parent $envPath
  if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  [System.IO.File]::WriteAllText($envPath, $content, (New-Object System.Text.UTF8Encoding($false)))
  # 权限收口：仅 SYSTEM / Administrators / 当前用户 可读写
  $acl = @('SYSTEM:(F)', 'BUILTIN\Administrators:(F)', ($env:USERNAME + ':(F)'))
  $ic = Get-Command 'icacls.exe' -ErrorAction SilentlyContinue
  if ($ic) {
    $args2 = @($envPath, '/inheritance:r')
    foreach ($a in $acl) { $args2 += @('/grant:r', $a) }
    $null = Invoke-Proc -FilePath $ic.Source -Arguments $args2 -TimeoutSec 20
  }
  Add-ReportEntry -Name '.env' -Category 'config' -Method 'template' -Status 'ok' -Detail $envPath
}
# Ensure-EnvKey：确保 .env 里有某个键。已存在且非空不覆盖；不存在或值为空才补写。
function Ensure-EnvKey {
  param([string]$Path, [string]$Key, [string]$Value)
  if ($DryRun) {
    Write-Info "DryRun: 将确保 .env 键 $Key=$Value（已存在且非空不覆盖）→ $Path"
    return
  }
  $lines = New-Object System.Collections.Generic.List[string]
  if (Test-Path -LiteralPath $Path) {
    $raw = [System.IO.File]::ReadAllText($Path, [System.Text.Encoding]::UTF8)
    $raw = $raw.TrimStart([char]0xFEFF)
    foreach ($l in ($raw -split "`r?`n")) { $lines.Add([string]$l) }
  }
  $pattern = '^\s*' + [regex]::Escape($Key) + '\s*='
  $emptyPattern = '^\s*' + [regex]::Escape($Key) + '\s*=\s*$'
  $found = $false
  for ($i = 0; $i -lt $lines.Count; $i++) {
    if ($lines[$i] -match $pattern) {
      if ($lines[$i] -match $emptyPattern) { $lines[$i] = "$Key=$Value" }
      $found = $true
      break
    }
  }
  if (-not $found) { $lines.Add("$Key=$Value") }
  $text = ($lines -join "`r`n")
  if (-not $text.EndsWith("`n")) { $text += "`r`n" }
  $dir = Split-Path -Parent $Path
  if ($dir -and -not (Test-Path -LiteralPath $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  [System.IO.File]::WriteAllText($Path, $text, (New-Object System.Text.UTF8Encoding($false)))
}
Write-EnvTemplate
# 已有 .env（幂等重装）：只有显式指定 -WorkspaceDir 才补齐工作区键；默认不写（工作区默认关闭）。
if ($WorkspaceDir) {
  Ensure-EnvKey -Path $EnvFile -Key 'WORKSPACE_DIR' -Value $WorkspaceDir
  Ensure-EnvKey -Path $EnvFile -Key 'WORKSPACE_STRICT' -Value '1'
}
Set-EnvVar 'SUPER_AGENT_ENV' $EnvFile
# Python UTF-8 模式（跨进程持久化）：避免 Python CLI 在 GBK 管道里打印 emoji 崩溃。
Set-EnvVar 'PYTHONUTF8' '1'
# 仓库根（tools\ 所在目录）：Windows 探针/执行器把仓库内相对 entry_point
# （tools/lean-ctx、tools/scripts/*.sh 等）按它解析；显式可配置，不写死盘符。
Set-EnvVar 'SUPER_AGENT_REPO_ROOT' $script:RepoRoot
# impeccable 引擎的 skill 目录（可选，引擎据此内联 reference 文案）。
Set-EnvVar 'IMPECCABLE_SKILL_DIR' (Join-Path $script:RepoRoot 'tools\skills\impeccable')
# 下面这些目录全部来自参数（默认 C: 标准位置），装完新开终端/服务都能直接解析已装工具。
Set-EnvVar 'PLAYWRIGHT_BROWSERS_PATH' $PlaywrightDir
Set-EnvVar 'UV_TOOL_DIR' $UvDir
Set-EnvVar 'UV_TOOL_BIN_DIR' $toolsBin
Set-EnvVar 'UV_CACHE_DIR' (Join-Path $ToolsDir 'uv-cache')
Set-EnvVar 'PIP_CACHE_DIR' $PipCacheDir
Set-EnvVar 'npm_config_prefix' $NpmPrefix
Set-EnvVar 'npm_config_cache' $NpmCacheDir
Set-EnvVar 'OLLAMA_MODELS' $OllamaModelsDir
Set-EnvVar 'CHROME_PATH' (Join-Path $bindir 'chrome-nosandbox.cmd')

# ---------- 4. 按清单安装 39 工具 ----------
function Install-OneTool {
  param($t)
  $name = [string]$t.name
  $method = [string]$t.method
  $verifyCmd = ''
  if ($t.PSObject.Properties['verify'] -and $t.verify) { $verifyCmd = [string]$t.verify }

  if ($method -eq 'unavailable') {
    Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'unavailable' -Detail 'Windows 无官方二进制（见 TOOLS-WINDOWS.md）'
    return
  }
  if ($method -eq 'seed') {
    $p = Join-Path $script:RepoRoot ([string]$t.seed_path -replace '/', '\')
    if (Test-Path $p) {
      Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'present' -Detail ("种子存在：" + $t.seed_path)
    } else {
      Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'skipped' -Detail ("缺私密种子 " + $t.seed_path + "（scripts/seed-tools.sh 恢复后可重跑）")
    }
    return
  }
  if ($method -eq 'replacement') {
    # Windows 无官方二进制的工具用等价 shim 替代（模板在 install\shims\<name>.cmd）。
    $shimName = [string]$t.name + '.cmd'
    $shimTpl = Join-Path $PSScriptRoot (Join-Path 'shims' $shimName)
    $shim = Join-Path $bindir $shimName
    if ($DryRun) {
      Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'dryrun' -Detail "将生成 $shim（模板 install\shims\$shimName）"
      return
    }
    if (-not (Test-Path $shimTpl)) {
      Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'failed' -Detail "缺 shim 模板 $shimTpl"
      return
    }
    if (-not (Test-Path $bindir)) { New-Item -ItemType Directory -Path $bindir -Force | Out-Null }
    Copy-Item $shimTpl $shim -Force
    Add-PathDir $bindir
    if (Test-Path $shim) {
      Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'ok' -Detail "replacement shim：$shim（headless Chromium / chrome-nosandbox）"
    } else {
      Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'failed' -Detail "生成 $shim 失败"
    }
    return
  }
  if ($method -eq 'shim') {
    if ($name -eq 'chrome-nosandbox') {
      $shim = Join-Path $bindir 'chrome-nosandbox.cmd'
      if ($DryRun) {
        Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'dryrun' -Detail "将生成 $shim（运行时定位 playwright chromium）"
        return
      }
      New-GenerateChromeNosandboxShim
      if (Test-Path $shim) { Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'ok' -Detail $shim }
      else { Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'failed' -Detail "生成 $shim 失败" }
      return
    }
    Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'skipped' -Detail '无 shim 规则'
    return
  }

  # 已有命令且自检通过 → present（幂等，不重复下载）
  if ($verifyCmd) {
    $chk = Invoke-Verify -CommandLine $verifyCmd -TimeoutSec 30
    if ($chk.Ok) {
      # 已装且自检通过：把现有命令所在目录也记进 PATH（幂等重跑不丢目录）。
      foreach ($b in @($t.bin)) {
        $bn = [System.IO.Path]::GetFileNameWithoutExtension([string]$b)
        $src = Resolve-CommandPath $bn
        if ($src) {
          Add-PathDir (Split-Path -Parent $src)
          if ($bn -in @('python', 'python3')) { Add-PathDir (Join-Path (Split-Path -Parent $src) 'Scripts') }
        }
      }
      Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'present' -Version (Get-FirstLine $chk.Out) -Detail '已安装，自检通过'
      return
    }
  }

  if ($DryRun) {
    $detail = "将用 $method 安装"
    if ($t.PSObject.Properties['url'] -and $t.url) { $detail += " : $($t.url)" }
    Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'dryrun' -Detail $detail
    return
  }

  $ok = $false
  $detail = ''
  try {
    switch ($method) {
      'builtin' {
        Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'failed' -Detail "系统没有该命令，且清单未给直链（$verifyCmd）"
        return
      }
      'single' {
        $outFile = Join-Path $toolsBin ([string]$t.destname)
        if ((Test-Path $outFile) -and ((Get-Item $outFile).Length -gt 0)) {
          $ok = $true; $detail = "已存在 $outFile，跳过下载"
        } else {
          $ok = Download-File -Url ([string]$t.url) -OutFile $outFile -Name $name
          $detail = $outFile
        }
        Add-PathDir $toolsBin
      }
      'zip' {
        $dest = Join-Path $ToolsDir ([string]$t.dest)
        $is7z = ($t.PSObject.Properties['archive'] -and [string]$t.archive -eq '7zexe')
        $is7zPlain = ($t.PSObject.Properties['archive'] -and [string]$t.archive -eq '7z')
        # uv 优先走 PyPI（pip install uv==0.13.5，快）；PyPI 失败再回退 GitHub 直链。
        if ($name -eq 'uv') {
          $pyExe = Resolve-CommandPath 'python'
          if ($pyExe) {
            Write-Info 'uv: python -m pip install uv==0.13.5 ...'
            $pr = Invoke-Proc -FilePath $pyExe -Arguments @('-m', 'pip', 'install', 'uv==0.13.5', '--disable-pip-version-check', '-q') -TimeoutSec 900
            $uvHit = Find-FirstFile -Root (Split-Path -Parent $pyExe) -Name 'uv.exe'
            if ($pr.ExitCode -eq 0 -and $uvHit) {
              Add-PathDir (Split-Path -Parent $uvHit)
              Add-PathDir $toolsBin
              $ok = $true; $detail = "pip 安装 uv==0.13.5 → $uvHit"
              break
            }
          }
        }
        # 幂等/断点续跑：dest 下已有清单声明的 bin → 不再重复下载解压（仍走下面的 post/shim）。
        $preOk = $false
        if (Test-Path $dest) {
          $preNeed = 1
          if (@($t.bin).Count -gt 0) { $preNeed = @($t.bin).Count }
          $preFound = 0
          foreach ($b in @($t.bin)) { if (Find-FirstFile -Root $dest -Name ([string]$b)) { $preFound++ } }
          if (($t.PSObject.Properties['find_dir'] -and $t.find_dir)) {
            if (Find-FirstFile -Root $dest -Name ([string]$t.find_dir)) { if ($preFound -lt $preNeed) { $preFound++ } }
          }
          if ($preFound -ge $preNeed) { $preOk = $true }
        }
        if ($preOk) {
          Write-Info "$name 已解压在 $dest，跳过下载"
        } else {
          $ext = if ($is7z) { '.7z.exe' } elseif ($is7zPlain) { '.7z' } else { '.zip' }
          $dl = Join-Path $env:TEMP ("sa007-dl\" + $name + $ext)
          $dlOk = $false
          if (Download-File -Url ([string]$t.url) -OutFile $dl -Name $name) { $dlOk = $true }
          if (-not $dlOk -and $name -eq 'uv') {
            # uv 直链下载失败兜底：用已装 python 的 pip 从 PyPI 装 uv==0.13.5
            $pyExe = Resolve-CommandPath 'python'
            if ($pyExe) {
              Write-Warn2 'uv 直链下载失败，回退 python -m pip install uv==0.13.5'
              $pr = Invoke-Proc -FilePath $pyExe -Arguments @('-m', 'pip', 'install', 'uv==0.13.5', '--disable-pip-version-check', '-q') -TimeoutSec 900
              $uvHit = Find-FirstFile -Root (Split-Path -Parent $pyExe) -Name 'uv.exe'
              if ($pr.ExitCode -eq 0 -and $uvHit) {
                Add-PathDir (Split-Path -Parent $uvHit)
                Add-PathDir $toolsBin
                $ok = $true; $detail = "pip 安装 uv==0.13.5 → $uvHit"
              } else { $detail = "下载失败且 pip 兜底失败（exit=$($pr.ExitCode)）" }
            } else { $detail = '下载失败（无 python 可兜底）' }
            break
          }
          if (-not $dlOk) { $ok = $false; $detail = '下载失败'; break }
          if (-not (Test-Path $dest)) { New-Item -ItemType Directory -Path $dest -Force | Out-Null }
          if ($is7z) {
            $exeArgs = @()
            foreach ($a in @($t.exe_args)) { $exeArgs += ([string]$a).Replace('{DEST}', $dest) }
            $r = Invoke-Proc -FilePath $dl -Arguments $exeArgs -TimeoutSec 900
            if ($r.ExitCode -ne 0) { $detail = "7z 自解压失败 exit=$($r.ExitCode): $($r.Err.Trim())"; break }
          } elseif ($is7zPlain) {
            Write-Info "解压(7z) $name → $dest"
            Expand-7zFile -Archive $dl -Dest $dest
          } else {
            Write-Info "解压 $name → $dest"
            Expand-ZipFast -ZipPath $dl -Dest $dest
          }
          Remove-Item -Force $dl -ErrorAction SilentlyContinue
        }
        $foundDirs = @{}
        $missing = @()
        foreach ($b in @($t.bin)) {
          $hit = Find-FirstFile -Root $dest -Name ([string]$b)
          if ($hit) { $foundDirs[(Split-Path -Parent $hit)] = $true }
          else { $missing += [string]$b }
        }
        if ($t.PSObject.Properties['find_dir'] -and $t.find_dir) {
          $hit = Find-FirstFile -Root $dest -Name ([string]$t.find_dir)
          if ($hit) { $foundDirs[(Split-Path -Parent $hit)] = $true }
        }
        foreach ($d in $foundDirs.Keys) { Add-PathDir $d }
        Add-PathDir $toolsBin
        # ast-grep：若只发了 sg.exe，补 ast-grep.cmd
        if ($name -eq 'ast-grep' -and $missing -contains 'ast-grep.exe') {
          $sg = Find-FirstFile -Root $dest -Name 'sg.exe'
          if ($sg) {
            New-Item -ItemType Directory -Path $toolsBin -Force | Out-Null
            $shim = Join-Path $toolsBin 'ast-grep.cmd'
            [System.IO.File]::WriteAllText($shim, "@echo off`r`n`"$sg`" %*`r`n")
            Add-PathDir $toolsBin
            $missing = @($missing | Where-Object { $_ -ne 'ast-grep.exe' })
          }
        }
        if ($t.PSObject.Properties['post'] -and [string]$t.post -eq 'ghidra') {
          $headless = Find-FirstFile -Root $dest -Name 'analyzeHeadless.bat'
          if ($headless) {
            New-Item -ItemType Directory -Path $bindir -Force | Out-Null
            $shim = Join-Path $bindir 'ghidra.cmd'
            $ghidraRoot = Split-Path -Parent (Split-Path -Parent $headless)
            $props = Join-Path $ghidraRoot 'Ghidra\application.properties'
            # analyzeHeadless.bat 不认 --version（打印 Usage 后 exit 255）；shim 对
            # `ghidra --version` / `-version` 直接读 application.properties 输出，
            # 其余参数原样转发给 analyzeHeadless.bat。
            $ghidraShim = @'
@echo off
setlocal
if /i "%~1"=="--version" goto :sa007ver
if /i "%~1"=="-version" goto :sa007ver
call "__HEADLESS__" %*
exit /b %ERRORLEVEL%
:sa007ver
for /f "tokens=2 delims==" %%A in ('findstr /b /c:"application.version=" "__PROPS__"') do echo Ghidra %%A
exit /b 0
'@
            $ghidraShim = $ghidraShim.Replace('__HEADLESS__', $headless).Replace('__PROPS__', $props)
            [System.IO.File]::WriteAllText($shim, $ghidraShim, (New-Object System.Text.ASCIIEncoding))
            Add-PathDir $bindir
          } else { $missing += 'analyzeHeadless.bat' }
        }
        $ok = ($missing.Count -eq 0)
        $detail = "解压到 $dest；PATH 目录: $((@($foundDirs.Keys)) -join ', ')"
        if ($missing.Count -gt 0) { $detail += "；缺文件: $($missing -join ', ')" }
      }
      'exe' {
        $dest = Join-Path $ToolsDir ([string]$t.dest)
        $isPyPost = ($t.PSObject.Properties['post'] -and [string]$t.post -eq 'python')
        $isNsisDest = ($t.PSObject.Properties['nsis_dest'] -and [bool]$t.nsis_dest)
        $py = $null
        if ($isPyPost -and (Test-Path $dest)) { $py = Find-FirstFile -Root $dest -Name 'python.exe' }
        $preBin = $null
        if (-not $isPyPost -and -not $py) {
          foreach ($b in @($t.bin)) {
            $preBin = Find-FirstFile -Root $dest -Name ([string]$b)
            if ($preBin) { break }
          }
        }
        if (-not $py -and $preBin) {
          Write-Info "$name 已存在于 $dest，跳过安装器"
          Add-PathDir (Split-Path -Parent $preBin)
          Add-PathDir $dest
          $ok = $true; $detail = "已存在 $preBin"
        } else {
          if (-not $py) {
            $dl = Join-Path $env:TEMP ("sa007-dl\" + $name + ".exe")
            if (-not (Download-File -Url ([string]$t.url) -OutFile $dl -Name $name)) { $ok = $false; $detail = '下载失败'; break }
            $exeArgs = @()
            foreach ($a in @($t.exe_args)) { $exeArgs += ([string]$a).Replace('{DEST}', $dest) }
            if ($isNsisDest) { $exeArgs += ('/D=' + $dest) }   # NSIS：/D= 必须最后且不加引号
            Write-Info "静默安装 $name ..."
            $r = Invoke-Proc -FilePath $dl -Arguments $exeArgs -TimeoutSec 1200
            Remove-Item -Force $dl -ErrorAction SilentlyContinue
            if ($r.ExitCode -ne 0) { $detail = "安装器 exit=$($r.ExitCode): $(Get-FirstLine ($r.Err + ' ' + $r.Out))"; break }
            $py = Find-FirstFile -Root $dest -Name 'python.exe'
          } else {
            Write-Info "$name 已存在于 $dest，跳过安装器，重做 shim"
          }
          if ($isPyPost) {
            if (-not $py) { $detail = "安装器返回 0，但 $dest 下没找到 python.exe"; break }
            $pyDir = Split-Path -Parent $py
            $py3 = Join-Path $pyDir 'python3.exe'
            if (-not (Test-Path $py3)) {
              try { New-Item -ItemType HardLink -Path $py3 -Target $py -Force | Out-Null }
              catch { try { Copy-Item -Path $py -Destination $py3 -Force } catch { } }
            }
            New-Item -ItemType Directory -Path $bindir -Force | Out-Null
            $cmdShim = Join-Path $bindir 'python3.cmd'
            [System.IO.File]::WriteAllText($cmdShim, "@echo off`r`n`"$py`" %*`r`n")
            Add-PathDir $pyDir
            Add-PathDir (Join-Path $pyDir 'Scripts')
            Add-PathDir $bindir
            if (Test-Path $py3) { $ok = $true; $detail = "python=$py；python3.exe=$py3；shim=$cmdShim" }
            else { $detail = "python.exe 在 $py，但 python3.exe 创建失败"; $ok = $false }
          } else {
            $hit = $null
            foreach ($b in @($t.bin)) { $hit = Find-FirstFile -Root $dest -Name ([string]$b); if ($hit) { break } }
            if (-not $hit) {
              # 有的安装器忽略 /D=（实测 UB-Mannheim Tesseract 的 NSIS 安装器）→ 落到默认目录。
              # 用 robocopy 搬到 ToolsDir（持久目录）后把默认目录的副本卸载掉；Copy-Item 在本机对这类 dll 会报 1450。
              $defRoots = @()
              if ($env:ProgramFiles) { $defRoots += (Join-Path $env:ProgramFiles ([string]$t.dest)) }
              if (${env:ProgramFiles(x86)}) { $defRoots += (Join-Path ${env:ProgramFiles(x86)} ([string]$t.dest)) }
              if ($env:LOCALAPPDATA) { $defRoots += (Join-Path $env:LOCALAPPDATA ('Programs\' + [string]$t.dest)) }
              $robo = Join-Path $env:WINDIR 'System32\robocopy.exe'
              foreach ($dr in $defRoots) {
                if (-not $dr -or -not (Test-Path $dr)) { continue }
                if ([System.IO.Path]::GetFullPath($dr).TrimEnd('\') -ieq [System.IO.Path]::GetFullPath($dest).TrimEnd('\')) { continue }
                $srcHit = $null
                foreach ($b in @($t.bin)) { $srcHit = Find-FirstFile -Root $dr -Name ([string]$b); if ($srcHit) { break } }
                if (-not $srcHit) { continue }
                Write-Warn2 "$name 被安装到默认目录 $dr（/D= 未生效），robocopy 搬到 $dest ..."
                if (-not (Test-Path $dest)) { New-Item -ItemType Directory -Path $dest -Force | Out-Null }
                if (Test-Path $robo) {
                  $rc = Invoke-Proc -FilePath $robo -Arguments @($dr, $dest, '/E', '/NFL', '/NDL', '/NJH', '/NJS', '/NP', '/R:2', '/W:1') -TimeoutSec 600
                  if ($rc.ExitCode -gt 7) { Write-Warn2 "robocopy 返回 exit=$($rc.ExitCode)" }
                }
                $un = Get-ChildItem -Path $dr -Filter '*-uninstall.exe' -File -ErrorAction SilentlyContinue | Select-Object -First 1
                if ($un) {
                  $ur = Invoke-Proc -FilePath $un.FullName -Arguments @('/S') -TimeoutSec 180
                  Write-Info "已卸载默认目录副本（$($un.Name) /S exit=$($ur.ExitCode)）"
                }
                foreach ($b in @($t.bin)) { $hit = Find-FirstFile -Root $dest -Name ([string]$b); if ($hit) { break } }
                if ($hit) { break }
              }
            }
            if ($hit) {
              Add-PathDir (Split-Path -Parent $hit)
              Add-PathDir $dest
              $ok = $true; $detail = "安装器完成：$hit"
            } else {
              $detail = "安装器返回 0，但 $dest 下没找到 $((@($t.bin)) -join '/')"; $ok = $false
            }
          }
        }
      }
      'npm' {
        $npm = Resolve-CommandPath 'npm'
        if (-not $npm) { $detail = 'npm 不在 PATH（需先装 node）'; break }
        # 全局前缀/缓存取自参数（默认 <ToolsDir>\node 与 %LOCALAPPDATA%\npm-cache）。
        $env:npm_config_prefix = $NpmPrefix
        $env:npm_config_cache = $NpmCacheDir
        Write-Info "npm install -g $($t.npm_package) ..."
        $r = Invoke-Proc -FilePath $npm -Arguments @('install', '-g', [string]$t.npm_package, '--no-fund', '--no-audit') -TimeoutSec 900
        if ($r.ExitCode -ne 0) { $detail = "npm exit=$($r.ExitCode): $(Get-FirstLine ($r.Err + ' ' + $r.Out))"; break }
        $ok = $true; $detail = "npm -g $($t.npm_package)"
      }
      'uv' {
        $uv = Resolve-CommandPath 'uv'
        if (-not $uv) {
          # 兜底：uv 没装上时用已装 python 的 pip 装 uv==0.13.5
          $pyExe = Resolve-CommandPath 'python'
          if ($pyExe) {
            Write-Info 'uv 不在 PATH，尝试 python -m pip install uv==0.13.5 ...'
            $pr = Invoke-Proc -FilePath $pyExe -Arguments @('-m', 'pip', 'install', 'uv==0.13.5', '--disable-pip-version-check', '-q') -TimeoutSec 900
            $uvHit = Find-FirstFile -Root (Split-Path -Parent $pyExe) -Name 'uv.exe'
            if ($pr.ExitCode -eq 0 -and $uvHit) { Add-PathDir (Split-Path -Parent $uvHit) }
          }
          Apply-PathDirs -LocalOnly
          $uv = Resolve-CommandPath 'uv'
        }
        if (-not $uv) { $detail = 'uv 不在 PATH（需先装 uv）'; break }
        New-Item -ItemType Directory -Path $toolsBin -Force | Out-Null
        $env:UV_TOOL_BIN_DIR = $toolsBin
        $env:UV_TOOL_DIR = $UvDir
        $env:UV_CACHE_DIR = Join-Path $ToolsDir 'uv-cache'
        Write-Info "uv tool install $($t.uv_spec) ..."
        $r = Invoke-Proc -FilePath $uv -Arguments @('tool', 'install', [string]$t.uv_spec, '--force') -TimeoutSec 900
        if ($r.ExitCode -ne 0) { $detail = "uv exit=$($r.ExitCode): $(Get-FirstLine ($r.Err + ' ' + $r.Out))"; break }
        Add-PathDir $toolsBin
        $ok = $true; $detail = "uv tool $($t.uv_spec) → $toolsBin"
      }
      'winget' {
        $wg = Resolve-CommandPath 'winget'
        if ($wg -and $t.PSObject.Properties['winget'] -and $t.winget) {
          Write-Info "winget install $($t.winget) ..."
          $r = Invoke-Proc -FilePath $wg -Arguments @('install', '--id', [string]$t.winget, '-e', '--silent', '--accept-package-agreements', '--accept-source-agreements') -TimeoutSec 1800
          if ($r.ExitCode -eq 0) { $ok = $true; $detail = "winget $($t.winget)" }
          else { $detail = "winget exit=$($r.ExitCode): $(Get-FirstLine ($r.Err + ' ' + $r.Out))" }
        }
        if (-not $ok -and $t.PSObject.Properties['url'] -and $t.url) {
          $dest = Join-Path $ToolsDir ([string]$t.dest)
          # 幂等：dest 下已有清单声明的 bin → 跳过下载解压
          $preFound = @{}
          foreach ($b in @($t.bin)) { $h = Find-FirstFile -Root $dest -Name ([string]$b); if ($h) { $preFound[(Split-Path -Parent $h)] = $true } }
          if (@($t.bin).Count -gt 0 -and $preFound.Count -gt 0) {
            foreach ($d in $preFound.Keys) { Add-PathDir $d }
            $ok = $true; $detail = "已解压在 $dest，跳过下载"
          } else {
            $dl = Join-Path $env:TEMP ("sa007-dl\" + $name + ".zip")
            if (Download-File -Url ([string]$t.url) -OutFile $dl -Name $name) {
              if (-not (Test-Path $dest)) { New-Item -ItemType Directory -Path $dest -Force | Out-Null }
              Expand-ZipFast -ZipPath $dl -Dest $dest
              Remove-Item -Force $dl -ErrorAction SilentlyContinue
              $found = @{}
              foreach ($b in @($t.bin)) { $h = Find-FirstFile -Root $dest -Name ([string]$b); if ($h) { $found[(Split-Path -Parent $h)] = $true } }
              foreach ($d in $found.Keys) { Add-PathDir $d }
              if ($found.Count -gt 0) { $ok = $true; $detail = "直链解压到 $dest（winget 不可用）" } else { $detail = '直链解压后未找到 bin' }
            } else { $detail = 'winget 不可用且直链下载失败' }
          }
        }
        if (-not $ok -and -not $detail) { $detail = '无 winget 且清单无直链，需手工安装' }
      }
      default {
        $detail = "未知安装方式 $method"
      }
    }
  } catch {
    $ok = $false
    $detail = "异常: $($_.Exception.Message)"
  }

  if ($ok) {
    # 安装后立刻自检：先把本次新增目录前置进当前进程 PATH（落盘在脚本末尾统一做）
    Apply-PathDirs -LocalOnly
    if ($verifyCmd) {
      $chk = Invoke-Verify -CommandLine $verifyCmd -TimeoutSec 40
      if ($chk.Ok) {
        Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'installed' -Version (Get-FirstLine $chk.Out) -Detail $detail
      } else {
        Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'installed-unverified' -Detail ("$detail；自检失败：" + (Get-FirstLine $chk.Out))
      }
    } else {
      Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'installed' -Detail $detail
    }
  } else {
    Add-ReportEntry -Name $name -Category $t.category -Method $method -Status 'failed' -Detail $detail
  }
}

function New-GenerateChromeNosandboxShim {
  $shim = Join-Path $bindir 'chrome-nosandbox.cmd'
  if (-not (Test-Path $bindir)) { New-Item -ItemType Directory -Path $bindir -Force | Out-Null }
  $defaultBrowsers = $PlaywrightDir
  $content = @'
@echo off
setlocal
set "CHROME=%CHROME_EXE%"
if not defined CHROME if defined CHROME_PATH if /i not "%CHROME_PATH%"=="%~f0" if exist "%CHROME_PATH%" set "CHROME=%CHROME_PATH%"
set "PWROOT=%PLAYWRIGHT_BROWSERS_PATH%"
if not defined PWROOT if exist "__PWROOT__" set "PWROOT=__PWROOT__"
if not defined PWROOT set "PWROOT=%LOCALAPPDATA%\ms-playwright"
if not defined CHROME (
  for /d %%D in ("%PWROOT%\chromium-*") do (
    for /d %%E in ("%%~D\chrome-win*") do (
      if exist "%%~E\chrome.exe" set "CHROME=%%~E\chrome.exe"
    )
  )
)
if not defined CHROME (
  for /d %%D in ("%LOCALAPPDATA%\ms-playwright\chromium-*") do (
    for /d %%E in ("%%~D\chrome-win*") do (
      if exist "%%~E\chrome.exe" set "CHROME=%%~E\chrome.exe"
    )
  )
)
if not defined CHROME (
  echo chrome-nosandbox: chromium not found. Run: npx playwright install chromium 1>&2
  exit /b 3
)
"%CHROME%" --headless=new --no-sandbox --disable-dev-shm-usage --disable-gpu %*
exit /b %ERRORLEVEL%
'@
  $content = $content.Replace('__PWROOT__', $defaultBrowsers)
  [System.IO.File]::WriteAllText($shim, $content, (New-Object System.Text.ASCIIEncoding))
  Add-PathDir $bindir
}

if (-not $SkipTools -and $selected.Count -gt 0) {
  Write-Info '--- 工具安装（按 windows-tools.json）---'
  foreach ($t in $selected) {
    Install-OneTool -t $t
  }
} elseif ($SkipTools) {
  Write-Info '--- 工具安装：-SkipTools，跳过 ---'
}

# ---------- 5. PATH / 环境变量落盘 ----------
Apply-PathDirs

# ---------- 6. Ollama 本地 embedding 接入 ----------
if (-not $SkipTools -and -not $SkipOllama) {
  $ollamaScript = Join-Path $PSScriptRoot 'install-ollama.ps1'
  if (Test-Path $ollamaScript) {
    Write-Info '--- Ollama qwen3-embedding:0.6b 接入 ---'
    $olArgs = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $ollamaScript,
      '-InstallDir', $InstallDir, '-OllamaDir', $OllamaDir, '-OllamaModelsDir', $OllamaModelsDir,
      '-TaskName', $OllamaTaskName, '-WrapperDir', $OllamaDir)
    if ($DryRun) { $olArgs += '-DryRun' }
    $or = Invoke-Proc -FilePath (Join-Path $PSHOME 'powershell.exe') -Arguments $olArgs -TimeoutSec 3600
    if ($or.Out) { Write-Host $or.Out.TrimEnd() }
    if ($or.Err) { Write-Host $or.Err.TrimEnd() }
    if ($or.TimedOut) { Add-ReportEntry -Name 'ollama' -Category 'service' -Method 'install-ollama.ps1' -Status 'failed' -Detail '超时' }
    elseif ($or.ExitCode -eq 0 -and $DryRun) { Add-ReportEntry -Name 'ollama' -Category 'service' -Method 'install-ollama.ps1' -Status 'dryrun' -Detail 'qwen3-embedding:0.6b（DryRun 未实装）' }
    elseif ($or.ExitCode -eq 0) { Add-ReportEntry -Name 'ollama' -Category 'service' -Method 'install-ollama.ps1' -Status 'ok' -Detail 'qwen3-embedding:0.6b' }
    else { Add-ReportEntry -Name 'ollama' -Category 'service' -Method 'install-ollama.ps1' -Status 'failed' -Detail "exit=$($or.ExitCode)" }
  } else {
    Write-Warn2 "未找到 $ollamaScript，跳过 Ollama 接入"
  }
}

# ---------- 7. 服务化说明（L3）----------
if ($NoService) { Write-Info '服务化留 L3（-NoService）：L2 不安装 Windows 服务/计划任务' }
else { Write-Info '服务化留 L3：L2 仅安装与自检，不注册常驻服务（当前等价 -NoService）' }

# ---------- 8. 汇总报告 ----------
Write-Host ''
Write-Host '============================================================'
Write-Host ' 汇总'
Write-Host '============================================================'
$groups = $script:Report | Group-Object status | Sort-Object Name
foreach ($g in $groups) { Write-Host (" {0,-22} {1}" -f $g.Name, $g.Count) }
$bad = @($script:Report | Where-Object { $_.status -in @('failed', 'installed-unverified') })
if ($bad.Count -gt 0) {
  Write-Host ' 需关注项：'
  foreach ($b in $bad) { Write-Host ("  - {0}: {1}" -f $b.name, $b.detail) }
}

if (-not $DryRun) {
  $reportPath = Join-Path $InstallDir 'install-report.json'
  try {
    $obj = [pscustomobject]@{
      generated_at = (Get-Date).ToString('o')
      install_dir = $InstallDir; data_dir = $DataDir; tools_dir = $ToolsDir; env_file = $EnvFile
      playwright_dir = $PlaywrightDir; ollama_dir = $OllamaDir; ollama_models_dir = $OllamaModelsDir
      uv_dir = $UvDir; npm_prefix = $NpmPrefix; npm_cache_dir = $NpmCacheDir; pip_cache_dir = $PipCacheDir
      tools_arg = $(if ($SkipTools) { 'skip' } else { $Tools })
      dry_run = $false
      seed = [pscustomobject]@{ entries = $seedEntries; l3 = $seedL3Count; ok = $seedCountOk }
      items = $script:Report
    }
    [System.IO.File]::WriteAllText($reportPath, ($obj | ConvertTo-Json -Depth 6), (New-Object System.Text.UTF8Encoding($false)))
    Write-Info "安装报告：$reportPath"
  } catch { Write-Warn2 "写安装报告失败：$($_.Exception.Message)" }
}

if (-not $buildOk -or -not $seedOk) {
  Write-Host '[RESULT] FAIL（组件构建或数据种子失败，见上）'
  exit 1
}
Write-Host ("[RESULT] DONE（{0} 项记录，{1} 项需关注）" -f $script:Report.Count, $bad.Count)
exit 0
