@echo off
setlocal
cd /d "%~dp0"

rem AI Center build wrapper for Command Prompt.
rem Usage: build.bat [version]     (default version: 1.2.0)
rem Delegates to build.ps1: runs tests, builds AI_Center.exe plus dist\ cross-platform binaries.

set "VERSION=%~1"
if "%VERSION%"=="" (
  powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0build.ps1"
) else (
  powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0build.ps1" -Version "%VERSION%"
)
if errorlevel 1 exit /b 1
endlocal
