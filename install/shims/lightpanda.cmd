@echo off
rem 007 Windows lightpanda compatibility shim (ASCII only: cmd.exe codepage safe).
rem
rem There is no official lightpanda build for Windows. This shim exposes the
rem commonly used lightpanda CLI surface on top of headless Chromium
rem (Playwright chromium, launched via chrome-nosandbox.cmd):
rem
rem   lightpanda version                      replacement note + Chromium version
rem   lightpanda help                         usage
rem   lightpanda fetch <url>                  rendered DOM on stdout
rem   lightpanda fetch <url> --dump html      same
rem   lightpanda fetch <url> --dump markdown / semantic_tree
rem                                           accepted, degrades to HTML DOM
rem   lightpanda fetch <url> --json / --dump-max-bytes N / --cookie FILE
rem                                           accepted, ignored
rem   lightpanda <url>                        same as lightpanda fetch <url>
rem
rem No hardcoded drive paths: the Chromium launcher is looked up next to this
rem script (%~dp0chrome-nosandbox.cmd) first, then on PATH.
setlocal EnableExtensions DisableDelayedExpansion

set "SUBCMD=%~1"
if /i "%SUBCMD%"=="version" goto :version
if /i "%SUBCMD%"=="--version" goto :version
if /i "%SUBCMD%"=="-v" goto :version
if /i "%SUBCMD%"=="help" goto :usage
if /i "%SUBCMD%"=="--help" goto :usage
if /i "%SUBCMD%"=="-h" goto :usage
if "%SUBCMD%"=="" goto :usage

set "URL="
set "DUMP="
:parse
if "%~1"=="" goto :parsed
set "A=%~1"
if /i "%A%"=="fetch" (
  shift
  goto :parse
)
if /i "%A%"=="--dump" (
  shift
  set "DUMP=%~1"
  shift
  goto :parse
)
if /i "%A%"=="--dump-max-bytes" (
  shift
  shift
  goto :parse
)
if /i "%A%"=="--cookie" (
  shift
  shift
  goto :parse
)
if /i "%A%"=="--cookie-jar" (
  shift
  shift
  goto :parse
)
if /i "%A%"=="--wait-ms" (
  shift
  shift
  goto :parse
)
if /i "%A%"=="--json" (
  shift
  goto :parse
)
if /i "%A%"=="--no-tls-verify" (
  shift
  goto :parse
)
if /i "%A%"=="--dump-max-bytes=*" (
  shift
  goto :parse
)
if /i "%A%"=="--cookie=*" (
  shift
  goto :parse
)
if not defined URL (
  set "URL=%A%"
  shift
  goto :parse
)
shift
goto :parse

:parsed
if not defined URL goto :usage

call :find_cn
if not defined CN goto :no_chrome
"%CN%" --dump-dom "%URL%"
exit /b %ERRORLEVEL%

:version
echo lightpanda (Windows replacement: headless Chromium via chrome-nosandbox.cmd; not the official engine)
powershell.exe -NoProfile -Command "$c = @($env:CHROME_EXE, $env:CHROME_PATH) | Where-Object { $_ -and (Test-Path $_) -and ($_ -notlike '*.cmd') -and ($_ -notlike '*.bat') } | Select-Object -First 1; if (-not $c) { $root = $env:PLAYWRIGHT_BROWSERS_PATH; if (-not $root) { $root = Join-Path $env:LOCALAPPDATA 'ms-playwright' }; $c = Get-ChildItem -Path (Join-Path $root 'chromium-*\chrome-win*\chrome.exe') -ErrorAction SilentlyContinue | Sort-Object FullName -Descending | Select-Object -First 1 -ExpandProperty FullName }; if ($c) { $v = (Get-Item $c).VersionInfo.ProductVersion; Write-Output ('Chromium ' + $v + ' [' + $c + ']') } else { Write-Output 'Chromium not found (run: npx playwright install chromium)' }"
exit /b 0

:usage
echo lightpanda (Windows replacement shim via headless Chromium / chrome-nosandbox.cmd)
echo.
echo Usage:
echo   lightpanda version
echo   lightpanda help
echo   lightpanda fetch ^<url^> [--dump html^|markdown^|semantic_tree] [--json]
echo                       [--dump-max-bytes N] [--cookie FILE] [--wait-ms N]
echo   lightpanda ^<url^>
echo.
echo Output is the rendered HTML DOM. --dump markdown / semantic_tree are accepted
echo for compatibility and degrade to HTML; --json / --dump-max-bytes / --cookie
echo are accepted and ignored. Not supported: serve, mcp, semantic_tree JSON.
exit /b 0

:find_cn
set "CN=%~dp0chrome-nosandbox.cmd"
if exist "%CN%" exit /b 0
set "CN="
for %%I in (chrome-nosandbox.cmd) do set "CN=%%~$PATH:I"
exit /b 0

:no_chrome
echo lightpanda: chrome-nosandbox.cmd not found next to this shim or on PATH 1>&2
exit /b 3
