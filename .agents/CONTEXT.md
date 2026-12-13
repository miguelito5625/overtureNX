# Contexto Técnico de OvertureNX

## 1. Visión General
OvertureNX implementa una red online privada para Nintendo Switch basada en [plan.md](../plan.md), compuesta por:
- **Cliente Homebrew (`nro/` -> `overture-nx.nro`):** C++17 compilado con `C:\devkitPro\devkitA64` + `libnx`. Lee `config.json` desde su propia carpeta (`argv[0]`), aplica `dns.mitm`, copia parches `.ips` (SSL + Browser), gestiona `exosphere.ini` de forma segura, habilita logs de depuración y permite probar conectividad con el servidor Go antes/después de reiniciar.
- **Servidor Privado (`server/` -> `overture-server.exe` y `overture-server` Linux):** Go 1.26+, SQLite puro (`modernc.org/sqlite`, sin CGO), escucha en:
  - `TCP :80` — HTTP (`ctest.cdn.nintendo.net`, `ctest-dl-lp1`, `ctest-ul-lp1`, `/health`, redirección HTTPS al portal).
  - `TCP :443` — Enrutador TLS/SNI (`internal/sni`) que despacha:
    - Portal Web (`internal/portal`): registro, login, dashboard en vivo (SSE `/api/presence/stream`), gestión de amigos, visor de logs.
    - Auth Switch (`internal/auth`): `accounts.nintendo.com`, `api.accounts.nintendo.com`, `dauth`, `dcert`, `aauth` (legacy + `aauth.hac`), `acert`, `dragons`.
    - BAAS (`internal/baas`): `m-lp1.baas.nintendo.com` y `e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com` (tokens, registro, login, federación, NSO simulado, amigos, presencia en vivo).
    - Stubs (`internal/stubs`): `api.hac.lp1.ctest.srv.nintendo.net`, BCAT (`*.bcat.srv.nintendo.net`, `bcat-*-lp1.cdn.nintendo.net`), Penne (`*.penne.srv.nintendo.net`), `service-status`, `bvc`, `op2`, `five`, `frs`.
    - Motor NEX (`internal/nex` + `internal/nex/games/mk8d`, `ssbu`): PRUDPLite sobre `wss://` en `:443`, Kerberos Switch (`uint64` PID), RMC dispatcher con logging forense de `(ProtocolID, MethodID)` no implementados.
  - `UDP :10025` y `UDP :10125` — NNCS NAT Check (`nncs1-lp1.n.n.srv.nintendo.net`, `nncs2-lp1.n.n.srv.nintendo.net`).
  - `UDP :10200` — Relé P2P UDP opcional para NAT C/D.

## 2. Estructura del Repositorio
```text
OvertureNX/
├── AGENTS.md                        # Reglas globales del workspace (auto-cargadas)
├── plan.md                          # Plan maestro de 6 fases
├── .agents/
│   ├── STATE.md                     # Estado vivo del proyecto y checklist de pruebas
│   ├── CONTEXT.md                   # Este documento de referencia técnica
│   ├── FRONTEND_DESIGN.md           # Referencia visual oficial (Themezer) y sistema de diseño frontend
│   └── skills/
│       └── overture-dev/SKILL.md    # Runbook de compilación, pruebas y análisis de logs
├── scripts/
│   ├── build-nro.ps1                # Compila overture-nx.nro con C:\devkitPro y empaqueta dist/
│   └── build-server.ps1             # Ejecuta tests y compila overture-server.exe (Windows) y overture-server (Linux amd64)
├── nro/                             # Código fuente C++ del cliente homebrew (.nro)
│   ├── source/                      # main.cpp, config.*, dns_mitm.*, patches.*, exosphere.*, net_test.*, logger.*
│   ├── include/                     # Cabeceras + nlohmann/json.hpp
│   ├── config.json                  # Plantilla de configuración portable
│   ├── patches/
│   │   ├── ssl/                     # Parches .ips disable_ca_verification (1.0.0 – 23.0.1)
│   │   └── browser/                 # Parches .ips disable_browser_ca_verification (8.0.0 – 23.0.1)
│   └── Makefile                     # Makefile alternativo (Linux/MSYS2)
├── server/                          # Servidor en Go
│   ├── cmd/server/main.go
│   ├── config.yaml
│   ├── data/titles.json             # Mapeo Title ID -> nombre de juego
│   ├── web/                         # Templates HTML/CSS/JS del portal y LoginApplet
│   └── internal/
│       ├── config/
│       ├── logging/                 # Logger dual (consola + logs/server.log + ring buffer)
│       ├── certs/                   # Auto CA + Wildcard *.nintendo.* + Portal TLS + RS256 JWKS
│       ├── db/                      # SQLite (users, device_accounts, oauth_sessions, friendships, presence)
│       ├── sni/                     # Enrutador TLS :443 y HTTP :80
│       ├── portal/                  # Portal web (estética oficial Themezer + //go:embed CSS/templates) + SSE presencia/logs
│       ├── auth/                    # accounts.nintendo.com, dauth v6-v8, aauth v3-v5, dragons
│       ├── baas/                    # BAAS (m-lp1 + hash clásico), amigos y presencia
│       ├── stubs/                   # ctest, bcat, penne, bvc, op2, service-status
│       ├── nex/                     # PRUDPLite WebSocket, Kerberos Switch, RMC, games/mk8d, games/ssbu
│       └── nncs/                    # NAT Check UDP (10025/10125) + Relé UDP (10200)
└── dist/
    ├── switch/overture-nx/          # Carpeta lista para copiar a sdmc:/switch/overture-nx/
    ├── server/                      # Windows: overture-server.exe + config.yaml + data/ + logs/ + certs/
    └── server-linux/                # Linux amd64 (CGO_ENABLED=0): overture-server + config.yaml + data/ + logs/ + certs/ (listo para ejecutar)
```

## 3. Entorno Local de Compilación (Windows)
- **devkitPro:** `C:\devkitPro`
  - Compilador: `C:\devkitPro\devkitA64\bin\aarch64-none-elf-g++.exe` (GCC 16.1.0)
  - SDK: `C:\devkitPro\libnx` (`-specs=C:/devkitPro/libnx/switch.specs`)
  - Herramientas: `C:\devkitPro\tools\bin\nacptool.exe`, `elf2nro.exe`
  - Nota: NO hay MSYS2 instalado; usar `scripts/build-nro.ps1` en PowerShell.
- **Go:** `go1.26.5 windows/amd64` (sin CGO; SQLite con `modernc.org/sqlite`). `scripts/build-server.ps1` compila obligatoriamente **ambos** binarios en cada cambio al servidor: `dist/server/overture-server.exe` (`GOOS=windows GOARCH=amd64 CGO_ENABLED=0`) y `dist/server-linux/overture-server` (`GOOS=linux GOARCH=amd64 CGO_ENABLED=0`) dentro de una carpeta autocontenida lista para ejecutar en Linux.
- **microSD de la Switch (despliegue automático):** Cuando se modifiquen archivos de la Switch (`nro/`, `.ips`, etc.), verificar siempre si la microSD está montada en el PC (unidad distinta de `C:\` con `atmosphere\` o `switch\overture-nx\`, habitualmente `D:\`) y copiar automáticamente los artefactos modificados (`overture-nx.nro`, parches `.ips`) verificando hash SHA256, sin sobrescribir el `config.json` del usuario en la microSD.

## 4. Detalles Críticos de Protocolos (Verificados contra NintendoClients & Atmosphère)

### Atmosphère `dns.mitm`
- Fuente: `stratosphere/ams_mitm/source/dns_mitm/dnsmitm_host_redirection.cpp`.
- `AddRedirection()` hace `emplace(begin(), ...)`, y `GetRedirectedHostByName()` devuelve la primera coincidencia del vector: **en el archivo de hosts, la ÚLTIMA regla que coincida GANA**.
- Prioridad de selección de archivo en emuMMC:
  1. `/atmosphere/hosts/emummc_%04lx.txt`
  2. `/atmosphere/hosts/emummc.txt`
  3. `/atmosphere/hosts/default.txt`
- Recarga en caliente disponible mediante IPC `sfdnsres` comando `65000` (`AtmosphereReloadHostsFile`).
- Logs nativos de Atmosphère:
  - `/atmosphere/logs/dns_mitm_startup.log` (siempre generado al arrancar / recargar).
  - `/atmosphere/logs/dns_mitm_debug.log` (si `atmosphere!enable_dns_mitm_debug_log = u8!0x1` en `/atmosphere/config/system_settings.ini`).
- **`exosphere.ini` (VERIFICADO EN HARDWARE REAL):**
  - Atmosphère lee `sdmc:/exosphere.ini` en la **raíz** de la microSD (NO en `/atmosphere/config/exosphere.ini`).
  - La consola del usuario corre **FW 23.0.1 / Atmosphère 1.12.2 / emuMMC** con `sys-patch 1.6.3` (`ctest_20.0.0+` y `blankcal0crashfix_17.0.0+` activos).

### Parches CA / SSL (hasta 23.0.1)
- Fuente: `misson20000/exefs_patches` (master 1.0.0–20.3.0 + PR #52 de `borntohonk` para 21.0.0, 21.2.0, 22.0.0, 22.5.0 y 23.0.0/23.0.1).
- Dos tipos necesarios:
  1. `disable_ca_verification` (ExeFS de `ssl`, Title ID `0100000000000024`) -> `/atmosphere/exefs_patches/overture_ssl/` (FW 23.0.0/23.0.1: `A60F17844E189167A4E4768F9F15ACF0A9619384.ips`).
  2. `disable_browser_ca_verification` (NRO `core_3/Default/cfi_nncfi/webkit_wkc.nro.lz4` de `BrowserDll` `0100000000000803`) -> `/atmosphere/nro_patches/overture_browser/`.
  - **HALLAZGO CRÍTICO FW 23.0.0/23.0.1 (verificado en hardware real):** En PR #52 de `borntohonk`, el archivo `.ips` fue truncado por error a 32 hex (`FED959FD18EAD21B0339B52520B60726.ips`), pero el `ModuleId` real de `webkit_wkc.nro` en 23.0.0/23.0.1 tiene **20 bytes (40 hex)**: **`FED959FD18EAD21B0339B52520B607262E62179A`**. Atmosphère (`patcher_api.cpp`) solo permite omitir ceros finales (`00`), por lo que con 32 hex ignoraba el parche y `LoginApplet` mostraba `2810-1819` (`X509_V_ERR_SELF_SIGNED_CERT_IN_CHAIN`). El archivo correcto es **`FED959FD18EAD21B0339B52520B607262E62179A.ips`**, y `browser_patcher.cpp` en el `.nro` corrige automáticamente nombres truncados para cualquier firmware.

### DAuth, AAuth, Dragons, BAAS y Accounts (fw 9.0.0 – 23.5.0)
- **DAuth (`dauth-lp1.ndas.srv.nintendo.net`):**
  - fw < 20.0.0: `/v6/` o `/v7/` (`challenge`, `device_auth_token`, `edge_token`) form-urlencoded.
  - fw >= 20.0.0: `/v8/challenge` (form), `/v8/device_auth_tokens` (JSON `{token_requests:[{client_id}]}` -> `{results:[{client_id, device_auth_token, expires_in}]}`), `/v8/edge_tokens` (JSON -> `{results:[{client_id, vendor_id, dtoken, expires_in}]}`).
- **AAuth:**
  - fw < 20.0.0: `aauth-lp1.ndas.srv.nintendo.net` (`/v3/`, `/v4/`, `/v5/`).
  - fw >= 20.0.0: `aauth.hac.lp1.ndas.srv.nintendo.net` (`/v5/challenge`, `/v5/application_auth_token`).
  - `/v1/time` devuelve `text/plain` con ms + IP y headers `X-NINTENDO-UNIXTIME` y `X-NINTENDO-GLOBAL-IP`.
- **Dragons (`dragons.hac.lp1.dragons.nintendo.net`):**
  - fw >= 15.0.0 usa `/v1/` y fw >= 20.0.0 usa `/v2/contents_authorization_token_for_aauth/issue`.
- **BAAS:**
  - `m-lp1.baas.nintendo.com` (módulo `account` en fw >= 21.0.0) y `e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com` (`friends` y fw < 21.0.0).
  - `POST /1.0.0/application/token` -> `{accessToken, tokenType:"Bearer", expiresIn:10800}`.
  - `POST /1.0.0/users` -> `201 Created` con usuario + `deviceAccounts[{id, password}]`.
  - `POST /1.0.0/login` y `POST /1.0.0/federation` -> `{accessToken, idToken, tokenType, expiresIn, user, summary:{nintendo:{hasMembership:true}}}` (NOTA: `summary` y `opp:MEMBERSHIP_REQUIRED`/`ph:GAME_SERVER`/`hm:true` SOLO se incluyen cuando el `appAuthNToken` tiene `opp == "MEMBERSHIP_REQUIRED"` y `ph == "GAME_SERVER"`, NUNCA para títulos `SYSTEM`/`FREE` como `010000000000002f` NPNS/Penne).
  - **`PUT /1.0.0/push_channels/{userId}/{deviceAccountId}` (VERIFICADO EN PRUEBA #10):** Llamado por `nnAccount` en **Crear un nuevo usuario -> Vincular** tras `god.penne/v1/accounts/.../links`. Devolver `{"status":"ok"}` provoca **`2124-3121`** (`ResultInvalidBaasResponse`); debe devolver el recurso JSON PushChannel (`id`, `userId`, `deviceAccountId`, `service`, `deviceToken`, `deviceAttributes`, `createdAt`, `updatedAt`).
  - **JWT `kid`s distintos por emisor (verificado contra Nextendo `baas-jwks/main.go`):** Horizon OS asocia `kid <-> issuer` y rechaza el flujo **Importar datos de usuario de otra consola** (`theme=simple_authenticate`) si `accounts.nintendo.com` y `baas` comparten el mismo `kid`. `certs.go` asigna `kid`s únicos por servicio (`KIDAccounts`, `KIDBAASID`, `KIDBAASAccess`, `KIDDCert`, `KIDACert`, `KIDDragons`) y expone sus JWKS independientes en cada endpoint.
  - **TLS `ClientAuth: tls.NoClientCert` en TODOS los hosts (VERIFICADO EN PRUEBA #11):** Enviar `tls.RequestClientCert` rompe clientes Switch sin certificado cliente: `g2b309e01-lp1.s.n.srv.nintendo.net` (MK8D → `2306-0502`), `e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com` (`nnFriends` presencia), `bcat-list`/`bcat-topics` y `accounts.nintendo.com`. Con `tls.NoClientCert` global funcionan tanto los módulos mTLS (`dauth`, `aauth`, `m-lp1.baas`, `penne`, `op2`) como los no-mTLS.
  - **Portal Web directo en HTTP `:80`:** Para navegadores de PC/móvil en LAN (`http://192.168.1.18/friends` o `http://localhost/friends`), `:80` sirve `Portal` directamente sin redirigir a HTTPS autofirmado (evita `remote error: tls: unknown certificate` en Chrome/Edge y bloqueos de SSE `/api/presence/stream`), manteniendo `ctest.cdn.nintendo.net` y `NX NIFM` en `CTest`.
  - **Formato real de `extras.self.nxAccount` en FW 23.0.1 (CAPTURADO EN PRUEBA #11):** Cadena de **232 caracteres**: prefijo ASCII `"01606150"` + 224 caracteres Base64 (= 168 bytes exactos: `Uid[16]` + `LastEditTimestamp uint64 BE` + `16B ceros` + `nn::account::UserData[128]` con `uint32 LE 1`, `bgColor 4`, `iconId 0x1000001C`). `buildDefaultNXAccountBlob` lo sintetiza para cuentas nuevas para que *Importar datos de usuario de otra consola* funcione sin vinculación previa.
  - **NEX Switch (`server/internal/nex/`):**
    - `ws.go`: upgrader RFC 6455 permisivo (`UpgradeSwitchWS`) porque Switch NEX envía `Sec-WebSocket-Protocol: NEX` y un `Sec-WebSocket-Key` que `gorilla/websocket` rechaza.
    - `kerberos.go`: `SwitchSecureServerPID = 2`, **`sourceKey` de 32 bytes** (16B hace que la Switch rechace el ticket), ticket externo `SessionKey(32) + TargetPID(8) + Buffer(Internal)` sin buffer JSON extra.
    - `prudp_lite.go` / `server.go`: `SYN+ACK` con `FlagACK|FlagHasSize` y minor version `5`; `DATA` con `FlagReliable|FlagNeedAck` (**SIN `FlagHasSize`**); `StationURL` `prudp:/address=<IP>;port=443;CID=1;PID=2;sid=2;stream=10;type=2` (reutiliza `:443` del firewall, enrutado por `Upgrade: websocket` + `lastGameByIP`); `Utility (0x6E)` (`AcquireNexUniqueID`, `AcquireNexUniqueIDWithPassword`, `GetIntegerSettings`/`GetStringSettings`) y `Ranking (0x70)` (`UploadCommonData`, `0x12`, `0x16`).
  - **Penne (`god.hac.lp1.penne.srv.nintendo.net`):** `POST /v1/accounts/{id}/links` debe decodificar el claim `sub` de `nsa_id_token` y devolver ese `nsa_id` real (no un ID fijo).
  - **Dragons (`dragons.hac.lp1.dragons.nintendo.net`):** `POST /v2/elicense_archives/publish` y `/v2/rights/publish_device_linked_elicenses` (llamados durante el import de usuario) devuelven `{"elicense_archives":[]}`.
  - `PATCH /1.0.0/users/{uid}/device_accounts/{did}` (`application/json-patch+json`) -> actualiza presencia (`/presence/state`, `/presence/extras/friends/appInfo:appId`, etc.).
  - `GET /2.0.0/users/{uid}/friends`, `POST /2.0.0/friend_requests`, `PATCH /2.0.0/friend_requests/{id}`, `GET /2.0.0/users/{uid}/friend_requests/{inbox|outbox}`, `POST /1.0.0/users/{uid}/generate_code`.
- **Accounts (`accounts.nintendo.com`, `api.accounts.nintendo.com`):**
  - `GET /connect/1.0.0/authorize` (LoginApplet, Client ID `6ffd70c434d303c8`, redirect `nintendo://account.nx.sys`).
  - `POST /connect/1.0.0/api/token`: Switch FW 23.0.1 pide los 12 scopes `openid offline napps urn:oauth:init-sso user user.birthday user.email user.links user.links[].id user.loginId user.screenName user.terms`; devolver todos en el array `scope` y emitir JWTs RS256 (`access_token`, `id_token` con `typ:"id_token"`, `country`, `at_hash` y `nonce`, y `refresh_token`/`session_token`).
  - `GET /2.0.0/users/me`: DEBE incluir `loginId`, `links` (`{"nintendoNetwork":null,"twitter":null,"facebook":null,"google":null,"apple":null}`), `language` en formato `ll-CC` (`es-MX`, etc.), `timezone` (`id`/`name`/`utcOffset`/`utcOffsetSeconds`), `eachEmailOptedIn`, `analyticsPermissions`, `clientFriendsOptedIn`, `emailOptedInUpdatedAt`, `phoneNumberEnabled`, `iconUri`, `mii`, `candidateMiis`; si falta algún campo requerido, `nnAccount` devuelve **`2124-3122`** (`ResultInvalidNasResponse`).
- **CTest:**
  - `http://ctest.cdn.nintendo.net` (HTTP :80) -> `200 OK`, `X-Organization: Nintendo`, body `ok`.
  - `https://api.hac.lp1.ctest.srv.nintendo.net` (HTTPS :443, fw >= 18.0.0) -> `/v1/ip`, `/v1/time`.
- **BVC — Browser Version Check (`bvc-hac-lp1.cdn.nintendo.net`, VERIFICADO EN SWITCH REAL FW 23.0.1):**
  - Invocado por `ns:vm` -> `nim` `RequestCheckSafeSystemVersion` mediante `HEAD /<major>-<minor>-<micro>` (ej. `HEAD /23-0-1`) justo antes de abrir `LoginApplet`/WebApplets.
  - **Invariante crítica:** **`200 OK`** significa que ese firmware está en la lista de bloqueo/obsoleto y hace que Horizon OS muestre *"Para continuar es necesario actualizar"*. **`404 Not Found`** (cuerpo vacío en `HEAD`, `Not found\n` en `GET`) significa firmware seguro -> permite abrir `LoginApplet`. **NUNCA devolver `200 OK` en BVC.**

### NEX Switch (PRUDPLite + Kerberos + RMC) & NNCS
- **PRUDPLite sobre WebSocket (`wss://g<serverid>-lp1.s.n.srv.nintendo.net:443/`):**
  - Un solo servidor WebSocket sirve Auth (puerto virtual `1`) y Secure (puerto virtual `2`), stream type `0xA` (`RVSecure`).
  - Cabecera de 12 bytes (little-endian): magic `0x80`, optLen, payloadSize, streamTypes `(src<<4)|dst`, srcPort, dstPort, fragID, typeFlags `(flags<<4)|type`, seqID.
  - Opción `0` (SupportedFunctions, 4B), Opción `1` (ConnectionSignature, 16B), Opción `0x80` (LiteSignature = `HMAC-MD5(MD5(accessKey), MD5(accessKey) || serverConnSig)`).
  - Sin RC4 en PRUDPLite (TLS cifra el canal).
- **MK8D:** Game Server ID `2B309E01`, Access Key `09c1c475`, Title ID `0100152000022000`.
- **SSBU:** Game Server ID `23380901`, Access Key `9587602b`, Title ID `01006A800016E000`.
- **NNCS UDP (`nncs1-lp1.n.n.srv.nintendo.net`, `nncs2-lp1.n.n.srv.nintendo.net`):**
  - Puertos UDP `10025` (primario) y `10125` (secundario), paquetes de 16 bytes big-endian `(type, extPort, extIP, localIP)`.

## 5. Rutas de Logs para Diagnóstico
- **Switch (microSD):**
  - `sdmc:/switch/overture-nx/overture.log` — Log detallado de nuestra app `.nro`.
  - `sdmc:/atmosphere/logs/dns_mitm_startup.log` — Reglas cargadas por Atmosphère al iniciar.
  - `sdmc:/atmosphere/logs/dns_mitm_debug.log` — Todas las consultas DNS realizadas por Horizon OS (si se activa con `[L]` en el `.nro`).
- **PC (Servidor Go):**
  - `logs/server.log` — Log completo de TLS/SNI, HTTP, Auth, BAAS, NEX y NNCS.
  - Dashboard web en vivo: `https://<IP_PC>:443/logs` (o consola de `overture-server.exe`).

## 6. Repositorios Git (Subida Obligatoria en Cada Cambio)
- Todo cambio solicitado por el usuario debe commitearse y subirse a **ambos remotos** (`main`):
  - **GitHub (`github`):** `https://github.com/miguelito5625/overtureNX.git`
  - **GitLab (`gitlab`):** `https://gitlab.com/plusware-group/overturenx.git`
- **Autenticación:** Se utiliza Git Credential Manager (`credential.helper = manager`), por lo que Git toma automáticamente las credenciales guardadas en Windows para `github.com` y `gitlab.com` (sin tokens escritos en comandos ni en la URL).
- Comandos de sincronización tras cada cambio:
  ```powershell
  git push github main
  git push gitlab main
  ```
