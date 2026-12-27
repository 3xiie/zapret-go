@echo off
setlocal EnableExtensions DisableDelayedExpansion
set "ERRORLEVEL="
pushd "%~dp0" || goto directory_error
call ".\zapret.cmd" %*
set "rc=%ERRORLEVEL%"
popd
if "%rc%"=="0" exit /b 0
echo Application exited with code %rc%.
pause
exit /b %rc%

:directory_error
echo Cannot open the application directory.
pause
exit /b 1
