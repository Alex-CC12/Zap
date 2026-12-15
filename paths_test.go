package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveAppRootNoAnidaZap(t *testing.T) {
	anidada := filepath.Join(t.TempDir(), "Zap")
	if got := resolveAppRoot(filepath.Join(anidada, "servidor.exe")); got != anidada {
		t.Errorf("dentro de Zap se esperaba %q, se obtuvo %q", anidada, got)
	}

	minúsculas := filepath.Join(t.TempDir(), "zap")
	if got := resolveAppRoot(filepath.Join(minúsculas, "servidor.exe")); got != minúsculas {
		t.Errorf("la comparación debe ignorar mayúsculas: %q", got)
	}
}

func TestResolveAppRootCreaSubcarpeta(t *testing.T) {
	base := t.TempDir()
	got := resolveAppRoot(filepath.Join(base, "servidor.exe"))
	if esperado := filepath.Join(base, "Zap"); got != esperado {
		t.Errorf("se esperaba %q, se obtuvo %q", esperado, got)
	}
}

func TestGetAppRootOverride(t *testing.T) {
	anterior := appRootOverride
	defer func() { appRootOverride = anterior }()

	dir := t.TempDir()
	appRootOverride = dir
	if got := getAppRoot(); got != dir {
		t.Errorf("se esperaba %q, se obtuvo %q", dir, got)
	}
	if got := appPath("Share"); got != filepath.Join(dir, "Share") {
		t.Errorf("appPath inesperado: %q", got)
	}
}

func TestArchivosDeRuntimeUsanLaRaiz(t *testing.T) {
	anterior := appRootOverride
	defer func() { appRootOverride = anterior }()

	dir := t.TempDir()
	appRootOverride = dir

	if got := configPath(); got != filepath.Join(dir, "config.json") {
		t.Errorf("configPath inesperado: %q", got)
	}
	if got := sharedFilePath(); got != filepath.Join(dir, "shared.json") {
		t.Errorf("sharedFilePath inesperado: %q", got)
	}

	initLog()
	t.Cleanup(func() {
		if logFile != nil {
			logFile.Close()
			logFile = nil
		}
	})
	if _, err := os.Stat(filepath.Join(dir, "zap.log")); err != nil {
		t.Errorf("no se creó zap.log en la raíz de datos: %v", err)
	}

	if err := saveConfig(Config{Port: 8099, MaxDevices: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Errorf("no se guardó config.json en la raíz de datos: %v", err)
	}
	if c, ok := loadConfig(); !ok || c.Port != 8099 || c.MaxDevices != 3 {
		t.Errorf("config inesperada: %+v ok=%t", c, ok)
	}
}
