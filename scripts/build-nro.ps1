param(
    [switch]$Clean
)

$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
$NroDir = Join-Path $Root "nro"
$BuildDir = Join-Path $NroDir "build"
$DistSwitchDir = Join-Path $Root "dist\switch\overture-nx"

$DevkitPro = "C:\devkitPro"
$env:DEVKITPRO = "C:/devkitPro"
$env:DEVKITA64 = "C:/devkitPro/devkitA64"
$Gxx = Join-Path $DevkitPro "devkitA64\bin\aarch64-none-elf-g++.exe"
$NacpTool = Join-Path $DevkitPro "tools\bin\nacptool.exe"
$Elf2Nro = Join-Path $DevkitPro "tools\bin\elf2nro.exe"
$Libnx = Join-Path $DevkitPro "libnx"
$DefaultIcon = Join-Path $NroDir "icon.jpg"
if (-not (Test-Path $DefaultIcon)) {
    $DefaultIcon = Join-Path $Libnx "default_icon.jpg"
}

if (-not (Test-Path $Gxx)) {
    throw "No se encontro $Gxx. Verifica C:\devkitPro."
}

if ($Clean -and (Test-Path $BuildDir)) {
    Remove-Item -Recurse -Force $BuildDir
}

New-Item -ItemType Directory -Force -Path $BuildDir, $DistSwitchDir | Out-Null

$IncludeFlags = @(
    "-I$NroDir\include",
    "-I$Libnx\include",
    "-I$DevkitPro\portlibs\switch\include",
    "-I$DevkitPro\portlibs\switch\include\SDL2"
)

$CxxFlags = @(
    "-g", "-Wall", "-O2", "-ffunction-sections",
    "-march=armv8-a+crc+crypto", "-mtune=cortex-a57", "-mtp=soft", "-fPIE",
    "-D__SWITCH__", "-std=gnu++17", "-fno-rtti"
)

$Sources = Get-ChildItem (Join-Path $NroDir "source") -Filter "*.cpp" | Sort-Object Name
$Objs = @()

Write-Host "=== Compilando OvertureNX (.nro) con devkitA64 ===" -ForegroundColor Cyan
foreach ($src in $Sources) {
    $obj = Join-Path $BuildDir ($src.BaseName + ".o")
    Write-Host "  [CXX] $($src.Name)"
    & $Gxx @CxxFlags @IncludeFlags -c $src.FullName -o $obj
    if ($LASTEXITCODE -ne 0) {
        throw "Error compilando $($src.Name)"
    }
    $Objs += $obj
}

$Elf = Join-Path $BuildDir "overture-nx.elf"
$Nacp = Join-Path $BuildDir "overture-nx.nacp"
$Nro = Join-Path $BuildDir "overture-nx.nro"

Write-Host "  [LD ] overture-nx.elf"
$LdFlags = @(
    "-specs=$Libnx\switch.specs",
    "-g", "-march=armv8-a+crc+crypto", "-mtune=cortex-a57", "-mtp=soft", "-fPIE",
    "-L$Libnx\lib", "-L$DevkitPro\portlibs\switch\lib"
)
$Libs = @(
    "-lSDL2_ttf", "-lharfbuzz", "-lfreetype", "-lbz2", "-lpng16", "-lz",
    "-lSDL2", "-lEGL", "-lglapi", "-ldrm_nouveau", "-lm", "-lnx", "-lpthread"
)
& $Gxx @LdFlags @Objs @Libs -o $Elf
if ($LASTEXITCODE -ne 0) {
    throw "Error enlazando overture-nx.elf"
}

Write-Host "  [NACP] overture-nx.nacp"
& $NacpTool --create "OvertureNX" "OvertureNX" "1.2.2" $Nacp
if ($LASTEXITCODE -ne 0) {
    throw "Error creando overture-nx.nacp"
}

Write-Host "  [NRO] overture-nx.nro"
& $Elf2Nro $Elf $Nro "--icon=$DefaultIcon" "--nacp=$Nacp"
if ($LASTEXITCODE -ne 0) {
    throw "Error creando overture-nx.nro"
}

# Empaquetar dist/switch/overture-nx/
Copy-Item -Force $Nro (Join-Path $DistSwitchDir "overture-nx.nro")
if (-not (Test-Path (Join-Path $DistSwitchDir "config.json"))) {
    Copy-Item -Force (Join-Path $NroDir "config.json") (Join-Path $DistSwitchDir "config.json")
} else {
    # Mantener config.json de usuario en dist si ya la edito, pero copiar plantilla actualizada
    Copy-Item -Force (Join-Path $NroDir "config.json") (Join-Path $DistSwitchDir "config.example.json")
}

$DstSsl = Join-Path $DistSwitchDir "patches\ssl"
$DstBrw = Join-Path $DistSwitchDir "patches\browser"
New-Item -ItemType Directory -Force -Path $DstSsl, $DstBrw | Out-Null
Copy-Item -Force (Join-Path $NroDir "patches\ssl\*.ips") $DstSsl -ErrorAction SilentlyContinue
Copy-Item -Force (Join-Path $NroDir "patches\browser\*.ips") $DstBrw -ErrorAction SilentlyContinue

$Size = (Get-Item (Join-Path $DistSwitchDir "overture-nx.nro")).Length
$SslCount = (Get-ChildItem $DstSsl -Filter "*.ips").Count
$BrwCount = (Get-ChildItem $DstBrw -Filter "*.ips").Count

Write-Host "=== Compilacion exitosa ===" -ForegroundColor Green
Write-Host "  NRO    : $DistSwitchDir\overture-nx.nro ($Size bytes)"
Write-Host "  Parches: $SslCount SSL + $BrwCount Browser (.ips)"
