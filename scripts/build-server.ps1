$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
$ServerDir = Join-Path $Root "server"
$DistServerDir = Join-Path $Root "dist\server"
$DistLinuxDir = Join-Path $Root "dist\server-linux"

New-Item -ItemType Directory -Force -Path `
    $DistServerDir, (Join-Path $DistServerDir "data"), (Join-Path $DistServerDir "logs"), (Join-Path $DistServerDir "certs"), `
    $DistLinuxDir, (Join-Path $DistLinuxDir "data"), (Join-Path $DistLinuxDir "logs"), (Join-Path $DistLinuxDir "certs") | Out-Null

$PrevCGO = $env:CGO_ENABLED
$PrevGOOS = $env:GOOS
$PrevGOARCH = $env:GOARCH

Push-Location $ServerDir
try {
    Write-Host "=== Resolviendo dependencias Go (go mod tidy) ===" -ForegroundColor Cyan
    go mod tidy
    if ($LASTEXITCODE -ne 0) { throw "go mod tidy fallo" }

    Write-Host "=== Ejecutando tests automatizados (go test ./...) ===" -ForegroundColor Cyan
    go test -v ./...
    if ($LASTEXITCODE -ne 0) { throw "go test fallo" }

    Write-Host "=== Compilando overture-server.exe (windows/amd64) ===" -ForegroundColor Cyan
    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    go build -o (Join-Path $DistServerDir "overture-server.exe") ./cmd/server
    if ($LASTEXITCODE -ne 0) { throw "go build (windows/amd64) fallo" }

    Write-Host "=== Compilando overture-server (linux/amd64) ===" -ForegroundColor Cyan
    $env:CGO_ENABLED = "0"
    $env:GOOS = "linux"
    $env:GOARCH = "amd64"
    go build -o (Join-Path $DistLinuxDir "overture-server") ./cmd/server
    if ($LASTEXITCODE -ne 0) { throw "go build (linux/amd64) fallo" }
} finally {
    $env:CGO_ENABLED = $PrevCGO
    $env:GOOS = $PrevGOOS
    $env:GOARCH = $PrevGOARCH
    Pop-Location
}

foreach ($TargetDir in @($DistServerDir, $DistLinuxDir)) {
    if (-not (Test-Path (Join-Path $TargetDir "config.yaml"))) {
        Copy-Item -Force (Join-Path $ServerDir "config.yaml") (Join-Path $TargetDir "config.yaml")
    } else {
        Copy-Item -Force (Join-Path $ServerDir "config.yaml") (Join-Path $TargetDir "config.example.yaml")
    }
    Copy-Item -Force (Join-Path $ServerDir "data\titles.json") (Join-Path $TargetDir "data\titles.json")
}

$WinSize = (Get-Item (Join-Path $DistServerDir "overture-server.exe")).Length
$LinuxSize = (Get-Item (Join-Path $DistLinuxDir "overture-server")).Length
Write-Host "=== Servidor Go compilado exitosamente (Windows + Linux) ===" -ForegroundColor Green
Write-Host "  WINDOWS : $DistServerDir\overture-server.exe ($WinSize bytes)"
Write-Host "  LINUX   : $DistLinuxDir\overture-server ($LinuxSize bytes)  [listo para ejecutar en Linux: chmod +x overture-server && sudo ./overture-server]"
