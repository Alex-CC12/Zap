package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const deviceTimeout = 15 * time.Second

type Device struct {
	ID       string
	IP       string
	Name     string
	LastSeen time.Time
}

type deviceView struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	IP      string `json:"ip"`
	Age     int    `json:"age"`
	Trusted bool   `json:"trusted"`
}

var (
	deviceMu     sync.Mutex
	devices      = map[string]*Device{}
	trusted      = map[string]bool{}
	sessionToken string
)

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("20060102150405.000000000")))
	}
	return hex.EncodeToString(b)
}

func initSession() {
	sessionToken = randomHex(16)
	deviceMu.Lock()
	for id := range trusted {
		delete(trusted, id)
	}
	deviceMu.Unlock()
	clearPending()
}

func setTrusted(id string, value bool) {
	deviceMu.Lock()
	defer deviceMu.Unlock()
	if value {
		trusted[id] = true
	} else {
		delete(trusted, id)
	}
}

func isTrusted(id string) bool {
	if id == "" {
		return false
	}
	deviceMu.Lock()
	defer deviceMu.Unlock()
	return trusted[id]
}

func deviceIDFromRequest(r *http.Request) string {
	c, err := r.Cookie("zap_device")
	if err != nil {
		return ""
	}
	return c.Value
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func setSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     "zap_session",
		Value:    sessionToken,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func validKey(k string) bool {
	if cfg.Key == "" {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(k), []byte(cfg.Key)) == 1
}

func authorized(r *http.Request) bool {
	if cfg.Key == "" {
		return true
	}
	c, err := r.Cookie("zap_session")
	return err == nil && sessionToken != "" && c.Value == sessionToken
}

// Si el QR trae ?k=clave, la acepta, fija la cookie y limpia la URL.
func handleKeyParam(w http.ResponseWriter, r *http.Request) bool {
	if cfg.Key == "" {
		return false
	}
	k := r.URL.Query().Get("k")
	if k == "" || !validKey(k) {
		return false
	}
	setSessionCookie(w)
	http.Redirect(w, r, "/", http.StatusFound)
	return true
}

func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func hostOnly(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r) {
			http.Error(w, "Acceso solo desde la PC del Host", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

// Quita los dispositivos sin actividad y devuelve cuántos quedaron.
func pruneDevicesLocked() int {
	now := time.Now()
	for id, d := range devices {
		if now.Sub(d.LastSeen) > deviceTimeout {
			logf("[DESCONECTADO] %s (%s)", d.Name, d.IP)
			delete(devices, id)
		}
	}
	return len(devices)
}

func deviceName(ua string) string {
	u := strings.ToLower(ua)
	switch {
	case strings.Contains(u, "tizen"):
		return "Tizen TV"
	case strings.Contains(u, "webos"):
		return "webOS TV"
	case strings.Contains(u, "android") && strings.Contains(u, "tv"):
		return "Android TV"
	case strings.Contains(u, "android"):
		return "Android"
	case strings.Contains(u, "iphone"):
		return "iPhone"
	case strings.Contains(u, "ipad"):
		return "iPad"
	case strings.Contains(u, "windows"):
		return "Windows"
	case strings.Contains(u, "mac os"):
		return "Mac"
	case strings.Contains(u, "linux"):
		return "Linux"
	default:
		return "Dispositivo"
	}
}

// Registra o actualiza al dispositivo. Devuelve false si no hay cupo.
func touchDevice(w http.ResponseWriter, r *http.Request) bool {
	c, err := r.Cookie("zap_device")
	id := ""
	if err == nil {
		id = c.Value
	}

	deviceMu.Lock()
	defer deviceMu.Unlock()

	count := pruneDevicesLocked()
	d, exists := devices[id]
	if !exists {
		if cfg.MaxDevices > 0 && count >= cfg.MaxDevices {
			return false
		}
		if id == "" {
			id = randomHex(8)
		}
		d = &Device{ID: id}
		devices[id] = d
		http.SetCookie(w, &http.Cookie{
			Name:     "zap_device",
			Value:    id,
			Path:     "/",
			MaxAge:   30 * 24 * 60 * 60,
			SameSite: http.SameSiteLaxMode,
		})
		logf("[CONECTADO] %s", id)
	}

	d.IP = remoteIP(r)
	d.Name = deviceName(r.UserAgent())
	d.LastSeen = time.Now()
	return true
}

func listDevices() []deviceView {
	deviceMu.Lock()
	defer deviceMu.Unlock()

	pruneDevicesLocked()
	now := time.Now()
	result := make([]deviceView, 0, len(devices))
	for _, d := range devices {
		result = append(result, deviceView{
			ID:      d.ID,
			Name:    d.Name,
			IP:      d.IP,
			Age:     int(now.Sub(d.LastSeen).Seconds()),
			Trusted: trusted[d.ID],
		})
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Age < result[j].Age
	})
	return result
}

func deviceCount() int {
	deviceMu.Lock()
	defer deviceMu.Unlock()
	return pruneDevicesLocked()
}
