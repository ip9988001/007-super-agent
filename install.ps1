#requires -Version 5.1
<#
.SYNOPSIS
  install.ps1 —— 007 超级 Agent Windows 一行式安装引导（bootstrap）。

.DESCRIPTION
  两种用法：
    1) 一行式：
         irm https://raw.githubusercontent.com/ip9988001/007Agent-Win/main/install.ps1 | iex
    2) 本地运行（已拿到 install.ps1 或 Release 包）：
         powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install.ps1 -ReleaseZipPath .\007Agent-Win-win64.zip

  流程：
    1) 管理员自提权（非管理员且未 -NoElevate → 用 Start-Process -Verb RunAs 带原参数重启本脚本）
    2) 解析/下载 Release 包 007Agent-Win-win64.zip（GitHub latest API → fallback v1.0.0 固定地址），
       解压到 %TEMP%\007Agent-Win-<guid> 暂存，再部署到持久目录 <InstallDir>\repo（默认 C:\sa007\repo）。
       持久 repo 目录不随临时目录删除：计划任务 wrapper 的 cd /d、registry 里的仓库脚本
       （tools/scripts/*.sh、tools/lean-ctx 等）、SUPER_AGENT_REPO_ROOT 都指向它。
    3) 调用 <InstallDir>\repo\install-windows.ps1（自动复用包内预编译 bin\super-agent.exe，免 Go）：
       组件 → 数据种子 131:131 → .env 模板（含 WORKSPACE_DIR）→ 工具（-Tools all|core）
    4) 密钥：DEEPSEEK_API_KEY（参数 > 环境变量 > 交互输入 > 占位 sk-placeholder-set-in-webui）只写 .env；
       PROMPT_KEY 仅当显式传 -PromptKey 或环境已有才写入（Release exe 已内置，无需配置）
    5) 可选 Ollama（install\install-ollama.ps1，默认做，-SkipOllama 跳过）
    6) 可选服务/计划任务（-SkipService / -SkipTasks；计划任务显式 -WorkDir <InstallDir>\repo
       -TaskPrefix <TaskPrefix>），等 GET http://127.0.0.1:6262/ 返回 200
    7) 只清理 %TEMP% 的下载 zip/临时解压目录，保留 <InstallDir>\repo；幂等；任何一步失败打印中文错误并以非 0 退出

  密钥只写入 .env / 进程内使用，任何日志都不打印密钥值。

.PARAMETER Repo
  GitHub 仓库 "owner/repo"。默认 'ip9988001/007Agent-Win'；
  fork 或改用其它 owner 时可在调用时用 -Repo 覆盖。

.PARAMETER ReleaseZipUrl
  直接指定 Release zip 的下载地址（跳过 GitHub API 查询）。

.PARAMETER ReleaseZipPath
  本地 Release zip 路径（本地测试 / 离线安装）。给了就不联网下载。

.PARAMETER InstallDir
  组件安装目录。默认 C:\sa007。

.PARAMETER ToolsDir
  工具安装根目录。默认 C:\tools。

.PARAMETER DataDir
  数据目录。默认 %ProgramData%\super-agent\data。

.PARAMETER EnvFile
  .env 路径。默认 %ProgramData%\super-agent\.env。

.PARAMETER WorkspaceDir
  007 工作区目录。**默认空 = 不启用工作区**（不切 cwd、不做路径围栏，整机可用）。
  显式指定时透传给 install-windows.ps1 建目录并写入 .env 的 WORKSPACE_DIR
  （已有 WORKSPACE_DIR 不覆盖；WORKSPACE_STRICT 缺省补 1）。

.PARAMETER TaskPrefix
  计划任务名前缀。默认 sa007（临时隔离测试可用 t10 等，卸载时用同一前缀）。

.PARAMETER Tools
  all | core（默认 all）。透传给 install-007.ps1。

.PARAMETER SkipOllama
  跳过 Ollama + qwen3-embedding:0.6b（默认会下载 OllamaSetup.exe ≈2GB 并 pull 模型）。

.PARAMETER OllamaDir
  Ollama 安装目录。默认 %LOCALAPPDATA%\Programs\Ollama。

.PARAMETER OllamaModelsDir
  Ollama 模型目录。默认 %ProgramData%\super-agent\ollama-models。

.PARAMETER PlaywrightDir
  Playwright 浏览器目录。默认 %LOCALAPPDATA%\ms-playwright。

.PARAMETER DeepSeekApiKey
  DeepSeek API Key（写进 .env，不打印）。不给则按 环境变量 → 交互输入 → 占位 处理。

.PARAMETER PromptKey
  仅在需要覆盖 exe 内置 key（或源码构建的 exe）时使用；写进 .env，不打印。

.PARAMETER SkipKeys
  不交互询问密钥：DEEPSEEK_API_KEY 用参数/环境变量，没有就写占位 sk-placeholder-set-in-webui。

.PARAMETER SkipService
  不注册 Windows 服务（install-service.ps1）。

.PARAMETER SkipTasks
  不注册计划任务（install-tasks.ps1）。

.PARAMETER NoElevate
  不做 UAC 自提权，以当前权限安装（仅写用户级 PATH；服务/计划任务需要管理员）。

.PARAMETER Interactive
  强制交互模式（询问 DEEPSEEK_API_KEY）。与 -NonInteractive 互斥。

.PARAMETER NonInteractive
  非交互模式：不询问任何输入，缺 key 时写占位。

.PARAMETER DryRun
  只预演：本地 zip 时解压并调用 install-007.ps1 -DryRun 展示详细计划；不写 .env、不装服务/任务。

.PARAMETER Listen
  可选：覆盖监听地址（如 127.0.0.1:6262），透传给 install-service.ps1 并用于就绪探测。

.EXAMPLE
  irm https://raw.githubusercontent.com/ip9988001/007Agent-Win/main/install.ps1 | iex
  powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\install.ps1 -ReleaseZipPath .\007Agent-Win-win64.zip -Tools core -SkipOllama

.NOTES
  默认指向 ip9988001/007Agent-Win（fork 可用 -Repo 覆盖）；真实密钥不进仓库、不进日志。
#>
[CmdletBinding()]
param(
  [string]$Repo = 'ip9988001/007Agent-Win',
  [string]$ReleaseZipUrl = '',
  [string]$ReleaseZipPath = '',
  [string]$InstallDir = 'C:\sa007',
  [string]$ToolsDir = 'C:\tools',
  [string]$DataDir = '',
  [string]$EnvFile = '',
  [string]$WorkspaceDir = '',
  [string]$TaskPrefix = 'sa007',
  [ValidateSet('all', 'core')]
  [string]$Tools = 'all',
  [switch]$SkipOllama,
  [string]$OllamaDir = '',
  [string]$OllamaModelsDir = '',
  [string]$PlaywrightDir = '',
  [string]$DeepSeekApiKey = '',
  [string]$PromptKey = '',
  [switch]$SkipKeys,
  [switch]$SkipService,
  [switch]$SkipTasks,
  [switch]$NoElevate,
  [switch]$Interactive,
  [switch]$NonInteractive,
  [switch]$DryRun,
  [string]$Listen = ''
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

if ($Interactive -and $NonInteractive) {
  Write-Host '[FAIL] -Interactive 与 -NonInteractive 不能同时使用'
  exit 2
}

$script:PsExe = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
$script:SelfPath = [string]$PSCommandPath
$script:WorkDir = ''
$script:TouchedKeyNames = @()

function Write-Step([string]$msg) { Write-Host "[007] $msg" }
function Write-Ok([string]$msg) { Write-Host "[ OK ] $msg" }
function Write-Warn2([string]$msg) { Write-Host "[WARN] $msg" }
function Write-Fail([string]$msg) { Write-Host "[FAIL] $msg" }

function Test-IsAdmin {
  try {
    return ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
  } catch { return $false }
}

# 把参数还原成命令行片段（供 UAC 自提权重启用）：开关原样，字符串值加双引号并转义。
function ConvertTo-ArgumentString {
  param([hashtable]$Bound, [string[]]$Exclude = @())
  $out = @()
  foreach ($k in ($Bound.Keys | Sort-Object)) {
    if ($Exclude -contains $k) { continue }
    $v = $Bound[$k]
    if ($v -is [switch]) {
      if ($v.IsPresent) { $out += ('-' + $k) }
    } else {
      $s = [string]$v
      if ($s -eq '') { continue }
      $s = $s.Replace('"', '\"')
      $out += ('-' + $k + ' "' + $s + '"')
    }
  }
  return ($out -join ' ')
}

# 把单个参数转成原生命令行片段（带空格/引号的值加双引号；Windows 命令行反斜杠转义规则）。
function ConvertTo-NativeArg {
  param([string]$Arg)
  if ($null -eq $Arg -or $Arg -eq '') { return '""' }
  if ($Arg -notmatch '[\s"]') { return $Arg }
  $s = [regex]::Replace($Arg, '(\\*)"', '$1$1\"')
  $s = [regex]::Replace($s, '(\\+)$', '$1$1')
  return '"' + $s + '"'
}

# 子脚本统一用独立的 Windows PowerShell 5.1 进程 + -ExecutionPolicy Bypass 调用：
# 既不受当前进程执行策略影响，也能拿到可靠的退出码。子进程直接继承控制台
# （不重定向 stdout），输出边跑边显示，也不会混进本函数的返回值。
function Invoke-ChildScript {
  param([string]$ScriptPath, [string[]]$Arguments = @())
  $argv = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $ScriptPath) + $Arguments
  $argLine = (@($argv | ForEach-Object { ConvertTo-NativeArg $_ })) -join ' '
  $psi = New-Object System.Diagnostics.ProcessStartInfo
  $psi.FileName = $script:PsExe
  $psi.Arguments = $argLine
  $psi.UseShellExecute = $false
  $psi.CreateNoWindow = $false
  $p = [System.Diagnostics.Process]::Start($psi)
  $p.WaitForExit()
  return [int]$p.ExitCode
}

# 快速解压：优先 .NET ZipFile（与 install-007.ps1 同款），失败回退系统 tar.exe(bsdtar)。
function Expand-ZipCompat {
  param([string]$Zip, [string]$Dest)
  if (-not (Test-Path -LiteralPath $Dest)) { New-Item -ItemType Directory -Path $Dest -Force | Out-Null }
  try {
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [System.IO.Compression.ZipFile]::ExtractToDirectory($Zip, $Dest)
    return
  } catch {
    Write-Warn2 "ZipFile 解压失败（$($_.Exception.Message)），回退系统 tar.exe"
  }
  $tar = Join-Path $env:WINDIR 'System32\tar.exe'
  if (-not (Test-Path -LiteralPath $tar)) { throw 'ZipFile 解压失败，且系统无 tar.exe 可回退' }
  & $tar -xf $Zip -C $Dest
  if ($LASTEXITCODE -ne 0) { throw "tar.exe 解压失败（exit=$LASTEXITCODE）" }
}

# 把 Source 目录下的全部内容（含隐藏/点开头文件）复制到 Dest。
function Copy-DirContents {
  param([string]$Source, [string]$Dest)
  if (-not (Test-Path -LiteralPath $Dest)) { New-Item -ItemType Directory -Path $Dest -Force | Out-Null }
  foreach ($item in @(Get-ChildItem -LiteralPath $Source -Force)) {
    Copy-Item -LiteralPath $item.FullName -Destination (Join-Path $Dest $item.Name) -Recurse -Force
  }
}

function Find-PackageRoot {
  param([string]$Dir)
  if (Test-Path -LiteralPath (Join-Path $Dir 'install\install-007.ps1')) { return $Dir }
  $hits = @(Get-ChildItem -LiteralPath $Dir -Directory -ErrorAction SilentlyContinue |
    Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName 'install\install-007.ps1') })
  if ($hits.Count -gt 0) { return $hits[0].FullName }
  return $null
}

# ---------- .env 单键读写（只改一个键，保留其它行；值不打印） ----------
function Test-PlaceholderValue {
  param([string]$Value)
  if (-not $Value) { return $true }
  if ($Value -match '^<.*>$') { return $true }
  return $false
}

function Get-EnvFileKeyValue {
  param([string]$Path, [string]$Key)
  if (-not (Test-Path -LiteralPath $Path)) { return '' }
  $pattern = '^\s*' + [regex]::Escape($Key) + '\s*=(.*)$'
  $lines = [System.IO.File]::ReadAllLines($Path)
  foreach ($l in $lines) {
    if ($l -match $pattern) { return $Matches[1].Trim() }
  }
  return ''
}

function Set-EnvFileKey {
  param([string]$Path, [string]$Key, [string]$Value = '', [switch]$Remove)
  $dir = Split-Path -Parent $Path
  if ($dir -and -not (Test-Path -LiteralPath $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
  $lines = New-Object System.Collections.Generic.List[string]
  if (Test-Path -LiteralPath $Path) {
    $raw = [System.IO.File]::ReadAllText($Path, [System.Text.Encoding]::UTF8)
    $raw = $raw.TrimStart([char]0xFEFF)
    foreach ($l in ($raw -split "`r?`n")) { $lines.Add([string]$l) }
  }
  $pattern = '^\s*#?\s*' + [regex]::Escape($Key) + '\s*='
  $done = $false
  for ($i = 0; $i -lt $lines.Count; $i++) {
    if ($lines[$i] -match $pattern) {
      if (-not $done) {
        if ($Remove) { $lines.RemoveAt($i); $i--; $done = $true; continue }
        $lines[$i] = "$Key=$Value"
        $done = $true
      } else {
        # 同名键重复出现：注释掉后面的行，避免后一行把前一行覆盖回去。
        if ($lines[$i] -notmatch '^\s*#') { $lines[$i] = '# ' + $lines[$i] }
      }
    }
  }
  if (-not $done -and -not $Remove) { $lines.Add("$Key=$Value") }
  $text = ($lines -join "`r`n")
  if (-not $text.EndsWith("`n")) { $text += "`r`n" }
  [System.IO.File]::WriteAllText($Path, $text, (New-Object System.Text.UTF8Encoding($false)))
}

# ---------- 0. 管理员自提权 ----------
if (-not (Test-IsAdmin) -and -not $NoElevate -and -not $DryRun) {
  $argStr = ConvertTo-ArgumentString -Bound $PSBoundParameters -Exclude @('NoElevate')
  try {
    if ($script:SelfPath -and (Test-Path -LiteralPath $script:SelfPath)) {
      $argList = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', ('"' + $script:SelfPath + '"'))
      if ($argStr) { $argList += $argStr }
    } else {
      # irm ... | iex 场景没有脚本路径：从仓库重新拉一份 install.ps1 交给管理员进程执行。
      $selfUrl = 'https://raw.githubusercontent.com/' + $Repo + '/main/install.ps1'
      $cmd = "& ([scriptblock]::Create((Invoke-RestMethod -UseBasicParsing '" + $selfUrl + "'))) " + $argStr
      $argList = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-Command', $cmd)
    }
    Write-Step '当前不是管理员：正在请求管理员权限（UAC）...'
    $p = Start-Process -FilePath $script:PsExe -Verb RunAs -ArgumentList $argList -Wait -PassThru
    if ($p) { exit ([int]$p.ExitCode) }
    exit 1
  } catch {
    Write-Fail "提权失败或被取消：$($_.Exception.Message)"
    Write-Fail '请以管理员身份打开 PowerShell 后重跑；或加 -NoElevate 以当前用户安装（仅用户级 PATH，服务/计划任务需管理员）。'
    exit 1
  }
}
if (-not (Test-IsAdmin)) {
  if ($DryRun) { Write-Warn2 '非管理员 + -DryRun：不自我提权，继续只读预演。' }
  else { Write-Warn2 '非管理员 + -NoElevate：继续以当前用户安装（服务/计划任务步骤会失败）。' }
}

# ---------- 1. 默认路径 ----------
$localBase = $env:LOCALAPPDATA
if (-not $localBase) { $localBase = Join-Path $env:USERPROFILE 'AppData\Local' }
if (-not $DataDir) { $DataDir = Join-Path $env:ProgramData 'super-agent\data' }
if (-not $EnvFile) { $EnvFile = Join-Path $env:ProgramData 'super-agent\.env' }
if (-not $OllamaDir) { $OllamaDir = Join-Path $localBase 'Programs\Ollama' }
if (-not $OllamaModelsDir) { $OllamaModelsDir = Join-Path $env:ProgramData 'super-agent\ollama-models' }
if (-not $PlaywrightDir) { $PlaywrightDir = Join-Path $localBase 'ms-playwright' }

# 交互判定：显式开关优先；否则看是否真交互终端（stdin 被重定向/CI → 非交互）。
$isInteractive = $false
if ($NonInteractive) { $isInteractive = $false }
elseif ($Interactive) { $isInteractive = $true }
else {
  try { $isInteractive = ([Environment]::UserInteractive -and -not [Console]::IsInputRedirected) } catch { $isInteractive = $true }
}

Write-Host '============================================================'
Write-Host ' 007 super-agent · Windows 一行式安装引导（bootstrap）'
Write-Host (" Repo={0}  Tools={1}  Admin={2}  Interactive={3}  DryRun={4}" -f $Repo, $Tools, (Test-IsAdmin), $isInteractive, [bool]$DryRun)
Write-Host (" InstallDir={0}" -f $InstallDir)
Write-Host (" ToolsDir={0}  DataDir={1}" -f $ToolsDir, $DataDir)
Write-Host (" EnvFile={0}" -f $EnvFile)
Write-Host (" WorkspaceDir={0}  RepoDir={1}  TaskPrefix={2}" -f $WorkspaceDir, (Join-Path $InstallDir 'repo'), $TaskPrefix)
Write-Host (" PlaywrightDir={0}  OllamaDir={1}  OllamaModelsDir={2}" -f $PlaywrightDir, $OllamaDir, $OllamaModelsDir)
Write-Host '============================================================'

$webHost = '127.0.0.1:6262'
if ($Listen) {
  $webHost = ($Listen -replace '^https?://', '').TrimEnd('/')
  if ($webHost -match '^:(\d+)$') { $webHost = '127.0.0.1' + $webHost }
  if ($webHost -match '^(0\.0\.0\.0|\[::\]):(\d+)$') { $webHost = '127.0.0.1:' + $Matches[2] }
}
$webUrl = 'http://' + $webHost + '/'

$exitCode = 0
try {
  # ---------- 2. 解析 / 下载安装包 ----------
  $zipFile = ''
  $zipSource = ''
  if ($ReleaseZipPath) {
    if (-not (Test-Path -LiteralPath $ReleaseZipPath)) { throw "本地安装包不存在：$ReleaseZipPath" }
    $zipFile = (Resolve-Path -LiteralPath $ReleaseZipPath).Path
    $zipSource = "本地文件 $zipFile"
  } elseif ($ReleaseZipUrl) {
    $zipSource = "指定地址 $ReleaseZipUrl"
  } else {
    $downloadUrl = ''
    $tagName = ''
    try {
      [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
      $api = "https://api.github.com/repos/$Repo/releases/latest"
      $rel = Invoke-RestMethod -Uri $api -Headers @{ 'User-Agent' = '007Agent-install-ps1'; 'Accept' = 'application/vnd.github+json' } -UseBasicParsing -TimeoutSec 30
      if ($rel) {
        $tagName = [string]$rel.tag_name
        $asset = @($rel.assets) | Where-Object { $_ -and ([string]$_.name -eq '007Agent-Win-win64.zip') } | Select-Object -First 1
        if ($asset) { $downloadUrl = [string]$asset.browser_download_url }
      }
    } catch {
      Write-Warn2 "查询 GitHub 最新 Release 失败：$($_.Exception.Message)"
    }
    if (-not $downloadUrl) {
      $downloadUrl = "https://github.com/$Repo/releases/download/v1.0.0/007Agent-Win-win64.zip"
      $zipSource = "固定地址回退（latest API 未命中）$downloadUrl"
    } else {
      $zipSource = "GitHub Release $tagName → $downloadUrl"
    }
    $ReleaseZipUrl = $downloadUrl
  }

  Write-Step "安装包来源：$zipSource"

  if ($DryRun) {
    $needLocal = $false
    if ($zipFile) { $needLocal = $true }
    if (-not $needLocal) {
      Write-Step 'DryRun 计划（未下载、未写任何文件）：'
      Write-Host "  将调用 install-windows.ps1 -InstallDir $InstallDir -ToolsDir $ToolsDir -DataDir $DataDir -EnvFile $EnvFile -WorkspaceDir $WorkspaceDir -Tools $Tools -SkipOllama"
      Write-Host ("  将写入 DEEPSEEK_API_KEY（占位 sk-placeholder-set-in-webui / 参数 / 环境变量 / 交互输入）→ {0}" -f $EnvFile)
      Write-Host ("  Ollama: {0}；服务: {1}；计划任务: {2}（前缀 {3}）" -f (-not $SkipOllama), (-not $SkipService), (-not $SkipTasks), $TaskPrefix)
      Write-Host ("  持久仓库目录: {0}\repo（真实安装时保留）" -f $InstallDir)
      Write-Host "  就绪探测: $webUrl"
      Write-Ok 'DryRun 完成（未下载安装包：给 -ReleaseZipPath 可做完整离线预演）'
      exit 0
    }
  }

  $script:WorkDir = Join-Path $env:TEMP ('007Agent-Win-' + [guid]::NewGuid().ToString('N').Substring(0, 10))
  New-Item -ItemType Directory -Path $script:WorkDir -Force | Out-Null
  $extractDir = Join-Path $script:WorkDir 'extract'

  if (-not $zipFile) {
    $zipFile = Join-Path $script:WorkDir '007Agent-Win-win64.zip'
    Write-Step "下载 007Agent-Win-win64.zip  → $zipFile"
    try {
      [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
      Invoke-WebRequest -Uri $ReleaseZipUrl -OutFile $zipFile -UseBasicParsing -TimeoutSec 900 -Headers @{ 'User-Agent' = '007Agent-install-ps1' }
    } catch {
      throw "下载失败：$ReleaseZipUrl（$($_.Exception.Message)）。可改用 -ReleaseZipPath <本地zip> 或 -ReleaseZipUrl <镜像地址>。"
    }
    if (-not (Test-Path -LiteralPath $zipFile) -or ((Get-Item -LiteralPath $zipFile).Length -lt 1024)) {
      throw "下载的安装包为空或过小：$zipFile"
    }
  }

  $zipBytes = (Get-Item -LiteralPath $zipFile).Length
  Write-Step ("解压安装包（{0:N1} MB）→ 暂存目录 {1}" -f ($zipBytes / 1MB), $extractDir)
  Expand-ZipCompat -Zip $zipFile -Dest $extractDir

  $stagedRoot = Find-PackageRoot -Dir $extractDir
  if (-not $stagedRoot) { throw "安装包结构不对：找不到 install\install-007.ps1（zip=$zipFile）" }

  # 持久仓库目录：<InstallDir>\repo（默认 C:\sa007\repo）。Release 一行式安装不能再把
  # 仓库放 %TEMP%（安装完被删 → 计划任务 cd /d 与 registry 探针全部找不到文件）。
  # 暂存解压成功后再覆盖部署；幂等重装 = 清空 repo 后用新包内容覆盖（不碰 DataDir）。
  $repoDir = Join-Path $InstallDir 'repo'
  if ($DryRun) {
    $pkgRoot = $stagedRoot
    Write-Step ("DryRun：真实安装会把仓库内容持久化到 {0}（保留；只清理 %TEMP% 暂存）" -f $repoDir)
  } else {
    Write-Step ("部署持久仓库目录：{0}（保留，计划任务/探针/后续升级引用）" -f $repoDir)
    if (-not (Test-Path -LiteralPath $InstallDir)) { New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null }
    if (Test-Path -LiteralPath $repoDir) {
      Remove-Item -LiteralPath $repoDir -Recurse -Force
    }
    New-Item -ItemType Directory -Path $repoDir -Force | Out-Null
    Copy-DirContents -Source $stagedRoot -Dest $repoDir
    if (-not (Test-Path -LiteralPath (Join-Path $repoDir 'install\install-007.ps1'))) {
      throw "持久仓库部署失败：$repoDir 下找不到 install\install-007.ps1"
    }
    $pkgRoot = $repoDir
  }

  $installWindows = Join-Path $pkgRoot 'install-windows.ps1'
  if (-not (Test-Path -LiteralPath $installWindows)) { $installWindows = Join-Path $pkgRoot 'install\install-007.ps1' }
  if (-not (Test-Path -LiteralPath $installWindows)) { throw "安装包结构不对：找不到 install-windows.ps1 / install\install-007.ps1" }
  $releaseMarker = Join-Path $pkgRoot 'RELEASE-WIN64.txt'
  if (Test-Path -LiteralPath $releaseMarker) {
    $markerLine = @(Get-Content -LiteralPath $releaseMarker -Encoding UTF8 -ErrorAction SilentlyContinue | Where-Object { $_ -match '^\s*(version|tag|built_at)\s*=' }) -join ' | '
    if ($markerLine) { Write-Step "Release 标记：$markerLine" }
  }

  # ---------- 3. 调用 install-windows.ps1（组件/种子/.env 模板/工具；自动复用预编译 exe；跳过 Ollama） ----------
  Write-Step '步骤 1/4：组件 + 数据种子 + .env 模板 + 工具（自动复用预编译 exe，免 Go；本步跳过 Ollama）'
  $instArgs = @(
    '-InstallDir', $InstallDir,
    '-ToolsDir', $ToolsDir,
    '-DataDir', $DataDir,
    '-EnvFile', $EnvFile,
    '-WorkspaceDir', $WorkspaceDir,
    '-PlaywrightDir', $PlaywrightDir,
    '-Tools', $Tools,
    '-SkipOllama'
  )
  if ($DryRun) { $instArgs += '-DryRun' }
  $rc = Invoke-ChildScript -ScriptPath $installWindows -Arguments $instArgs
  if ($rc -ne 0) { throw "组件安装失败：install-windows.ps1 退出码 $rc（看上面的 [FAIL] 行；预编译 exe 缺失且没有 Go 时会报缺 Go/缺预编译）。" }

  if ($DryRun) {
    Write-Step 'DryRun 预演完成：未写 .env、未装 Ollama、未注册服务/计划任务。'
    exit 0
  }

  # ---------- 4. 密钥（只写 .env，不打印值） ----------
  Write-Step '步骤 2/4：密钥写入 .env（值不打印）'
  if (-not (Test-Path -LiteralPath $EnvFile)) { throw "找不到 .env：$EnvFile（install-007.ps1 应已生成模板）" }

  # 4.1 PROMPT_KEY：Release exe 已内置；仅当显式传 -PromptKey / 环境已有才写入（写了就优先于内置）。
  $promptVal = ''
  $promptSrc = ''
  if ($PromptKey) { $promptVal = $PromptKey.Trim(); $promptSrc = '-PromptKey 参数' }
  elseif ($env:PROMPT_KEY) { $promptVal = ([string]$env:PROMPT_KEY).Trim(); $promptSrc = '环境变量 PROMPT_KEY' }
  if ($promptVal) {
    Set-EnvFileKey -Path $EnvFile -Key 'PROMPT_KEY' -Value $promptVal
    Write-Ok "PROMPT_KEY 已写入 .env（来源：$promptSrc；值不打印）。注意：环境变量 PROMPT_KEY 会优先于 exe 内置 key。"
  } else {
    $curPrompt = Get-EnvFileKeyValue -Path $EnvFile -Key 'PROMPT_KEY'
    if ($curPrompt -and (Test-PlaceholderValue $curPrompt)) {
      Set-EnvFileKey -Path $EnvFile -Key 'PROMPT_KEY' -Remove
      Write-Ok '已移除 .env 里的 PROMPT_KEY 占位行（Release 版使用 exe 内置 key，源码构建请填真值）'
    } else {
      Write-Ok 'PROMPT_KEY：未写入 .env —— Release 预编译 exe 已内置，无需配置。'
    }
  }

  # 4.2 DEEPSEEK_API_KEY：参数 > 环境变量 > 交互输入（交互且未 SkipKeys）> 已有真值 > 占位。
  $dsVal = ''
  $dsSrc = ''
  if ($DeepSeekApiKey) {
    $dsVal = $DeepSeekApiKey.Trim(); $dsSrc = '-DeepSeekApiKey 参数'
  } elseif ($env:DEEPSEEK_API_KEY) {
    $dsVal = ([string]$env:DEEPSEEK_API_KEY).Trim(); $dsSrc = '环境变量 DEEPSEEK_API_KEY'
  } elseif (-not $SkipKeys -and $isInteractive) {
    try {
      $sec = Read-Host -AsSecureString '请输入 DEEPSEEK_API_KEY（直接回车跳过，稍后可在 WebUI 设置）'
      if ($sec -and $sec.Length -gt 0) {
        $bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($sec)
        try { $plain = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($bstr) } finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr) }
        if ($plain -and $plain.Trim()) { $dsVal = $plain.Trim(); $dsSrc = '交互输入' }
      }
    } catch {
      Write-Warn2 '交互输入不可用，跳过询问（稍后可在 WebUI 设置）'
    }
  }
  if (-not $dsVal) {
    $curDs = Get-EnvFileKeyValue -Path $EnvFile -Key 'DEEPSEEK_API_KEY'
    if ($curDs -and (-not (Test-PlaceholderValue $curDs)) -and ($curDs -ne 'sk-placeholder-set-in-webui')) {
      Write-Ok 'DEEPSEEK_API_KEY：保留 .env 中已有值（不覆盖，值不打印）'
    } else {
      $dsVal = 'sk-placeholder-set-in-webui'
      $dsSrc = '占位值（未提供真 key）'
    }
  }
  if ($dsVal) {
    Set-EnvFileKey -Path $EnvFile -Key 'DEEPSEEK_API_KEY' -Value $dsVal
    $script:TouchedKeyNames += 'DEEPSEEK_API_KEY'
    Write-Ok "DEEPSEEK_API_KEY 已写入 .env（来源：$dsSrc；值不打印）"
  }
  Write-Step "提示：DEEPSEEK_API_KEY 可随时在 WebUI 设置里更换并重启服务；占位值 sk-placeholder-set-in-webui 只用于过启动校验，真正调用模型前请换成真 key。"

  # ---------- 5. Ollama ----------
  if (-not $SkipOllama) {
    $ollamaScript = Join-Path $pkgRoot 'install\install-ollama.ps1'
    if (-not (Test-Path -LiteralPath $ollamaScript)) { throw "找不到 $ollamaScript" }
    Write-Step '步骤 3/4：Ollama + qwen3-embedding:0.6b（下载 OllamaSetup.exe ≈2GB + pull 模型；-SkipOllama 可跳过）'
    $olArgs = @('-InstallDir', $InstallDir, '-OllamaDir', $OllamaDir, '-OllamaModelsDir', $OllamaModelsDir)
    $rc = Invoke-ChildScript -ScriptPath $ollamaScript -Arguments $olArgs
    if ($rc -ne 0) { throw "Ollama 安装失败：install-ollama.ps1 退出码 $rc（可加 -SkipOllama 跳过，稍后手动执行 install\install-ollama.ps1）" }
  } else {
    Write-Step '步骤 3/4：-SkipOllama，跳过 Ollama 与 qwen3-embedding:0.6b'
  }

  # ---------- 6. 服务 / 计划任务 ----------
  Write-Step '步骤 4/4：服务与计划任务'
  if (-not $SkipService) {
    $svcScript = Join-Path $pkgRoot 'install\install-service.ps1'
    if (-not (Test-Path -LiteralPath $svcScript)) { throw "找不到 $svcScript" }
    $svcArgs = @('-InstallDir', $InstallDir, '-DataDir', $DataDir, '-EnvFile', $EnvFile, '-ToolsDir', $ToolsDir)
    if ($Listen) { $svcArgs += @('-Listen', $Listen) }
    $rc = Invoke-ChildScript -ScriptPath $svcScript -Arguments $svcArgs
    if ($rc -ne 0) { throw "服务注册失败：install-service.ps1 退出码 $rc（需管理员；可加 -SkipService 跳过）" }
  } else {
    Write-Step '-SkipService：跳过 Windows 服务注册'
  }
  if (-not $SkipTasks) {
    $taskScript = Join-Path $pkgRoot 'install\install-tasks.ps1'
    if (-not (Test-Path -LiteralPath $taskScript)) { throw "找不到 $taskScript" }
    # -WorkDir 显式指向持久 repo（wrapper 的 cd /d 与 registry 仓库脚本都靠它）；
    # -TaskPrefix 透传，隔离测试可用临时前缀（如 t10）并在测完后用同前缀卸载。
    $taskArgs = @('-InstallDir', $InstallDir, '-DataDir', $DataDir, '-EnvFile', $EnvFile, '-WorkDir', $repoDir, '-TaskPrefix', $TaskPrefix)
    $rc = Invoke-ChildScript -ScriptPath $taskScript -Arguments $taskArgs
    if ($rc -ne 0) { throw "计划任务注册失败：install-tasks.ps1 退出码 $rc（需管理员；可加 -SkipTasks 跳过）" }
  } else {
    Write-Step '-SkipTasks：跳过计划任务注册'
  }

  # ---------- 7. 就绪探测 ----------
  if (-not $SkipService) {
    Write-Step "等待 WebUI 就绪：$webUrl（最多 90 秒）"
    $ready = $false
    $deadline = (Get-Date).AddSeconds(90)
    while ((Get-Date) -lt $deadline) {
      try {
        $resp = Invoke-WebRequest -Uri $webUrl -UseBasicParsing -TimeoutSec 5
        if ($resp.StatusCode -eq 200) { $ready = $true; break }
      } catch { }
      Start-Sleep -Seconds 2
    }
    if (-not $ready) {
      throw "服务未在 90 秒内就绪：$webUrl 未返回 200。看日志 $DataDir\logs\super-agent.log，或手动重启服务（Restart-Service super-agent）。"
    }
    Write-Ok "WebUI 已就绪：$webUrl（HTTP 200）"
  } else {
    Write-Warn2 "未注册服务（-SkipService）：未做 $webUrl 就绪探测。手动启动示例：$InstallDir\bin\super-agent.exe --data-dir `"$DataDir`" --listen 127.0.0.1:6262"
  }

  # 阶段 22：把「一键下载安装部署全部推荐工具」脚本（一次 UAC）复制到安装根目录。
  foreach ($nm in @('install-all-tools.bat', 'install-all-tools.ps1')) {
    $src = Join-Path $repoDir ('install\' + $nm)
    if (Test-Path -LiteralPath $src) {
      Copy-Item -LiteralPath $src -Destination (Join-Path $InstallDir $nm) -Force
    }
  }

  Write-Host ''
  Write-Host '============================================================'
  Write-Host ' 007 安装完成'
  Write-Host ("  WebUI    : {0}" -f $webUrl)
  Write-Host ("  安装目录 : {0}" -f $InstallDir)
  Write-Host ("  仓库目录 : {0}（持久保留）" -f $repoDir)
  Write-Host ("  工作区   : {0}" -f $WorkspaceDir)
  Write-Host ("  数据目录 : {0}" -f $DataDir)
  Write-Host ("  配置文件 : {0}" -f $EnvFile)
  Write-Host '  下一步   : 打开 WebUI → 设置里填入/更换 DEEPSEEK_API_KEY → 保存并重启服务。'
  Write-Host ('             PROMPT_KEY 已内置于 Release exe，无需配置。')
  Write-Host '============================================================'

  if (-not $SkipService -and $isInteractive) {
    try { Start-Process -FilePath $webUrl } catch { }
  }
  $exitCode = 0
} catch {
  Write-Fail $_.Exception.Message
  $exitCode = 1
} finally {
  if ($script:WorkDir -and (Test-Path -LiteralPath $script:WorkDir)) {
    try { Remove-Item -LiteralPath $script:WorkDir -Recurse -Force -ErrorAction SilentlyContinue } catch { }
  }
}
exit $exitCode
