param(
    [switch]$Install
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

$dist = Join-Path $root 'dist'
New-Item -ItemType Directory -Force -Path $dist | Out-Null

Write-Host '[1/4] Embedding Windows PE icon & manifest (if windres is available)...'
$windres = Get-Command windres -ErrorAction SilentlyContinue
if ($windres) {
    Push-Location (Join-Path $root 'assets\windows')
    windres -O coff -F pe-x86-64 app.rc -o ..\..\cmd\agysw-tray\rsrc_windows_amd64.syso
    windres -O coff -F pe-x86-64 app.rc -o ..\..\cmd\agysw\rsrc_windows_amd64.syso
    Pop-Location
}

Write-Host '[2/4] Running tests & offline credential-engine audit...'
go vet ./...
go test ./...
$credNetDeps = go list -f '{{range .Deps}}{{println .}}{{end}}' ./internal/store ./internal/keyring ./internal/token ./internal/desktop ./internal/wincred |
    Sort-Object -Unique | Where-Object { $_ -match '^net($|/)|^crypto/tls' }
if ($credNetDeps) {
    throw "Offline credential audit failed! Unexpected network packages: $($credNetDeps -join ', ')"
}

Write-Host '[3/4] Building agysw.exe (CLI)...'
go build -trimpath -ldflags='-s -w' -o (Join-Path $dist 'agysw.exe') ./cmd/agysw

Write-Host '[4/4] Building agysw-tray.exe (Windows 11 Fluent System Tray)...'
go build -trimpath -ldflags='-s -w -H=windowsgui' -o (Join-Path $dist 'agysw-tray.exe') ./cmd/agysw-tray

Get-Item (Join-Path $dist 'agysw.exe'), (Join-Path $dist 'agysw-tray.exe') |
    Select-Object Name, @{Name='SizeMB';Expression={[math]::Round($_.Length / 1MB, 2)}}, LastWriteTime |
    Format-Table -AutoSize

if ($Install) {
    $installDir = Join-Path $env:LOCALAPPDATA 'agysw'
    New-Item -ItemType Directory -Force -Path $installDir | Out-Null
    Copy-Item -Force (Join-Path $dist 'agysw.exe') (Join-Path $installDir 'agysw.exe')
    Copy-Item -Force (Join-Path $dist 'agysw-tray.exe') (Join-Path $installDir 'agysw-tray.exe')

    $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
    if (-not $userPath) { $userPath = '' }
    $entries = $userPath -split ';' | Where-Object { $_ -ne '' }
    if ($entries -notcontains $installDir) {
        $newPath = ($entries + $installDir) -join ';'
        [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
        Write-Host "Installed to $installDir and added to User PATH (reopen terminal to use 'agysw')."
    } else {
        Write-Host "Updated binaries in $installDir."
    }

    try {
        $startMenuDir = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
        if (Test-Path $startMenuDir) {
            $lnkPath = Join-Path $startMenuDir 'agysw.lnk'
            $trayExe = Join-Path $installDir 'agysw-tray.exe'
            $wsh = New-Object -ComObject WScript.Shell
            $sc = $wsh.CreateShortcut($lnkPath)
            $sc.TargetPath = $trayExe
            $sc.WorkingDirectory = $installDir
            $sc.IconLocation = "$trayExe,0"
            $sc.Description = 'agysw - Google Antigravity Account Switcher'
            $sc.Save()
            Write-Host "Updated Start Menu shortcut: $lnkPath"
        }
    } catch {
        Write-Warning "Could not create Start Menu shortcut: $_"
    }
}
