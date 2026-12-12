@echo off
setlocal
cd /d "%~dp0"
medcare.exe setup
if errorlevel 1 pause
