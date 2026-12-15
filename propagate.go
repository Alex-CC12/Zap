package main

import (
	"fmt"
	"net/http"
	"os"
	"runtime"
)

// serveMeta expone el SO del Host al invitado (/api/info es solo localhost).
func serveMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"goos": runtime.GOOS})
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
