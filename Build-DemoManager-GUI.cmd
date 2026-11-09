@echo off
setlocal
chcp 65001 >nul
pushd "%~dp0"
where go >nul 2>&1
if errorlevel 1 (
  echo Building requires Go on PATH: https://go.dev/dl/
  pause
  popd
  exit /b 1
)
if not exist "build" mkdir "build"
go build -trimpath -ldflags="-H=windowsgui" -o "DemoManager.exe" "./cmd/demo-manager-gui"
if errorlevel 1 (
  echo GUI executable build FAILED.
  pause
  popd
  exit /b 1
)
copy /y "DemoManager.exe" "build\DemoManager.exe" >nul
if errorlevel 1 (
  echo Main EXE built, but failed to copy the backup to build folder.
  pause
  popd
  exit /b 1
)
echo GUI executable built: DemoManager.exe (also build\DemoManager.exe)
pause
popd
exit /b 0
