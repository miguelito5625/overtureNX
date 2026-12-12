# Estado del Proyecto — OvertureNX

> Última actualización: 2026-12-12 (Frontend web y `LoginApplet` rediseñados íntegramente con la referencia visual oficial de **Themezer** documentada en `.agents/FRONTEND_DESIGN.md`; tests 100% PASS, `dist/server/overture-server.exe` recompilado `19.97 MB`, deadlock SQLite en `listFriendRequests` corregido y `server.log` limpiado. Por petición del usuario, **no agregar más entradas de historial de pruebas a este archivo de momento** para evitar que crezca.)

## Resumen de Fases (`plan.md`)

| Fase | Estado | Compilado | Probado en Switch real | Notas |
| --- | --- | --- | --- | --- |
| **Fase 1:** Diseño `config.json` + parches `.ips` | Completada | N/A | Sí (`ssl` + `browser` 40-hex OK) | `LoginApplet`, OAuth, `dns.mitm` y `exosphere.ini` verificados en FW 23.0.1. |
| **Fase 2:** Cliente Homebrew `.nro` (`overture-nx.nro`) | Completada (v1.2.1 GUI + Auto-fix 40-hex) | Sí (devkitA64 + SDL2) | Sí | Reversible 100% entre Modo Privado y Modo Offline. |
| **Fase 3:** Infraestructura Go (`:80`, `:443` SNI, SQLite, Certs, Stubs) | Completada + Tests PASS | Sí (`19.85 MB`) | Sí | HTTP `:80` (CTest + Portal directo sin error SSL), `:443` SNI (`tls.NoClientCert` global), `BVC -> 404`, `BCAT -> 200`. |
| **Fase 4:** Portal Web, Accounts OAuth, DAuth/AAuth/Dragons, BAAS + Presencia | **Completada y VERIFICADA** | Sí | **Sí** | Login Web Applet, vínculo de perfil, `nnFriends` (`/friends`, `/blocks`), `capi.op2`, y presencia en vivo `PLAYING` en `http://localhost/friends` verificados. |
| **Fase 5:** Motor NEX (PRUDPLite WSS), NNCS UDP + Relé, MK8D | **Auth + Secure + Utility + Ranking VERIFICADOS en MK8D 1J** | Sí | **Sí (MK8D Internet 1J OK)** | Falta solo prueba multijugador real entre 2 consolas (`MatchMakeExtension 0x6D` + `NATTraversal 0x03` + NNCS/P2P). |
| **Fase 6:** Pruebas E2E multi-consola, Red en PC y expansión | En curso | — | 1 consola verificada | Consola: FW **23.0.1**, Atmosphère **1.12.2**, emuMMC, Switch `192.168.1.33`, PC `192.168.1.18`, `sys-patch 1.6.3`. |

## Historial de Pruebas en Hardware Real y Correcciones
> **Nota:** Historial congelado tras la Prueba #12 por petición del usuario (no seguir añadiendo registros de pruebas aquí para mantener `STATE.md` compacto).
- `2026-12-11` — **Prueba #1 (v1.0.0):** `exosphere.ini` corregido a `sdmc:/exosphere.ini`.
- `2026-12-11` — **Prueba #2 (v1.1.0):** `HEAD bvc-hac-lp1.cdn.nintendo.net/23-0-1` corregido de `200 OK` -> `404 Not Found` (eliminó aviso de actualización).
- `2026-12-11` — **Prueba #3 (BVC 404):** `accounts.nintendo.com` cambiado de `tls.RequestClientCert` -> `tls.NoClientCert` + cert hoja 365d (eliminó `EOF` TLS).
- `2026-12-11` — **Prueba #4:** `LoginApplet` mostró `2810-1819` (`X509_V_ERR_SELF_SIGNED_CERT_IN_CHAIN`).
- `2026-12-11` — **Prueba #5 (v1.2.0 — HALLAZGO DEFINITIVO en `D:\overture.log` línea 90!):**
  - El inspector `browser_patcher.cpp` descomprimió los 4 NROs de `BrowserDll` (`0100000000000803`) en la Switch real FW 23.0.1 y reveló la causa exacta al 100%:
    - El `ModuleId` real de `core_3/Default/cfi_nncfi/webkit_wkc.nro.lz4` tiene **20 bytes (40 hex)**: **`FED959FD18EAD21B0339B52520B607262E62179A`** (los 4 bytes finales `2E62179A` son NO-CERO).
    - El parche comunitario de PR #52 estaba nombrado `FED959FD18EAD21B0339B52520B60726.ips` (**solo 32 hex**, truncado por error).
    - Atmosphère (`patcher_api.cpp`) rellena con `00` hasta 32 bytes y hace `memcmp`, así que **`FED959FD...00000000 != FED959FD...2E62179A`** y **nunca aplicaba el parche!**
    - Además, se verificaron las 4 instrucciones ARM64 en `0x01914B6C` (`52800042` = `mov w2,#2`), `0x01914B80` (`52800022` = `mov w2,#1`), `0x0193BF1C` (`52800042`) y `0x0193BF30` (`52800022`): los 4 offsets del `.ips` son 100% exactos!
- `2026-12-11` — **Iteración #6 (v1.2.1 compilada y desplegada directo en `D:\` + `server.log` limpiado):**
  - Creado `FED959FD18EAD21B0339B52520B607262E62179A.ips` en el repo, en `dist\`, en `D:\atmosphere\nro_patches\overture_browser\` y en `D:\switch\overture-nx\patches\browser\`.
  - Actualizado `nro/source/browser_patcher.cpp` para promover automáticamente nombres `.ips` truncados (32 hex) al nombre completo `id_trimmed` (40 hex) en futuras ejecuciones.
  - Compilado y copiado `overture-nx.nro` v1.2.1 a `D:\switch\overture-nx\overture-nx.nro`.
  - Limpiado `dist\server\logs\server.log` a 0 bytes.

- `2026-12-11` — **Prueba #6 (`2810-1819` RESUELTO -> `2124-3122` tras iniciar sesión):**
  - **Hito verificado:** `LoginApplet` cargó el formulario de OvertureNX, aceptó el login (`exbinario@gmail.com` / `123456`), redirigió `302 nintendo://account.nx.sys?code=...&state=...`, `nnAccount` (`010000000000001e`) llamó a `POST accounts.nintendo.com/connect/1.0.0/api/token -> 200` y luego a `GET api.accounts.nintendo.com/2.0.0/users/me -> 200`, y ahí se detuvo en seco con **`2124-3122`** (`ResultInvalidNasResponse`: hermano de `2124-3120` AAuth y `2124-3121` BAAS).
  - **Causa raíz (`server.log` líneas 183 y 187 + `dns_mitm_debug.log`):**
    1. `nnAccount` FW 23.0.1 pidió los 12 scopes `openid offline napps urn:oauth:init-sso user user.birthday user.email user.links user.links[].id user.loginId user.screenName user.terms`, pero `/2.0.0/users/me` omitía campos obligatorios (`loginId`, `links`, `iconUri`, `phoneNumberEnabled`, `emailOptedInUpdatedAt`, `eachEmailOptedIn`, `clientFriendsOptedIn`, `clientFriendsOptedInUpdatedAt`, `analyticsOptedInUpdatedAt`, `analyticsPermissions`, `mii`, `candidateMiis`) y devolvía `language: "es-419"` en vez de `ll-CC` (`"es-MX"`) y `timezone.name: "CST"` en vez del nombre IANA.
    2. `/connect/1.0.0/api/token` devolvía solo 6 scopes (faltando `napps`, `urn:oauth:init-sso`, `user.links`, `user.links[].id`, `user.loginId`, `user.terms`), tokens opacos en vez de JWTs RS256, y un `id_token` sin `typ: "id_token"`, `country` ni `at_hash`.
- `2026-12-11` — **Iteración #7 (`server/` actualizado, tests PASS, `overture-server.exe` recompilado y `server.log` limpiado):**
  - `server/internal/auth/accounts.go`: `/connect/1.0.0/api/token` ahora hace eco exacto de los 12 scopes pedidos por FW 23.0.1, emite `access_token`, `session_token`/`refresh_token` e `id_token` como JWTs RS256 completos (`typ`, `country`, `at_hash`, UUIDv4 `jti`, `nonce`), y `/2.0.0/users/me` devuelve el esquema completo de Nintendo Account v2 (incluyendo `loginId`, `links`, `eachEmailOptedIn`, `analyticsPermissions`, `clientFriendsOptedIn`, `language: "es-MX"`, `ETag`, etc.).
  - `server/internal/baas/baas.go` + `server/internal/db/db.go`: endurecidos los endpoints que siguen justo después de `/2.0.0/users/me` (`GET /1.0.0/users/{id}` para dispositivos no vinculados, `PATCH /1.0.0/users/{id}` con `/thumbnailUrl` y fallback de JSON válido, `POST /1.0.0/users/{id}/link` persistiendo vínculo en SQLite, `etag` 16-hex y `thumbnail2Url`/`thumbnailUploadedAt` condicionales).
  - `server/internal/logging/logger.go`: ampliados previews forenses de `req`/`resp` (1024B / 1400B).
  - `go test ./...` PASS 100% (incluyendo pruebas FW 23.0.1 para `/api/token` y `/2.0.0/users/me`), `dist/server/overture-server.exe` recompilado y `dist/server/logs/server.log` truncado a 0 bytes.

- `2026-12-11` — **Prueba #7 (`2124-3122` 100% RESUELTO -> flujo completo hasta `POST m-lp1.baas.nintendo.com/1.0.0/federation -> 200 OK`!):**
  - Verificado en `server.log`: `POST /connect/1.0.0/authorize -> 302`, `POST /connect/1.0.0/api/token -> 200`, `GET /2.0.0/users/me -> 200`, `POST /1.0.0/application/token -> 200`, `POST /1.0.0/users -> 201`, `POST /1.0.0/federation -> 200 OK` (¡sin ningún código de error `2124-xxxx`!).
  - El usuario había entrado a **Añadir un usuario -> Importar datos de usuario de otra consola**, y como `buildUserJSON` devolvía `thumbnailUrl: ""` (sin avatar ni `thumbnailUploadedAt`), Horizon OS mostró *"No puedes registrar un perfil porque has iniciado sesión en una cuenta Nintendo que no se había usado antes en ninguna consola Nintendo Switch"*.
- `2026-12-11` — **Iteración #8 (`server/` actualizado, tests PASS, `overture-server.exe` recompilado y `server.log` limpiado):**
  - `server/internal/baas/baas.go`: genera automáticamente un avatar JPEG 256×256 real (`data/avatars/default.jpg`), lo sirve en `https://cdn-image-e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com/1/...` (con fallback a `default.jpg`), y devuelve siempre `thumbnailUrl`, `thumbnail2Url`, `thumbnailUploadedAt` y `deviceAccounts` completos en `buildUserJSON`.
  - `server/internal/db/db.go` + `baas.go`: añadida columna `users.nx_account` para persistir `/extras/self/nxAccount` de `PATCH /1.0.0/users/{id}` + logging completo del body PATCH.
  - `server/internal/logging/logger.go`: preview de respuestas ampliado a 2600B para ver `user` completo de `/1.0.0/federation`.
  - `go test ./...` PASS 100% (incluyendo descarga JPEG en `cdn-image-*` y `PATCH /extras/self/nxAccount`), `dist/server/overture-server.exe` recompilado (`20.0 MB`) y `dist/server/logs/server.log` limpiado a 0 bytes.

- `2026-12-11` — **Prueba #8 (Prueba A/B definitiva en `server.log` línea 125):**
  - En `POST m-lp1.baas.nintendo.com/1.0.0/federation -> 200 OK`, el servidor ya devolvió `nickname: "exbinario"`, `thumbnailUrl` + `thumbnail2Url` + `thumbnailUploadedAt` y 2 `deviceAccounts`, pero `extras.self` seguía saliendo vacío (`{}`) porque `u.NXAccount` estaba vacío en SQLite.
  - Horizon OS ni siquiera intentó descargar `thumbnailUrl` y volvió a mostrar el mismo diálogo (*"No puedes registrar un perfil porque has iniciado sesión en una cuenta Nintendo que no se había usado antes en ninguna consola Nintendo Switch"*), demostrando que el campo que comprueba `nnAccount` en *"Importar datos de usuario de otra consola"* es **`user.extras.self.nxAccount`**.
- `2026-12-11` — **Iteración #9 (`server/` actualizado, tests PASS, `overture-server.exe` recompilado y `server.log` limpiado):**
  - `server/internal/baas/baas.go`: `buildUserJSON` ahora **siempre** popula `extras.self.nxAccount` (usa `u.NXAccount` si ya fue guardado por `PATCH /1.0.0/users/{id}`, o genera un UUIDv4 determinista RFC 4122 derivado de `BAASUserID + NASID` cuando está vacío).
  - `server/internal/sni/router.go`: `cdn-image-*` añadido a hosts sin solicitud de certificado cliente (`tls.NoClientCert`) para agilizar la descarga de avatares CDN.
  - `server/internal/logging/logger.go`: buffer de captura de respuestas HTTP subido a `4096B` (preview `3400B`) para ver el JSON completo de `POST /1.0.0/federation` sin truncamiento.
  - `server/cmd/server/integration_test.go`: añadida aserción verificando que `POST /1.0.0/federation` devuelve `user.extras.self.nxAccount` no vacío.
  - `go test ./...` PASS 100%, `dist/server/overture-server.exe` recompilado (`20.04 MB`) y `dist/server/logs/server.log` limpiado a 0 bytes.

- `2026-12-11` — **Prueba #9 (confirmado `theme=simple_authenticate` + respuesta completa de `POST /1.0.0/federation` sin truncar):**
  - El usuario volvió a entrar por **Importar datos de usuario de otra consola** (`theme=simple_authenticate`, `IOAuthProcedureForUserRegistration`).
  - `POST m-lp1.baas.nintendo.com/1.0.0/federation -> 200 OK` devolvió el JSON completo con `nickname`, `thumbnailUrl`, `thumbnail2Url`, `thumbnailUploadedAt`, 2 `deviceAccounts` y `extras.self.nxAccount` en formato UUIDv4, y aun así Horizon OS no solicitó `thumbnailUrl` y mostró el mismo diálogo (*"cuenta Nintendo que no se había usado antes en ninguna consola Nintendo Switch"*), demostrando que el formato real de `extras.self.nxAccount` (o algún campo extra en `PATCH /1.0.0/users/{id}` de FW 17–23) no es un UUIDv4 simple.
- `2026-12-11` — **Iteración #10 (`server/` actualizado, tests PASS, `overture-server.exe` recompilado y `server.log` limpiado):**
  - `server/internal/db/db.go`: añadido `AdoptBAASUserID` para que cuando una Switch nueva vincule mediante `POST /1.0.0/users/{X}/link`, la cuenta adopte el `baas_user_id = X` y todos los IDs (`URL`, `accessToken.sub`, `image_upload.ownerId`, `PATCH /1.0.0/users/{X}`) coincidan exactamente.
  - `server/internal/baas/baas.go`:
    - Añadido `resolveUser(baasID, r)` y corregido `currentUserFromAuth` para resolver también usuarios vinculados vía `device_accounts.baas_user_id`.
    - `handleLinkAccount` mantiene `extras.self` vacío en la primera vinculación (`user.NXAccount == ""`) para que la Switch suba su icono real (`POST /1.0.0/image_upload`) y envíe `PATCH /1.0.0/users/{X}` con el valor real de `/extras/self/nxAccount` de FW 23.0.1.
    - `handleImageUpload` ahora detecta dimensiones reales del JPEG (256×256 o 512×512) y registra log forense completo.
    - Generados avatares por defecto 256×256 (`/1/0000000000000001`) y 512×512 (`/1/0000000000000002`) con IDs de 16 hex reales.
  - `server/cmd/server/integration_test.go`: añadida prueba E2E completa del flujo `POST /1.0.0/users` -> `POST /1.0.0/login` -> `POST /1.0.0/users/{X}/link` -> `PATCH /1.0.0/users/{X}`.
  - `go test ./...` PASS 100%, `dist/server/overture-server.exe` recompilado (`20.05 MB`) y `dist/server/logs/server.log` truncado a 0 bytes.

- `2026-12-11` — **Prueba #10 (`Crear un nuevo usuario -> Vincular una cuenta Nintendo` -> error `2124-3121` antes del navegador):**
  - El análisis de `dist/server/logs/server.log` (líneas 71–92 y 106–120) mostró la secuencia exacta antes de `2124-3121` (`ResultInvalidBaasResponse`): `POST /1.0.0/users -> 201` -> `POST /1.0.0/login -> 200` -> `POST aauth/v5/application_auth_token (010000000000002f SYSTEM/FREE) -> 200` -> `POST /1.0.0/login -> 200` -> `POST god.penne/v1/accounts/.../notification_tokens -> 200` -> `POST god.penne/v1/accounts/.../links -> 200` (devolvía `nsa_id` fijo `"0000000000000001"`) -> **`PUT m-lp1.baas.nintendo.com/1.0.0/push_channels/{uid}/{did} -> 200`** devolviendo `{"status":"ok"}`, punto exacto donde `nnAccount` abortó dos veces consecutivas con **`2124-3121`**.
  - En paralelo, se investigaron los repositorios públicos de **Nextendo** (`baas-jwks/main.go`, `nx-dauth/main.go`, `Prelude-Nro/source/nextendo_update.h`):
    1. **`baas-jwks/main.go`:** Horizon OS enlaza `kid <-> issuer` y **rechaza el flujo `Importar datos de usuario de otra consola` (`theme=simple_authenticate`) si `accounts.nintendo.com` y `baas` comparten el mismo `kid`**.
    2. **`Prelude-Nro/source/nextendo_update.h` (build 35):** confirma que el campo `extras.self.nxAccount` que valida Horizon OS en el import es un blob de perfil NX (`nxAccountBlob`), no un UUIDv4 simple.
    3. **`nx-dauth/main.go`:** `POST dragons.../v2/rights/publish_device_linked_elicenses` y `/v2/elicense_archives/publish` (invocados durante el import de usuario) devuelven `{"elicense_archives":[]}`.
- `2026-12-11` — **Iteración #11 (`server/` actualizado, tests PASS, `overture-server.exe` recompilado `20.04 MB` y `server.log` limpiado a 0 bytes):**
  - `server/internal/certs/certs.go` + `auth/*.go` + `baas/baas.go`: asignados **`kid`s distintos por emisor** (`KIDAccounts`, `KIDBAASID`, `KIDBAASAccess`, `KIDDCert`, `KIDACert`, `KIDDragons`) seleccionados automáticamente por `jku`, con JWKS independientes por servicio.
  - `server/internal/baas/baas.go`: implementado `handlePushChannel` para `PUT /1.0.0/push_channels/{uid}/{did}` (recurso JSON completo con `id`, `userId`, `deviceAccountId`, `service`, `deviceToken`, `deviceAttributes`, `createdAt`, `updatedAt`, y `204` en `DELETE`), corregido `respondDeviceLogin` para respetar `opp == "FREE"` en títulos `SYSTEM` (`010000000000002f`, sin inyectar `MEMBERSHIP_REQUIRED`/`summary`), y todos los `jti` de BAAS migrados a UUIDv4 con guiones.
  - `server/internal/stubs/stubs.go`: `POST god.penne/v1/accounts/.../links` ahora decodifica `sub` de `nsa_id_token` y devuelve el `nsa_id` real.
  - `server/internal/auth/dragons.go` + `aauth.go`: añadidos `/v2/rights/publish_device_linked_elicenses`, `/v2/elicense_archives/publish` (`{"elicense_archives":[]}`), `/v2/elicense_archives/*/report`, `/v2/elicenses/migration_state`, `/v2/penne_id`, y extracción real de `di`/`sn` en `aauth` `SYSTEM`.
  - `server/cmd/server/integration_test.go`: nuevas pruebas verificando `kid`s distintos entre `accounts`, `baas idToken` y `baas accessToken`, más `PUT /1.0.0/push_channels/{uid}/{did}`.
  - `go test -v ./...` PASS 100%; el binario anterior (`overture-server.exe` en ejecución como Admin, PID 1368) se renombró a `overture-server.old.exe` para compilar `dist/server/overture-server.exe` limpio (`20.04 MB`) y `dist/server/logs/server.log` quedó truncado a 0 bytes.

- `2026-12-11` — **Prueba #11 (¡VINCULACIÓN DE CUENTA 100% EXITOSA EN SWITCH FW 23.0.1! + captura exacta de 3 fallos):**
  - **Éxito verificado:** *Añadir un usuario → Crear un nuevo usuario → Vincular una cuenta Nintendo* pasó `PUT /1.0.0/push_channels`, completó el login, envió `POST /1.0.0/image_upload` y `PATCH /1.0.0/users/b43f2b9b9e34528a`, dejando la cuenta vinculada y capturando el formato real de `extras.self.nxAccount` en FW 23.0.1: **`"01606150"` + 224 chars Base64 (168B = `Uid[16] + TimestampBE[8] + 16B ceros + UserData[128]`)**.
  - **Causa raíz de MK8D `2306-0502` + presencia `nnFriends` sin actualizar + `BCAT`:** En `server.log` líneas 350, 614 y 616, `sni/router.go` enviaba `clientAuth=true` (`tls.RequestClientCert`) a `g2b309e01-lp1.s.n.srv.nintendo.net`, `e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com` (`nnFriends`) y `bcat-*`; al no tener cert cliente para esos hosts, Switch abortaba TLS en silencio.
  - **Causa raíz de navegador PC bloqueado:** Puerto `:80` hacía `301` hacia `https://192.168.1.18` (cert autofirmado) generando cientos de `remote error: tls: unknown certificate` y bloqueando `/friends` + SSE.
  - **Hallazgos adicionales en `server.log` + `nextendo-nex`:** `HTTPMiddleware` truncaba bodies > 16 KB (cortando el JPEG de `/1.0.0/image_upload`), `gorilla/websocket` rechaza el `Sec-WebSocket-Key` y subprotocolo `"NEX"` de la Switch, `sourceKey` Kerberos debe ser de 32 bytes (no 16), `DATA` PRUDP-Lite no debe llevar `FlagHasSize`, y `Utility (0x6E)` + `Ranking (0x70)` son necesarios al entrar a MK8D online.
- `2026-12-11` — **Iteración #12 (`server/` actualizado, tests PASS, `overture-server.exe` recompilado `19.85 MB` único `.exe`, `server.log` limpiado a 0 bytes):**
  - [router.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/sni/router.go): `tls.NoClientCert` global en `:443`, Portal servido directo por HTTP `:80` (`http://192.168.1.18/friends`), y enrutado WSS Secure por IP en `:443` (`lastGameByIP`).
  - [ws.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/nex/ws.go) + [kerberos.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/nex/kerberos.go) + [prudp_lite.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/nex/prudp_lite.go) + [server.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/nex/server.go): upgrader WebSocket permisivo para Switch (`NEX`), Kerberos `sourceKey` de 32B y `SwitchSecureServerPID=2`, `DATA` sin `FlagHasSize` con fragmentación 1300B, `StationURL` `prudp:/address=...;port=443;CID=1;PID=2;sid=2;stream=10;type=2`, recall de PID por IP, `Utility (0x6E)` + `Ranking (0x70)` y actualización instantánea de presencia `PLAYING`.
  - [baas.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/baas/baas.go) + [logger.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/logging/logger.go) + [accounts.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/auth/accounts.go) + [portal.go](file:///c:/Users/exbinario/Documents/desarrollo/antigravity/OvertureNX/server/internal/portal/portal.go): generador real `buildDefaultNXAccountBlob` (232 chars `01606150...`) para que *Importar datos de usuario de otra consola* funcione en cualquier cuenta, `io.MultiReader` para no truncar `image_upload`, `prompt=none` en `/authorize`, presencia instantánea al lanzar juego y polling de respaldo en `/friends`.

- `2026-12-11` — **Prueba #12 (¡HITO VERIFICADO EN HARDWARE REAL FW 23.0.1 — MK8D INTERNET 1J + PORTAL + PRESENCIA EN VIVO OK!):**
  - **Portal Web HTTP `:80`:** `GET http://localhost/friends -> 200`, SSE `/api/presence/stream` y `/api/presence -> 200` funcionando sin errores de certificado, mostrando a `exbinario` (`mike`) **ONLINE / PLAYING Mario Kart 8 Deluxe**.
  - **Servicios del sistema Switch:** `bcat-list-lp1.cdn.nintendo.net -> 200`, `bcat-topics-lp1.cdn.nintendo.net -> 200` (incluyendo `0100152000022000`), `e0d67c509fb203858ebcb2fe3f88c2aa.baas.nintendo.com` (`nnFriends`: `/friends` y `/blocks -> 200`), `capi.lp1.op2.nintendo.net/v1/users/.../memberships -> 200`.
  - **Mario Kart 8 Deluxe (`Internet → 1J`):** Ciclo NEX completo sin errores ni `[UNHANDLED]`/`[NEX UNIMPLEMENTED]`: `g2b309e01-lp1.s.n.srv.nintendo.net` WSS (`wsProto="NEX"`) → Auth `vport=1` (`SYN` → `CONNECT` → `LoginEx` OK `PID=3764775760879178378`) → Secure `vport=2` en `192.168.1.18:443` (`ipNex=true`, PID heredado por IP, `cid=101`) → `SecureConnection.Register (0x0B/0x01)` → `Utility.GetIntegerSettings (0x6E/0x07)` x2 → `Ranking.UploadCommonData (0x70/0x04)` → keepalives `PING` activos hasta cierre limpio de sesión.

## Próximos Pasos Pendientes
1. **Prueba multijugador real (2 consolas o Switch + emulador):** agregar amigos, crear/unirse a sala en MK8D (`MatchMakeExtension 0x6D`, `Notification 0x0E`, `NATTraversal 0x03`, `NNCS` UDP / Relé P2P) y completar una carrera.
2. **Validación opcional de *Importar datos de usuario de otra consola*** con una cuenta nueva (usando el generador `01606150` de 232 caracteres ya implementado).
3. **Expansión a más títulos NEX** (p. ej. Super Smash Bros. Ultimate `23380901`).
