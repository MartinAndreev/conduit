# Build the React interface into views/dist when its source is newer than the last build.
# Pass -Force to build it every time.
param([switch]$Force)
$ErrorActionPreference = 'Stop'
$guiDir = Join-Path (Split-Path -Parent $PSScriptRoot) 'internal/presentation/gui'
$built = Join-Path $guiDir 'views/dist/index.html'
Push-Location (Join-Path $guiDir 'frontend')
try {
    if (-not $Force -and (Test-Path $built)) {
        $builtAt = (Get-Item $built).LastWriteTimeUtc
        # Folders count too, so a deleted or renamed file also starts a build.
        $inputs = 'src', 'public', 'index.html', 'package.json', 'pnpm-lock.yaml', 'pnpm-workspace.yaml', 'tsconfig.json', 'vite.config.ts'
        $changed = @(Get-Item $inputs) + @(Get-ChildItem 'src', 'public' -Recurse) |
            Where-Object { $_.LastWriteTimeUtc -gt $builtAt } | Select-Object -First 1
        if (-not $changed) { return }
    }
    if (-not (Get-Command pnpm -ErrorAction SilentlyContinue)) {
        throw 'Node.js and pnpm are required to build the interface. See https://pnpm.io/installation.'
    }
    Write-Host 'Building the interface...'
    & pnpm install --frozen-lockfile
    if ($LASTEXITCODE -ne 0) { throw 'pnpm install failed.' }
    & pnpm build
    if ($LASTEXITCODE -ne 0) { throw 'The interface build failed.' }
} finally {
    Pop-Location
}
