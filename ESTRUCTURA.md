# Estructura del proyecto Zap

## Resumen

Zap es una app local/offline de transferencia de archivos en LAN. El **Host** (PC)
ejecuta un binario Go que sirve una UI web embebida; los **invitados** entran
desde el navegador usando la IP local o el QR. No usa servidores externos ni
dependencias fuera de la librería estándar de Go.

- Módulo Go: `Pruebas` (`go.mod`, `go 1.27.4`).
- Frontend: HTML/CSS/JS vanilla embebido con `//go:embed`.
- Binario Windows sin consola:
  `go build -ldflags="-H windowsgui" -o servidor.exe .`

## Árbol de archivos

```text
Zap/                        # Proyecto (si el .exe corre desde aquí, también es la raíz de datos)
├─ go.mod                  # Módulo Go
├─ main.go                 # Entrada, ciclo de vida, rutas y handlers HTTP
├─ paths.go                # Raíz de runtime (Zap/) y rutas derivadas
├─ config.go               # Configuración persistida (config.json)
├─ state.go                # Sesión, dispositivos, cookies, auth y cupo
├─ pending.go              # Aprobación de subidas (staging + timeout)
├─ share.go                # Selección explícita de archivos compartidos
├─ hostwatch.go            # Vigila el panel del Host y apaga al cerrarlo
├─ picker_windows.go       # Selector nativo de archivos en Windows
├─ picker_other.go         # Selector nativo en macOS/Linux (best-effort)
├─ propagate.go            # SO del Host y descarga del binario en ejecución
├─ qr.go                   # Generador QR PNG en Go puro
├─ index.html              # UI invitado: bajar/subir y propagación
├─ host.html               # Panel Host: QR, compartir, dispositivos, pendientes
├─ setup.html              # Configuración inicial (solo localhost)
├─ login.html              # Pantalla de clave para invitados
├─ style.css               # Estilos compartidos embebidos
├─ README.md               # Uso, build y endpoints
├─ ESTRUCTURA.md           # Este documento
├─ *_test.go               # Tests unitarios e integración HTTP
└─ servidor.exe            # Binario compilado (artefacto)
```

En runtime todos los datos viven en una única carpeta `Zap/` junto al
ejecutable (o en la misma carpeta si el ejecutable ya está dentro de una carpeta
llamada `Zap`):

```text
Descargas/                 # o cualquier carpeta que contenga el .exe
├─ servidor.exe
└─ Zap/                    # Raíz única de datos
   ├─ Share/               # Archivos candidatos a compartir
   ├─ Received/            # Archivos aceptados/recibidos
   ├─ Pending/             # Staging temporal de subidas pendientes
   ├─ config.json          # Configuración guardada
   ├─ shared.json          # Archivos compartidos elegidos
   └─ zap.log              # Log local
```


## Backend (Go)

### `main.go`

- Embebe `index.html`, `host.html`, `setup.html`, `login.html` y `style.css`.
- `paths.go` resuelve la raíz única de datos con `os.Executable()`:
  - si la carpeta del ejecutable ya se llama `Zap` (sin importar mayúsculas), se
    usa esa misma para no anidar `Zap/Zap/`;
  - si no, usa `Zap/` junto al ejecutable.
- Inicializa `zap.log` en la raíz de runtime y crea las carpetas `Share`,
  `Received` y `Pending` dentro de ella.
- Carga la configuración guardada, pero **no abre la LAN** hasta que el usuario
  confirma en `/setup`.
- Carga `shared.json`; si no existe o está corrupto arranca sin archivos compartidos.
- **Servidor de setup** (`127.0.0.1:8080`): `/setup`, `/style.css`, `/api/ips`,
  `/api/start`.
- **Servidor principal** (`0.0.0.0:<puerto>`): UI de invitado/host y APIs.
- Reglas de acceso: `hostOnly` (solo loopback) y `guestOnly` (PIN/cupo).
- Descarga de archivos compartidos, subida, aprobación y nombres únicos
  (`createUniqueFile`: `archivo (2).ext`, etc.).
- Apertura de carpetas del Host (`/api/open`) y del navegador al iniciar.
- Detección de IPs locales reales (`getLocalIPs`, `defaultIP`), ordenando las
  interfaces virtuales al final.
- «Dejar de compartir»: baja el servidor LAN, vuelve al setup localhost y
  programa la salida del proceso a los 30 s si no se reinicia.
- Vigila el panel del Host (`hostwatch.go`): latidos cada 10 s y aviso de cierre
  por `sendBeacon`; al quedar sin pestañas abiertas, espera 5 s y apaga el
  proceso. Una recarga cancela el apagado; si el navegador muere sin avisar, el
  respaldo lo apaga tras 2 min sin latidos.

### `config.go`

- `Config`: `port`, `max_devices`, `key`, `auto_accept`, `ip`.
- Carga/guarda `config.json` en la raíz de runtime; valida rangos y defaults.

### `state.go`

- Estado en memoria de la sesión: token, dispositivos vistos y confianza.
- Cookies `zap_session` (auth por PIN) y `zap_device` (identidad/cupo).
- Timeout de actividad por dispositivo (15 s) y máximo configurable.
- `hostOnly`, `isLoopback`, `authorized`, `validKey`.
- `initSession()` reinicia confianza y limpia `Pending/` al iniciar o detener.

### `pending.go`

- Flujo de aprobación cuando `auto_accept` está apagado y el dispositivo no es
  confiable.
- Guarda la subida en `Pending/`, crea una solicitud y responde `202`.
- Aceptar/rechazar individual o todas; al aceptar mueve a `Received/`.
- Rechazo automático a los 60 s. `clearPending()` limpia el staging al cambiar
  de sesión.

### `share.go`

- Lista explícita `sharedItems` de archivos visibles para invitados, con el
  interruptor global `shareEnabled` desactivado por defecto (no se importa
  automáticamente el contenido de `Share/`).
- Cada ítem: `id`, `name` (nombre visible único), `file` (nombre dentro de
  `Share/` o ruta absoluta externa) y `source` (`share`/`external`).
- Persistencia en `shared.json`; si no existe o está corrupto arranca sin
  archivos seleccionados.
- Endpoints host-only:
  - `GET /api/share`: lista compartida + candidatos de `Share/` + `enabled`.
  - `POST /api/share/enabled`: activa o desactiva la compartición de archivos.
  - `POST /api/share/toggle`: comparte/oculta un archivo de `Share/`.
  - `POST /api/share/remove`: quita un ítem (no borra el archivo).
  - `POST /api/share/pick`: abre el selector nativo y agrega archivos externos.
- Vista del invitado:
  - `GET /api/files`: devuelve `[]` mientras la compartición esté desactivada;
    con ella activa, solo ítems existentes como `[{id,name}]`.
  - `GET /download/{id}`: responde `404` si la compartición está desactivada;
    si está activa, resuelve el ID contra la lista permitida y sirve el archivo
    con `Content-Disposition: attachment`.
- Los archivos externos se referencian por ruta; no se copian. Si desaparecen,
  dejan de listarse para invitados y el Host los ve como «no encontrado».

### `hostwatch.go`

- Mantiene un mapa de pestañas del panel del Host (`id` → último latido).
- `POST /api/host/ping` (solo localhost): registra/refresca una pestaña y
  cancela cualquier apagado pendiente.
- `POST /api/host/close` (solo localhost): quita la pestaña; si no queda
  ninguna, programa el apagado con 5 s de gracia.
- Vigilante cada 5 s: descarta pestañas sin latidos durante 2 min y apaga si no
  queda ninguna (respaldo para cierres abruptos del navegador).
- «Dejar de Compartir» desactiva el vigilante para volver al setup sin que el
  cierre de la pestaña termine el proceso.
- El apagado registra `[CIERRE]` en `zap.log`, sincroniza el log y sale con
  `os.Exit(0)`.

### `picker_windows.go` / `picker_other.go`

- `pickFiles()` abre un selector nativo en la PC del Host, no en el navegador.
- Windows: PowerShell + `System.Windows.Forms.OpenFileDialog` (multiselección),
  ventana oculta y salida UTF-8 por archivo temporal.
- macOS: `osascript` (`choose file`).
- Linux: `zenity` o `kdialog` (best-effort).
- Si el usuario cancela, devuelve una lista vacía.

### `propagate.go`

- `GET /api/meta`: `runtime.GOOS` del Host (público).
- `GET /api/propagate`: sirve el binario en ejecución (`os.Executable()`) como
  adjunto (`Content-Disposition: attachment`). Solo hay descarga directa cuando
  el sistema operativo del invitado coincide con el del Host.
- Para otros sistemas operativos, la vista del invitado enlaza al release
  oficial en GitHub (descarga directa del asset para Windows/Linux/macOS o
  página de releases para móviles/TV). No existen binarios locales arbitrarios.

### `qr.go`

- Generador QR (versiones 1–6, nivel M, modo byte, máscara 0) y render PNG en
  Go puro, sin dependencias.

## Frontend (embebido)

- `setup.html`: PIN opcional (con «Generar PIN»), máximo de dispositivos,
  auto-aceptar, puerto e IP avanzados. Envía `POST /api/start`.
- `host.html`: panel localhost.
  - QR y URL de invitado; estado de clave y modo. Tarjeta Conexión plegable.
  - **Archivos compartidos**: interruptor deslizable para activar/desactivar la
    compartición; arranca desactivado y con la tarjeta colapsada. Al activarlo
    muestra la lista actual, candidatos de `Share/` con Compartir/Ocultar y el
    botón para agregar archivos externos.
  - **Archivos recibidos**: tarjeta con botón «Abrir carpeta de recibidos» y,
    dentro de la misma tarjeta, la sección **Solicitudes** pendientes
    (aceptar/rechazar/todas).
  - **Dispositivos** conectados (confiar/quitar confianza), en un panel
    ocultable; en móvil/TV es un cajón inferior y arranca cerrado.
  - El panel de Dispositivos arranca colapsado en escritorio, móvil y TV; se
    abre y cierra con el botón correspondiente.
  - Abrir la carpeta de archivos para compartir desde su tarjeta y «Dejar de
    Compartir»; en móvil/TV se ocultan las acciones de abrir carpetas y la
    tarjeta de compartir.
  - Latidos cada 10 s; al cerrar la pestaña avisa con `sendBeacon`.
  - Polling cada 2–5 s y actualización al recuperar foco.
- `index.html`: vista invitado.
  - Lista de archivos compartidos y descarga por ID.
  - Subida secuencial, una request por archivo, con progreso y polling de
    aprobación (`202` + `/api/upload/status`).
  - Tarjeta de propagación plegable: consulta `/api/meta` y detecta el SO del
    invitado (y ARM64 cuando el navegador lo expone). Si coincide con el Host,
    ofrece la descarga local por `/api/propagate` y mantiene GitHub como opción
    secundaria; si es otro SO de escritorio, enlaza directo al asset oficial de
    GitHub Releases; en móviles y TV enlaza a la página de releases. La URL del
    repo y los nombres de los assets (x64 y arm64) se editan en las constantes
    `GITHUB_REPO` y `RELEASE_ASSETS`.
- `login.html`: ingreso de PIN cuando la sesión no está autorizada.
- `style.css`: estilos comunes.

## Flujo de ejecución

1. `main()` crea la raíz de runtime, inicia el log, prepara las carpetas, carga
   `config.json` y `shared.json`, inicializa la sesión y levanta **solo**
   `127.0.0.1:8080`.
2. Abre el navegador en `/setup`.
3. El Host confirma (`POST /api/start`): guarda `config.json`, actualiza URLs,
   cierra el setup y levanta el servidor LAN en `0.0.0.0:<puerto>`.
4. Los invitados entran por IP/QR: se valida PIN/cupo y acceden a descargas y
   subidas.
5. Subidas: con auto-aceptar o dispositivo confiable van a `Received/`; si no,
   esperan en `Pending/` hasta la decisión del Host o 60 s.
6. «Dejar de compartir»: baja la LAN, vuelve al setup localhost y reinicia la
   sesión; si no se reinicia en 30 s, el proceso termina.
7. Cierre del panel: el navegador avisa con `sendBeacon`; si no quedan paneles
   abiertos, Zap espera 5 s y termina. Una recarga cancela el apagado. Si el
   navegador muere sin avisar, el respaldo por latidos lo apaga tras 2 min.

## Flujo de compartición

1. El Host abre `/host` desde la misma PC. La tarjeta «Archivos compartidos»
   arranca colapsada y con la compartición desactivada.
2. El interruptor deslizable activa o desactiva la compartición. Al activarlo
   se expande la tarjeta y se ven los archivos de `Share/`; cada uno se puede
   **Compartir** u **Ocultar**.
3. «Agregar archivo…» abre el selector nativo en la PC y agrega la ruta original
   como archivo externo (con nombre visible único).
4. Mientras la compartición está desactivada, `/api/files` devuelve `[]` y
   `/download/{id}` responde `404`. Activa, el invitado solo ve esos ítems y
   solo puede descargarlos por `/download/{id}`.
5. La selección se guarda en `shared.json` y sobrevive reinicios; el interruptor
   arranca desactivado en cada inicio de sesión/servidor.

## Endpoints

### Servidor temporal (`127.0.0.1:8080`)

| Ruta | Descripción |
|---|---|
| `GET /setup` | Formulario de configuración |
| `GET /style.css` | Estilos embebidos |
| `GET /api/ips` | IPv4 detectadas (sin loopback) |
| `POST /api/start` | Guarda configuración y levanta la LAN |

### Servidor de red (`0.0.0.0:<puerto>`)

| Ruta | Acceso | Descripción |
|---|---|---|
| `GET /` | Invitado (PIN/cupo) | Vista de transferencia |
| `POST /api/login` | Público | Valida PIN y fija cookie |
| `GET /api/files` | Invitado (PIN/cupo) | Archivos compartidos `[{id,name}]` |
| `GET /download/{id}` | Invitado (PIN/cupo) | Descarga un archivo permitido |
| `POST /api/upload` | Invitado (PIN/cupo) | Subida (campo `file`) |
| `GET /api/upload/status?id=` | Invitado (PIN/cupo) | Estado de aprobación |
| `GET /api/meta` | Público | SO del Host |
| `GET /api/propagate` | Invitado (PIN/cupo) | Descarga el binario en ejecución |
| `GET /host` | Solo localhost | Panel del Host |
| `GET /api/info` | Solo localhost | URL, puerto, PIN y modo |
| `GET /api/qr` | Solo localhost | QR del invitado |
| `GET /api/devices` | Solo localhost | Dispositivos activos y confianza |
| `POST /api/trust` | Solo localhost | Marca/desmarca confiable |
| `GET /api/pending` | Solo localhost | Solicitudes pendientes |
| `POST /api/decision` | Solo localhost | Resuelve una solicitud |
| `POST /api/decision/all` | Solo localhost | Resuelve todas |
| `GET /api/share` | Solo localhost | Selección, candidatos y estado `enabled` |
| `POST /api/share/enabled` | Solo localhost | Activa/desactiva la compartición |
| `POST /api/share/toggle` | Solo localhost | Comparte/oculta un archivo |
| `POST /api/share/remove` | Solo localhost | Quita un ítem de la lista |
| `POST /api/share/pick` | Solo localhost | Selector nativo de archivos |
| `POST /api/open?dir=share\|received` | Solo localhost | Abre una carpeta en la PC |
| `POST /api/stop` | Solo localhost | Deja de compartir |
| `POST /api/host/ping` | Solo localhost | Latido de una pestaña del panel (`id`) |
| `POST /api/host/close` | Solo localhost | Avisa el cierre de una pestaña (`id`) |

## Directorios y datos de runtime

Todos cuelgan de la raíz única `Zap/` resuelta por `paths.go` (la misma carpeta
del ejecutable si ya se llama `Zap`):

- `Zap/Share/`: archivos candidatos; el Host elige cuáles se comparten.
- `Zap/Received/`: destino de archivos aceptados.
- `Zap/Pending/`: staging temporal; se limpia al iniciar/reiniciar sesión.
- `Zap/config.json`: preferencias del Host.
- `Zap/shared.json`: selección de archivos compartidos y rutas externas.
- `Zap/zap.log`: eventos, decisiones y errores.

## Seguridad y diseño

- Sin dependencias externas; solo la librería estándar de Go.
- Panel y controles del Host restringidos a loopback (`hostOnly`).
- Invitados protegidos por PIN de sesión (cookie) y límite de dispositivos.
- Descargas resueltas por ID contra una lista blanca; nunca por ruta arbitraria.
- Solo se comparten binarios oficiales: el ejecutable en ejecución por LAN o los
  releases oficiales de GitHub; no se leen carpetas locales de binarios.
- Los archivos externos solo se agregan mediante el selector nativo ejecutado en
  la PC del Host; el navegador no puede enviar rutas.
- Nombres saneados con `filepath.Base`; colisiones resueltas con sufijo.
- El PIN se guarda en texto plano en `config.json`: es una herramienta de LAN,
  no un sistema seguro frente a acceso físico a la PC.

## Compilar y probar

```text
go build -ldflags="-H windowsgui" -o servidor.exe .
go test ./...
```

Los tests cubren IPs, QR, subidas con nombres únicos, aprobación/confianza,
propagación y selección/descarga de archivos compartidos.
