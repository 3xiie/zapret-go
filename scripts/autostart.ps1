#Requires -Version 5.1
#Requires -RunAsAdministrator
param([switch]$ValidateOnly)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$name = 'zapret-go'
$dest = Join-Path ([Environment]::GetFolderPath('ProgramFiles')) $name
if (-not [Environment]::Is64BitProcess) { throw 'Run 64-bit PowerShell.' }
if ((Test-Path -LiteralPath $dest) -or (Get-ScheduledTask | Where-Object { $_.TaskPath -eq '\' -and $_.TaskName -eq $name })) {
    throw 'Existing zapret-go installation or task. Nothing changed.'
}
if (Get-Process -Name winws2 -ErrorAction SilentlyContinue) { throw 'Stop winws2 first.' }
foreach ($marker in 'pre-test.env', 'pre-test.stopped') {
    if (Test-Path -LiteralPath (Join-Path $root ".state\$marker")) { throw 'Recover the interrupted test first.' }
}

# The boot task must never execute the editable checkout as SYSTEM.
New-Item -ItemType Directory -Path $dest | Out-Null
try {
    foreach ($dir in 'bin','profiles','lists','lua') {
        $target = Join-Path $dest $dir
        New-Item -ItemType Directory -Path $target | Out-Null
        $filter = @{bin='*.bin'; profiles='*.conf'; lists='*.txt'; lua='*.lua'}[$dir]
        Get-ChildItem -LiteralPath (Join-Path $root $dir) -File -Filter $filter | ForEach-Object {
            [IO.File]::Copy($_.FullName, (Join-Path $target $_.Name))
        }
    }
    foreach ($file in 'bin\zapret-tui.exe','bin\winws2.exe','bin\cygwin1.dll','bin\WinDivert.dll','bin\WinDivert64.sys','config.default.env','zapret.cmd','config.env') {
        $src = Join-Path $root $file
        if ($file -eq 'config.env' -and !(Test-Path -LiteralPath $src)) { continue }
        [IO.File]::Copy($src, (Join-Path $dest $file))
    }
    $exe = Join-Path $dest 'bin\zapret-tui.exe'
    & $exe check
    if ($LASTEXITCODE -ne 0) { throw 'Profile validation failed.' }
    $action = New-ScheduledTaskAction -Execute $exe -WorkingDirectory $dest -Argument 'start'
    $trigger = New-ScheduledTaskTrigger -AtStartup
    $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
    if (!$ValidateOnly) {
        Register-ScheduledTask -TaskName $name -TaskPath '\' -Action $action -Trigger $trigger -Settings $settings -User 'SYSTEM' -RunLevel Highest | Out-Null
    }
} catch {
    Remove-Item -LiteralPath $dest -Recurse -Force
    throw
}
if ($ValidateOnly) {
    Remove-Item -LiteralPath $dest -Recurse -Force
} else {
    Write-Host "Enabled at boot. Manage the installed copy with: `"$dest\zapret.cmd`" status|stop|start"
    Write-Host "Disable startup: Disable-ScheduledTask -TaskName '$name' -TaskPath '\'"
}
