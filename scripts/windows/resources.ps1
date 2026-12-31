# Writes the icon, the version and the manifest that `go build` puts in the two programs.
param([string]$Version = '0.0.0')
$ErrorActionPreference = 'Stop'
$repoDir = Split-Path -Parent (Split-Path -Parent $PSScriptRoot)
$numeric = ($Version -split '[-+]')[0] + '.0'
# This program runs here, also when the build is for another processor.
$goos, $goarch = $env:GOOS, $env:GOARCH
$env:GOOS, $env:GOARCH = '', ''
try {
    foreach ($name in 'conduit-gui', 'conduit') {
        & go run github.com/tc-hib/go-winres@v0.3.3 make --in "$PSScriptRoot/$name.json" --out "$repoDir/cmd/$name/rsrc" `
            --arch amd64,arm64 --product-version $Version --file-version $numeric
        if ($LASTEXITCODE -ne 0) { throw "No resources for $name." }
    }
} finally {
    $env:GOOS, $env:GOARCH = $goos, $goarch
}
