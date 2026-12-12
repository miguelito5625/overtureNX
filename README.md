# OvertureNX — Red Online Privada para Nintendo Switch

Cliente homebrew configurable (`.nro`) + servidor autoalojado en Go (`:80`, `:443` SNI, NNCS UDP + relé P2P), compatible con Atmosphère hasta firmware **23.0.1+**.

## Inicio Rápido

### 1. En tu PC (Servidor Go)
1. Edita `dist/server/config.yaml` y pon en `server.public_host` la IP local de tu PC en tu red Wi-Fi/LAN (por ejemplo `192.168.1.18`).
2. Abre los puertos en el Firewall de Windows ejecutando como Administrador:
   ```powershell
   powershell -ExecutionPolicy Bypass -File .\scripts\setup-firewall.ps1
   ```
3. Inicia el servidor (como Administrador para escuchar en `:80` y `:443`):
   ```powershell
   cd dist\server
   .\overture-server.exe
   ```
4. Abre `https://<TU_IP>/register` en tu navegador para crear tu cuenta y ver el panel en vivo (`https://<TU_IP>/friends`) y logs en tiempo real (`https://<TU_IP>/logs`).

### 2. En tu Nintendo Switch (microSD)
1. Copia la carpeta completa `dist/switch/overture-nx/` a tu microSD en:
   `sdmc:/switch/overture-nx/`
2. Abre **OvertureNX** desde el Homebrew Menu.
3. Pulsa `[X]` para escribir la IP de tu PC en `config.json` (si no la editaste antes en PC).
4. Pulsa `[Y]` para probar que la Switch alcanza tu servidor Go en `:80` y `:443`.
5. Pulsa `[A]` para aplicar `dns.mitm` + parches SSL y Browser + `exosphere.ini` y **reiniciar** la Switch.
6. Al reiniciar, crea un perfil nuevo y entra en *Configuración -> Usuarios -> Vincular una cuenta de Nintendo* usando el correo/contraseña creados en tu portal web.

## Logs de Diagnóstico
Si algo falla, comparte estos archivos:
- **Switch:** `sdmc:/switch/overture-nx/overture.log`
- **Atmosphère DNS:** `sdmc:/atmosphere/logs/dns_mitm_startup.log` y `sdmc:/atmosphere/logs/dns_mitm_debug.log`
- **Servidor Go:** `dist/server/logs/server.log`

## Recompilación
- **Cliente `.nro` (`C:\devkitPro`):** `powershell -ExecutionPolicy Bypass -File .\scripts\build-nro.ps1`
- **Servidor Go + Tests:** `powershell -ExecutionPolicy Bypass -File .\scripts\build-server.ps1`
