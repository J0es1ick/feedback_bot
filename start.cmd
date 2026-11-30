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
echo Downloading the Windows x64 build from GitHub...
powershell.exe -NoProfile -Command ^
  "$ErrorActionPreference = 'Stop'; $tag = 'v1.1.0'; $name = 'feedback-bot-' + $tag + '-windows-x64.zip';" ^
  "$r = Invoke-RestMethod -Uri ('https://api.github.com/repos/J0es1ick/feedback_bot/releases/tags/' + $tag);" ^
  "$asset = $r.assets | Where-Object name -eq $name; if ($asset.digest -notmatch '^sha256:[0-9a-f]{64}$') { throw 'Release checksum unavailable' };" ^
  "$file = [IO.Path]::GetTempFileName(); $stage = Join-Path (Get-Location) ([IO.Path]::GetRandomFileName());" ^
  "try { Invoke-WebRequest -UseBasicParsing -Uri $asset.browser_download_url -OutFile $file;" ^
  "  $hash = [Security.Cryptography.SHA256]::Create(); $s = [IO.File]::OpenRead($file);" ^
  "  try { $actual = 'sha256:' + [BitConverter]::ToString($hash.ComputeHash($s)).Replace('-','') } finally { $s.Dispose(); $hash.Dispose() };" ^
  "  if ($actual -ne $asset.digest) { throw 'ZIP checksum mismatch' };" ^
  "  Add-Type -AssemblyName System.IO.Compression.FileSystem; $zip = [IO.Compression.ZipFile]::OpenRead($file);" ^
  "  try { [IO.Compression.ZipFileExtensions]::ExtractToFile($zip.GetEntry('feedback-bot.exe'), $stage) } finally { $zip.Dispose() };" ^
  "  [IO.File]::Move($stage, (Join-Path (Get-Location) 'feedback-bot.exe'))" ^
  "} finally { [IO.File]::Delete($file); [IO.File]::Delete($stage) }"
if not errorlevel 1 goto configure
echo Extract the matching Windows x64 release ZIP or build with Go.
goto failed

:configure
if /i "%~1"=="-setup-proxy" goto setup_proxy
if defined FEEDBACK_BOT_TOKEN goto launch
if exist "bot.token" goto launch
echo Получите токен для своего бота в Telegram у @BotFather. Введите его в этом окне.
powershell.exe -NoProfile -Command "$ErrorActionPreference = 'Stop'; $secret = Read-Host 'Telegram bot token' -AsSecureString; $plain = [System.Net.NetworkCredential]::new('', $secret).Password.Trim(); if ($plain -cnotmatch '^[0-9]+:[A-Za-z0-9_-]+$') { throw 'Invalid Telegram token format' }; [System.IO.File]::WriteAllText((Join-Path (Get-Location) 'bot.token'), $plain)"
if errorlevel 1 goto failed

:launch
".\feedback-bot.exe"
goto result
:setup_proxy
".\feedback-bot.exe" -setup-proxy
:result
if errorlevel 1 goto failed
popd
exit /b 0

:failed
echo Для выхода нажмите любую клавишу.
pause >nul
popd
exit /b 1
