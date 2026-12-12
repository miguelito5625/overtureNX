# Ejecutar en PowerShell como Administrador para abrir los puertos de OvertureNX en el Firewall de Windows
$ErrorActionPreference = "Stop"

$rules = @(
    @{ Name = "OvertureNX HTTP (80/TCP - CTest)";         Protocol = "TCP"; Port = 80 },
    @{ Name = "OvertureNX HTTPS/SNI/NEX (443/TCP)";       Protocol = "TCP"; Port = 443 },
    @{ Name = "OvertureNX NNCS Primary (10025/UDP)";      Protocol = "UDP"; Port = 10025 },
    @{ Name = "OvertureNX NNCS Secondary (10125/UDP)";    Protocol = "UDP"; Port = 10125 },
    @{ Name = "OvertureNX P2P Relay (10200/UDP)";         Protocol = "UDP"; Port = 10200 }
)

foreach ($r in $rules) {
    $existing = Get-NetFirewallRule -DisplayName $r.Name -ErrorAction SilentlyContinue
    if ($existing) {
        Write-Host "  [OK] Regla ya existe: $($r.Name)" -ForegroundColor Yellow
    } else {
        New-NetFirewallRule -DisplayName $r.Name -Direction Inbound -Action Allow -Protocol $r.Protocol -LocalPort $r.Port | Out-Null
        Write-Host "  [+] Regla creada: $($r.Name)" -ForegroundColor Green
    }
}

Write-Host "`nPuertos abiertos correctamente para OvertureNX." -ForegroundColor Cyan
