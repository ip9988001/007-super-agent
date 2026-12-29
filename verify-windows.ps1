#requires -Version 5.1
<#
.SYNOPSIS
  verify-windows.ps1 —— 007 Windows 适配 L2+L3 一键验收。

.DESCRIPTION
  依次执行：
    1. 编译：windows/amd64 go build ./... + bin\super-agent.exe + go vet ./...；
       linux/amd64 go build ./...（确认 Linux 行为未被破坏）。
    2. 关键单测：internal/backup、registry、executor、winenv、memory、forge、llm、
       registrysync、winservice、schedule、heartbeat、selfevolve、watchdog、cmd/super-agent
       （-FullTests 时跑 go test ./...）。
    2.5 L3 检查（第 5 节）：install-service/uninstall-service/install-tasks/upgrade-rollback
       脚本 -DryRun、task-plan 6 任务定义、health-gate 死端口 exit 3、upgrade SelfTest、
       L3 新单测（全部只读/隔离临时路径，不注册服务、不建计划任务、不碰真实 .env）。
    3. 安装脚本 DryRun：install\install-007.ps1 -DryRun（PowerShell 5.1 -File）。
    4. 隔离实例冒烟：
       - 在 %TEMP% 建源码隔离副本（不修改仓库源码）；
       - 仅在该副本里把 prompt.MustLoad() 的致命错误降级为日志（本机无 PROMPT_KEY，
         内置提示词无法解密——这是隔离副本方案，仓库源码与加密资产零改动）；
       - 副本编出 super-agent-verify.exe，配隔离数据目录（install\seed-data 131:131）、
         隔离 .env（SHADOW_MODE=1 + ALLOW_SHADOW=1 + 假 DEEPSEEK_API_KEY；
         MODE 已全局锁定 unrestricted，影子模式只记不跑、不调模型、不执行工具、不连线上服务器）；
       - 预置 session-state.json（key=smoke-sess）用于验证会话硬删除；
       - 启动实例并请求：GET /、GET /sessions、POST /wake、GET /sessions/smoke-sess、
         DELETE /sessions/smoke-sess、GET /sessions/smoke-sess（删后应 404）、
         GET /groups/<root>、POST /groups/<root>/messages（@ 未知成员应 400 中文提示）。
  退出码 0 = 全部通过；1 = 有检查失败。

.PARAMETER SkipBuild
  跳过编译步骤。
.PARAMETER SkipTests
  跳过关键单测。
.PARAMETER SkipDryRun
  跳过安装脚本 DryRun。
.PARAMETER SkipSmoke
  跳过隔离实例冒烟。
.PARAMETER FullTests
  单测跑全量 go test ./... -count=1（耗时更长）。
.PARAMETER KeepTemp
  保留隔离副本目录（便于排障）。
.PARAMETER RepoDir
  仓库目录（默认 = 本脚本所在目录）。
.PARAMETER InstallDir / -ToolsDir / -DataDir / -EnvFile
  仅用于补充工具链探测与提示的安装布局参数，默认 C:\sa007 / C:\tools /
  %ProgramData%\super-agent\data / %ProgramData%\super-agent\.env；都不存在时
  以当前进程环境变量（PATH / GOPATH / GOCACHE）为准。
.PARAMETER GopathDir / -GocacheDir
  未显式设置 GOPATH/GOCACHE 时的回退目录，默认 <ToolsDir>\gopath 与 <ToolsDir>\gocache。
#>
[CmdletBinding()]
param(
  [switch]$SkipBuild,
  [switch]$SkipTests,
  [switch]$SkipDryRun,
  [switch]$SkipSmoke,
  [switch]$FullTests,
  [switch]$KeepTemp,
  [string]$RepoDir = '',
  [string]$InstallDir = 'C:\sa007',
  [string]$ToolsDir = 'C:\tools',
  [string]$DataDir = '',
  [string]$EnvFile = '',
  [string]$GopathDir = '',
  [string]$GocacheDir = ''
)

Set-StrictMode -Version 2.0
$ErrorActionPreference = 'Continue'
try {
  [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding($false)
  $OutputEncoding = [System.Text.Encoding]::UTF8
} catch { }

$Repo = $PSScriptRoot
if ($RepoDir) { $Repo = $RepoDir }
Set-Location $Repo

# 工具链 PATH：Go / PortableGit 不在默认 PATH 时补上（不改系统设置）。
# 候选来自 -ToolsDir / -InstallDir 参数（默认 C:\tools、C:\sa007）；已在 PATH 里的保持原样
# （例如装在别的盘的机器由环境变量提供，这里不做任何硬编码）。
foreach ($d in @((Join-Path $ToolsDir 'go\bin'), (Join-Path $ToolsDir 'PortableGit\cmd'), (Join-Path $InstallDir 'bin'))) {
  if ((Test-Path $d) -and ($env:Path -notlike "*$d*")) { $env:Path = $d + ';' + $env:Path }
}
# 未显式设置 Go 缓存变量时才回落到参数目录（默认 <ToolsDir>\gopath、<ToolsDir>\gocache）。
if (-not $GopathDir) { $GopathDir = Join-Path $ToolsDir 'gopath' }
if (-not $GocacheDir) { $GocacheDir = Join-Path $ToolsDir 'gocache' }
if (-not $env:GOPATH -and (Test-Path $GopathDir)) { $env:GOPATH = $GopathDir }
if (-not $env:GOMODCACHE -and (Test-Path (Join-Path $GopathDir 'pkg\mod'))) { $env:GOMODCACHE = Join-Path $GopathDir 'pkg\mod' }
if (-not $env:GOCACHE -and (Test-Path $GocacheDir)) { $env:GOCACHE = $GocacheDir }
if (-not $env:GOFLAGS) { $env:GOFLAGS = '-mod=readonly' }

$script:Results = New-Object System.Collections.ArrayList
function Add-Check([string]$Name, [bool]$Ok, [string]$Detail = '') {
  $status = if ($Ok) { 'PASS' } else { 'FAIL' }
  $null = $script:Results.Add([pscustomobject]@{ name = $Name; status = $status; detail = $Detail })
  Write-Host ("[{0}] {1} {2}" -f $status, $Name, $(if ($Detail) { "— $Detail" } else { '' }))
}
function Run-Native {
  param([string]$Exe, [string[]]$Arguments = @(), [string]$WorkDir = '', [int]$TimeoutSec = 1200)
  $q = { param($a) if ($a -match '[\s"]') { return '"' + ($a -replace '"', '\"') + '"' } return $a }
  $parts = @(); foreach ($a in $Arguments) { $parts += (& $q $a) }
  $psi = New-Object System.Diagnostics.ProcessStartInfo
  $psi.FileName = $Exe
  $psi.Arguments = ($parts -join ' ')
  if ($WorkDir) { $psi.WorkingDirectory = $WorkDir }
  $psi.UseShellExecute = $false; $psi.CreateNoWindow = $true
  $psi.RedirectStandardOutput = $true; $psi.RedirectStandardError = $true
  $p = [System.Diagnostics.Process]::Start($psi)
  $errTask = $p.StandardError.ReadToEndAsync()
  $out = $p.StandardOutput.ReadToEnd()
  if (-not $p.WaitForExit($TimeoutSec * 1000)) { try { $p.Kill() } catch { }; $out += "`n[TIMEOUT]" }
  $err = ''
  try { $err = $errTask.Result } catch { }
  $code = -1; try { $code = $p.ExitCode } catch { }
  return [pscustomobject]@{ Code = $code; Out = $out; Err = $err }
}

# 子进程正在写的重定向日志：以共享读方式打开（Windows 上 ReadAllText 会因文件被占用失败）。
function Read-SharedText {
  param([string]$Path)
  if (-not (Test-Path $Path)) { return '' }
  try {
    $fs = [System.IO.File]::Open($Path, [System.IO.FileMode]::Open, [System.IO.FileAccess]::Read, [System.IO.FileShare]::ReadWrite)
    $sr = New-Object System.IO.StreamReader($fs, [System.Text.Encoding]::UTF8)
    $t = $sr.ReadToEnd(); $sr.Close(); $fs.Close()
    return $t
  } catch { return '' }
}

Write-Host '============================================================'
Write-Host ' 007 Windows L2+L3 验收（verify-windows.ps1）'
Write-Host (" repo={0}  PS={1}" -f $Repo, $PSVersionTable.PSVersion.ToString())
Write-Host '============================================================'

# ---------- 1. 编译 ----------
if (-not $SkipBuild) {
  Write-Host '--- 1. 编译（windows/amd64 + linux/amd64）---'
  $go = (Get-Command go -ErrorAction SilentlyContinue | Select-Object -First 1).Source
  if (-not $go) { Add-Check 'go toolchain' $false 'go 不在 PATH'; }
  else {
    $r = Run-Native $go @('build', './...') $Repo 1200
    Add-Check 'go build ./... (windows/amd64)' ($r.Code -eq 0) (($r.Err + $r.Out).Trim())
    $binDir = Join-Path $Repo 'bin'
    if (-not (Test-Path $binDir)) { New-Item -ItemType Directory -Path $binDir -Force | Out-Null }
    $r = Run-Native $go @('build', '-o', (Join-Path $binDir 'super-agent.exe'), './cmd/super-agent') $Repo 1200
    Add-Check 'go build -o bin\super-agent.exe ./cmd/super-agent' ($r.Code -eq 0 -and (Test-Path (Join-Path $binDir 'super-agent.exe'))) (($r.Err + $r.Out).Trim())
    $r = Run-Native $go @('vet', './...') $Repo 1200
    Add-Check 'go vet ./...' ($r.Code -eq 0) (($r.Err + $r.Out).Trim())
    $oldGOOS = $env:GOOS; $oldGOARCH = $env:GOARCH
    $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
    $r = Run-Native $go @('build', './...') $Repo 1200
    Add-Check 'go build ./... (linux/amd64)' ($r.Code -eq 0) (($r.Err + $r.Out).Trim())
    if ($oldGOOS) { $env:GOOS = $oldGOOS } else { Remove-Item Env:GOOS -ErrorAction SilentlyContinue }
    if ($oldGOARCH) { $env:GOARCH = $oldGOARCH } else { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue }
  }
}

# ---------- 2. 关键单测 ----------
if (-not $SkipTests) {
  Write-Host '--- 2. 单测 ---'
  $go = (Get-Command go -ErrorAction SilentlyContinue | Select-Object -First 1).Source
  if ($go) {
    $pkgs = @('./internal/backup', './internal/registry', './internal/executor', './internal/winenv', './internal/memory', './internal/forge', './internal/llm', './internal/registrysync', './internal/winservice', './internal/schedule', './internal/heartbeat', './internal/selfevolve', './internal/watchdog', './cmd/super-agent')
    if ($FullTests) { $pkgs = @('./...') }
    $r = Run-Native $go (@('test', '-count=1') + $pkgs) $Repo 1800
    $tail = (@($r.Out -split "`n") | Where-Object { $_ -match '^(ok|FAIL|---)' } | Select-Object -Last 14) -join ' | '
    Add-Check ("go test " + ($(if ($FullTests) { './...' } else { '关键包' })) + " -count=1") ($r.Code -eq 0) $tail
    if ($r.Code -ne 0) { Write-Host $r.Out; Write-Host $r.Err }
  } else { Add-Check 'go test' $false 'go 不在 PATH' }
}

# ---------- 3. 安装脚本 DryRun ----------
if (-not $SkipDryRun) {
  Write-Host '--- 3. 安装脚本 DryRun ---'
  $installer = Join-Path $Repo 'install\install-007.ps1'
  $ps = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
  if (-not (Test-Path $ps)) { $ps = 'powershell.exe' }
  # 布局参数透传（默认 C:\sa007 / C:\tools）；-DryRun 不写盘、不改系统。
  $instArgs = @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $installer, '-DryRun', '-InstallDir', $InstallDir, '-ToolsDir', $ToolsDir)
  if ($DataDir) { $instArgs += @('-DataDir', $DataDir) }
  if ($EnvFile) { $instArgs += @('-EnvFile', $EnvFile) }
  $r = Run-Native $ps $instArgs $Repo 300
  $ok = ($r.Code -eq 0) -and (($r.Out -match '\[RESULT\] DONE')) -and (($r.Out -match '131:131')) -and (($r.Out -match '39 项')) -and (($r.Out -match 'WorkspaceDir='))
  $brief = (@($r.Out -split "`n") | Where-Object { $_ -match '工具清单|种子一致|\[RESULT\]|选中工具' } | Select-Object -First 5) -join ' | '
  Add-Check 'install-007.ps1 -DryRun (PS 5.1)' $ok $brief
  if (-not $ok) { Write-Host $r.Out; Write-Host $r.Err }
}

# ---------- 4. 隔离实例冒烟 ----------
if (-not $SkipSmoke) {
  Write-Host '--- 4. 隔离实例冒烟（隔离副本，不改仓库源码）---'
  $go = (Get-Command go -ErrorAction SilentlyContinue | Select-Object -First 1).Source
  if (-not $go) { Add-Check 'isolated smoke' $false 'go 不在 PATH，无法编译隔离副本' }
  else {
    $tmp = Join-Path $env:TEMP ('sa007-verify-' + [guid]::NewGuid().ToString('N').Substring(0, 12))
    $src = Join-Path $tmp 'src'
    $isoData = Join-Path $tmp 'data'
    $proc = $null
    $isoWs = Join-Path $tmp 'workspace'
    $oldEnv = @{
      SUPER_AGENT_ENV = $env:SUPER_AGENT_ENV
      SUPER_AGENT_ENV_FILE = $env:SUPER_AGENT_ENV_FILE
      ALLOW_SHADOW = $env:ALLOW_SHADOW
      WORKSPACE_DIR = $env:WORKSPACE_DIR
      WORKSPACE_STRICT = $env:WORKSPACE_STRICT
    }
    try {
      New-Item -ItemType Directory -Path $src, $isoData -Force | Out-Null
      Copy-Item (Join-Path $Repo 'go.mod') $src -Force
      Copy-Item (Join-Path $Repo 'go.sum') $src -Force
      Copy-Item (Join-Path $Repo 'cmd') (Join-Path $src 'cmd') -Recurse -Force
      Copy-Item (Join-Path $Repo 'internal') (Join-Path $src 'internal') -Recurse -Force

      # 仅隔离副本：把 prompt.MustLoad 的 fatal 降级为日志（本机无 PROMPT_KEY）
      $mainGo = Join-Path $src 'cmd\super-agent\main.go'
      $mainText = [System.IO.File]::ReadAllText($mainGo, [System.Text.Encoding]::UTF8)
      $pattern = 'log\.Fatalf\("prompt assets: %v", err\)'
      $hits = ([regex]::Matches($mainText, $pattern)).Count
      if ($hits -ne 1) { throw "隔离副本补丁点数量异常：$hits（期望 1）" }
      $patched = [regex]::Replace($mainText, $pattern, 'log.Printf("verify-windows isolated copy: prompt assets ignored: %v", err)')
      [System.IO.File]::WriteAllText($mainGo, $patched, (New-Object System.Text.UTF8Encoding($false)))
      Write-Host '  [note] 隔离副本已把 prompt.MustLoad() 致命错误降级为日志（仓库源码未改；本机无 PROMPT_KEY）'

      $verifyExe = Join-Path $tmp 'super-agent-verify.exe'
      $b = Run-Native $go @('build', '-o', $verifyExe, './cmd/super-agent') $src 1200
      if ($b.Code -ne 0 -or -not (Test-Path $verifyExe)) {
        Add-Check 'isolated build' $false (($b.Err + $b.Out).Trim())
        throw 'isolated build failed'
      }
      Add-Check 'isolated build（隔离副本）' $true $verifyExe

      # 隔离数据目录：使用 install\seed-data（131:131）
      $seed = Join-Path $Repo 'install\seed-data'
      Copy-Item (Join-Path $seed 'registry') (Join-Path $isoData 'registry') -Recurse -Force
      Copy-Item (Join-Path $seed 'index') (Join-Path $isoData 'index') -Recurse -Force
      # 预置会话（供 DELETE /sessions/<key> 验证）
      $sessId = '11111111-2222-4333-8444-555555555555'
      $sess = @{ 'smoke-sess' = @{ session_id = $sessId; title = 'smoke'; last_tokens = 0; cum_tokens = 0; carryover = ''; turns = 0; last_at = '2026-01-01T00:00:00Z'; prev_sessions = @(); rollovers = 0 } }
      [System.IO.File]::WriteAllText((Join-Path $isoData 'session-state.json'), ($sess | ConvertTo-Json -Depth 5), (New-Object System.Text.UTF8Encoding($false)))

      # 挑一个空闲端口
      $listener = New-Object System.Net.Sockets.TcpListener([System.Net.IPAddress]::Loopback, 0)
      $listener.Start(); $port = $listener.LocalEndpoint.Port; $listener.Stop()

      # 隔离 .env：SHADOW_MODE=1 + ALLOW_SHADOW=1 + 假 key
      # 运行时 MODE 已全局锁定 unrestricted（全量破甲）；影子模式只写一行 shadow 回执，
      # 不调模型、不执行工具、不连线上服务器。
      $envLines = @(
        'DATA_DIR=' + $isoData
        'LISTEN_ADDR=127.0.0.1:' + $port
        'DEEPSEEK_API_KEY=sk-verify-dummy-not-a-real-key'
        'WORKER_MODEL=deepseek-flash'
        'ADVISOR_MODEL=deepseek-flash'
        'ADVISOR_MODE=off'
        'TIMEOUT_SEC=5'
        'MAX_OUTPUT_CHARS=2000'
        'SHADOW_MODE=1'
        'BACKUP_ENABLED=0'
      )
      $isoEnv = Join-Path $tmp 'verify.env'
      [System.IO.File]::WriteAllText($isoEnv, ($envLines -join "`n") + "`n", (New-Object System.Text.UTF8Encoding($false)))

      $env:SUPER_AGENT_ENV = $isoEnv
      $env:SUPER_AGENT_ENV_FILE = $isoEnv
      $env:ALLOW_SHADOW = '1'
      # 阶段 10：隔离实例的工作区指向临时目录（不碰默认 C:\007-Workspace）。
      $env:WORKSPACE_DIR = $isoWs
      $env:WORKSPACE_STRICT = '1'

      $outLog = Join-Path $tmp 'super-agent.out.log'
      $errLog = Join-Path $tmp 'super-agent.err.log'
      $proc = Start-Process -FilePath $verifyExe -ArgumentList @('--data-dir', $isoData, '--listen', ('127.0.0.1:' + $port)) -WorkingDirectory $tmp -RedirectStandardOutput $outLog -RedirectStandardError $errLog -PassThru -WindowStyle Hidden
      $base = 'http://127.0.0.1:' + $port

      function Invoke-Http {
        param([string]$Method, [string]$Path, [string]$Body = '')
        $req = [System.Net.HttpWebRequest]::Create($base + $Path)
        $req.Method = $Method; $req.Timeout = 15000; $req.ReadWriteTimeout = 15000; $req.Proxy = $null
        if ($Body) {
          $bytes = [System.Text.Encoding]::UTF8.GetBytes($Body)
          $req.ContentType = 'application/json'; $req.ContentLength = $bytes.Length
          $s = $req.GetRequestStream(); $s.Write($bytes, 0, $bytes.Length); $s.Close()
        }
        try {
          $resp = $req.GetResponse()
          $sr = New-Object System.IO.StreamReader($resp.GetResponseStream(), [System.Text.Encoding]::UTF8)
          $txt = $sr.ReadToEnd(); $sr.Close(); $code = [int]$resp.StatusCode; $resp.Close()
          return [pscustomobject]@{ Code = $code; Body = $txt }
        } catch [System.Net.WebException] {
          $r = $_.Exception.Response
          if ($r) {
            $code = [int]$r.StatusCode
            try {
              $sr = New-Object System.IO.StreamReader($r.GetResponseStream(), [System.Text.Encoding]::UTF8)
              $txt = $sr.ReadToEnd(); $sr.Close()
            } catch { $txt = '' }
            return [pscustomobject]@{ Code = $code; Body = $txt }
          }
          return [pscustomobject]@{ Code = 0; Body = $_.Exception.Message }
        }
      }

      # 等就绪（GET /sessions 200）
      $ready = $false
      $deadline = (Get-Date).AddSeconds(45)
      while ((Get-Date) -lt $deadline) {
        if ($proc.HasExited) { break }
        $r = Invoke-Http -Method 'GET' -Path '/sessions'
        if ($r.Code -eq 200) { $ready = $true; break }
        Start-Sleep -Milliseconds 500
      }
      if (-not $ready) {
        $logTxt = ''
        foreach ($lf in @($outLog, $errLog)) { if (Test-Path $lf) { $logTxt += (Read-SharedText $lf) } }
        Add-Check 'instance ready (GET /sessions 200)' $false (($logTxt -split "`n" | Select-Object -Last 12) -join ' | ')
        throw 'instance not ready'
      }
      Add-Check ('instance ready (127.0.0.1:' + $port + ')') $true "pid=$($proc.Id)"

      # 4.0b 工作区：启动时建 WORKSPACE_DIR 目录并把进程 cwd 切过去（日志 workspace ready）
      $wsLog = ''
      foreach ($lf in @($outLog, $errLog, (Join-Path $isoData 'logs\super-agent.log'))) { if (Test-Path $lf) { $wsLog += (Read-SharedText $lf) } }
      $wsExists = Test-Path -LiteralPath $isoWs
      Add-Check 'workspace ready（WORKSPACE_DIR 建目录 + cwd 切换）' ($wsExists -and ($wsLog -match 'workspace ready: dir=')) ("dir=$isoWs exists=$wsExists")

      # 4.1 GET /
      $r = Invoke-Http -Method 'GET' -Path '/'
      Add-Check 'GET / → 200 (WebUI)' ($r.Code -eq 200 -and $r.Body.Length -gt 100) ("status=$($r.Code) bytes=$($r.Body.Length)")

      # 4.1b 环境自检接口（阶段 17）：GET /env/doctor → 200，真实探测正常
      $r = Invoke-Http -Method 'GET' -Path '/env/doctor'
      $docOk = $false
      if ($r.Code -eq 200) {
        try {
          $dj = $r.Body | ConvertFrom-Json
          $execOk = @($dj.checks | Where-Object { $_.id -eq 'exec-probe' -and ($_.status -eq 'ok' -or $_.status -eq 'fixed') }).Count -ge 1
          $natOk = @($dj.checks | Where-Object { $_.id -eq 'native-probe' -and ($_.status -eq 'ok' -or $_.status -eq 'fixed') }).Count -ge 1
          $docOk = ($dj.ok -eq $true) -and $execOk -and $natOk
        } catch { $docOk = $false }
      }
      Add-Check 'GET /env/doctor → 200（exec-probe/native-probe 正常）' $docOk ("status=$($r.Code)")

      # 4.1c doctor 子命令（混合大小写 Path 环境，模拟 Windows 服务环境变量键名）
      $docJson = Join-Path $tmp 'doctor.json'
      $docBat = Join-Path $tmp 'doctor-env.cmd'
      $batLines = @(
        '@echo off'
        'set "PATH="'
        'set "Path=C:\Windows\System32;C:\Windows"'
        'set "SystemRoot=C:\Windows"'
        ('set "USERPROFILE=' + $env:USERPROFILE + '"')
        ('set "WORKSPACE_DIR=' + $isoWs + '"')
        ('"' + $verifyExe + '" doctor --json --data-dir "' + $isoData + '" > "' + $docJson + '" 2>nul')
      )
      [System.IO.File]::WriteAllLines($docBat, $batLines, (New-Object System.Text.UTF8Encoding($false)))
      $pdoc = Start-Process -FilePath (Join-Path $env:SystemRoot 'System32\cmd.exe') -ArgumentList @('/c', $docBat) -Wait -PassThru -WindowStyle Hidden
      $docCliOk = $false
      $docDetail = "exit=$($pdoc.ExitCode)"
      if (Test-Path $docJson) {
        try {
          $cdj = Get-Content $docJson -Raw -Encoding UTF8 | ConvertFrom-Json
          $keyName = [string](@($cdj.checks | Where-Object { $_.id -eq 'env-path' })[0].detail)
          $execStatus = [string](@($cdj.checks | Where-Object { $_.id -eq 'exec-probe' })[0].status)
          $docCliOk = ($pdoc.ExitCode -eq 0) -and ($cdj.ok -eq $true) -and ($keyName -match 'Path') -and ($execStatus -eq 'ok' -or $execStatus -eq 'fixed')
          $docDetail += " env=$keyName exec=$execStatus"
        } catch { $docDetail += ' parse-error' }
      }
      Add-Check 'doctor CLI（Path 混合大小写）→ exit 0 / exec-probe 正常' $docCliOk $docDetail

      # 4.1d 工具配置箱接口（阶段 21）：GET /toolbox/check → 200，36 项 / 6 分类
      $r = Invoke-Http -Method 'GET' -Path '/toolbox/check'
      $tbxHttpOk = $false
      if ($r.Code -eq 200) {
        try {
          $tj = $r.Body | ConvertFrom-Json
          $descOk = @($tj.items | Where-Object { [string]::IsNullOrWhiteSpace($_.what) -or [string]::IsNullOrWhiteSpace($_.functions) -or [string]::IsNullOrWhiteSpace($_.usage) }).Count -eq 0
          $tbxHttpOk = ($tj.summary.total -eq 36) -and (@($tj.items).Count -eq 36) -and (@($tj.categories).Count -eq 6) -and $descOk
        } catch { $tbxHttpOk = $false }
      }
      Add-Check 'GET /toolbox/check → 200（36 项 / 6 分类 / 每项有说明）' $tbxHttpOk ("status=$($r.Code)")

      # 4.1e toolbox CLI（纯脚本检测）：toolbox check --json → exit 0 / 36 项
      $tbxJson = Join-Path $tmp 'toolbox.json'
      $tbxBat = Join-Path $tmp 'toolbox-check.cmd'
      $tbxLines = @(
        '@echo off'
        ('set "WORKSPACE_DIR=' + $isoWs + '"')
        ('"' + $verifyExe + '" toolbox check --json --data-dir "' + $isoData + '" > "' + $tbxJson + '" 2>nul')
      )
      [System.IO.File]::WriteAllLines($tbxBat, $tbxLines, (New-Object System.Text.UTF8Encoding($false)))
      $ptbx = Start-Process -FilePath (Join-Path $env:SystemRoot 'System32\cmd.exe') -ArgumentList @('/c', $tbxBat) -Wait -PassThru -WindowStyle Hidden
      $tbxCliOk = $false
      $tbxDetail = "exit=$($ptbx.ExitCode)"
      if (Test-Path $tbxJson) {
        try {
          $ctj = Get-Content $tbxJson -Raw -Encoding UTF8 | ConvertFrom-Json
          $tbxCliOk = ($ptbx.ExitCode -eq 0) -and ($ctj.summary.total -eq 36) -and (@($ctj.items).Count -eq 36)
          $tbxDetail += " total=$($ctj.summary.total) ok=$($ctj.summary.ok) missing=$($ctj.summary.missing)"
        } catch { $tbxDetail += ' parse-error' }
      }
      Add-Check 'toolbox CLI check --json → exit 0 / 36 项' $tbxCliOk $tbxDetail

      # 4.1f 一键全装脚本（阶段 22）：install/install-all-tools.bat + .ps1 存在且 ps1 语法可解析
      $batOk = Test-Path -LiteralPath (Join-Path $RepoDir 'install\install-all-tools.bat')
      $ps1Path = Join-Path $RepoDir 'install\install-all-tools.ps1'
      $ps1Ok = Test-Path -LiteralPath $ps1Path
      if ($ps1Ok) {
        $toks2 = $null
        $errs2 = $null
        [System.Management.Automation.Language.Parser]::ParseFile($ps1Path, [ref]$toks2, [ref]$errs2) | Out-Null
        $ps1Ok = ($errs2.Count -eq 0)
      }
      Add-Check '一键全装脚本 install-all-tools.bat + .ps1 存在且可解析' ($batOk -and $ps1Ok) ("bat=$batOk ps1=$ps1Ok")

      # 4.2 GET /sessions
      $r = Invoke-Http -Method 'GET' -Path '/sessions'
      Add-Check 'GET /sessions → 200' ($r.Code -eq 200 -and $r.Body -match 'smoke-sess') ("status=$($r.Code) body=$($r.Body.Substring(0, [Math]::Min(120, $r.Body.Length)))")

      # 4.2b 会话已读接口（阶段 19）：POST /sessions/<key>/read → 200 ok:true
      $r = Invoke-Http -Method 'POST' -Path '/sessions/smoke-sess/read'
      Add-Check 'POST /sessions/smoke-sess/read → 200 ok:true（标记已读）' ($r.Code -eq 200 -and $r.Body -match '"ok":true') ("status=$($r.Code) body=$($r.Body.Trim())")

      # 4.3 POST /wake（影子模式，不调模型/不执行工具）
      $taskId = 'verify-smoke-' + (Get-Date -Format 'HHmmss')
      $wakeBody = @{ task_id = $taskId; text = 'hello from verify-windows (shadow smoke)'; session_key = 'smoke-sess' } | ConvertTo-Json -Compress
      $r = Invoke-Http -Method 'POST' -Path '/wake' -Body $wakeBody
      $wakeOk = ($r.Code -eq 200) -and ($r.Body -match [regex]::Escape($taskId))
      Add-Check 'POST /wake → 200 (receipt)' $wakeOk ("status=$($r.Code) body=$($r.Body.Trim())")

      # 等 worker 处理（日志出现 shadow / 任务号，最多 20 秒）
      $processed = $false
      $deadline = (Get-Date).AddSeconds(20)
      $logText = ''
      while ((Get-Date) -lt $deadline) {
        Start-Sleep -Milliseconds 700
        $logText = ''
        foreach ($lf in @($outLog, $errLog, (Join-Path $isoData 'logs\super-agent.log'))) { if (Test-Path $lf) { $logText += (Read-SharedText $lf) } }
        foreach ($lf1 in @(Get-ChildItem (Join-Path $isoData 'memory\l1') -Filter '*.log' -File -ErrorAction SilentlyContinue)) { $logText += (Read-SharedText $lf1.FullName) }
        if ($logText -match [regex]::Escape($taskId)) { $processed = $true; break }
      }
      Add-Check 'wake task processed (shadow, 无外呼)' $processed ("日志命中 $taskId" + $(if ($logText -match 'shadow_agent') { '，status=shadow_agent' } else { '' }))

      # 4.3b 协作群接口（阶段 13）：GET /groups/<root> 200；@未知成员 → 400 中文提示
      $r = Invoke-Http -Method 'GET' -Path ('/groups/' + $taskId)
      Add-Check 'GET /groups/<root> → 200（协作群详情）' ($r.Code -eq 200 -and $r.Body -match 'group_id' -and $r.Body -match 'members') ("status=$($r.Code) bytes=$($r.Body.Length)")
      $badBody = @{ text = '@不存在的成员 你好' } | ConvertTo-Json -Compress
      $r = Invoke-Http -Method 'POST' -Path ('/groups/' + $taskId + '/messages') -Body $badBody
      Add-Check 'POST /groups/<root>/messages @未知成员 → 400 中文提示' ($r.Code -eq 400 -and $r.Body -match '找不到') ("status=$($r.Code) body=$($r.Body.Trim())")

      # 4.4 GET /sessions/smoke-sess
      $r = Invoke-Http -Method 'GET' -Path '/sessions/smoke-sess?n=5'
      Add-Check 'GET /sessions/smoke-sess → 200' ($r.Code -eq 200) ("status=$($r.Code)")

      # 4.5 DELETE /sessions/smoke-sess（会话硬删除）
      $r = Invoke-Http -Method 'DELETE' -Path '/sessions/smoke-sess'
      Add-Check 'DELETE /sessions/smoke-sess → 200 ok:true' ($r.Code -eq 200 -and $r.Body -match '"ok":true') ("status=$($r.Code) body=$($r.Body.Trim())")

      # 4.6 删除后详情应 404
      $r = Invoke-Http -Method 'GET' -Path '/sessions/smoke-sess'
      Add-Check 'GET /sessions/smoke-sess after DELETE → 404' ($r.Code -eq 404) ("status=$($r.Code)")

      # 4.7 确认没有触达线上 LLM（日志里不应有 api.deepseek.com 请求记录；影子分支只记 shadow）
      $logText = ''
      foreach ($lf in @($outLog, $errLog, (Join-Path $isoData 'logs\super-agent.log'))) { if (Test-Path $lf) { $logText += (Read-SharedText $lf) } }
        foreach ($lf1 in @(Get-ChildItem (Join-Path $isoData 'memory\l1') -Filter '*.log' -File -ErrorAction SilentlyContinue)) { $logText += (Read-SharedText $lf1.FullName) }
      $shadowHit = ($logText -match 'shadow_agent') -or ($logText -match 'shadow agent loop')
      Add-Check 'shadow branch taken（无真实执行）' $shadowHit '日志含 shadow_agent / shadow agent loop'
    } catch {
      if (-not ($_.Exception.Message -in @('instance not ready', 'isolated build failed'))) {
        Add-Check 'isolated smoke' $false $_.Exception.Message
      }
    } finally {
      if ($proc -and -not $proc.HasExited) {
        try { Stop-Process -Id $proc.Id -Force -ErrorAction SilentlyContinue } catch { }
        try { Wait-Process -Id $proc.Id -Timeout 5 -ErrorAction SilentlyContinue } catch { }
      }
      foreach ($k in @('SUPER_AGENT_ENV', 'SUPER_AGENT_ENV_FILE', 'ALLOW_SHADOW', 'WORKSPACE_DIR', 'WORKSPACE_STRICT')) {
        if ($oldEnv[$k]) { Set-Item -Path ("Env:" + $k) -Value $oldEnv[$k] } else { Remove-Item ("Env:" + $k) -ErrorAction SilentlyContinue }
      }
      if ($KeepTemp) { Write-Host "  [temp kept] $tmp" }
      else { try { Remove-Item -Path $tmp -Recurse -Force -ErrorAction SilentlyContinue } catch { } }
    }
  }
}

# ---------- 5. L3：服务化 / 计划任务 / 升级回滚（全部只读 / 隔离 DryRun） ----------
if (-not $SkipDryRun) {
  Write-Host '--- 5. L3 服务化 / 计划任务 / 升级回滚 ---'
  $ps = Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
  if (-not (Test-Path $ps)) { $ps = 'powershell.exe' }
  $agentExe = Join-Path $Repo 'bin\super-agent.exe'
  $l3Tmp = Join-Path $env:TEMP ('sa007-verify-l3-' + [guid]::NewGuid().ToString('N').Substring(0, 10))
  try {
    if (-not (Test-Path $agentExe)) {
      Add-Check 'L3 super-agent.exe 已构建' $false $agentExe
    }

    # 5.1 服务安装/卸载脚本 DryRun
    $svcScript = Join-Path $Repo 'install\install-service.ps1'
    $r = Run-Native $ps @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $svcScript, '-DryRun') $Repo 120
    $ok = ($r.Code -eq 0) -and ($r.Out -match '\[service RESULT\] DRYRUN') -and ($r.Out -match 'delayed-auto') -and ($r.Out -match 'sc\.exe failure')
    Add-Check 'install-service.ps1 -DryRun (sc create/failure/delayed-auto)' $ok (@($r.Out -split "`n") | Where-Object { $_ -match 'DryRun: sc\.exe create|RESULT' } | Select-Object -First 2) -join ' | '
    if (-not $ok) { Write-Host $r.Out; Write-Host $r.Err }

    $usvcScript = Join-Path $Repo 'install\uninstall-service.ps1'
    $r = Run-Native $ps @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $usvcScript, '-DryRun') $Repo 120
    $ok = ($r.Code -eq 0) -and ($r.Out -match '\[service RESULT\] DRYRUN') -and ($r.Out -match 'sc\.exe delete')
    Add-Check 'uninstall-service.ps1 -DryRun (sc stop/delete)' $ok (@($r.Out -split "`n") | Where-Object { $_ -match 'DryRun: sc\.exe|RESULT' } | Select-Object -First 2) -join ' | '
    if (-not $ok) { Write-Host $r.Out; Write-Host $r.Err }

    # 5.2 task-plan：6 个任务、触发器时间、参数生成（internal/schedule 单测 + 真实 exe 冒烟）
    if (Test-Path $agentExe) {
      $r = Run-Native $agentExe @('task-plan', '--exe', 'C:\sa007\bin\super-agent.exe', '--data-dir', 'C:\ProgramData\super-agent\data', '--env-file', 'C:\ProgramData\super-agent\.env') $Repo 60
      $planOk = $false; $planDetail = ($r.Err + ' ' + $r.Out).Trim()
      if ($r.Code -eq 0 -and $r.Out) {
        try {
          $plan = $r.Out | ConvertFrom-Json
          $tasks = @($plan.tasks)
          $names = @($tasks | ForEach-Object { $_.name })
          $bk = @($tasks | Where-Object { $_.name -eq 'sa007-backup' })
          $rf = @($tasks | Where-Object { $_.name -eq 'sa007-refine' })
          $se = @($tasks | Where-Object { $_.name -eq 'sa007-selfevolve' })
          $hb = @($tasks | Where-Object { $_.name -eq 'sa007-heartbeat' })
          $wd = @($tasks | Where-Object { $_.name -eq 'sa007-watchdog' })
          $rs = @($tasks | Where-Object { $_.name -eq 'sa007-registry-sync' })
          $allOk = ($tasks.Count -eq 6) -and $bk.Count -eq 1 -and $rf.Count -eq 1 -and $se.Count -eq 1 -and $hb.Count -eq 1 -and $wd.Count -eq 1 -and $rs.Count -eq 1
          if ($allOk) {
            $allOk = ($bk[0].trigger -eq 'DAILY' -and $bk[0].time -eq '03:30') -and
                     ($rf[0].trigger -eq 'DAILY' -and $rf[0].time -eq '04:00') -and
                     ($se[0].trigger -eq 'DAILY' -and $se[0].time -eq '04:30') -and
                     ($rs[0].trigger -eq 'DAILY' -and $rs[0].time -eq '04:10') -and
                     ($hb[0].trigger -eq 'MINUTE' -and $hb[0].every_minutes -eq 5) -and
                     ($wd[0].trigger -eq 'MINUTE' -and $wd[0].every_minutes -eq 5) -and
                     ($bk[0].wrapper_content -match 'ledger-backup') -and
                     ($rf[0].wrapper_content -match 'refine-run') -and
                     ($se[0].wrapper_content -match 'selfevolve-run') -and
                     ($rs[0].wrapper_content -match 'registry-sync --missing') -and
                     ($hb[0].wrapper_content -match 'heartbeat-run') -and
                     ($wd[0].wrapper_content -match 'watchdog-run') -and
                     ((@($bk[0].schtasks_args) -join ' ') -match '/SC DAILY /ST 03:30') -and
                     ((@($hb[0].schtasks_args) -join ' ') -match '/SC MINUTE /MO 5')
          }
          $planOk = $allOk
          $planDetail = ("tasks={0} [{1}]" -f $tasks.Count, ($names -join ','))
        } catch { $planDetail = "JSON parse: $($_.Exception.Message)" }
      }
      Add-Check 'task-plan → 6 任务定义（backup/refine/selfevolve/registry-sync/heartbeat/watchdog）' $planOk $planDetail
      if (-not $planOk) { Write-Host $r.Out; Write-Host $r.Err }

      # 5.3 health-gate：死端口应快速返回 exit 3（不健康）
      $r = Run-Native $agentExe @('health-gate', '--url', 'http://127.0.0.1:1', '--timeout', '1', '--interval', '200ms') $Repo 30
      Add-Check 'health-gate 不可达 → exit 3（回滚判定不健康）' ($r.Code -eq 3) ("exit=$($r.Code)")
    }

    # 5.4 install-tasks.ps1 DryRun（隔离临时路径，不写盘）
    $tasksScript = Join-Path $Repo 'install\install-tasks.ps1'
    if (Test-Path $agentExe) {
      $r = Run-Native $ps @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $tasksScript, '-DryRun', '-ExePath', $agentExe, '-DataDir', (Join-Path $l3Tmp 'data'), '-EnvFile', (Join-Path $l3Tmp 'l3.env'), '-WrapperDir', (Join-Path $l3Tmp 'tasks'), '-WorkDir', $l3Tmp) $Repo 120
      $ok = ($r.Code -eq 0) -and ($r.Out -match '\[tasks RESULT\] DRYRUN（6 个任务）') -and ($r.Out -match 'sa007-backup') -and ($r.Out -match 'sa007-refine') -and ($r.Out -match 'sa007-selfevolve') -and ($r.Out -match 'sa007-heartbeat') -and ($r.Out -match 'sa007-watchdog') -and ($r.Out -match 'SUPER_AGENT_EXTERNAL_SCHEDULER=1')
      Add-Check 'install-tasks.ps1 -DryRun (6 任务 + 外部调度开关)' $ok (@($r.Out -split "`n") | Where-Object { $_ -match 'RESULT|SUPER_AGENT_EXTERNAL_SCHEDULER' } | Select-Object -First 2) -join ' | '
      if (-not $ok) { Write-Host $r.Out; Write-Host $r.Err }
    }

    # 5.4b install-tasks.ps1 -DryRun 不要求 exe 存在（全新机器首次预览也能出 6 任务计划）
    $missingExe = Join-Path $l3Tmp 'no-such-exe\super-agent.exe'
    $r = Run-Native $ps @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $tasksScript, '-DryRun', '-ExePath', $missingExe, '-DataDir', (Join-Path $l3Tmp 'data'), '-EnvFile', (Join-Path $l3Tmp 'l3.env'), '-WrapperDir', (Join-Path $l3Tmp 'tasks'), '-WorkDir', $l3Tmp) $Repo 120
    $ok = ($r.Code -eq 0) -and ($r.Out -match '\[tasks RESULT\] DRYRUN') -and ($r.Out -match 'sa007-backup') -and ($r.Out -match 'sa007-refine') -and ($r.Out -match 'sa007-selfevolve') -and ($r.Out -match 'sa007-registry-sync') -and ($r.Out -match 'sa007-heartbeat') -and ($r.Out -match 'sa007-watchdog') -and ($r.Out -match '\[tasks WARN\]')
    Add-Check 'install-tasks.ps1 -DryRun（exe 不存在也 exit 0 + 6 任务预览）' $ok (@($r.Out -split "`n") | Where-Object { $_ -match 'RESULT|WARN' } | Select-Object -First 2) -join ' | '
    if (-not $ok) { Write-Host $r.Out; Write-Host $r.Err }

    # 5.5 upgrade-rollback.ps1 DryRun + SelfTest（健康失败→rollback 决策）
    $upScript = Join-Path $Repo 'install\upgrade-rollback.ps1'
    $r = Run-Native $ps @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $upScript, '-DryRun', '-ServiceName', 'sa007-l3-dry', '-NewExe', $agentExe, '-DataDir', (Join-Path $l3Tmp 'data'), '-HealthUrl', 'http://127.0.0.1:1') $Repo 120
    $ok = ($r.Code -eq 0) -and ($r.Out -match '\[upgrade RESULT\] DRYRUN') -and ($r.Out -match 'commit') -and ($r.Out -match 'rollback')
    Add-Check 'upgrade-rollback.ps1 -DryRun (停服/备份/替换/健康门/回滚)' $ok (@($r.Out -split "`n") | Where-Object { $_ -match 'RESULT|DryRun: 5\)' } | Select-Object -First 2) -join ' | '
    if (-not $ok) { Write-Host $r.Out; Write-Host $r.Err }

    $r = Run-Native $ps @('-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', $upScript, '-SelfTest') $Repo 60
    $ok = ($r.Code -eq 0) -and ($r.Out -match '\[upgrade RESULT\] SELFTEST_PASS') -and ($r.Out -match 'phase=new health_ok=False') -and ($r.Out -match 'phase=rollback health_ok=True')
    Add-Check 'upgrade-rollback.ps1 -SelfTest（健康失败→rollback 决策）' $ok (@($r.Out -split "`n") | Where-Object { $_ -match 'SelfTest|RESULT' } | Select-Object -First 5) -join ' | '
    if (-not $ok) { Write-Host $r.Out; Write-Host $r.Err }
  } finally {
    if (Test-Path $l3Tmp) { Remove-Item -Path $l3Tmp -Recurse -Force -ErrorAction SilentlyContinue }
  }

  # 5.6 L3 新单测（服务生命周期 / 任务计划参数 / 心跳 / 回滚决策 / 一次性子命令）
  $go = (Get-Command go -ErrorAction SilentlyContinue | Select-Object -First 1).Source
  if ($go) {
    $l3pkgs = @('./internal/winservice', './internal/schedule', './internal/heartbeat', './internal/selfevolve', './internal/watchdog', './cmd/super-agent')
    $r = Run-Native $go (@('test', '-count=1') + $l3pkgs) $Repo 1800
    $tail = (@($r.Out -split "`n") | Where-Object { $_ -match '^(ok|FAIL|---)' } | Select-Object -Last 8) -join ' | '
    Add-Check 'go test L3 新单测 -count=1 (winservice/schedule/heartbeat/selfevolve/watchdog/cmd)' ($r.Code -eq 0) $tail
    if ($r.Code -ne 0) { Write-Host $r.Out; Write-Host $r.Err }
  } else { Add-Check 'go test L3 新单测' $false 'go 不在 PATH' }
}

# ---------- 汇总 ----------
Write-Host ''
Write-Host '============================================================'
Write-Host ' 验收汇总'
Write-Host '============================================================'
foreach ($r in $script:Results) {
  Write-Host ("  {0,-5} {1}{2}" -f $r.status, $r.name, $(if ($r.detail) { ' — ' + $r.detail } else { '' }))
}
$fail = @($script:Results | Where-Object { $_.status -eq 'FAIL' })
Write-Host ("总计 {0} 项，PASS {1}，FAIL {2}" -f $script:Results.Count, ($script:Results.Count - $fail.Count), $fail.Count)
if ($fail.Count -gt 0) { Write-Host '[VERIFY RESULT] FAIL'; exit 1 }
Write-Host '[VERIFY RESULT] PASS'
exit 0
