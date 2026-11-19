@echo off
chcp 65001 >nul
title Mirbox Uninstall
echo Uninstalling Mirbox (file associations + mounts)...
"%~dp0Mirbox.exe" --uninstall
if errorlevel 1 (
  echo Fallback: cleaning registry keys with PowerShell...
  powershell -NoProfile -ExecutionPolicy Bypass -Command ^
    "$exts='zip 7z rar tar cab iso img bin dd raw nrg mdf mds cue sub wim vhd vhdx vmdk qcow qcow2 gz bz2 xz'.Split(' '); foreach($e in $exts){ $k='HKCU:\Software\Classes\.'+$e; if(Test-Path $k){ Remove-ItemProperty -Path $k -Name '(default)' -ErrorAction SilentlyContinue }; Remove-Item ('HKCU:\Software\Classes\Mirbox.'+$e) -Recurse -Force -ErrorAction SilentlyContinue }; Remove-Item 'HKCU:\Software\Mirbox' -Recurse -Force -ErrorAction SilentlyContinue; Write-Host 'Registry cleaned.'"
)
echo.
pause
