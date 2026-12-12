# Plan de Trabajo: Red Online Privada para Nintendo Switch — OvertureNX (`.nro` + Servidor en Go)

Plan dividido en 6 fases para construir un cliente homebrew configurable (`overture-nx.nro`) y un servidor en Go autoalojado en PC (`overture-server.exe`), con portal web en `:80`/`:443` para registro de amigos, presencia en vivo y soporte para juegos NEX hasta firmware **23.0.1+** (Atmosphère).

> **Estado actual (verificado en Nintendo Switch real FW 23.0.1 / Atmosphère 1.12.2 / emuMMC):**
> Fases **1, 2, 3 y 4 completadas y verificadas en consola real**, y **Fase 5 verificada hasta entrada completa a Mario Kart 8 Deluxe → Internet → 1J sin errores**, con el portal web en PC mostrando el estado `PLAYING · Mario Kart 8 Deluxe` en vivo. Pendiente únicamente la prueba multijugador con una segunda consola/emulador (salas `MatchMakeExtension` + P2P/NNCS) y la expansión a juegos adicionales.

## Arquitectura General (Implementada)

```plaintext
[PC / Celular de Amigos] ── HTTP :80 (sin error SSL) / HTTPS :443 ──┐
                                                                    ▼
[Switch (overture-nx.nro + dns.mitm)]
   ├── HTTP :80  (ctest.cdn.nintendo.net) ──────────────► [Go Router :80 / :443]
   ├── HTTPS/WSS :443 (SNI: *.nintendo.* + IP Secure) ──► ├── Portal Web (Registro + Amigos en Vivo SSE)
   └── UDP :10025/:10125 (NNCS) + :10200 (Relé P2P) ────► ├── Auth / Web Applet (accounts.nintendo.com)
                                                          ├── dauth v6–v8 / aauth v3–v5 / dragons v2
                                                          ├── BAAS (m-lp1 + clásico friends, NSO, Presencia)
                                                          ├── Stubs (ctest, bvc 404, bcat, penne, op2)
                                                          └── Motor NEX (PRUDPLite WSS + Kerberos + RMC)
```

---

## Fase 1: Diseño del Archivo de Configuración del `.nro` — ✅ Completada

El `.nro` (`overture-nx.nro`) lee siempre su configuración desde su propia carpeta usando `argv[0]` (`sdmc:/switch/overture-nx/config.json`). Si cambia la IP del PC o se agrega un dominio nuevo, solo se edita ese archivo o desde la UI del `.nro` sin recompilar.

### Estructura de archivos en la microSD (implementada)

```plaintext
sdmc:/switch/overture-nx/
├── overture-nx.nro          # Cliente homebrew v1.2.1 con interfaz gráfica SDL2 + carátula
├── config.json              # IP/DDNS, dominios y opciones de exosphere
├── overture.log             # Log detallado de operaciones en Switch
└── patches/
    ├── ssl/                 # Parches .ips disable_ca_verification (1.0.0 – 23.0.1)
    └── browser/             # Parches .ips disable_browser_ca_verification (8.0.0 – 23.0.1, 40-hex)
```

### Esquema de `config.json`

```json
{
  "server_name": "OvertureNX - Red Privada",
  "server_ip": "192.168.1.18",
  "server_ddns": "",
  "target_nand": "emummc",
  "manage_exosphere": true,
  "ssl_patches_dir": "patches/ssl",
  "browser_patches_dir": "patches/browser",
  "redirect_domains": [
    "accounts.nintendo.com",
    "api.accounts.nintendo.com",
    "dauth-lp1.ndas.srv.nintendo.net",
    "aauth-lp1.ndas.srv.nintendo.net",
    "aauth.hac.lp1.ndas.srv.nintendo.net",
    "dcert-lp1.ndas.srv.nintendo.net",
    "acert-lp1.ndas.srv.nintendo.net",
    "dragons.hac.lp1.dragons.nintendo.net",
    "m-lp1.baas.nintendo.com",
    "e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com",
    "cdn-image-e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com",
    "ctest.cdn.nintendo.net",
    "api.hac.lp1.ctest.srv.nintendo.net",
    "bvc-hac-lp1.cdn.nintendo.net",
    "*.penne.srv.nintendo.net",
    "*.op2.nintendo.net",
    "*.bcat.srv.nintendo.net",
    "bcat-list-lp1.cdn.nintendo.net",
    "bcat-topics-lp1.cdn.nintendo.net",
    "*.s.n.srv.nintendo.net",
    "*.r.n.srv.nintendo.net"
  ],
  "game_domains": [
    "g2b309e01-lp1.s.n.srv.nintendo.net",
    "g23380901-lp1.s.n.srv.nintendo.net"
  ],
  "block_domains": [
    "*nintendo.net",
    "*nintendo.com",
    "*nintendo.jp",
    "*nintendowifi.net"
  ]
}
```

### Tareas de la Fase 1

- [x] Definir la lista completa de dominios de sistema para FW 9.0.0–23.0.1+ (incluyendo `m-lp1.baas.nintendo.com`, `e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com`, `aauth.hac.lp1.ndas.srv.nintendo.net`, `dragons.hac.lp1.dragons.nintendo.net`, `api.hac.lp1.ctest.srv.nintendo.net`, `bvc-hac-lp1.cdn.nintendo.net`, `*.penne.srv.nintendo.net`, `*.op2.nintendo.net` y `bcat-*-lp1.cdn.nintendo.net`).
- [x] Separar `redirect_domains` y `game_domains` en `config.json`.
- [x] Incluir soporte de `server_ddns` (resolución IPv4 al aplicar) con fallback directo a `server_ip`.
- [x] Incorporar parches `.ips` dobles: `patches/ssl/` (ExeFS `ssl`) y `patches/browser/` (`BrowserDll` WebKit del LoginApplet), incluyendo el parche corregido de 40 caracteres hex **`FED959FD18EAD21B0339B52520B607262E62179A.ips`** para FW 23.0.0/23.0.1.

---

## Fase 2: Desarrollo del Cliente Homebrew (`overture-nx.nro` en C++17) — ✅ Completada

### Stack técnico utilizado

- **Compilador y SDK:** `C:\devkitPro\devkitA64` (GCC 16.1.0) + `libnx`, compilado con `scripts/build-nro.ps1`.
- **Parser JSON:** `nlohmann/json` (header-only).
- **Interfaz:** Interfaz gráfica intuitiva en **SDL2** con carátula personalizada 256×256 (`nro/icon.jpg`), estado en vivo, teclado nativo `swkbd` y logs en `sdmc:/switch/overture-nx/overture.log`.

### Tareas de la Fase 2

- [x] **Resolución de ruta local:** Extracción del directorio base desde `argv[0]` para cargar `config.json` y `patches/` de forma portable.
- [x] **Generador de `dns.mitm` con orden verificado contra Atmosphère:**
  - Validación de IPv4 / resolución DDNS y respaldo en `backup_emummc.txt`.
  - **Corrección crítica descubierta:** En Atmosphère (`dnsmitm_host_redirection.cpp`), **la ÚLTIMA coincidencia gana**, por lo que `block_domains` (`127.0.0.1`) se escribe **PRIMERO** y `redirect_domains` + `game_domains` (`server_ip`) al **FINAL**.
  - Soporte de recarga en caliente (`sfdnsres` cmd `65000`) y toggle de `dns_mitm_debug.log`.
- [x] **Gestor de parches SSL + Browser (`patches.cpp` + `browser_patcher.cpp`):**
  - Instala/retira `/atmosphere/exefs_patches/overture_ssl/` y `/atmosphere/nro_patches/overture_browser/`.
  - Auto-inspección de `BrowserDll` (`0100000000000803`) que promueve automáticamente nombres `.ips` truncados (32 hex) al `ModuleId` completo (40 hex) requerido por Atmosphère (`FED959FD18EAD21B0339B52520B607262E62179A.ips` en FW 23.0.1, resolviendo `2810-1819`).
- [x] **Control seguro y reversible de `exosphere.ini`:**
  - **Corrección crítica descubierta:** Atmosphère lee **`sdmc:/exosphere.ini` en la raíz** (no `/atmosphere/config/exosphere.ini`).
  - Solo habilita `blank_prodinfo_emummc=0` tras confirmar que `emummc.txt` bloquea `*nintendo.*`; al volver a modo offline restaura `blank_prodinfo_emummc=1` conservando el bloqueo `127.0.0.1`.
- [x] **Menú gráfico, prueba de red y reinicio:**
  - Muestra estado actual (Modo Privado / Offline), IP configurada, cantidad de dominios, versión de firmware y prueba HTTP `/health` contra el PC.
  - Botones para activar/desactivar, editar IP con `swkbd`, activar log DNS-MITM y reiniciar mediante `spsm`/`bpc`.

---

## Fase 3: Infraestructura Base del Servidor en Go (`:80` y `:443`) — ✅ Completada

El servidor en Go (`dist/server/overture-server.exe`, ~19.85 MB, sin CGO) corre en un único binario escuchando en `TCP :80`, `TCP :443`, `UDP :10025/:10125` (NNCS) y `UDP :10200` (relé P2P).

### Estructura implementada (`server/`)

```plaintext
server/
├── cmd/server/main.go               # Arranque + integration_test.go
├── config.yaml                      # Puertos, host LAN/público, SQLite, logging forense
├── data/titles.json                 # Mapeo Title ID -> nombre e ícono
└── internal/
    ├── config/                      # Carga YAML + catálogo de títulos
    ├── logging/                     # Logger dual (consola + logs/server.log + SSE) con MultiReader sin truncar bodies
    ├── certs/                       # CA local + wildcard *.nintendo.* + Portal TLS + RS256 con kids distintos por emisor
    ├── db/                          # SQLite puro (modernc.org/sqlite): users, device_accounts, oauth_sessions, friendships, presence
    ├── sni/                         # Enrutador HTTP :80 (CTest + Portal directo) y TLS/WSS :443 (SNI + IP NEX Secure)
    ├── portal/                      # Portal web (/register, /login, /friends, /logs, SSE /api/presence/stream)
    ├── auth/                        # accounts.nintendo.com OAuth, dauth v6–v8, aauth v3–v5, dragons v1–v2
    ├── baas/                        # BAAS (m-lp1 + hash clásico + cdn-image-*), amigos, push_channels y presencia
    ├── stubs/                       # ctest, bvc (404), bcat, penne, op2, service-status
    ├── nex/                         # WS permisivo Switch (ws.go), PRUDPLite, Kerberos 32B, RMC, Utility, Ranking
    │   └── games/
    │       ├── mk8d/                # Mario Kart 8 Deluxe (2B309E01)
    │       └── ssbu/                # Plantilla Super Smash Bros. Ultimate (23380901)
    └── nncs/                        # NAT Check UDP (10025/10125) + Relé UDP P2P (10200)
```

### Tareas de la Fase 3

- [x] **Base de datos SQLite (`internal/db`):** Tablas `users` (incluyendo `nx_account`, `nas_id`, `baas_user_id`, `nex_pid`, `friend_code`), `device_accounts`, `oauth_sessions`, `friendships`, `friend_requests` y `presence` con bus de eventos en vivo.
- [x] **Certificados y JWT RS256 (`internal/certs`):** CA local, certificados hoja dinámicos por SNI y **`kid`s JWT distintos por emisor** (`accounts`, `baas idToken`, `baas accessToken`, `dcert`, `acert`, `dragons`) con JWKS independientes.
- [x] **Enrutador HTTP `:80` + TLS/SNI `:443` (`internal/sni`):**
  - HTTP `:80` atiende `http://ctest.cdn.nintendo.net`, `/health` y sirve el **Portal Web directamente** (`http://192.168.1.18/friends` / `http://localhost/friends`) para evitar bloqueos por certificado autofirmado en navegadores de PC/móvil.
  - HTTPS/WSS `:443` usa **`ClientAuth: tls.NoClientCert` global** (hallazgo crítico: `RequestClientCert` hacía abortar el handshake a `g2b309e01` MK8D, `e0d67c509fb203858ebcb2fe3f88c2aa.baas` `nnFriends`, `bcat-*` y `accounts.nintendo.com`) y enruta conexiones Secure NEX por IP (`sni == ""`, `Upgrade: websocket`) al juego activo.
- [x] **Stubs obligatorios (`internal/stubs`):**
  - `ctest.cdn.nintendo.net` (`HTTP :80`, `200 OK`, `X-Organization: Nintendo`, body `ok`) y `api.hac.lp1.ctest.srv.nintendo.net` (`/v1/ip`, `/v1/time`).
  - **`bvc-hac-lp1.cdn.nintendo.net` → `404 Not Found`** (hallazgo crítico: devolver `200 OK` hace que FW 23.0.1 muestre *"Es necesario actualizar"*).
  - `bcat-list-lp1.cdn.nintendo.net`, `bcat-topics-lp1.cdn.nintendo.net` y `*.bcat.srv.nintendo.net` (`200 OK`, catálogos vacíos).
  - `god/val.hac.lp1.penne.srv.nintendo.net` (extrayendo `nsa_id` real del JWT `nsa_id_token`) y `capi.lp1.op2.nintendo.net` (`memberships` activo).

---

## Fase 4: Portal Web, Login de Consola y Presencia en Vivo — ✅ Completada y Verificada

### Tareas de la Fase 4

- [x] **Portal Web (`http://<ip-pc>/friends` y `https://<ip-pc>/friends`):**
  - Registro (`/register`), login (`/login`), descarga CA (`/certs/ca.crt`), visor de logs en vivo (`/logs`) y panel de amigos (`/friends`) con SSE `/api/presence/stream` + polling de respaldo cada 5 s y mapeo de juegos desde `titles.json`.
- [x] **Flujo de vinculación en el Web Applet (`accounts.nintendo.com` + `api.accounts.nintendo.com`):**
  - Formulario HTML compatible con `LoginApplet` WebKit (inicio de sesión y registro rápido).
  - Intercambio OAuth completo (`/connect/1.0.0/authorize` incluyendo `prompt=none`, `/connect/1.0.0/api/token` devolviendo los 12 scopes exactos de FW 23.0.1 en JWTs RS256, y `/2.0.0/users/me` con el esquema completo que resolvió `2124-3122`).
- [x] **Servicios `dauth`, `aauth` y `dragons` (FW 9.0.0 – 23.0.1+):**
  - `dauth` `/v8/challenge`, `/v8/device_auth_tokens` (lotes JSON) y `/v8/edge_tokens` (+ compatibilidad v6/v7).
  - `aauth.hac.lp1.ndas.srv.nintendo.net` `/v5/challenge` y `/v5/application_auth_token` (`GAMECARD`, `DIGITAL`, `SYSTEM/FREE`).
  - `dragons.hac.lp1.dragons.nintendo.net` `/v2/contents_authorization_token_for_aauth/issue`, `/v2/elicense_archives/publish` y `/v2/rights/publish_device_linked_elicenses`.
- [x] **Servicio BAAS (`m-lp1.baas.nintendo.com`, `e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com` y `cdn-image-*`):**
  - `/1.0.0/application/token`, `/1.0.0/users`, `/1.0.0/login` (respetando `opp=FREE` en títulos de sistema y `hasMembership=true` en juegos), `/1.0.0/federation`, `/1.0.0/users/{id}/link`, `PATCH /1.0.0/users/{id}` y `/1.0.0/image_upload` (sin truncamiento de body).
  - **`PUT /1.0.0/push_channels/{uid}/{did}`:** devuelve el recurso JSON completo de PushChannel (resolvió el error **`2124-3121`** en *Crear un nuevo usuario → Vincular*).
  - **Perfil NX (`extras.self.nxAccount`):** capturado el formato real de FW 23.0.1 (`"01606150"` + Base64 de 168B = 232 caracteres) e implementado generador `buildDefaultNXAccountBlob` para cuentas nuevas.
  - Endpoints de amigos (`nnFriends` `/2.0.0/users/{id}/friends`, `/blocks`, `/friend_requests`) y actualización instantánea de presencia (`ONLINE` / `PLAYING <juego>`) hacia el portal web.

### Hito de validación (Fin de Fase 4) — ✅ Verificado en Switch real FW 23.0.1
Cuenta creada y vinculada en la consola real, `nnFriends` y `BCAT` respondiendo `200 OK`, y el navegador del PC mostrando en tiempo real **`PLAYING · Mario Kart 8 Deluxe`**.

---

## Fase 5: Motor de Juegos NEX (PRUDPLite) y NNCS — ✅ Base + MK8D 1J Verificados

### Tareas de la Fase 5

- [x] **Transporte NEX en Go (`internal/nex`):**
  - **Upgrader WebSocket permisivo (`ws.go`):** acepta el `Sec-WebSocket-Key` no estándar de la Switch y negocia `Sec-WebSocket-Protocol: NEX` (resolviendo incompatibilidades de `gorilla/websocket`).
  - **PRUDPLite + Kerberos Switch (`prudp_lite.go`, `kerberos.go`, `server.go`):** `SwitchSecureServerPID=2`, `sourceKey` de **32 bytes**, ticket externo limpio sin bloque JSON extra, `SYN+ACK` con minor version `5`, paquetes `DATA` sin `FlagHasSize` con fragmentación a 1300B, recall de PID por IP para Secure CONNECT sin ticket y logger forense de `(ProtocolID, MethodID)`.
  - **Multiplexado Secure en `:443`:** `StationURL` `prudp:/address=<IP>;port=443;CID=1;PID=2;sid=2;stream=10;type=2` (sin requerir abrir puertos TCP extra en firewall).
  - **Protocolos Core implementados y verificados en MK8D:** `Authentication (0x0A)` (`LoginEx`, `ValidateAndRequestTicketWithParam`), `SecureConnection (0x0B)` (`Register`/`RegisterEx`), `Utility (0x6E)` (`AcquireNexUniqueID`, `AcquireNexUniqueIDWithPassword`, `GetIntegerSettings`/`GetStringSettings`), `Ranking (0x70)` (`UploadCommonData`, `0x12`, `0x16`), `NATTraversal (0x03)` y `Notification (0x0E)`.
- [x] **Servicio NNCS y Relé UDP (`internal/nncs`):**
  - Escuchando en `UDP :10025` (primario), `UDP :10125` (secundario) y `UDP :10200` (relé P2P), verificado por test automatizado (`go test ./...`).
- [x] **Juego Piloto — Mario Kart 8 Deluxe (`internal/nex/games/mk8d`, `2B309E01`, Access Key `09c1c475`):**
  - Auth Server + Secure Server activos y **verificados en Switch real entrando a *Internet → 1J* sin errores** (resuelto `2306-0502`, sesión estable con keepalives `PING`).
  - Manejadores base de `MatchMakeExtension (0x6D)` y `Notification (0x0E)` listos para depurar y afinar en prueba real de 2 consolas.

---

## Fase 6: Pruebas, Red en PC y Expansión a Más Juegos — 🔄 En Curso

### Checklist de red en PC

- [x] IP local del PC configurada (`192.168.1.18`) en `config.yaml` y `config.json`.
- [x] Reglas de Firewall de Windows creadas para `80/TCP`, `443/TCP`, `10025/UDP`, `10125/UDP` y `10200/UDP`.
- [ ] Configurar Port Forwarding en router / DDNS si se jugará con amigos fuera de la LAN local.

### Protocolo de pruebas

- [x] **Prueba 1 (Web + Registro + Presencia):** Portal accesible en `http://192.168.1.18/friends` (`http://localhost/friends`) con SSE y presencia en vivo verificada.
- [x] **Prueba 2 (`.nro` + Vínculo + MK8D 1J en Switch real FW 23.0.1):** `overture-nx.nro` v1.2.1 aplicado, cuenta vinculada sin errores, `nnFriends`/`BCAT` activos y **Mario Kart 8 Deluxe → Internet → 1J** conectado sin errores con estado `PLAYING` en el portal.
- [ ] **Prueba 3 (Partida multijugador real entre 2 consolas):** Agregar 2 cuentas como amigos, crear/unirse a una sala en MK8D y completar una carrera verificando `MatchMakeExtension (0x6D)`, `NATTraversal (0x03)` y tráfico P2P/NNCS/relé.
- [ ] **Prueba 4 (Validación opcional de *Importar datos de usuario de otra consola*):** Probar con una cuenta nueva el generador `01606150` de `nxAccountBlob`.

### Plantilla repetible para agregar un juego nuevo (ej. Super Smash Bros. Ultimate)

1. Obtener Title ID, versión estándar del grupo, Game Server ID y Sandbox Access Key (`ssbu` ya tiene plantilla en `server/internal/nex/games/ssbu/` con `23380901` / `9587602b`).
2. Agregar el subdominio en `game_domains` de `config.json` (solo si no lo cubre `*.s.n.srv.nintendo.net`).
3. Registrar la ruta del subdominio en `internal/sni` hacia el nuevo paquete `internal/nex/games/<juego>`.
4. Instanciar Auth Server + Secure Server con la Access Key del juego.
5. Abrir el juego en la Switch, observar en `logs/server.log` qué `(ProtocolID, MethodID)` aparece con `[NEX UNIMPLEMENTED]` e implementar únicamente esos manejadores.

---

## Resumen de Entregables por Fase

| Fase | Entregable principal | Estado | Resultado verificado |
| --- | --- | --- | --- |
| 1 y 2 | `overture-nx.nro` v1.2.1 + `config.json` + `patches/{ssl,browser}` | ✅ Completada | La Switch FW 23.0.1 alterna de forma reversible entre Modo Privado y Offline, con parches SSL + Browser 40-hex aplicados automáticamente. |
| 3 y 4 | `overture-server.exe` (`sni` + `portal` + `auth` + `baas` + `stubs`) en `:80`/`:443` | ✅ Completada | Cuenta creada y vinculada en Switch real, `nnFriends`/`BCAT` OK y presencia en vivo visible en `http://192.168.1.18/friends`. |
| 5 | Motor NEX (`ws` + `PRUDPLite` + `Kerberos 32B` + `Utility`/`Ranking`) + NNCS + `mk8d` | ✅ Base verificada / 🔄 Multijugador pendiente | Entrada sin errores a **MK8D → Internet → 1J** en Switch real; pendiente prueba de carrera entre 2 consolas. |
| 6 | Guía de red + plantilla `ssbu` y pruebas multi-consola | 🔄 En curso | Reglas LAN/Firewall listas; pendiente Port Forwarding externo, carrera 2J y nuevos juegos NEX. |
