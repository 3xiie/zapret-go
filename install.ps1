#Requires -Version 5.1
$ErrorActionPreference = 'Stop'
$arch = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) { $arch = $env:PROCESSOR_ARCHITEW6432 }
if ($env:OS -ne 'Windows_NT' -or $arch -ne 'AMD64' -or [Environment]::OSVersion.Version.Major -lt 10) {
    throw 'Windows 10/11 x64 is required.'
}
$sourceBuild = Test-Path -LiteralPath (Join-Path $PSScriptRoot 'tui\go.mod')
if ($sourceBuild -and ((go env GOOS) -ne 'windows' -or (go env GOARCH) -ne 'amd64')) {
    throw 'Install Go for Windows amd64 and check GOOS and GOARCH.'
}
foreach ($tool in 'curl.exe','ping.exe') { Get-Command $tool -ErrorAction Stop | Out-Null }

$revision = '88eb5d4a216c6d68ca3acd23a331038b52d3b889'
$base = "https://raw.githubusercontent.com/Flowseal/zapret-discord-youtube/$revision/bin"
$hashes = @{
    'cygwin1.dll'     = '103104a52e5293ce418944725df19e2bf81ad9269b9a120d71d39028e821499b'
    'WinDivert.dll'   = '16abd6a029e65557c6a309bea7b13bf81fff4e193567582e1cddbf6719f323e0'
    'WinDivert64.sys' = '8da085332782708d8767bcace5327a6ec7283c17cfb85e40b03cd2323a90ddc2'
    'winws2.exe'      = '9f03a077ddf22cc5704176bd5c2bcbf54246f83bf3f04d001301f91e2408ed2d'
}

$stage = Join-Path $PSScriptRoot ('.install-' + [guid]::NewGuid())
Push-Location -LiteralPath $PSScriptRoot
try {
    [void][IO.Directory]::CreateDirectory($stage)
    $files = @()
    foreach ($name in $hashes.Keys) {
        $existing = Join-Path $PSScriptRoot "bin\$name"
        if ((Test-Path -LiteralPath $existing -PathType Leaf) -and
            (Get-FileHash -LiteralPath $existing -Algorithm SHA256).Hash -eq $hashes[$name]) {
            continue
        }
        Write-Host "Restoring $name..."
        $file = Join-Path $stage $name
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$name" -OutFile $file
        if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $hashes[$name]) {
            throw "SHA-256 mismatch for $name. Installation aborted."
        }
        $files += $name
    }
    if ($sourceBuild) {
        go -C tui build -trimpath -o (Join-Path $stage 'zapret-tui.exe') .
        if ($LASTEXITCODE -ne 0) { throw 'TUI build failed.' }
        $files += 'zapret-tui.exe'
    } elseif (!(Test-Path -LiteralPath 'bin\zapret-tui.exe' -PathType Leaf)) {
        throw 'Missing release executable. Extract the entire Windows archive.'
    }

    [void][IO.Directory]::CreateDirectory((Join-Path $PSScriptRoot '.state'))
    $lock = [IO.File]::Open((Join-Path $PSScriptRoot '.state\project.lock'), 'OpenOrCreate', 'ReadWrite', 'None')
    try {
        if ((Test-Path .state\pre-test.env) -or (Test-Path .state\pre-test.stopped)) {
            throw 'Recover the interrupted test before updating.'
        }
        if (Get-Process -Name winws2,zapret-tui -ErrorAction SilentlyContinue) {
            throw 'Stop winws2 and close zapret-tui before updating.'
        }
        foreach ($name in $files) {
            Move-Item -LiteralPath (Join-Path $stage $name) -Destination "bin\$name" -Force
        }
        foreach ($name in $hashes.Keys) {
            if ((Get-FileHash -LiteralPath "bin\$name" -Algorithm SHA256).Hash -ne $hashes[$name]) {
                throw "Invalid bin\$name after installation. Check Windows Security protection history."
            }
        }
        & .\bin\winws2.exe --version
        if ($LASTEXITCODE -ne 0) {
            throw ('winws2.exe failed to load (0x{0:X8}). Check Windows Security protection history and Application logs.' -f $LASTEXITCODE)
        }
        foreach ($name in 'list-general', 'list-exclude', 'ipset-exclude') {
            $file = "lists\$name-user.txt"
            if (!(Test-Path -LiteralPath $file)) { New-Item -ItemType File -Path $file | Out-Null }
        }
        if (!(Test-Path -LiteralPath 'lists\ipset-all.txt')) {
            Copy-Item -LiteralPath 'lists\ipset-default.txt' -Destination 'lists\ipset-all.txt'
        }
    } finally {
        $lock.Dispose()
    }
    & .\zapret.cmd check
    if ($LASTEXITCODE -ne 0) { throw 'Offline profile validation failed.' }
    Write-Host 'Ready. Run .\zapret.cmd from a normal terminal. For live operations, open a terminal as Administrator yourself.'
} finally {
    Pop-Location
    if (Test-Path -LiteralPath $stage) { Remove-Item -LiteralPath $stage -Recurse -Force }
}
