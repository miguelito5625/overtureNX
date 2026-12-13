# OvertureNX — Reglas e Instrucciones del Proyecto

Este repositorio implementa **OvertureNX**: una red online privada autoalojada para Nintendo Switch (cliente homebrew `.nro` configurable + servidor en Go en `:80`, `:443` y UDP NNCS/relé), soportando desde firmware 9.0.0 hasta **23.0.1+** (Atmosphère).

## Memoria Persistente del Proyecto (`.agents/`)

Al iniciar cualquier sesión o tarea en este repositorio, **LEE SIEMPRE PRIMERO**:
1. `.agents/STATE.md` — Estado actual por fase, qué se ha compilado/probado en consola real, errores reportados por el usuario y próximos pasos inmediatos.
2. `.agents/CONTEXT.md` — Decisiones de arquitectura, descubrimientos críticos de Horizon OS / Atmosphère / protocolos de Nintendo (fw 20–23), rutas de compilación (`C:\devkitPro`, Go) y rutas de logs.
3. `.agents/skills/overture-dev/SKILL.md` — Procedimiento obligatorio de compilación, empaquetado del `.nro`, ejecución del servidor Go y diagnóstico por logs.
4. `.agents/FRONTEND_DESIGN.md` — **Referencia visual oficial (Themezer)** y sistema de diseño obligatorio para cualquier creación o modificación del frontend web.

## Reglas Obligatorias de Trabajo

1. **Ciclo iterativo con hardware real:**
   - Después de CADA cambio al cliente Switch (`nro/`, parches `.ips`, etc.), **compila inmediatamente `overture-nx.nro`** usando `scripts/build-nro.ps1`, copia el artefacto a `dist/switch/overture-nx/overture-nx.nro` y **verifica SIEMPRE si la microSD de la Switch está conectada** (buscando unidades distintas de `C:\` que contengan `atmosphere\` o `switch\overture-nx\`, normalmente `D:\`). Si está conectada, **copia automáticamente los archivos modificados a la microSD** (`<SD>\switch\overture-nx\overture-nx.nro`, y los `.ips` si cambiaron, **sin sobrescribir el `config.json` del usuario en la microSD** salvo que se solicite explícitamente) y verifica el hash/tamaño antes de pedir al usuario probar en la consola.
   - Después de CADA cambio al servidor Go (`server/`), ejecuta `scripts/build-server.ps1` (`go test ./...`) y compila **AMBOS binarios**:
     - Windows (`windows/amd64`): `dist/server/overture-server.exe`
     - Linux (`linux/amd64`, `CGO_ENABLED=0`): `dist/server-linux/overture-server` (carpeta `dist/server-linux/` completa con `config.yaml`, `data/titles.json`, `logs/` y `certs/`, lista solo para copiar y ejecutar en Linux).
   - **Actualiza `.agents/STATE.md`** al finalizar cada iteración (qué cambió, qué versión se compiló, qué falta probar).

2. **Logging obligatorio y forense:**
   - Mantén habilitados logs detallados en el `.nro` (`sdmc:/switch/overture-nx/overture.log`) y en el servidor Go (`logs/server.log` + consola).
   - En el servidor Go, registra SIEMPRE SNI, Host, método, ruta, query, headers relevantes, cuerpo y código de respuesta, además de marcar claramente rutas HTTP no implementadas (`[UNHANDLED]`) y llamadas RMC NEX no implementadas (`[NEX UNIMPLEMENTED] proto=0x.. method=0x..`).
   - **Limpieza obligatoria de logs del servidor:** Al terminar de revisar y corregir errores en cada iteración, **limpia/trunca siempre `dist/server/logs/server.log`** (dejándolo vacío para la siguiente prueba) para evitar que crezca demasiado.

3. **Hallazgos técnicos que NUNCA debes revertir:**
   - **Orden de `dns.mitm` (verificado en el código fuente de Atmosphère `dnsmitm_host_redirection.cpp`):** `AddRedirection()` inserta al inicio del vector, por lo que **la ÚLTIMA coincidencia del archivo gana**. Por tanto, `block_domains` (`127.0.0.1`) DEBE ir **PRIMERO** y `redirect_domains` + `game_domains` (`server_ip`) DEBEN ir **AL FINAL**.
   - **Parches SSL dobles:** Se necesitan tanto `disable_ca_verification` (ExeFS `ssl`, `0100000000000024` -> `/atmosphere/exefs_patches/overture_ssl/`) como `disable_browser_ca_verification` (NRO WebKit del LoginApplet -> `/atmosphere/nro_patches/overture_browser/`).
   - **Puerto 80 obligatorio:** `http://ctest.cdn.nintendo.net` usa HTTP plano en puerto 80 (no solo HTTPS 443).
   - **Firmwares 20.0.0 – 23.0.1+:**
     - `dauth` usa `/v8/challenge`, `/v8/device_auth_tokens` y `/v8/edge_tokens` (cuerpo JSON por lotes, no solo form-urlencoded v6/v7).
     - `aauth` cambió al host `aauth.hac.lp1.ndas.srv.nintendo.net` y API `/v5/`.
     - `baas` usa `m-lp1.baas.nintendo.com` (módulo `account`, fw >= 21.0.0) y `e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com` (módulo `friends` y fw < 21.0.0).
     - `dragons.hac.lp1.dragons.nintendo.net` (`/v2/contents_authorization_token_for_aauth/issue`) es requerido por títulos digitales en fw >= 15.0.0.
     - `api.hac.lp1.ctest.srv.nintendo.net` (`/v1/ip`, `/v1/time`) reemplazó a `/v1/time` de `aauth` en fw >= 18.0.0.

4. **Seguridad de la Switch:**
   - **Ruta real de `exosphere.ini`:** Atmosphère lee `sdmc:/exosphere.ini` en la **RAÍZ** de la microSD (NO `/atmosphere/config/exosphere.ini`).
   - Nunca habilitar `blank_prodinfo_emummc=0` en `sdmc:/exosphere.ini` sin haber escrito y verificado primero el archivo `dns.mitm` con bloqueo `127.0.0.1` para `*nintendo.*`.
   - Al volver a modo offline, restaurar siempre `blank_prodinfo_emummc=1` en `sdmc:/exosphere.ini` y conservar el bloqueo `127.0.0.1` en `emummc.txt`.

5. **Identidad Visual Frontend Obligatoria (Referencia Themezer):**
   - Todo el frontend web de OvertureNX (Portal Web `/friends`, `/login`, `/register`, `/logs`, `LoginApplet` en `/connect/1.0.0/authorize` y cualquier pantalla o componente futuro) **DEBE mantener estrictamente la identidad visual de Themezer** documentada en `.agents/FRONTEND_DESIGN.md`.
   - Usa siempre los tokens CSS `--tz-*` (`server/internal/portal/assets/themezer.css`), el lienzo oscuro piedra `#0c0a09` con gradiente ambiental esmeralda-a-magenta y patrón chevron, la barra superior flotante tipo píldora con cristal esmerilado, tarjetas `bg-frosted` con borde `rgba(68,64,60,0.58)` y anillo hover esmeralda `#0ab379`, geometría agrupada `.joined` y comportamiento responsive completo.
   - Antes de crear o modificar cualquier vista/componente web, lee `.agents/FRONTEND_DESIGN.md` y verifica su checklist de consistencia.

6. **Control de versiones Git (OBLIGATORIO en cada cambio):**
   - Después de CADA cambio solicitado por el usuario, haz `git add`, `git commit` con un mensaje descriptivo y sube los cambios a **ambos remotos**:
     - **GitHub (`github`):** `https://github.com/miguelito5625/overtureNX.git`
     - **GitLab (`gitlab`):** `https://gitlab.com/plusware-group/overturenx.git` (autenticación vía Git Credential Manager `credential.helper = manager`, nunca escribir tokens en comandos ni URLs).
   - Comandos: `git push github main` y `git push gitlab main` (o la rama actual).
