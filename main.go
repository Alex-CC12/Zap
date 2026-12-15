package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed index.html
var guestHTML []byte

//go:embed host.html
var hostHTML []byte

//go:embed setup.html
var setupHTML []byte

//go:embed login.html
var loginHTML []byte

//go:embed style.css
var cssContent []byte

const (
	setupAddr   = "127.0.0.1:8080"
	idleTimeout = 30 * time.Second
)

var (
	shareDir    = "./Share"
	receivedDir = "./Received"
	pendingDir  = "./Pending"
)

var (
	cfg       Config
	currentIP string
	baseURL   string
	guestURL  string
	logFile   *os.File
	serverMu  sync.Mutex
	setupSrv  *http.Server
	mainSrv   *http.Server
	idleMu    sync.Mutex
	idleTimer *time.Timer
)

func initLog() {
	dir := "."
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	f, err := os.OpenFile(filepath.Join(dir, "zap.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err == nil {
		logFile = f
	}
}

func logf(format string, args ...interface{}) {
	line := time.Now().Format("2006-01-02 15:04:05") + " " + fmt.Sprintf(format, args...) + "\n"
	if logFile != nil {
		logFile.WriteString(line)
	}
	fmt.Fprint(os.Stderr, line)
}

func updateURLs() {
	ip := cfg.IP
	if ip == "" {
		ip = defaultIP(getLocalIPs())
		if ip == "" {
			ip = "localhost"
		}
	}
	currentIP = ip
	baseURL = "http://" + ip + ":" + portString()
	guestURL = baseURL + "/"
	if cfg.Key != "" {
		guestURL += "?k=" + url.QueryEscape(cfg.Key)
	}
}

func main() {
	initLog()
	if logFile != nil {
		defer logFile.Close()
	}

	os.MkdirAll(shareDir, os.ModePerm)
	os.MkdirAll(receivedDir, os.ModePerm)
	os.MkdirAll(pendingDir, os.ModePerm)
	ensurePayloadsDir()
	loadShared()

	// La configuración guardada no se aplica hasta que el usuario confirme en /setup.
	cfg, _ = loadConfig()
	initSession()
	startHostWatchdog()
	updateURLs()

	if err := startSetupServer(); err != nil {
		logf("No se pudo iniciar el servidor de configuración en %s: %v", setupAddr, err)
		return
	}
	logf("Servidor de configuración listo en http://%s/setup (solo localhost)", setupAddr)

	go func() {
		time.Sleep(300 * time.Millisecond)
		if err := openBrowser("http://" + setupAddr + "/setup"); err != nil {
			logf("No se pudo abrir el navegador: %v", err)
		}
	}()

	<-make(chan struct{})
}

// ---------- Ciclo de vida de los servidores ----------

func startSetupServer() error {
	serverMu.Lock()
	defer serverMu.Unlock()
	if setupSrv != nil {
		return nil
	}
	ln, err := net.Listen("tcp", setupAddr)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		http.Redirect(w, r, "/setup", http.StatusFound)
	})
	mux.HandleFunc("/setup", func(w http.ResponseWriter, r *http.Request) {
		writeHTML(w, setupHTML)
	})
	mux.HandleFunc("/style.css", serveCSS)
	mux.HandleFunc("/api/ips", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]interface{}{"ips": getLocalIPs()})
	})
	mux.HandleFunc("/api/start", handleStart)

	setupSrv = &http.Server{Handler: mux}
	go setupSrv.Serve(ln)
	return nil
}

func stopSetupServer() {
	serverMu.Lock()
	defer serverMu.Unlock()
	if setupSrv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	setupSrv.Shutdown(ctx)
	setupSrv = nil
}

func startMainServer(port int) error {
	serverMu.Lock()
	defer serverMu.Unlock()
	if mainSrv != nil {
		return nil
	}
	addr := "0.0.0.0:" + strconv.Itoa(port)
	var ln net.Listener
	var err error
	for i := 0; i < 20; i++ {
		ln, err = net.Listen("tcp", addr)
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	mainSrv = &http.Server{Handler: buildMainMux()}
	resetHostWatch()
	go mainSrv.Serve(ln)
	return nil
}

func stopMainServer() {
	serverMu.Lock()
	defer serverMu.Unlock()
	if mainSrv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	mainSrv.Shutdown(ctx)
	mainSrv = nil
}

func scheduleIdleExit() {
	idleMu.Lock()
	defer idleMu.Unlock()
	if idleTimer != nil {
		idleTimer.Stop()
	}
	idleTimer = time.AfterFunc(idleTimeout, func() {
		logf("Setup sin confirmar durante %s: cerrando el programa", idleTimeout)
		if logFile != nil {
			logFile.Sync()
		}
		os.Exit(0)
	})
}

func cancelIdleExit() {
	idleMu.Lock()
	defer idleMu.Unlock()
	if idleTimer != nil {
		idleTimer.Stop()
		idleTimer = nil
	}
}

// ---------- Fase 1: configuración ----------

func handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	if !isLoopback(r) {
		http.Error(w, "Solo localhost", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	port, err := strconv.Atoi(r.FormValue("port"))
	if err != nil || port < 1 || port > 65535 {
		http.Error(w, "Puerto inválido", http.StatusBadRequest)
		return
	}
	maxDevices, err := strconv.Atoi(r.FormValue("max_devices"))
	if err != nil || maxDevices < 0 || maxDevices > 100 {
		http.Error(w, "Máximo de dispositivos inválido", http.StatusBadRequest)
		return
	}

	ip := strings.TrimSpace(r.FormValue("ip"))
	ips := getLocalIPs()
	if ip == "" {
		ip = defaultIP(ips)
	}
	if ip != "" {
		permitida := false
		for _, x := range ips {
			if x == ip {
				permitida = true
				break
			}
		}
		if !permitida {
			http.Error(w, "IP no válida", http.StatusBadRequest)
			return
		}
	}

	next := Config{
		Port:       port,
		MaxDevices: maxDevices,
		Key:        r.FormValue("key"),
		AutoAccept: formBool(r.FormValue("auto_accept")),
		IP:         ip,
	}
	if err := saveConfig(next); err != nil {
		logf("No se pudo guardar config.json: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	cfg = next
	initSession()
	updateURLs()
	ensurePayloadsDir()
	cancelIdleExit()
	logf("[INICIO] ip=%s puerto=%d max_devices=%d clave=%t auto_accept=%t", currentIP, port, maxDevices, cfg.Key != "", cfg.AutoAccept)

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))

	go func() {
		time.Sleep(250 * time.Millisecond)
		stopSetupServer()
		if err := startMainServer(port); err != nil {
			logf("No se pudo iniciar el servidor en el puerto %d: %v", port, err)
			startSetupServer()
			return
		}
		logf("Servidor compartiendo en 0.0.0.0:%d → %s", port, baseURL)
	}()
}

// ---------- Fase 2: servidor en la red ----------

func buildMainMux() *http.ServeMux {
	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if handleKeyParam(w, r) {
			return
		}
		if !authorized(r) {
			writeHTML(w, loginHTML)
			return
		}
		if !touchDevice(w, r) {
			serveBusy(w)
			return
		}
		writeHTML(w, guestHTML)
	})

	mux.HandleFunc("/host", hostOnly(func(w http.ResponseWriter, r *http.Request) {
		writeHTML(w, hostHTML)
	}))

	mux.HandleFunc("/style.css", serveCSS)

	mux.HandleFunc("/api/info", hostOnly(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]interface{}{
			"url":          baseURL,
			"guest":        guestURL,
			"port":         cfg.Port,
			"max_devices":  cfg.MaxDevices,
			"key_required": cfg.Key != "",
			"auto_accept":  cfg.AutoAccept,
			"ip":           currentIP,
		})
	}))

	mux.HandleFunc("/api/qr", hostOnly(serveQR))
	mux.HandleFunc("/qr.png", hostOnly(serveQR))

	// Modo propagación: el invitado puede llevarse la app o un payload.
	mux.HandleFunc("/api/meta", serveMeta) // público: SO del Host
	mux.Handle("/api/propagate", guestOnly(http.HandlerFunc(servePropagate)))
	mux.Handle("/api/payloads", guestOnly(http.HandlerFunc(listPayloads)))
	mux.Handle("/api/payloads/", guestOnly(http.HandlerFunc(servePayload)))

	mux.HandleFunc("/api/devices", hostOnly(func(w http.ResponseWriter, r *http.Request) {
		devs := listDevices()
		writeJSON(w, map[string]interface{}{
			"devices": devs,
			"count":   len(devs),
			"max":     cfg.MaxDevices,
		})
	}))

	// Dispositivos confiables (solo durante esta sesión).
	mux.HandleFunc("/api/trust", hostOnly(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
			return
		}
		r.ParseForm()
		id := r.FormValue("id")
		if id == "" {
			http.Error(w, "Falta el id", http.StatusBadRequest)
			return
		}
		valor := formBool(r.FormValue("trusted"))
		setTrusted(id, valor)
		logf("[CONFIANZA] %s → %t", id, valor)
		w.Write([]byte("OK"))
	}))

	// Solicitudes de archivos pendientes de aprobación.
	mux.HandleFunc("/api/pending", hostOnly(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]interface{}{"pending": listPending()})
	}))

	mux.HandleFunc("/api/decision", hostOnly(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
			return
		}
		r.ParseForm()
		status, err := decidePending(r.FormValue("id"), formBool(r.FormValue("accept")))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Write([]byte(status))
	}))

	mux.HandleFunc("/api/decision/all", hostOnly(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
			return
		}
		r.ParseForm()
		aceptados, rechazados := decideAllPending(formBool(r.FormValue("accept")))
		writeJSON(w, map[string]int{"accepted": aceptados, "rejected": rechazados})
	}))

	mux.HandleFunc("/api/host/ping", hostOnly(handleHostPing))
	mux.HandleFunc("/api/host/close", hostOnly(handleHostClose))
	mux.HandleFunc("/api/stop", hostOnly(handleStop))

	// Selección de archivos que el Host comparte con los invitados.
	mux.HandleFunc("/api/share", hostOnly(handleShareList))
	mux.HandleFunc("/api/share/toggle", hostOnly(handleShareToggle))
	mux.HandleFunc("/api/share/remove", hostOnly(handleShareRemove))
	mux.HandleFunc("/api/share/pick", hostOnly(handleSharePick))

	mux.HandleFunc("/api/open", hostOnly(func(w http.ResponseWriter, r *http.Request) {
		target := ""
		switch r.URL.Query().Get("dir") {
		case "share":
			target = shareDir
		case "received":
			target = receivedDir
		default:
			http.Error(w, "Parámetro dir inválido", http.StatusBadRequest)
			return
		}
		abs, err := filepath.Abs(target)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := openFolder(abs); err != nil {
			logf("No se pudo abrir %s: %v", abs, err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		logf("Carpeta abierta: %s", abs)
		w.Write([]byte("OK"))
	}))

	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
			return
		}
		r.ParseForm()
		if !validKey(r.FormValue("key")) {
			http.Error(w, "Clave incorrecta", http.StatusUnauthorized)
			return
		}
		setSessionCookie(w)
		w.Write([]byte("OK"))
	})

	mux.Handle("/api/files", guestOnly(http.HandlerFunc(handleListShared)))
	mux.HandleFunc("/api/received", hostOnly(listFiles(receivedDir)))
	mux.Handle("/download/", guestOnly(http.HandlerFunc(handleDownloadShared)))
	mux.Handle("/api/upload", guestOnly(http.HandlerFunc(handleUpload)))
	mux.Handle("/api/upload/status", guestOnly(http.HandlerFunc(handleUploadStatus)))

	return mux
}

func handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	if !isLoopback(r) {
		http.Error(w, "Solo localhost", http.StatusForbidden)
		return
	}

	// El panel se va al setup: no debe disparar el apagado por cierre de pestaña.
	disableHostWatch()

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))

	go func() {
		time.Sleep(250 * time.Millisecond)
		stopMainServer()
		initSession() // nueva sesión: se pierde la confianza y se limpia Pending/
		if err := startSetupServer(); err != nil {
			logf("No se pudo volver al setup: %v", err)
			return
		}
		scheduleIdleExit()
		logf("Se dejó de compartir; setup disponible durante %s", idleTimeout)
	}()
}

// ---------- Helpers HTTP ----------

func serveCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Write(cssContent)
}

func writeHTML(w http.ResponseWriter, content []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(content)
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func formBool(v string) bool {
	return v == "1" || v == "on" || v == "true" || v == "yes"
}

func guestOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authorized(r) {
			http.Error(w, "Se requiere clave de acceso", http.StatusUnauthorized)
			return
		}
		if !touchDevice(w, r) {
			serveBusy(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func serveBusy(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusTooManyRequests)
	w.Write([]byte("<!DOCTYPE html><html lang='es'><head><meta charset='utf-8'><title>Zap</title><link rel='stylesheet' href='/style.css'></head><body><div class='card'><h1>Sin cupo</h1><p>Se alcanzó el máximo de dispositivos conectados. Probá de nuevo en unos segundos.</p></div></body></html>"))
}

func serveQR(w http.ResponseWriter, r *http.Request) {
	pngBytes, err := qrPNG(guestURL, 12, 4)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(pngBytes)
}

func listFiles(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		files := []string{}
		for _, e := range entries {
			if !e.IsDir() {
				files = append(files, e.Name())
			}
		}
		writeJSON(w, files)
	}
}

// createUniqueFile reserva un nombre libre en dir y devuelve el archivo ya creado.
// Si el nombre existe, prueba "archivo (2).ext", "archivo (3).ext", etc.
func createUniqueFile(dir, name string) (*os.File, string, error) {
	name = filepath.Base(name)
	if name == "." || name == ".." || name == "" || name == string(filepath.Separator) {
		name = "archivo"
	}
	ext := filepath.Ext(name)
	base := name[:len(name)-len(ext)]

	for i := 1; ; i++ {
		candidate := name
		if i > 1 {
			candidate = base + " (" + strconv.Itoa(i) + ")" + ext
		}
		f, err := os.OpenFile(filepath.Join(dir, candidate), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err == nil {
			return f, candidate, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
}

func handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	file, handler, err := r.FormFile("file")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	defer file.Close()

	deviceID := deviceIDFromRequest(r)

	// Modo directo: autoaceptar activo o dispositivo confiable en esta sesión.
	if cfg.AutoAccept || isTrusted(deviceID) {
		savedName, err := guardarArchivo(file, receivedDir, handler.Filename)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		logf("[RECIBIDO] %s", savedName)
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
		return
	}

	// Modo aprobación: el archivo espera en Pending/ hasta que el Host decida.
	if err := os.MkdirAll(pendingDir, os.ModePerm); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	staged, stagedName, err := createUniqueFile(pendingDir, handler.Filename)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := io.Copy(staged, file); err != nil {
		staged.Close()
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	staged.Close()

	pr := &PendingRequest{
		ID:         randomHex(8),
		DeviceID:   deviceID,
		DeviceName: deviceName(r.UserAgent()),
		IP:         remoteIP(r),
		Filename:   handler.Filename,
		Size:       handler.Size,
		Created:    time.Now(),
		Status:     "pending",
		Staged:     filepath.Join(pendingDir, stagedName),
	}
	addPending(pr)
	schedulePendingTimeout(pr.ID)
	logf("[PENDIENTE] %s de %s", pr.Filename, pr.DeviceName)
	writePendingAccepted(w, pr.ID)
}

func guardarArchivo(src io.Reader, dir, name string) (string, error) {
	dst, saved, err := createUniqueFile(dir, name)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	if _, err := io.Copy(dst, src); err != nil {
		return "", err
	}
	return saved, nil
}

func openBrowser(target string) error {
	switch runtime.GOOS {
	case "windows":
		if err := exec.Command("rundll32", "url.dll,FileProtocolHandler", target).Start(); err == nil {
			return nil
		}
		return exec.Command("cmd", "/c", "start", "", target).Start()
	case "darwin":
		return exec.Command("open", target).Start()
	default:
		return exec.Command("xdg-open", target).Start()
	}
}

func openFolder(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("explorer.exe", path).Start()
	case "darwin":
		return exec.Command("open", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}

// getLocalIPs devuelve todas las IPv4 de interfaces activas, sin loopback y sin
// depender de internet. Las placas virtuales (Docker, VPN, WSL…) van al final.
func getLocalIPs() []string {
	type candidato struct {
		ip       string
		virtual  bool
		interfaz string
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{}
	}

	vistos := map[string]bool{}
	candidatos := []candidato{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			ip = ip.To4()
			if ip == nil {
				continue
			}
			texto := ip.String()
			if vistos[texto] {
				continue
			}
			vistos[texto] = true
			candidatos = append(candidatos, candidato{
				ip:       texto,
				virtual:  esInterfazVirtual(iface.Name),
				interfaz: iface.Name,
			})
		}
	}

	sort.SliceStable(candidatos, func(i, j int) bool {
		if candidatos[i].virtual != candidatos[j].virtual {
			return !candidatos[i].virtual
		}
		return candidatos[i].interfaz < candidatos[j].interfaz
	})

	resultado := make([]string, 0, len(candidatos))
	for _, c := range candidatos {
		resultado = append(resultado, c.ip)
	}
	return resultado
}

// defaultIP devuelve la primera IP detectada, que ya viene ordenada con las
// interfaces reales (Wi-Fi/Ethernet) antes que las virtuales.
func defaultIP(ips []string) string {
	if len(ips) == 0 {
		return ""
	}
	return ips[0]
}

func esInterfazVirtual(nombre string) bool {
	n := strings.ToLower(nombre)
	for _, patron := range []string{"docker", "vbox", "vmware", "virtual", "hyper-v", "wsl", "vpn", "tap", "tun", "veth", "br-"} {
		if strings.Contains(n, patron) {
			return true
		}
	}
	return false
}
