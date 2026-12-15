package main

import (
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const hostWatchEvery = 5 * time.Second

var (
	hostMu          sync.Mutex
	hostTabs        = map[string]time.Time{}
	hostSeen        bool
	hostWatchOn     bool
	hostStopTimer   *time.Timer
	hostPageTimeout = 2 * time.Minute
	hostCloseGrace  = 5 * time.Second
	hostStaleGrace  = 20 * time.Second
	hostShutdownFn  = shutdownFromHostClose
)

// resetHostWatch arma el vigilante al levantar el servidor de red. No se apaga
// nada hasta que el panel del Host se haya conectado al menos una vez.
func resetHostWatch() {
	hostMu.Lock()
	defer hostMu.Unlock()
	hostWatchOn = true
	hostSeen = false
	hostTabs = map[string]time.Time{}
	if hostStopTimer != nil {
		hostStopTimer.Stop()
		hostStopTimer = nil
	}
}

// disableHostWatch se usa cuando el Host elige "Dejar de Compartir": el panel
// se está yendo al setup y no debe apagar el proceso.
func disableHostWatch() {
	hostMu.Lock()
	defer hostMu.Unlock()
	hostWatchOn = false
	hostSeen = false
	hostTabs = map[string]time.Time{}
	if hostStopTimer != nil {
		hostStopTimer.Stop()
		hostStopTimer = nil
	}
}

func hostPing(id string) {
	if id == "" {
		return
	}

	hostMu.Lock()
	if !hostWatchOn {
		hostMu.Unlock()
		return
	}
	primeraVez := !hostSeen
	hostSeen = true
	now := time.Now()
	hostTabs[id] = now
	cancelo := false
	if hostStopTimer != nil {
		hostStopTimer.Stop()
		hostStopTimer = nil
		cancelo = true
	}
	pruneHostTabsLocked(now)
	hostMu.Unlock()

	if primeraVez {
		logf("[HOST] panel del Host conectado")
	}
	if cancelo {
		logf("[HOST] panel del Host reconectado; se cancela el apagado")
	}
}

func hostClose(id string) {
	if id == "" {
		return
	}

	hostMu.Lock()
	if !hostWatchOn {
		hostMu.Unlock()
		return
	}
	delete(hostTabs, id)
	pruneHostTabsLocked(time.Now())
	programar := hostSeen && len(hostTabs) == 0
	if programar {
		scheduleHostShutdownLocked(hostCloseGrace)
	}
	hostMu.Unlock()

	if programar {
		logf("[HOST] panel del Host cerrado; apagando en %s si no vuelve", hostCloseGrace)
	}
}

func pruneHostTabsLocked(now time.Time) {
	for id, visto := range hostTabs {
		if now.Sub(visto) > hostPageTimeout {
			delete(hostTabs, id)
		}
	}
}

func scheduleHostShutdownLocked(delay time.Duration) {
	if hostStopTimer != nil {
		hostStopTimer.Stop()
	}
	hostStopTimer = time.AfterFunc(delay, func() {
		hostMu.Lock()
		if !hostWatchOn || !hostSeen {
			hostMu.Unlock()
			return
		}
		pruneHostTabsLocked(time.Now())
		if len(hostTabs) > 0 {
			hostMu.Unlock()
			return
		}
		hostStopTimer = nil
		hostMu.Unlock()
		hostShutdownFn()
	})
}

// hostTick es el respaldo para navegadores que se cierran sin avisar (crash o
// cierre forzado): si ninguna pestaña dio señales durante hostPageTimeout,
// programa el apagado.
func hostTick(now time.Time) {
	hostMu.Lock()
	if !hostWatchOn || !hostSeen {
		hostMu.Unlock()
		return
	}
	pruneHostTabsLocked(now)
	programar := len(hostTabs) == 0 && hostStopTimer == nil
	if programar {
		scheduleHostShutdownLocked(hostStaleGrace)
	}
	hostMu.Unlock()

	if programar {
		logf("[HOST] sin señales del panel del Host; apagando si no vuelve")
	}
}

func startHostWatchdog() {
	go func() {
		ticker := time.NewTicker(hostWatchEvery)
		defer ticker.Stop()
		for now := range ticker.C {
			hostTick(now)
		}
	}()
}

func shutdownFromHostClose() {
	logf("[CIERRE] Se cerró la ventana del Host; apagando el servidor")
	if logFile != nil {
		logFile.Sync()
	}
	os.Exit(0)
}

func handleHostPing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	if id == "" {
		http.Error(w, "Falta el id", http.StatusBadRequest)
		return
	}
	hostPing(id)
	w.Write([]byte("OK"))
}

func handleHostClose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	id := strings.TrimSpace(r.FormValue("id"))
	if id == "" {
		http.Error(w, "Falta el id", http.StatusBadRequest)
		return
	}
	hostClose(id)
	w.Write([]byte("OK"))
}
