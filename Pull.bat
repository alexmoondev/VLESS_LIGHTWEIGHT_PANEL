@echo off
setlocal
pushd "%~dp0" || exit /b 1

git pull --ff-only
set "RESULT=%ERRORLEVEL%"
echo.
if not "%RESULT%"=="0" echo Pull failed. See Git's message above.

popd
pause
exit /b %RESULT%
