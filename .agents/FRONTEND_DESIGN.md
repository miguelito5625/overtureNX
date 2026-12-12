# Directrices Oficiales de Diseño Frontend — Referencia Visual Themezer

> **Política Obligatoria:** A partir de esta versión, **todo el frontend web de OvertureNX** (Portal Web `/friends`, `/login`, `/register`, `/logs`, `LoginApplet` en `/connect/1.0.0/authorize` y cualquier pantalla, componente, modal o widget futuro) **DEBE seguir estrictamente el sistema de diseño visual de [Themezer](https://themezer.net/)** documentado en este archivo.
>
> Ninguna modificación futura de la interfaz puede introducir estilos genéricos, temas claros improvisados, paletas ajenas ni romper la coherencia visual establecida aquí.

---

## 1. Filosofía Visual y Estructura General (Análisis de Themezer)

Themezer emplea una estética **dark-first, atmosférica, translúcida y orientada a consolas homebrew**, construida originalmente sobre Nuxt + UnoCSS + Una UI + Reka UI. Sus rasgos distintivos inconfundibles son:

1. **Lienzo oscuro atmosférico con patrón chevron:** Base piedra muy oscura (`#0c0a09`) bañada en un gradiente ambiental profundo de **esmeralda-verde azulado (`#053324`) a ciruela-magenta (`#3f0836`)**, superpuesto con un **patrón geométrico diagonal sutil de chevrones/zigzag** que aporta textura sin restar legibilidad.
2. **Barra de navegación flotante tipo píldora de cristal (`.header-shell` / `.header`):** Sticky en la parte superior, con radio completo (`9999px`), transparente en reposo y transformándose en cristal esmerilado (`backdrop-filter: blur(24px)`, `rgba(12, 10, 9, 0.42)`, borde `rgba(68, 64, 60, 0.58)` y sombra suave) al hacer scroll (`data-scroll-state="stuck"`).
3. **Superficies translúcidas (`bg-frosted` / `.frosted-panel`):** Tarjetas, barras laterales, popovers y paneles usan fondos semitransparentes oscuros (`rgba(12, 10, 9, 0.36)` a `0.56`), desenfoque de fondo (`blur(20px)`–`24px`), bordes finos cálidos (`1px solid rgba(68, 64, 60, 0.58)` o `rgba(255, 255, 255, 0.08)`) y radios amplios (`14px`–`24px`).
4. **Geometría agrupada con esquinas unidas (`.joined`):** Grupos de botones, barras de consolas, filas de enlaces o tarjetas adyacentes comparten esquinas exteriores muy redondeadas (`16px`–`24px`) y esquinas interiores más cerradas (`6px`) separadas por un hueco compacto (`4px`–`8px`).
5. **Contraste cromático Esmeralda + Magenta + Acentos de Consola:** El verde esmeralda (`#0ab379` / `#2fd898`) comanda las acciones principales y estados activos; el magenta neón (`#ff32cc` / `#ff6ad6`) aporta energía de marca, gradientes script y resaltados especiales; el rojo Switch suave (`#500006` / `#ff5966`), azul suave (`#172554` / `#60a5fa`) y cian (`#053047` / `#18cdf8`) diferencian tabs activos, metadatos y estados.
6. **Tipografía de alto impacto + acento script degradado:** `Inter` con pesos extremos (`800`/`900`, `tracking-tight`, `text-shadow` suave) en titulares, combinada con un acento cursivo/expresivo degradado (`linear-gradient(90deg, #ff00ce, #00d079)`) en palabras clave de marca o hero.

---

## 2. Sistema de Tokens CSS (Paleta Oficial)

Todas las pantallas deben usar las variables CSS definidas en `server/internal/portal/assets/themezer.css` (o su equivalente inline en vistas aisladas como Switch `LoginApplet`):

### 2.1 Superficies y Neutros (Escala Stone — Dark Mode Forzado)
| Token CSS | Valor | Uso |
|---|---|---|
| `--tz-bg` | `#0c0a09` | Fondo base del documento (`color-scheme: dark`) |
| `--tz-stone-900` | `#1c1917` | Superficies elevadas opacas / fallback sin blur |
| `--tz-stone-800` | `#292524` | Campos de texto, hover de ítems de menú, botones secundarios |
| `--tz-stone-700` | `#44403c` | Base de bordes y divisores |
| `--tz-border` | `rgba(68, 64, 60, 0.58)` | Borde estándar de tarjetas, inputs, navbar stuck y popovers |
| `--tz-border-subtle` | `rgba(255, 255, 255, 0.08)` | Borde luminoso sutil para paneles frosted |
| `--tz-frosted` | `rgba(12, 10, 9, 0.42)` | Superficie cristal esmerilado estándar (`blur(20px)`) |
| `--tz-frosted-strong` | `rgba(12, 10, 9, 0.68)` | Superficies de mayor densidad (modales, popovers, consola logs) |
| `--tz-fg` | `#ffffff` | Texto principal de alto contraste |
| `--tz-fg-soft` | `#e7e5e4` | Texto de cuerpo secundario / descripciones |
| `--tz-muted` | `#a8a29e` | Metadatos, etiquetas secundarias, placeholders |

### 2.2 Colores de Marca y Semánticos
| Categoría | Token / Valor | Uso en OvertureNX |
|---|---|---|
| **Primary (Esmeralda)** | Solid `#0ab379`, Hover `#2fd898`, Soft BG `#012d22`, Badge BG `rgba(47,216,152,0.12)`, Ring `rgba(47,216,152,0.34)`, Text `#2fd898` | CTAs principales (`Registrarse`, `Entrar`, `Agregar amigo`), estado `PLAYING`, conexión SSE activa, anillo hover de tarjetas |
| **Secondary (Magenta)** | Solid `#ff32cc`, Soft BG `#57003d`, Text `#ff6ad6`, Ring `rgba(255,50,204,0.34)` | Salas NEX activas, acentos de marca, gradiente hero (`#ff00ce -> #00d079`) |
| **Blue Soft (Tab / Info)** | Soft BG `#172554`, Text `#60a5fa`, Ring `rgba(96,165,250,0.32)` | Pestaña/sección activa en barra de tabs, estado `ONLINE` (Menú HOME), logs `INFO` |
| **Switch Crimson Soft** | Soft BG `#500006`, Text `#ff5966`, Ring `rgba(255,89,102,0.32)` | Insignias Nintendo Switch, acciones de cierre/rechazo o énfasis de consola |
| **Cyan Soft (Red / IDs)** | Soft BG `#053047`, Text `#18cdf8`, Ring `rgba(24,205,248,0.30)` | Códigos de Amigo (`SW-xxxx`), BAAS IDs, descargas/enlaces técnicos |
| **Amber / Yellow** | Soft BG `rgba(234,179,8,0.14)`, Text `#facc15`, Ring `rgba(234,179,8,0.35)` | Estado `INACTIVE`, reconexión SSE, logs `WARN` |
| **Error / Red** | Solid `#ef4444`, Soft BG `#450a0a`, Text `#f87171`, Ring `rgba(239,68,68,0.35)` | Mensajes de error de formulario, logs `ERROR` |

### 2.3 Lienzo Ambiental (Fondo)
- Capa base fija detrás del contenido:
  - Gradiente radial/diagonal multi-foco: verde esmeralda profundo (`rgba(8, 92, 63, 0.62)`) en zona superior-izquierda/inferior-izquierda, ciruela-magenta profundo (`rgba(112, 14, 92, 0.48)`) en zona derecha/superior-derecha, fundiendo sobre `#0c0a09`.
  - Patrón diagonal chevron SVG ligero repetido (`32x19px`, opacidad sutil `~3.5%`) para emular la textura característica de `.page-background-layer`.

---

## 3. Tipografía y Escala

- **Fuente Principal:** `'Inter', system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif` (importada desde Google Fonts con `display=swap` en navegador PC/móvil; fallback limpio del sistema cuando no hay acceso a internet o en Switch `LoginApplet`).
- **Acento Display / Script:** `'Caveat', 'Pacifico', 'Segoe Script', cursive` con `background: linear-gradient(90deg, #ff00ce, #00d079); -webkit-background-clip: text; color: transparent;` y `filter: drop-shadow(3px 3px 6px rgba(0,0,0,0.35))`.
- **Monospace:** `ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, 'Liberation Mono', monospace` para códigos de amigo, BAAS IDs, Title IDs y consola de logs.
- **Jerarquía:**
  - Titular Hero / Principal (`h1`): `clamp(2rem, 4vw, 3.25rem)`, `font-weight: 900`, `line-height: 1.02`, `letter-spacing: -0.025em`, `text-shadow: 0 3px 12px rgba(0,0,0,0.35)`.
  - Título de Sección (`h2`): `1.35rem`–`1.75rem`, `font-weight: 800`, `letter-spacing: -0.02em`.
  - Título de Tarjeta (`.tz-card-title`): `1.05rem`, `font-weight: 700`, `color: #ffffff`.
  - Texto base: `15px`–`16px`, `line-height: 1.5`, `-webkit-font-smoothing: antialiased`.
  - Metadatos / Badges: `12px`–`13px`, `font-weight: 600`.

---

## 4. Componentes Oficiales y Patrones de Interfaz

### 4.1 Navegación Superior (`.tz-header-shell` + `.tz-header`)
- Contenedor `position: sticky; top: 0; z-index: 40; padding: 10px 12px;`.
- Barra interior tipo píldora (`border-radius: 9999px`, `max-width: 1300px`, `margin: 0 auto`, `min-height: 68px` desktop / `60px` móvil).
- Al hacer scroll (`body.is-scrolled` / `.tz-header.is-stuck`), activa `background: rgba(12, 10, 9, 0.56)`, `backdrop-filter: blur(24px)`, `border-color: var(--tz-border)` y `box-shadow: 0 20px 25px -5px rgba(0,0,0,0.28)`.
- **Distribución Desktop:**
  - **Izquierda:** Logo OvertureNX (emblema degradado `#ff00ce -> #00d079` + wordmark) + botón `Menú ▾` con popover frosted desplegable (`Amigos en Vivo`, `Logs Servidor`, `Descargar CA`, `Estado JSON /health`).
  - **Centro/Derecha:** Enlaces directos / píldora de búsqueda o filtro rápido con `<kbd>/</kbd>` donde aplique + bloque de sesión (chip de usuario autenticado + `Salir`, o `Entrar` ghost + `Registrarse` solid esmeralda).
- **Distribución Móvil (`<= 768px`):**
  - Se mantiene como **barra píldora flotante superior** (nunca barra inferior).
  - Izquierda: botón circular hamburguesa (`40x40px`) para abrir el menú popover.
  - Centro: logotipo compacto.
  - Derecha: CTA principal compacta (`Entrar` / `Registrarse` o chip de perfil).

### 4.2 Sub-barra de Contexto, Breadcrumbs y Tabs (`.tz-subbar`, `.tz-tabs`)
- Inspirada en `/switch/themes`:
  - Breadcrumb compacto a la izquierda (`OvertureNX > Amigos en Vivo`, con el segmento activo en `#2fd898`).
  - Contenedor de pestañas `.tz-tabs` (`background: var(--tz-frosted)`, `border: 1px solid var(--tz-border)`, `border-radius: 16px`, `padding: 4px`): la pestaña activa usa el estilo soft-blue de Themezer (`background: #172554; color: #60a5fa;`), mientras las inactivas son ghost con hover esmeralda suave.

### 4.3 Tarjetas Frosted (`.tz-card`, `.tz-player-card`)
- Fondo `var(--tz-frosted)`, `backdrop-filter: blur(20px)`, `border: 1px solid var(--tz-border)`, `border-radius: 16px` (`24px` para paneles contenedores principales `.tz-panel`).
- Las tarjetas de jugadores en vivo (`/friends`) replican la estructura de tarjeta visual de Themezer:
  - **Cabecera visual 16:9 / banner compacto** con gradiente dinámico por estado (`PLAYING` esmeralda/magenta, `ONLINE` azul/cian, `INACTIVE` ámbar, `OFFLINE` piedra) + icono del juego + badge de estado en esquina superior derecha.
  - **Cuerpo (`.tz-card-body`):** Nombre/apodo en negrita blanca, subtítulo con juego actual e icono, código de amigo (`SW-xxxx`) en píldora mono cian, y píldora magenta para sala NEX activa cuando exista.
  - **Hover:** `transform: translateY(-2px)`, `box-shadow: 0 0 0 2px #0ab379, 0 14px 28px -10px rgba(0,0,0,0.5)` con transición `200ms cubic-bezier(.4, 0, .2, 1)`.

### 4.4 Panel Lateral de Filtros / Perfil (`.tz-sidebar`)
- En `/friends`, disposición de **2 columnas en desktop** (`320px` sidebar frosted a la izquierda + grid principal fluido a la derecha, colapsando limpiamente en 1 columna en `< 960px`, exactamente como `/switch/themes`).
- El sidebar contiene paneles frosted redondeados (`24px`) con `gap: 10px` para:
  - Filtro en vivo de jugadores (búsqueda por apodo/código/juego + chips de estado `Todos`, `Jugando`, `En línea`, `Desconectados`).
  - Tarjeta de Perfil y Gestión de Amigos (código de amigo copiables, BAAS ID, formulario `POST /friends/add`, y bandeja de solicitudes recibidas `Aceptar` / `Rechazar`) cuando el usuario ha iniciado sesión — o tarjeta de acceso rápido a `Iniciar sesión` / `Registrarse` cuando es visitante.

### 4.5 Botones, Inputs y Badges
- **Radios estándar:** `14px` (`calc(1rem - 2px)`) para botones/inputs estándar; `9999px` para pills de búsqueda, badges y CTA flotantes; `24px` para paneles contenedores.
- **Botón Primario (`.tz-btn-primary`):** `background: #0ab379`, `color: #062117` (o `#ffffff` con alto contraste en variantes oscuras — preferir `#042016` sobre `#0ab379` / `#2fd898` para contraste WCAG AAA, o `#047857` con blanco), `font-weight: 700`, `height: 40px`, hover `#2fd898` + elevación suave.
- **Botón Soft Secundario (`.tz-btn-soft-magenta` / `.tz-btn-soft-switch` / `.tz-btn-soft-blue`):** Fondos suaves `#57003d`, `#500006`, `#172554` con textos brillantes `#ff6ad6`, `#ff5966`, `#60a5fa` y borde sutil.
- **Botón Ghost / Frosted (`.tz-btn-ghost`):** Fondo `rgba(12,10,9,0.36)`, borde `var(--tz-border)`, texto `#e7e5e4`, hover borde `#2fd898` / fondo `rgba(41,37,36,0.75)`.
- **Inputs (`.tz-input`):** Fondo `rgba(12, 10, 9, 0.52)`, borde `1px solid var(--tz-border)`, texto `#ffffff`, placeholder `#a8a29e`, focus con anillo esmeralda (`box-shadow: 0 0 0 2px rgba(10, 179, 121, 0.35); border-color: #0ab379;`).

### 4.6 Iconografía
- Iconos vectoriales limpios estilo **Lucide** (`stroke-width="2"`, `stroke-linecap="round"`, `stroke-linejoin="round"`, `fill="none"`, tamaño `1em`–`1.15em`) renderizados como SVG inline livianos y consistentes (sin depender de CDNs externos que puedan fallar en LAN).

### 4.7 Animaciones y Microinteracciones
- Transiciones rápidas y fluidas: `150ms`–`220ms cubic-bezier(.4, 0, .2, 1)` para hover, focus, botones, tabs y anillos de tarjetas.
- Entrada suave de vistas y tarjetas (`tz-fade-up`: `opacity 0, translateY(10px) -> 1, 0` en `320ms cubic-bezier(.16, 1, .3, 1)`).
- Pulso sutil en indicador en vivo SSE (`tz-pulse`).
- Respetar siempre `@media (prefers-reduced-motion: reduce)` desactivando animaciones y transiciones prolongadas.

### 4.8 Footer (`.tz-footer`)
- Renderizado directamente sobre el lienzo ambiental (sin bloque negro opaco que corte el gradiente).
- Filas de acceso rápido agrupadas con estilo `.joined` frosted (enlaces útiles reales: `Amigos en Vivo`, `Consola de Logs`, `Descargar Certificado CA`, `API Presencia JSON`, `Estado /health`) + pie de página con aviso de red privada local OvertureNX.

### 4.9 Reglas Especiales para Switch `LoginApplet` (`accounts.go`)
- La vista `/connect/1.0.0/authorize` se muestra dentro del WebKit integrado de Horizon OS en Nintendo Switch (`1280x720`, navegación táctil y con Joy-Con).
- Debe mantener **el 100% de la identidad visual Themezer** (lienzo `#0c0a09` + gradiente esmeralda/magenta + chevron SVG inline, tarjeta frosted `24px`, CTA esmeralda `#0ab379`, botón alternativo frosted/soft, tipografía limpia), pero:
  - CSS **100% inline y autocontenido** (cero peticiones a Google Fonts o archivos externos, porque Switch bloquea internet externo vía `dns.mitm`).
  - Inputs y botones amplios (`min-height: 46px`, `font-size: 16px`), contraste nítido y foco visible para cursor/Joy-Con.

---

## 5. Checklist Obligatorio para Cambios Futuros en el Frontend

Antes de aprobar o fusionar cualquier cambio visual en OvertureNX:
1. ¿Usa las variables `--tz-*` de `themezer.css` y respeta la paleta piedra `#0c0a09` + esmeralda `#0ab379` + magenta `#ff32cc`?
2. ¿Conserva la barra superior píldora flotante, el lienzo chevron ambiental y las superficies frosted con bordes `rgba(68,64,60,0.58)`?
3. ¿Aplica radios consistentes (`14px` controles, `16px` tarjetas, `24px` paneles, `9999px` pills/header) y efecto hover con anillo esmeralda?
4. ¿Es completamente responsive en desktop (`1440px`), tablet (`768px`–`1024px`) y móvil (`390px`)?
5. ¿Mantiene intactas todas las rutas, formularios, endpoints SSE/JSON y compatibilidad con `overture-server.exe` autocontenido (`//go:embed`) y Switch `LoginApplet`?
