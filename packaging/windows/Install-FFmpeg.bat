@echo off
setlocal DisableDelayedExpansion
echo BeamDesk uses FFmpeg to share your screen.
where winget >nul 2>&1
if errorlevel 1 goto manual
choice /m "Install Gyan.FFmpeg with Windows Package Manager and accept the source and package agreements"
if errorlevel 2 exit /b 0
winget install -e --id Gyan.FFmpeg --accept-source-agreements --accept-package-agreements
if errorlevel 1 goto manual
echo Installation complete. Close BeamDesk and reopen Start BeamDesk.bat.
pause
exit /b 0

:manual
echo Windows Package Manager is unavailable or the install failed.
echo Download a Windows build from https://ffmpeg.org/download.html
echo Extract it and add the bin folder containing ffmpeg.exe to your PATH.
echo Then reopen Start BeamDesk.bat.
pause
exit /b 1
