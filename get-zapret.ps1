#Requires -Version 5.1
$ErrorActionPreference = 'Stop'
if ($env:OS -ne 'Windows_NT' -or $env:PROCESSOR_ARCHITECTURE -ne 'AMD64' -or [Environment]::OSVersion.Version.Major -lt 10) {
    throw 'Open 64-bit PowerShell on Windows 10 or 11 x64.'
}
foreach ($tool in 'curl.exe','ping.exe','Expand-Archive') { Get-Command $tool -ErrorAction Stop | Out-Null }
$dest = Join-Path $PWD.Path 'zapret-go'
if (Test-Path -LiteralPath $dest) { throw 'zapret-go already exists. Choose an empty parent directory.' }
$stage = Join-Path $PWD.Path ('.zapret-install-' + [guid]::NewGuid())
$zip = Join-Path $stage 'windows.zip'
$url = 'https://github.com/3xiie/zapret-go/releases/download/v0.1.1/zapret-go-windows-x64.zip'
[void][IO.Directory]::CreateDirectory($stage)
try {
    Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $zip
    if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne '599ff5a34a1e64ebfe2c9d1eaeb406cf8de99aba58fff103e97c171e9d26ffa8') {
        throw 'Windows archive SHA-256 mismatch.'
    }
    Expand-Archive -LiteralPath $zip -DestinationPath $stage
    $app = Join-Path $stage 'zapret-go'
    & (Join-Path $app 'install.ps1')
    [IO.Directory]::Move($app, $dest)
    Write-Host "Ready. Open $dest\zapret-go.bat"
} finally {
    Remove-Item -LiteralPath $stage -Recurse -Force
}
