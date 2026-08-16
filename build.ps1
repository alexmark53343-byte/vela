# Builds Vela as a single self-contained executable.
#
#   .\build.ps1              debug-ish build into build\Vela.exe
#   .\build.ps1 -Release     stripped, version-stamped release build
#   .\build.ps1 -Test        run the suite first and stop on failure

param(
    [switch]$Release,
    [switch]$Test,
    [string]$Version = "0.1.0"
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

if ($Test) {
    Write-Host "running tests..." -ForegroundColor Cyan
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw "tests failed; not building" }

    Write-Host "vetting..." -ForegroundColor Cyan
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "vet failed; not building" }
}

# -H windowsgui suppresses the console window: Vela is a tray application.
$ldflags = "-H windowsgui -X github.com/alexm/vela/internal/shell.Version=$Version"
if ($Release) { $ldflags = "$ldflags -s -w" }

$env:CGO_ENABLED = "0"
New-Item -ItemType Directory -Force build | Out-Null

Write-Host "building Vela $Version..." -ForegroundColor Cyan
go build -trimpath -ldflags $ldflags -o build\Vela.exe .\cmd\vela
if ($LASTEXITCODE -ne 0) { throw "build failed" }

$size = [math]::Round((Get-Item build\Vela.exe).Length / 1MB, 1)
Write-Host "build\Vela.exe  ($size MB)" -ForegroundColor Green
