@echo off
setlocal
chcp 65001 >nul
pushd "%~dp0" || exit /b 1
if exist "feedback-bot.exe" goto configure
where go.exe >nul 2>&1
if errorlevel 1 (
    echo Open the Windows release archive, or install Go 1.22+ to build the source.
    goto failed
)
go build -buildvcs=false -trimpath -o feedback-bot.exe ./cmd/feedback-bot
if errorlevel 1 goto failed

:configure
if defined FEEDBACK_BOT_TOKEN goto launch
if exist "bot.token" goto launch
echo Получите токен для своего бота в Telegram у @BotFather. Введите его в этом окне.
powershell.exe -NoProfile -Command "$ErrorActionPreference = 'Stop'; $secret = Read-Host 'Telegram bot token' -AsSecureString; $plain = [System.Net.NetworkCredential]::new('', $secret).Password.Trim(); if ($plain -cnotmatch '^[0-9]+:[A-Za-z0-9_-]+$') { throw 'Invalid Telegram token format' }; [System.IO.File]::WriteAllText((Join-Path (Get-Location) 'bot.token'), $plain)"
if errorlevel 1 goto failed

:launch
".\feedback-bot.exe"
if errorlevel 1 goto failed
popd
exit /b 0

:failed
echo Для выхода нажмите любую клавишу.
pause >nul
popd
exit /b 1
