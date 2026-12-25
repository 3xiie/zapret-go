@echo off
setlocal
pushd "%~dp0" || exit /b 1
if not exist "bin\zapret-tui.exe" (
    echo Run .\install.ps1 first. 1>&2
    popd
    exit /b 1
)
"bin\zapret-tui.exe" %*
set "result=%errorlevel%"
popd
exit /b %result%
