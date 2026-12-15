package main

import (
	"os"
	"path/filepath"
	"strings"
)

// appRootOverride permite a las pruebas aislar los archivos de runtime.
var appRootOverride string

// getAppRoot devuelve la carpeta única de datos de Zap. Si el ejecutable ya
// está dentro de una carpeta llamada Zap (sin importar mayúsculas), se usa esa
// misma para no anidar Zap/Zap. En cualquier otro caso se usa una subcarpeta
// Zap junto al ejecutable.
func getAppRoot() string {
	if appRootOverride != "" {
		return appRootOverride
	}
	exe, err := os.Executable()
	if err != nil {
		if wd, err := os.Getwd(); err == nil {
			return wd
		}
		return "."
	}
	return resolveAppRoot(exe)
}

// resolveAppRoot calcula la raíz de datos a partir de la ruta del ejecutable.
func resolveAppRoot(exePath string) string {
	dir := filepath.Dir(exePath)
	if strings.EqualFold(filepath.Base(dir), "Zap") {
		return dir
	}
	return filepath.Join(dir, "Zap")
}

// appPath arma una ruta dentro de la carpeta raíz de runtime.
func appPath(elem ...string) string {
	return filepath.Join(append([]string{getAppRoot()}, elem...)...)
}

// Carpetas de runtime. Se resuelven una vez al arrancar a partir de la raíz.
var (
	shareDir    = appPath("Share")
	receivedDir = appPath("Received")
	pendingDir  = appPath("Pending")
	payloadsDir = appPath("payloads")
)
