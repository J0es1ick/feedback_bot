@echo off
setlocal
chcp 65001 >nul
pushd "%~dp0" || exit /b 1
if exist "feedback-bot.exe" goto configure
where go.exe >nul 2>&1
if errorlevel 1 goto download
go build -buildvcs=false -trimpath -o feedback-bot.exe ./cmd/feedback-bot
if errorlevel 1 goto failed
goto configure

:download
echo Загружаю готовую сборку бота для Windows x64 с GitHub...
rem Only install the executable from the matching, checksum-pinned release.
powershell.exe -NoProfile -Command ^
  "$ErrorActionPreference = 'Stop';" ^
  "$url = 'https://github.com/J0es1ick/feedback_bot/releases/download/v1.0.0/feedback-bot-v1.0.0-windows-x64.zip';" ^
  "$sha = '467b66ce56581c27ae4cc39f16be5a0b5bbc932ed91586d3d2395f4a08dd5e11';" ^
  "$file = [IO.Path]::GetTempFileName(); $staged = Join-Path (Get-Location) ([IO.Path]::GetRandomFileName());" ^
  "try {" ^
  "  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $file;" ^
  "  $hash = [Security.Cryptography.SHA256]::Create(); $stream = [IO.File]::OpenRead($file);" ^
  "  try { $actual = [BitConverter]::ToString($hash.ComputeHash($stream)).Replace('-','') } finally { $stream.Dispose(); $hash.Dispose() };" ^
  "  if ($actual -ne $sha) { throw 'ZIP checksum mismatch' };" ^
  "  Add-Type -AssemblyName System.IO.Compression.FileSystem; $zip = [IO.Compression.ZipFile]::OpenRead($file);" ^
  "  try { [IO.Compression.ZipFileExtensions]::ExtractToFile($zip.GetEntry('feedback-bot.exe'), $staged) } finally { $zip.Dispose() };" ^
  "  [IO.File]::Move($staged, (Join-Path (Get-Location) 'feedback-bot.exe'));" ^
  "} finally { [IO.File]::Delete($file); [IO.File]::Delete($staged) }"
if not errorlevel 1 goto configure
echo Если загрузка недоступна, скачайте Windows x64 ZIP на другом ПК:
echo https://github.com/J0es1ick/feedback_bot/releases/latest
goto failed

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
