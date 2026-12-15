<p align="center"><img src="assets/zap_app_logo.svg" alt="Zap" width="320" /></p>

<p align="center"><strong>Transferencia de archivos ultra rápida en red local, 100% offline y sin dependencias externas.</strong></p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go 1.27+" />
  <img src="https://img.shields.io/badge/Zero%20Dependencies-%E2%9C%93-10b981?style=flat-square" alt="Zero Dependencies" />
  <img src="https://img.shields.io/badge/Offline%20%2F%20LAN-100%25-0ea5e9?style=flat-square" alt="Offline / LAN" />
  <img src="https://img.shields.io/badge/Cross%20Platform-Windows%20%7C%20macOS%20%7C%20Linux-334155?style=flat-square" alt="Cross-Platform" />
</p>

---

## Descripción y Características Principales

**Zap** convierte a cualquier PC en un servidor de archivos para tu red local. Un único binario portable escrito en Go (solo `stdlib`) sirve una interfaz web embebida y permite compartir archivos entre la computadora y cualquier otro dispositivo conectado a la misma red, sin internet, sin instalaciones y sin cuentas.

- **Un solo binario portable:** compilado únicamente con la librería estándar de Go, sin frameworks, CDNs ni dependencias externas. Los HTML, CSS y JS se embeben con `//go:embed`.
- **Interfaz web para todos los dispositivos:** funciona en PC, móviles y Android TV. Incluye diseño responsive, tarjetas plegables, panel lateral/cajón inferior y controles accesibles por teclado o D-pad.
- **Detección inteligente de IPs locales:** enumera las IPv4 activas de la máquina, excluye loopback y prioriza las interfaces reales (Wi-Fi/Ethernet) sobre las virtuales (Docker, VPN, WSL, etc.), que quedan al final y no se eligen por defecto.
- **QR generado en Go puro:** el código QR se dibuja localmente con el encoder propio del proyecto (`qr.go`), sin servicios externos, e incluye la URL local y el PIN si se configuró una clave.
- **Aprobación de archivos entrantes:** los archivos pueden aceptarse automáticamente, entrar directo si el dispositivo es confiable o quedar en espera en `Pending/` hasta que el Host decida. Al aceptar se guardan en `Received/`.
- **Selección explícita de archivos compartidos:** por defecto no se comparte ningún archivo. Un interruptor en la tarjeta **Archivos compartidos** activa o desactiva la compartición; al desactivarlo la tarjeta queda colapsada y los invitados no ven ni descargan nada. El Host elige qué ofrecer desde `Share/` o agrega archivos externos mediante el selector nativo de la PC. La lista se guarda en `shared.json`.
- **Propagación de binarios oficiales:** si el invitado usa el mismo sistema operativo que el Host, descarga el binario en ejecución por la red local (`GET /api/propagate`) sin internet. Si usa otro sistema operativo, la tarjeta ofrece el release oficial más reciente de GitHub.
- **Cierre automático del servidor:** el panel del Host envía latidos; al cerrar sus pestañas, Zap espera unos segundos y apaga el proceso.
- **Multiplataforma:** se compila para Windows, Linux y macOS. Todos los datos de runtime quedan encapsulados en una única carpeta `Zap/`.

## Cómo funciona (flujo rápido)

1. **Arranque seguro (solo localhost).** Al ejecutar el binario se levanta un servidor temporal en `http://127.0.0.1:8080/setup`. Nadie en la LAN puede acceder todavía. Desde ahí se definen el PIN opcional, el máximo de dispositivos, la aceptación automática, el puerto y la IP a exponer.
2. **Exposición en la LAN.** Al confirmar la configuración se guarda `Zap/config.json`, se cierra el servidor temporal y se levanta el servidor definitivo en `0.0.0.0:<puerto>`. El panel del Host se abre en `http://localhost:<puerto>/host` con el QR, la URL de invitado y los controles de administración.
3. **Acceso de invitados.** Los invitados entran por la IP local o escaneando el QR. Si hay PIN, deben ingresarlo una vez; el cupo de dispositivos activos se controla automáticamente.
4. **Archivos entrantes.** Con aceptación automática o un dispositivo marcado como confiable, el archivo se guarda directo en `Zap/Received/`. En caso contrario se aloja temporalmente en `Zap/Pending/` y el Host lo acepta o rechaza desde el panel; si no se decide en 60 segundos, se rechaza solo y se borra el temporal.
5. **Archivos salientes.** La compartición arranca desactivada y la tarjeta se muestra colapsada. El Host la activa con el interruptor, comparte u oculta archivos de `Zap/Share/` y puede agregar archivos externos por referencia usando el selector nativo de la PC (no se copian). Mientras está desactivada, los invitados no ven ni descargan nada; al activarla ven solo los archivos seleccionados que todavía existan y los descargan por ID.
6. **Cierre automático.** Mientras el panel del Host está abierto se envían latidos cada 10 segundos. Al cerrar la pestaña, el servidor espera 5 segundos de gracia y se apaga; una recarga cancela el apagado y un respaldo por inactividad lo apaga tras 2 minutos si el navegador muere sin avisar. El botón **Dejar de Compartir** vuelve al setup sin disparar ese cierre.

### Propagación oficial

La tarjeta **Compartir** de la vista del invitado ofrece únicamente binarios oficiales:

- **Mismo sistema operativo que el Host:** descarga directa del binario en ejecución por la red local (`GET /api/propagate`), sin internet.
- **Otro sistema operativo de escritorio:** descarga directa del asset oficial para ese sistema en GitHub Releases (`zap-windows.exe` / `zap-windows-arm64.exe`, `zap-linux` / `zap-linux-arm64`, `zap-darwin` / `zap-darwin-arm64`). Si el navegador expone la arquitectura ARM64, se elige el binario ARM64; en caso contrario se usa x64.
- **Móviles y TV:** enlace a la página de releases oficiales, ya que no existe binario de escritorio para esas plataformas.
- Cuando la descarga local está disponible, el enlace a GitHub Releases se mantiene visible como opción secundaria.
- No se leen ni comparten binarios de carpetas locales. La URL del repositorio y los nombres de los assets se configuran en las constantes `GITHUB_REPO` y `RELEASE_ASSETS` al inicio del `<script>` de `index.html`.

## Compilación y ejecución

Requiere **Go 1.27+** (el módulo declara `go 1.27.4`). No hay dependencias externas que descargar.

### Windows (sin ventana de consola)

```powershell
go build -ldflags="-H windowsgui" -o zap.exe .
```

Luego ejecuta `zap.exe`. Se abrirá `http://127.0.0.1:8080/setup` en el navegador. Usa `go build` en lugar de `go run` para que el Firewall de Windows recuerde el permiso de red.

### Linux / macOS

```bash
go build -o zap .
```

Ejecuta `./zap` y abre `http://127.0.0.1:8080/setup`.

### Tests

```bash
go test ./...
```

## Estructura en Runtime

Al ejecutarse, Zap resuelve su ubicación con `os.Executable()` y concentra todo en una única carpeta raíz `Zap/` junto al binario:

```text
Descargas/                    # carpeta donde esté el ejecutable
├─ zap.exe
└─ Zap/                       # raíz única de datos (se crea automáticamente)
   ├─ Share/                  # archivos candidatos a compartir
   ├─ Received/               # archivos aceptados
   ├─ Pending/                # staging temporal de subidas pendientes
   ├─ config.json             # preferencias del Host
   ├─ shared.json             # selección de archivos compartidos
   └─ zap.log                 # registro local de actividad
```

Si el ejecutable ya está dentro de una carpeta llamada `Zap/` (sin distinguir mayúsculas), se usa esa misma carpeta y no se anida `Zap/Zap/`. El directorio donde vive el ejecutable queda limpio: no se crean archivos sueltos fuera de esa raíz.

## Seguridad y Privacidad

- **Panel del Host solo por localhost:** `/host` y las APIs administrativas están restringidas a loopback; cualquier invitado de la LAN que intente acceder recibe un error `403`. El servidor de configuración inicial (`127.0.0.1:8080`) tampoco es accesible desde la red.
- **Acceso de invitados con PIN y cupo:** se puede configurar una clave de acceso, que se valida contra una cookie de sesión. Además se aplica un límite de dispositivos activos con timeout por inactividad (15 s) y la confianza de un dispositivo se pierde al reiniciar la sesión.
- **Descargas por lista blanca:** los invitados solo pueden descargar archivos seleccionados y existentes, identificados por un ID interno (`/download/{id}`); nunca se exponen rutas del sistema ni se aceptan rutas arbitrarias en las peticiones.
- **Saneamiento de nombres:** los nombres se limpian con `filepath.Base` y las colisiones se resuelven con sufijos (`archivo (2).ext`, `archivo (3).ext`, etc.).
- **Solo binarios oficiales:** `/api/propagate` sirve siempre el propio ejecutable en ejecución (`os.Executable()`), nunca archivos arbitrarios de disco; para otros sistemas operativos solo se enlazan los releases oficiales de GitHub.
- **Archivos externos solo desde la PC del Host:** se agregan exclusivamente mediante el selector nativo que corre en la máquina del Host; el navegador no puede enviar rutas. Se guardan por referencia, así que si el archivo se mueve o se elimina deja de ofrecerse.
- **Limpieza de temporales:** los archivos en `Pending/` se eliminan al rechazarse, al expirar o al reiniciar/detener la sesión.
- **100% local y offline:** no hay conexiones a internet, telemetría ni recursos remotos; todas las interfaces y estilos están embebidos en el binario.

> **Nota:** el PIN se guarda en texto plano dentro de `Zap/config.json`. Zap es una herramienta práctica para redes locales de confianza, no un sistema de seguridad frente a accesos físicos o compromisos del equipo Host.

---

<p align="center"><sub>Más detalles de la arquitectura interna en <a href="ESTRUCTURA.md">ESTRUCTURA.md</a>.</sub></p>
