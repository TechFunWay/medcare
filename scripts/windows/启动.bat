@echo off
setlocal
cd /d "%~dp0"

rem 首次运行进入交互式 setup，以后按保存配置后台启动
if exist "medcare.config.json" (
  medcare.exe start --open
) else (
  medcare.exe setup
)

if errorlevel 1 (
  echo.
  echo 启动失败，请把上面的错误信息截图发给作者。
  pause
)
