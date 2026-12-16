@echo off
setlocal DisableDelayedExpansion
pushd "%~dp0" || (pause & exit /b 1)
.\beamdesk.exe %*
set "result=%errorlevel%"
popd
if not "%result%"=="0" (
    echo BeamDesk stopped with error %result%.
    pause
)
exit /b %result%
