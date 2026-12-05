@echo off
rem Build the single-file iris.exe (web UI is embedded).
cd /d "%~dp0"
set CGO_ENABLED=0
go build -trimpath -ldflags "-s -w" -o iris.exe ./cmd/server
if errorlevel 1 (
  echo Build failed.
  exit /b 1
)
echo OK: iris.exe built. Double-click it or run from a terminal.
