# Installs Conduit, opens it, tries to install over it and removes it. For a computer
# without Conduit, like the one of GitHub Actions.
param([Parameter(Mandatory)][string]$Setup, [Parameter(Mandatory)][string]$Version, [string]$Pictures = 'installer-test')
$ErrorActionPreference = 'Stop'
$app = "$env:LOCALAPPDATA\Programs\Conduit"
$shortcut = "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\Conduit.lnk"
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\{6C1B7B0E-6E0C-4D53-9C53-3B5F0B0D7A41}_is1'
if ((Test-Path $app) -or (Test-Path "$HOME\.conduit")) { throw 'Conduit is already here.' }
New-Item -ItemType Directory -Force $Pictures | Out-Null
Add-Type -AssemblyName System.Drawing, System.Windows.Forms

function Check([bool]$ok, [string]$what) {
    if (-not $ok) { throw "Not true: $what" }
    Write-Host "ok: $what"
}
function Run([string]$program) {
    $process = Start-Process $program '/VERYSILENT', '/SUPPRESSMSGBOXES', '/NORESTART' -PassThru
    if (-not $process.WaitForExit(120000)) { $process.Kill(); throw "$program did not end." }
    $process.ExitCode
}
function Photo([string]$name) {
    $size = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
    $picture = New-Object System.Drawing.Bitmap $size.Width, $size.Height
    [System.Drawing.Graphics]::FromImage($picture).CopyFromScreen(0, 0, 0, 0, $picture.Size)
    $picture.Save((Join-Path (Resolve-Path $Pictures) "$name.png"))
}
function Wait-Until([scriptblock]$done, [int]$seconds = 40) {
    for ($i = 0; $i -lt $seconds * 2; $i++) { if (& $done) { return $true }; Start-Sleep -Milliseconds 500 }
    $false
}

Check ((Run $Setup) -eq 0) 'the installer ends well'
foreach ($name in 'conduit-gui.exe', 'conduit.exe') {
    $info = (Get-Item "$app\$name").VersionInfo
    Check ($info.ProductVersion -eq $Version -and $info.ProductName -eq 'Conduit') "$name says version $($info.ProductVersion)"
    [System.Drawing.Icon]::ExtractAssociatedIcon("$app\$name").ToBitmap().Save((Join-Path (Resolve-Path $Pictures) "$name.png"))
}
Check (Test-Path $shortcut) 'the Start menu has Conduit'
Check ((Get-ItemProperty $key).DisplayVersion -eq $Version) 'the list of apps has the version'

# As after an update from inside Conduit, which does not run the installer.
Set-ItemProperty $key DisplayVersion '0.0.1'
Start-Process $shortcut
Check (Wait-Until { (Get-Process conduit-gui -ErrorAction SilentlyContinue).MainWindowHandle -gt 0 }) 'the window opens'
Check (Wait-Until { (Get-ItemProperty $key).DisplayVersion -eq $Version }) 'the daemon corrects the version in the list of apps'
Start-Sleep 8
Photo 'open'
Check ((Run $Setup) -ne 0) 'the installer does not touch a Conduit that works'

Get-Process conduit-gui, conduit -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Sleep 2
Check ((Run $Setup) -eq 0) 'installing again works'
Check ((Run "$app\unins000.exe") -eq 0) 'removing ends well'
Check (Wait-Until { -not (Test-Path $app) }) 'the folder is gone'
Check (-not (Test-Path $shortcut) -and -not (Test-Path $key)) 'the shortcut and the list of apps are clean'
Check (Test-Path "$HOME\.conduit") 'the data of the user stays'
