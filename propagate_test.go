package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func usarPayloadsTemporales(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "payloads")
	anterior := payloadsDir
	payloadsDir = dir
	t.Cleanup(func() { payloadsDir = anterior })
	ensurePayloadsDir()
	return dir
}

func TestServeMeta(t *testing.T) {
	rec := httptest.NewRecorder()
	serveMeta(rec, httptest.NewRequest("GET", "/api/meta", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}
	var meta map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
		t.Fatal(err)
	}
	if meta["goos"] != runtime.GOOS {
		t.Errorf("se esperaba %q, se obtuvo %q", runtime.GOOS, meta["goos"])
	}
}

func TestListPayloadsVacio(t *testing.T) {
	usarPayloadsTemporales(t)
	rec := httptest.NewRecorder()
	listPayloads(rec, httptest.NewRequest("GET", "/api/payloads", nil))
	if strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("se esperaba [], se obtuvo %q", rec.Body.String())
	}
}

func TestServePayloadRechazaTraversal(t *testing.T) {
	usarPayloadsTemporales(t)
	rec := httptest.NewRecorder()
	servePayload(rec, httptest.NewRequest("GET", "/api/payloads/..", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("se esperaba 400, se obtuvo %d", rec.Code)
	}
}
