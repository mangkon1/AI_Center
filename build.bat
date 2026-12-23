@echo off
setlocal
cd /d "%~dp0"

rem AI Center build script for Command Prompt.
rem Usage: build.bat [version]     (default version: 1.0.0)
rem Runs "go test ./..." then builds a single AI_Center.exe with embedded web UI.

set "GO_EXE="
where go >nul 2>nul && set "GO_EXE=go"
if not defined GO_EXE if defined GO if exist "%GO%" set "GO_EXE=%GO%"
if not defined GO_EXE if exist "%USERPROFILE%\Tools\go\bin\go.exe" set "GO_EXE=%USERPROFILE%\Tools\go\bin\go.exe"
if not defined GO_EXE if exist "C:\Go\bin\go.exe" set "GO_EXE=C:\Go\bin\go.exe"

if not defined GO_EXE (
  echo [AI Center] Go was not found. Install Go 1.23+ and add it to PATH, or set GO to go.exe.
  exit /b 1
)

set "VERSION=%~1"
if "%VERSION%"=="" set "VERSION=1.0.0"

echo [1/2] Running tests: go test ./...
"%GO_EXE%" test ./...
if errorlevel 1 (
  echo [AI Center] Tests failed.
  exit /b 1
)

echo [2/2] Building AI_Center.exe (version %VERSION%)...
"%GO_EXE%" build -trimpath -ldflags "-s -w -X main.version=%VERSION%" -o AI_Center.exe .
if errorlevel 1 (
  echo [AI Center] Build failed.
  exit /b 1
)

echo.
echo Build succeeded: %CD%\AI_Center.exe
AI_Center.exe version
endlocal
