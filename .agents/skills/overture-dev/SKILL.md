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
   - Qué archivo(s) copiar a la microSD (o si reiniciar `overture-server.exe`).
   - Qué acción probar en la Switch.
   - Qué archivos de log devolverte si ocurre algún fallo (`overture.log`, `server.log`, `dns_mitm_startup.log`).
