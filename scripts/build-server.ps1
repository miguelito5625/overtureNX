$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
$ServerDir = Join-Path $Root "server"
$DistServerDir = Join-Path $Root "dist\server"

New-Item -ItemType Directory -Force -Path $DistServerDir, (Join-Path $DistServerDir "data"), (Join-Path $DistServerDir "logs"), (Join-Path $DistServerDir "certs") | Out-Null

Push-Location $ServerDir
try {
    Write-Host "=== Resolviendo dependencias Go (go mod tidy) ===" -ForegroundColor Cyan
    go mod tidy
    if ($LASTEXITCODE -ne 0) { throw "go mod tidy fallo" }

    Write-Host "=== Ejecutando tests automatizados (go test ./...) ===" -ForegroundColor Cyan
    go test -v ./...
    if ($LASTEXITCODE -ne 0) { throw "go test fallo" }

    Write-Host "=== Compilando overture-server.exe ===" -ForegroundColor Cyan
    $env:CGO_ENABLED = "0"
    go build -o (Join-Path $DistServerDir "overture-server.exe") ./cmd/server
    if ($LASTEXITCODE -ne 0) { throw "go build fallo" }
} finally {
    Pop-Location
}

if (-not (Test-Path (Join-Path $DistServerDir "config.yaml"))) {
    Copy-Item -Force (Join-Path $ServerDir "config.yaml") (Join-Path $DistServerDir "config.yaml")
} else {
    Copy-Item -Force (Join-Path $ServerDir "config.yaml") (Join-Path $DistServerDir "config.example.yaml")
}
Copy-Item -Force (Join-Path $ServerDir "data\titles.json") (Join-Path $DistServerDir "data\titles.json")

$Size = (Get-Item (Join-Path $DistServerDir "overture-server.exe")).Length
Write-Host "=== Servidor Go compilado exitosamente ===" -ForegroundColor Green
Write-Host "  BINARIO: $DistServerDir\overture-server.exe ($Size bytes)"
