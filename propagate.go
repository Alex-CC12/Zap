package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

var payloadsDir = "./payloads"

func ensurePayloadsDir() {
	os.MkdirAll(payloadsDir, os.ModePerm)
}

// serveMeta expone el SO del Host al invitado (/api/info es solo localhost).
func serveMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"goos": runtime.GOOS})
}

// servePropagate sirve el mismo binario que está corriendo.
func servePropagate(w http.ResponseWriter, r *http.Request) {
	exe, err := os.Executable()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	nombre := "zap-" + runtime.GOOS
	if runtime.GOOS == "windows" {
		nombre += ".exe"
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", nombre))
	http.ServeFile(w, r, exe)
}

func listPayloads(w http.ResponseWriter, r *http.Request) {
	entries, err := os.ReadDir(payloadsDir)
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

func servePayload(w http.ResponseWriter, r *http.Request) {
	nombre := filepath.Base(strings.TrimPrefix(r.URL.Path, "/api/payloads/"))
	if nombre == "." || nombre == ".." || nombre == "" || nombre == string(filepath.Separator) {
		http.Error(w, "Nombre inválido", http.StatusBadRequest)
		return
	}
	ruta := filepath.Join(payloadsDir, nombre)
	info, err := os.Stat(ruta)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", nombre))
	http.ServeFile(w, r, ruta)
}
