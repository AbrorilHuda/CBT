<#
.SYNOPSIS
  Build frontend (jika folder web/ ada) -> salin ke internal/web/dist -> build binary Windows amd64 tanpa CGO.
.EXAMPLE
  .\build.ps1
  .\build.ps1 -SkipWeb
#>
param(
    [switch]$SkipWeb
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Push-Location $root

try {
    $webPkg = Join-Path $root 'web\package.json'
    if (-not $SkipWeb -and (Test-Path $webPkg)) {
        Write-Host '=== 1/3 Membangun frontend di web/ (npm ci && npm run build) ==='
        Push-Location (Join-Path $root 'web')
        try {
            $npmCmd = if (Get-Command npm.cmd -ErrorAction SilentlyContinue) { 'npm.cmd' } else { 'npm' }
            & $npmCmd ci
            if ($LASTEXITCODE -ne 0) { throw "npm ci gagal ($LASTEXITCODE)" }
            & $npmCmd run build
            if ($LASTEXITCODE -ne 0) { throw "npm run build gagal ($LASTEXITCODE)" }
        } finally {
            Pop-Location
        }

        Write-Host '=== 2/3 Menyalin web/dist -> internal/web/dist ==='
        $srcDist = Join-Path $root 'web\dist'
        $dstDist = Join-Path $root 'internal\web\dist'
        if (-not (Test-Path $srcDist)) { throw "Folder $srcDist tidak ditemukan setelah npm run build" }
        Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $dstDist
        New-Item -ItemType Directory -Force -Path $dstDist | Out-Null
        Copy-Item -Recurse -Force (Join-Path $srcDist '*') $dstDist
    } else {
        Write-Host '=== 1-2/3 Menggunakan placeholder bawaan internal/web/dist (web/package.json belum ada atau -SkipWeb) ==='
    }

    Write-Host '=== 3/3 Membangun binary Go (CGO_ENABLED=0 windows/amd64) ==='
    $env:GOTOOLCHAIN = 'local'
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    New-Item -ItemType Directory -Force -Path (Join-Path $root 'bin') | Out-Null

    $targets = @(
        @('cat-server.exe', '.\cmd\server'),
        @('cat-seed.exe', '.\cmd\seed'),
        @('cat-loadgen.exe', '.\cmd\loadgen'),
        @('cat-crashcheck.exe', '.\cmd\crashcheck')
    )
    foreach ($t in $targets) {
        Write-Host "  go build -> bin\$($t[0])"
        go build -trimpath -ldflags="-s -w" -o (Join-Path $root "bin\$($t[0])") $t[1]
        if ($LASTEXITCODE -ne 0) { throw "go build $($t[0]) gagal ($LASTEXITCODE)" }
    }

    Write-Host '=== Build selesai ==='
    Get-ChildItem (Join-Path $root 'bin\*.exe') | Select-Object Name, Length, LastWriteTime
} finally {
    Pop-Location
}
