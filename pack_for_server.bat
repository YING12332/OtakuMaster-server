@echo off
setlocal
cd /d "%~dp0"
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0tools\pack-cloud.ps1"
if errorlevel 1 (
  echo [ERROR] Packaging failed. Do not upload this build.
  exit /b 1
)
echo Upload the new dist\cloud-...\otaku-cloud.tar.gz file only.
