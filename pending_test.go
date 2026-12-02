package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func usarDirTemporales(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	recv := filepath.Join(base, "Received")
	pend := filepath.Join(base, "Pending")
	os.MkdirAll(recv, 0755)
	os.MkdirAll(pend, 0755)

	oldRecv, oldPend := receivedDir, pendingDir
	receivedDir, pendingDir = recv, pend
	t.Cleanup(func() {
		receivedDir, pendingDir = oldRecv, oldPend
		pending = map[string]*PendingRequest{}
	})
	return recv, pend
}

func nuevaSolicitud(t *testing.T, id, nombre string, pend string) *PendingRequest {
	t.Helper()
	staged := filepath.Join(pend, nombre)
	if err := os.WriteFile(staged, []byte("contenido de "+nombre), 0644); err != nil {
		t.Fatal(err)
	}
	pr := &PendingRequest{
		ID:         id,
		DeviceName: "Android",
		Filename:   nombre,
		Created:    time.Now(),
		Status:     "pending",
		Staged:     staged,
	}
	addPending(pr)
	return pr
}

func TestDecisionAceptar(t *testing.T) {
	recv, pend := usarDirTemporales(t)
	nuevaSolicitud(t, "id-aceptar", "foto.txt", pend)

	status, err := decidePending("id-aceptar", true)
	if err != nil {
		t.Fatal(err)
	}
	if status != "accepted" {
		t.Fatalf("se esperaba accepted, se obtuvo %s", status)
	}
	data, err := os.ReadFile(filepath.Join(recv, "foto.txt"))
	if err != nil {
		t.Fatalf("no se guardó el archivo aceptado: %v", err)
	}
	if string(data) != "contenido de foto.txt" {
		t.Fatalf("contenido inesperado: %q", data)
	}
	if _, err := os.Stat(filepath.Join(pend, "foto.txt")); !os.IsNotExist(err) {
		t.Error("el archivo temporal no se borró")
	}
}

func TestDecisionRechazar(t *testing.T) {
	recv, pend := usarDirTemporales(t)
	nuevaSolicitud(t, "id-rechazar", "video.mp4", pend)

	status, err := decidePending("id-rechazar", false)
	if err != nil {
		t.Fatal(err)
	}
	if status != "rejected" {
		t.Fatalf("se esperaba rejected, se obtuvo %s", status)
	}
	if _, err := os.Stat(filepath.Join(recv, "video.mp4")); !os.IsNotExist(err) {
		t.Error("un archivo rechazado no debe llegar a Received")
	}
	if _, err := os.Stat(filepath.Join(pend, "video.mp4")); !os.IsNotExist(err) {
		t.Error("el archivo rechazado no se borró de Pending")
	}
}

func TestTimeoutRechazaAutomaticamente(t *testing.T) {
	_, pend := usarDirTemporales(t)
	pr := nuevaSolicitud(t, "id-viejo", "viejo.txt", pend)
	pr.Created = time.Now().Add(-pendingTimeout - time.Second)

	listPending()
	status, _, _ := getPendingStatus("id-viejo")
	if status != "rejected" {
		t.Fatalf("se esperaba rejected por timeout, se obtuvo %s", status)
	}
}

func TestConfianzaSeReseteaAlIniciarSesion(t *testing.T) {
	usarDirTemporales(t)
	setTrusted("disp-1", true)
	if !isTrusted("disp-1") {
		t.Fatal("el dispositivo debería ser confiable")
	}
	initSession()
	if isTrusted("disp-1") {
		t.Error("la confianza no debe sobrevivir al inicio de sesión")
	}
}
