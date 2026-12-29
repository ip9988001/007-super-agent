@echo off
chcp 65001 >nul
setlocal
cd /d "%~dp0"
net session >nul 2>&1
if not "%errorlevel%"=="0" (
  echo [007] 正在申请管理员权限（只需一次 UAC 授权）...
  powershell -NoProfile -ExecutionPolicy Bypass -Command "Start-Process -FilePath '%~f0' -Verb RunAs"
  exit /b
)
echo [007] 管理员权限已获取：开始检测并下载/安装/部署全部推荐工具...
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0install-all-tools.ps1" %*
set "RC=%ERRORLEVEL%"
echo.
if "%RC%"=="0" (echo [007] 完成：全部工具已安装/部署或已就绪。) else (echo [007] 流程结束但有失败项，退出码 %RC%，详见上方日志。)
pause
exit /b %RC%
