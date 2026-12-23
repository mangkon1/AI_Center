#requires -Version 5.1
<#
.SYNOPSIS
    Build AI_Center.exe (single file, embedded web UI) after running the test suite.

.PARAMETER Version
    Version string injected with -X main.version (default: 1.2.0).

.PARAMETER SkipTests
    Skip "go test ./..." and only build.

.PARAMETER SkipCross
    Build only the Windows amd64 binary (skip linux-amd64 / darwin-arm64).

.EXAMPLE
    .\build.ps1
    .\build.ps1 -Version 1.2.0
    .\build.ps1 -SkipTests
#>
[CmdletBinding()]
param(
    [string]$Version = "1.2.0",
    [switch]$SkipTests,
    [switch]$SkipCross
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

    function Build-Target {
        param(
            [string]$GoOS,
            [string]$GoArch,
            [string]$Output
        )
        $saved = @{
            GOOS        = $env:GOOS
            GOARCH      = $env:GOARCH
            CGO_ENABLED = $env:CGO_ENABLED
        }
        try {
            $env:GOOS = $GoOS
            $env:GOARCH = $GoArch
            $env:CGO_ENABLED = "0"
            Write-Host "==> Building $GoOS/$GoArch -> $Output"
            & $go build -trimpath -ldflags "-s -w -X main.version=$Version" -o $Output .
            if ($LASTEXITCODE -ne 0) { throw "go build failed for $GoOS/$GoArch (exit code $LASTEXITCODE)" }
        } finally {
            foreach ($key in @("GOOS", "GOARCH", "CGO_ENABLED")) {
                if ($null -eq $saved[$key]) {
                    Remove-Item -Path "Env:$key" -ErrorAction SilentlyContinue
                } else {
                    Set-Item -Path "Env:$key" -Value $saved[$key]
                }
            }
        }
    }

    $dist = Join-Path $projectRoot "dist"
    if (-not (Test-Path -LiteralPath $dist)) {
        New-Item -ItemType Directory -Path $dist | Out-Null
    }

    $winOut = Join-Path $dist "AI_Center-windows-amd64.exe"
    Build-Target -GoOS "windows" -GoArch "amd64" -Output $winOut
    Copy-Item -LiteralPath $winOut -Destination (Join-Path $projectRoot "AI_Center.exe") -Force

    $outputs = @($winOut, (Join-Path $projectRoot "AI_Center.exe"))
    if (-not $SkipCross) {
        $linuxOut = Join-Path $dist "AI_Center-linux-amd64"
        $darwinOut = Join-Path $dist "AI_Center-darwin-arm64"
        Build-Target -GoOS "linux" -GoArch "amd64" -Output $linuxOut
        Build-Target -GoOS "darwin" -GoArch "arm64" -Output $darwinOut
        $outputs += @($linuxOut, $darwinOut)
    }

    Write-Host ""
    Write-Host "Build succeeded (version $Version):" -ForegroundColor Green
    foreach ($path in $outputs) {
        $sizeMB = [Math]::Round((Get-Item -LiteralPath $path).Length / 1MB, 2)
        Write-Host ("  {0} ({1} MB)" -f $path, $sizeMB)
    }
    $exe = Join-Path $projectRoot "AI_Center.exe"
    & $exe version
} finally {
    Pop-Location
}
