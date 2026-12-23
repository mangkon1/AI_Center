#requires -Version 5.1
<#
.SYNOPSIS
    Build AI_Center.exe (single file, embedded web UI) after running the test suite.

.PARAMETER Version
    Version string injected with -X main.version (default: 1.1.1).

.PARAMETER SkipTests
    Skip "go test ./..." and only build.

.EXAMPLE
    .\build.ps1
    .\build.ps1 -Version 1.1.0
    .\build.ps1 -SkipTests
#>
[CmdletBinding()]
param(
    [string]$Version = "1.1.1",
    [switch]$SkipTests
)

$ErrorActionPreference = "Stop"
$projectRoot = Split-Path -Parent $MyInvocation.MyCommand.Path
Push-Location $projectRoot
try {
    # Locate the Go toolchain: $env:GO, PATH, then common portable install locations.
    $go = $null
    $candidates = @(
        $env:GO,
        "go",
        (Join-Path $env:USERPROFILE "Tools\go\bin\go.exe"),
        "C:\Go\bin\go.exe"
    )
    foreach ($candidate in $candidates) {
        if ([string]::IsNullOrWhiteSpace($candidate)) { continue }
        $cmd = Get-Command $candidate -ErrorAction SilentlyContinue
        if ($cmd) { $go = $cmd.Source; break }
    }
    if (-not $go) {
        throw "Go was not found. Install Go 1.23+ and add it to PATH, or set the GO variable to go.exe."
    }

    Write-Host "==> Go: $go"
    & $go version
    if ($LASTEXITCODE -ne 0) { throw "go version failed (exit code $LASTEXITCODE)" }

    if (-not $SkipTests) {
        Write-Host "==> Running tests: go test ./..."
        & $go test ./...
        if ($LASTEXITCODE -ne 0) { throw "go test failed (exit code $LASTEXITCODE)" }
    }

    Write-Host "==> Building: go build -trimpath -ldflags `"-s -w -X main.version=$Version`" -o AI_Center.exe ."
    & $go build -trimpath -ldflags "-s -w -X main.version=$Version" -o AI_Center.exe .
    if ($LASTEXITCODE -ne 0) { throw "go build failed (exit code $LASTEXITCODE)" }

    $exe = Join-Path $projectRoot "AI_Center.exe"
    $sizeMB = [Math]::Round((Get-Item -LiteralPath $exe).Length / 1MB, 2)
    Write-Host ""
    Write-Host "Build succeeded: $exe ($sizeMB MB)" -ForegroundColor Green
    & $exe version
} finally {
    Pop-Location
}
