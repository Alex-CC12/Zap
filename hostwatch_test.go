package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func prepararHostWatch(t *testing.T) chan struct{} {
	t.Helper()

	hostMu.Lock()
	if hostStopTimer != nil {
		hostStopTimer.Stop()
		hostStopTimer = nil
	}
	hostTabs = map[string]time.Time{}
	hostSeen = false
	hostWatchOn = false
	hostMu.Unlock()

	viejoShutdown := hostShutdownFn
	viejoGrace := hostCloseGrace
	viejoStale := hostStaleGrace
	viejoTimeout := hostPageTimeout

	hostCloseGrace = 40 * time.Millisecond
	hostStaleGrace = 40 * time.Millisecond
	hostPageTimeout = time.Minute
	apagado := make(chan struct{}, 1)
	hostShutdownFn = func() { apagado <- struct{}{} }

	t.Cleanup(func() {
		hostMu.Lock()
		if hostStopTimer != nil {
			hostStopTimer.Stop()
			hostStopTimer = nil
		}
		hostTabs = map[string]time.Time{}
		hostSeen = false
		hostWatchOn = false
		hostMu.Unlock()
		hostShutdownFn = viejoShutdown
		hostCloseGrace = viejoGrace
		hostStaleGrace = viejoStale
		hostPageTimeout = viejoTimeout
	})

	return apagado
}

func esperarApagado(t *testing.T, apagado <-chan struct{}) {
	t.Helper()
	select {
	case <-apagado:
	case <-time.After(2 * time.Second):
		t.Fatal("el servidor no se apagó")
	}
}

func esperarSinApagado(t *testing.T, apagado <-chan struct{}, espera time.Duration) {
	t.Helper()
	select {
	case <-apagado:
		t.Fatal("el servidor se apagó antes de tiempo")
	case <-time.After(espera):
	}
}

func TestHostCloseApagaServidor(t *testing.T) {
	apagado := prepararHostWatch(t)
	resetHostWatch()

	hostPing("tab-1")
	hostClose("tab-1")
	esperarApagado(t, apagado)
}

func TestHostCloseConOtraPestanaAbiertaNoApaga(t *testing.T) {
	apagado := prepararHostWatch(t)
	resetHostWatch()

	hostPing("tab-1")
	hostPing("tab-2")
	hostClose("tab-1")
	esperarSinApagado(t, apagado, 150*time.Millisecond)

	hostClose("tab-2")
	esperarApagado(t, apagado)
}

func TestHostPingCancelaApagado(t *testing.T) {
	apagado := prepararHostWatch(t)
	resetHostWatch()

	hostPing("tab-1")
	hostClose("tab-1")
	time.Sleep(15 * time.Millisecond)
	hostPing("tab-2")
	esperarSinApagado(t, apagado, 200*time.Millisecond)
}

func TestHostWatchDeshabilitadoNoApaga(t *testing.T) {
	apagado := prepararHostWatch(t)
	resetHostWatch()

	hostPing("tab-1")
	disableHostWatch()
	hostClose("tab-1")
	hostPing("tab-2")

	hostMu.Lock()
	_, registrada := hostTabs["tab-2"]
	hostMu.Unlock()
	if registrada {
		t.Fatal("un ping registró una pestaña con el vigilante deshabilitado")
	}
	esperarSinApagado(t, apagado, 150*time.Millisecond)
}

func TestHostTickApagaSinLatidos(t *testing.T) {
	apagado := prepararHostWatch(t)
	resetHostWatch()

	hostPing("vieja")
	hostMu.Lock()
	hostTabs["vieja"] = time.Now().Add(-2 * hostPageTimeout)
	hostMu.Unlock()

	hostTick(time.Now())
	esperarApagado(t, apagado)
}

func TestHostTickNoApagaConPestanaViva(t *testing.T) {
	apagado := prepararHostWatch(t)
	resetHostWatch()

	hostPing("vieja")
	hostPing("viva")
	hostMu.Lock()
	hostTabs["vieja"] = time.Now().Add(-2 * hostPageTimeout)
	hostMu.Unlock()

	hostTick(time.Now())
	esperarSinApagado(t, apagado, 150*time.Millisecond)

	hostMu.Lock()
	_, viva := hostTabs["viva"]
	_, vieja := hostTabs["vieja"]
	hostMu.Unlock()
	if !viva || vieja {
		t.Fatalf("pestañas inesperadas: viva=%t vieja=%t", viva, vieja)
	}
}

func TestHostSinPanelNuncaApaga(t *testing.T) {
	apagado := prepararHostWatch(t)
	resetHostWatch()

	hostClose("desconocida")
	hostTick(time.Now())
	esperarSinApagado(t, apagado, 150*time.Millisecond)
}

func nuevaSolicitudHost(metodo, cuerpo string) *http.Request {
	req := httptest.NewRequest(metodo, "/api/host/ping", strings.NewReader(cuerpo))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	req.RemoteAddr = "127.0.0.1:5555"
	return req
}

func TestHostPingHandler(t *testing.T) {
	prepararHostWatch(t)
	resetHostWatch()

	rec := httptest.NewRecorder()
	hostOnly(handleHostPing)(rec, nuevaSolicitudHost(http.MethodPost, "id=tab-1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}

	hostMu.Lock()
	_, registrada := hostTabs["tab-1"]
	hostMu.Unlock()
	if !registrada {
		t.Fatal("el ping no registró la pestaña")
	}
}

func TestHostPingHandlerRechazaSinId(t *testing.T) {
	prepararHostWatch(t)
	resetHostWatch()

	rec := httptest.NewRecorder()
	hostOnly(handleHostPing)(rec, nuevaSolicitudHost(http.MethodPost, "id="))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}
}

func TestHostPingHandlerRechazaGet(t *testing.T) {
	prepararHostWatch(t)
	resetHostWatch()

	rec := httptest.NewRecorder()
	hostOnly(handleHostPing)(rec, nuevaSolicitudHost(http.MethodGet, ""))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}
}

func TestHostCloseHandlerApaga(t *testing.T) {
	apagado := prepararHostWatch(t)
	resetHostWatch()
	hostPing("tab-1")

	rec := httptest.NewRecorder()
	hostOnly(handleHostClose)(rec, nuevaSolicitudHost(http.MethodPost, "id=tab-1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}
	esperarApagado(t, apagado)
}

func TestHostEndpointsSoloLoopback(t *testing.T) {
	prepararHostWatch(t)
	resetHostWatch()

	req := nuevaSolicitudHost(http.MethodPost, "id=tab-1")
	req.RemoteAddr = "192.168.0.50:1234"
	rec := httptest.NewRecorder()
	hostOnly(handleHostPing)(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}

	hostMu.Lock()
	total := len(hostTabs)
	hostMu.Unlock()
	if total != 0 {
		t.Fatalf("se registraron pestañas desde la LAN: %d", total)
	}
}
