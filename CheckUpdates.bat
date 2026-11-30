@echo off
setlocal
pushd "%~dp0" || exit /b 1

git fetch
if not errorlevel 1 git status --short --branch
set "RESULT=%ERRORLEVEL%"
echo.
if not "%RESULT%"=="0" echo Update check failed. See Git's message above.

popd
pause
exit /b %RESULT%
