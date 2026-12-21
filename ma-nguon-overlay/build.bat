@echo off
chcp 65001 >nul
cd /d "%~dp0"
title Build VNUT Auto Nuoi

where go >nul 2>nul
if errorlevel 1 (
  echo.
  echo  [LOI] May chua cai Go.
  echo  1. Tai Go tai: https://go.dev/dl/  ^(chon ban Windows .msi^)
  echo  2. Cai dat xong, DONG cua so nay va bam dup build.bat lan nua.
  echo.
  start "" "https://go.dev/dl/"
  pause
  exit /b 1
)

echo Dang build VNUT-AutoNuoi.exe ...
go build -trimpath -ldflags "-H windowsgui -s -w" -o VNUT-AutoNuoi.exe .
if errorlevel 1 (
  echo.
  echo  [LOI] Build that bai. Chup man hinh cua so nay gui lai de duoc ho tro.
  pause
  exit /b 1
)

echo.
echo  XONG! File VNUT-AutoNuoi.exe nam trong thu muc nay.
explorer /select,"%~dp0VNUT-AutoNuoi.exe"
pause
