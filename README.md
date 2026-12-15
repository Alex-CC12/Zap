# Zap · Transferencia local "cero instalación"

Un único dispositivo (Host) corre el servidor y los demás entran desde su navegador
por IP local + puerto, sin instalar nada. 100 % local, sin internet y sin
dependencias externas (solo la librería estándar de Go).

## Compilar

```
go build -ldflags="-H windowsgui" -o servidor.exe .
```

> `-H windowsgui` evita la ventana negra de terminal. El `.` final compila todos
> los archivos Go. Usá `go build` (no `go run`) para que el Firewall de Windows
> recuerde el permiso en redes privadas.

## Fase 1 — Configuración (solo localhost)

Al hacer doble clic en `servidor.exe`, Go levanta un servidor temporal escuchando
**solo en `127.0.0.1:8080`** y abre `http://127.0.0.1:8080/setup`.
Nadie en la Wi-Fi puede verlo todavía. El formulario está siempre limpio:

- **Clave / PIN** (vacío = libre) y botón **Generar PIN**.
- **Máximo de dispositivos**: Ilimitado, 1, 2, 5, 10 o 20.
- **Aceptar archivos automáticamente** (desactivado por defecto): si está
  desmarcado, cada archivo requiere la aprobación del Host.
- **Avanzado → Puerto** (default 8080) e **IP a exponer en la red**. Las IPs se
  detectan con `net.Interfaces()` (sin consultar internet): se listan todas las
  IPv4 de interfaces activas, excluyendo loopback. Por defecto queda preseleccionada
  la primera IP de una interfaz real (Wi-Fi/Ethernet): las de Docker/VPN/virtuales
  se ordenan al final y hay que elegirlas explícitamente si se quiere usar una.

Con `Iniciar Servidor` se envía `POST /api/start`.

## Fase 2 — Uso compartido

Go cierra el servidor temporal y levanta el definitivo en **`0.0.0.0:<puerto>`**.
El navegador se redirige a `http://localhost:<puerto>/host`, que muestra:

- QR gigante con la IP LAN (y el PIN incluido en la URL si se configuró).
- **Solicitudes pendientes**: quién envía, nombre, tamaño y antigüedad, con
  Aceptar / Rechazar y botones para aceptar o rechazar todas. Se actualizan cada 2 s.
- Lista de dispositivos conectados, con opción **Confiar** / **Quitar confianza**.
- **Archivos compartidos**: selección explícita de qué ve el invitado, desde
  `Share/` o con el selector nativo de la PC para archivos externos.
- Botones para abrir `Share/` y `Received/`, y archivos recibidos.
- Botón **Dejar de Compartir**.
- **Cierre automático**: mientras el panel está abierto envía latidos; al cerrar
  su pestaña, Zap apaga el servidor tras 5 segundos de gracia (una recarga lo
  cancela).

En el celular o TV, el QR abre `http://IP:<puerto>/`. El invitado ve «Esperando a
que el Host acepte…» mientras su archivo está pendiente, y continúa con el
siguiente cuando se resuelve.

### Selección de archivos compartidos

- El invitado **solo** puede listar y descargar los archivos que el Host haya
  marcado en la tarjeta **Archivos compartidos**.
- En «Archivos en la carpeta Share» cada archivo tiene un botón
  **Compartir/Ocultar**. Los archivos nuevos que aparezcan en `Share/` quedan
  ocultos hasta que el Host los marque.
- **Agregar archivo fuera de Share…** abre el selector nativo de archivos en la
  PC del Host (Windows: diálogo de Windows; macOS/Linux: `osascript` o
  `zenity`/`kdialog`). El archivo se agrega por **referencia**: no se copia, y si
  después se mueve o se borra deja de ofrecerse (el Host lo ve como «no
  encontrado»).
- La selección se guarda en `shared.json` y sobrevive reinicios. La primera vez
  que se ejecuta esta versión, si `shared.json` no existe, se seleccionan todos
  los archivos que ya estaban en `Share/` para no romper el uso anterior.

### Aprobación de archivos

- Con **aceptar automáticamente** activado, o si el dispositivo fue marcado como
  **confiable**, el archivo se guarda directo en `Received/` (respuesta 200).
- Si no, se copia a `Pending/` y se responde `202` con un id. El invitado consulta
  el estado cada segundo. Al aceptar se mueve a `Received/` (con sufijo si el
  nombre ya existía); al rechazar se borra.
- Si el Host no decide en **60 segundos**, la solicitud se rechaza automáticamente.
- La confianza es **solo de la sesión**: se pierde al reiniciar o al volver a
  configurar. `Pending/` también se limpia en esos momentos.

El panel `/host` es solo localhost: un invitado de la LAN que intente entrar
recibe 403.

## Modo Propagación (binario liviano + `./payloads`)

Cualquier invitado puede llevarse la app a otro dispositivo de la red sin internet:

- `GET /api/propagate` sirve **el mismo binario en ejecución** (`os.Executable()`)
  como descarga, con nombre `zap-<SO>.exe` en Windows y `zap-<SO>` en Linux/macOS.
- `GET /api/payloads` lista los archivos de `./payloads` (como `zap-windows.exe`,
  `zap-linux`, `zap-darwin` o `zap-mac.dmg`), y `GET /api/payloads/{archivo}` los
  baja. Los nombres se sane con `filepath.Base`.
- Al pie de la vista del invitado aparece una tarjeta discreta con **todos** los
  payloads que ofrece el Host (cada uno con su botón de descarga) y, si el SO del
  visitante coincide con el del Host, un botón a `/api/propagate`. Si no hay nada
  que ofrecer, la tarjeta permanece oculta.

En Linux/macOS el archivo descargado no tendrá permiso de ejecución: hay que
hacer `chmod +x` en el dispositivo destino (no se puede hacer desde el navegador).
En esta etapa **no se compilan binarios para otros SO** ni se agregan scripts de
build cruzado: `./payloads` se llena manualmente con los archivos que quieras
ofrecer.

## Dejar de compartir

Cierra el servidor de red, vuelve al setup en `127.0.0.1:8080` y arma un
temporizador de **30 segundos**. Si no se confirma `Iniciar Servidor`, el programa
se cierra solo; si se confirma, el temporizador se cancela. No se puede
reconfigurar mientras se está compartiendo.

También podés **cerrar la pestaña del panel del Host**: Zap detecta el cierre,
espera 5 segundos por si fue una recarga y apaga el proceso. Si el navegador se
cierra de golpe y no alcanza a avisar, el respaldo por latidos lo apaga al no
recibir señales durante 2 minutos.

## Archivos generados

| Archivo | Contenido |
|---|---|
| `config.json` | IP elegida, puerto, máximo, PIN y modo de aceptación usados |
| `shared.json` | Archivos que el Host decidió compartir (y rutas externas) |
| `zap.log` | Arranque, conexiones, confianza, solicitudes, decisiones, recibidos y errores |
| `Pending/` | Archivos esperando aprobación (se limpia al iniciar/detener) |
| `payloads/` | Binarios listos para propagar a otros sistemas |

No se muestra ninguna ventana: si algo falla, mirá `zap.log`.

## Endpoints

### Servidor temporal (127.0.0.1:8080)
| Ruta | Descripción |
|---|---|
| `GET /setup` | Formulario (embebido) |
| `GET /style.css` | Estilos (embebidos) |
| `GET /api/ips` | IPv4 detectadas en interfaces activas (sin loopback) |
| `POST /api/start` | Guarda la configuración (incluida la IP) y levanta el servidor de red |

### Servidor de red (0.0.0.0:puerto)
| Ruta | Acceso | Descripción |
|---|---|---|
| `GET /` | Invitado (con PIN si hace falta) | Vista de transferencia |
| `GET /host` | Solo localhost | Panel del Host (embebido) |
| `GET /style.css` | Público | Estilos compartidos |
| `GET /api/info` | Solo localhost | URL LAN, puerto, PIN y modo |
| `GET /api/meta` | Público | `{"goos": runtime.GOOS}` del Host |
| `GET /api/propagate` | Invitado (PIN/cupo) | Descarga el binario en ejecución |
| `GET /api/payloads` | Invitado (PIN/cupo) | Lista de archivos en `./payloads` |
| `GET /api/payloads/{archivo}` | Invitado (PIN/cupo) | Descarga un payload |
| `GET /api/qr` | Solo localhost | QR de la URL del invitado (`/qr.png` es alias) |
| `GET /api/devices` | Solo localhost | Dispositivos activos y confiables |
| `POST /api/trust` | Solo localhost | Marca/desmarca un dispositivo como confiable |
| `GET /api/pending` | Solo localhost | Solicitudes pendientes |
| `POST /api/decision` | Solo localhost | `{id, accept}` |
| `POST /api/decision/all` | Solo localhost | Acepta/rechaza todas las pendientes |
| `GET /api/upload/status` | Invitado | Estado de una solicitud (`?id=`) |
| `POST /api/stop` | Solo localhost | Deja de compartir y vuelve al setup |
| `POST /api/host/ping` | Solo localhost | Latido del panel del Host (`id`) |
| `POST /api/host/close` | Solo localhost | Avisa que se cerró una pestaña (`id`) |
| `GET /api/share` | Solo localhost | Archivos compartidos y candidatos de `Share/` |
| `POST /api/share/toggle` | Solo localhost | `{name, selected}`: comparte u oculta un archivo de `Share/` |
| `POST /api/share/remove` | Solo localhost | `{id}`: quita un archivo de la lista (no borra el archivo) |
| `POST /api/share/pick` | Solo localhost | Abre el selector nativo y agrega archivos externos por referencia |
| `POST /api/open?dir=share\|received` | Solo localhost | Abre la carpeta en el Host |
| `POST /api/login` | Público | Valida el PIN y fija cookie de sesión |
| `GET /api/files` | Invitado | JSON de archivos compartidos (`[{id,name}]`) |
| `GET /api/received` | Solo localhost | JSON de `Received/` |
| `GET /download/{id}` | Invitado | Descarga un archivo de la lista compartida |
| `POST /api/upload` | Invitado | Subida a `Received/` o `Pending/` (campo `file`) |

## Notas

- El QR se genera con un encoder propio en `qr.go` (modo byte, nivel M,
  versiones 1-10), portado de Nayuki's QR Code generator (MIT). Sin librerías
  externas.
- Los nombres de archivo se sanea con `filepath.Base`; si hay colisión se usa
  `archivo (2).ext`, `archivo (3).ext`, etc.
- El PIN se guarda en texto plano en `config.json`: es una herramienta de LAN,
  no un sistema seguro frente a quien tenga acceso físico a la PC.
