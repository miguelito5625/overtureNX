---
name: overture-dev
description: >-
  Use this skill whenever working on OvertureNX to compile overture-nx.nro with
  C:\devkitPro, build/test the Go server, inspect Switch or Go logs provided by
  the user, or update .agents/STATE.md after each hardware test iteration.
---

# OvertureNX — Procedimiento de Desarrollo, Compilación y Depuración

## 1. Antes de hacer cambios
1. Lee `.agents/STATE.md` y `.agents/CONTEXT.md`.
2. Si el usuario adjuntó logs (`overture.log`, `dns_mitm_startup.log`, `dns_mitm_debug.log` o `server.log`):
   - Busca primero errores de TLS/certificado (`unknown_ca`, `bad_certificate`) -> revisa que el Build ID del `ssl` o `webkit_wkc.nro` del firmware del usuario tenga su `.ips` instalado en `/atmosphere/exefs_patches/overture_ssl/` o `/atmosphere/nro_patches/overture_browser/`.
   - Busca entradas `[UNHANDLED]` en `server.log` -> indican un endpoint HTTP nuevo de Horizon OS que falta implementar o stubbear.
   - Busca entradas `[NEX UNIMPLEMENTED]` en `server.log` -> indican un par `(ProtocolID, MethodID)` del juego que requiere handler o stub.
   - Revisa `dns_mitm_startup.log` -> confirma qué archivo `hosts` seleccionó Atmosphère (cuidado con `emummc_XXXX.txt` sobrescribiendo `emummc.txt`) y verifica que los dominios redirigidos aparezcan **ANTES** de `*nintendo.*` en la salida impresa por Atmosphère (lo que significa que están **AL FINAL** del archivo `.txt`).

## 2. Compilar el cliente `.nro`
Ejecuta desde la raíz del repositorio:
```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build-nro.ps1
```
Verifica que:
- El comando termina con código 0.
- Existe `dist\switch\overture-nx\overture-nx.nro` actualizado.
- Existen `dist\switch\overture-nx\config.json`, `patches\ssl\*.ips` y `patches\browser\*.ips`.

### 2.1 Despliegue automático a la microSD (OBLIGATORIO verificar siempre)
Después de compilar o modificar cualquier archivo destinado a la Switch (`overture-nx.nro`, parches `.ips`, etc.), **comprueba SIEMPRE si la microSD está conectada** buscando una unidad con `atmosphere\` o `switch\overture-nx\` (habitualmente `D:\`):
```powershell
Get-PSDrive -PSProvider FileSystem | Where-Object { $_.Root -ne 'C:\' } | ForEach-Object {
    $r = $_.Root
    if ((Test-Path (Join-Path $r 'atmosphere')) -or (Test-Path (Join-Path $r 'switch\overture-nx'))) { $r }
}
```
Si se detecta la microSD (p. ej. `D:\`):
1. Copia los archivos modificados a la microSD:
   - `dist\switch\overture-nx\overture-nx.nro` -> `<SD>\switch\overture-nx\overture-nx.nro`
   - Si se modificaron parches `.ips`, copia `dist\switch\overture-nx\patches\ssl\*.ips` -> `<SD>\switch\overture-nx\patches\ssl\` y `patches\browser\*.ips` -> `<SD>\switch\overture-nx\patches\browser\` (y si corresponde a los directorios activos de Atmosphère).
   - **NUNCA sobrescribas `<SD>\switch\overture-nx\config.json`** si ya existe (contiene la IP/configuración del usuario), salvo petición expresa; puedes actualizar `config.example.json`.
2. Verifica con `Get-FileHash` (SHA256) que el archivo copiado en la microSD coincide exactamente con `dist\switch\overture-nx\`.
3. Informa al usuario si los archivos ya fueron copiados a la microSD o si la microSD no estaba conectada.

## 3. Probar y compilar el servidor Go (Windows + Linux)
Ejecuta desde la raíz del repositorio:
```powershell
powershell -ExecutionPolicy Bypass -File .\scripts\build-server.ps1
```
Verifica que:
- `go test ./...` pasa al 100%.
- Existe `dist\server\overture-server.exe` (`windows/amd64`).
- Existe `dist\server-linux\overture-server` (`linux/amd64`, `CGO_ENABLED=0`) junto con `dist\server-linux\config.yaml`, `dist\server-linux\data\titles.json`, `logs\` y `certs\`, listo para ejecutar directamente en Linux (`chmod +x overture-server && sudo ./overture-server`).

## 4. Después de cada cambio
1. **Limpia siempre el log del servidor** (`dist\server\logs\server.log`, truncándolo a 0 bytes) al terminar de revisar y corregir los errores, para evitar que crezca demasiado entre pruebas.
2. Actualiza `.agents/STATE.md` registrando:
   - Qué se corrigió o añadió.
   - Qué artefactos se recompilaron.
   - Qué prueba concreta debe realizar el usuario a continuación.
3. **Sube los cambios a GitHub y GitLab (OBLIGATORIO):**
   - Haz `git add` + `git commit` con un mensaje claro y descriptivo.
   - Ejecuta `git push github main` (`https://github.com/miguelito5625/overtureNX.git`) y `git push gitlab main` (`https://gitlab.com/plusware-group/overturenx.git`), usando Git Credential Manager (`credential.helper = manager`, sin tokens en comandos ni URLs).
4. En tu respuesta al usuario, indícale claramente:
   - Si la microSD estaba conectada y los archivos ya se copiaron automáticamente (indicando la unidad y ruta exacta), o qué archivo(s) copiar manualmente si no estaba conectada (y si debe reiniciar `overture-server.exe`).
   - Qué acción probar en la Switch.
   - Qué archivos de log devolverte si ocurre algún fallo (`overture.log`, `server.log`, `dns_mitm_startup.log`).
