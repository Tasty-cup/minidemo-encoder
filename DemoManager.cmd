@echo off
setlocal
chcp 65001 >nul
pushd "%~dp0"
where go >nul 2>&1
if errorlevel 1 (
  echo Go is not installed or not on PATH. Install Go first: https://go.dev/dl/
  pause
  popd
  exit /b 1
)
go run .\cmd\demo-manager %*
set "rc=%errorlevel%"
if not "%rc%"=="0" (
  echo.
  echo Demo Manager exited with an error.
  pause
)
popd
exit /b %rc%
