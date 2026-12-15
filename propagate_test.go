package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
)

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

func TestServePropagate(t *testing.T) {
	rec := httptest.NewRecorder()
	servePropagate(rec, httptest.NewRequest("GET", "/api/propagate", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}
	if rec.Body.Len() == 0 {
		t.Error("el binario servido no debería estar vacío")
	}
	esperado := "zap-" + runtime.GOOS
	if runtime.GOOS == "windows" {
		esperado += ".exe"
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, `attachment; filename="`+esperado+`"`) {
		t.Errorf("Content-Disposition inesperado: %q", cd)
	}
}
