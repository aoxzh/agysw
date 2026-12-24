param(
    [string]$Version = 'latest'
)

$ErrorActionPreference = 'Stop'
$repo = 'aoxzh/agysw'
$arch = if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq 'Arm64') { 'arm64' } else { 'amd64' }

$releaseUrl = if ($Version -eq 'latest') {
    "https://api.github.com/repos/$repo/releases/latest"
} else {
    "https://api.github.com/repos/$repo/releases/tags/$Version"
}

Write-Host "Fetching release metadata from $repo ($arch)..."
$rel = Invoke-RestMethod -Uri $releaseUrl -Headers @{ 'User-Agent' = 'agysw-installer' }
$tag = $rel.tag_name
$asset = $rel.assets | Where-Object { $_.name -match "windows-$arch\.zip$" } | Select-Object -First 1
if (-not $asset) {
    throw "No Windows $arch release asset found for $tag"
}

$tmpZip = Join-Path $env:TEMP $asset.name
$installDir = Join-Path $env:LOCALAPPDATA 'agysw'
New-Item -ItemType Directory -Force -Path $installDir | Out-Null

Write-Host "Downloading $($asset.name)..."
Invoke-WebRequest -Uri $asset.browser_download_url -OutFile $tmpZip -UseBasicParsing

$tmpExtract = Join-Path $env:TEMP "agysw-extract-$(Get-Random)"
Expand-Archive -Path $tmpZip -DestinationPath $tmpExtract -Force
Copy-Item -Force (Join-Path $tmpExtract 'agysw.exe') (Join-Path $installDir 'agysw.exe')
Copy-Item -Force (Join-Path $tmpExtract 'agysw-tray.exe') (Join-Path $installDir 'agysw-tray.exe')
Remove-Item -Force $tmpZip
Remove-Item -Recurse -Force $tmpExtract

$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (-not $userPath) { $userPath = '' }
$entries = $userPath -split ';' | Where-Object { $_ -ne '' }
if ($entries -notcontains $installDir) {
    [Environment]::SetEnvironmentVariable('Path', (($entries + $installDir) -join ';'), 'User')
    Write-Host "Added $installDir to User PATH. Reopen your terminal to run 'agysw'."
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
        Write-Host "Created Start Menu shortcut: $lnkPath"
    }
} catch {
    Write-Warning "Could not create Start Menu shortcut: $_"
}

Write-Host "Installed agysw $tag to $installDir!"
Write-Host "Launch 'agysw' from the Start Menu, or run 'agysw --help' / 'agysw tray'."
