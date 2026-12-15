package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func prepararShareTest(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	viejoShare := shareDir
	shareDir = dir
	sharedFileOverride = filepath.Join(t.TempDir(), "shared.json")

	sharedMu.Lock()
	sharedItems = nil
	shareEnabled = false
	sharedLoaded = false
	sharedMu.Unlock()

	t.Cleanup(func() {
		shareDir = viejoShare
		sharedFileOverride = ""
		sharedMu.Lock()
		sharedItems = nil
		shareEnabled = false
		sharedLoaded = false
		sharedMu.Unlock()
	})
	return dir
}

func itemsSnapshot() []SharedItem {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	copia := make([]SharedItem, len(sharedItems))
	copy(copia, sharedItems)
	return copia
}

func TestListaYDescargaCompartida(t *testing.T) {
	dir := prepararShareTest(t)
	if err := os.WriteFile(filepath.Join(dir, "hola.txt"), []byte("contenido"), 0644); err != nil {
		t.Fatal(err)
	}

	loadShared() // sin selección previa: no importa automáticamente Share/
	setShareEnabled(true)
	if err := selectShareFile("hola.txt", true); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	handleListShared(rec, httptest.NewRequest("GET", "/api/files", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}
	var files []guestFile
	if err := json.Unmarshal(rec.Body.Bytes(), &files); err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != "hola.txt" || files[0].ID == "" {
		t.Fatalf("lista inesperada: %+v", files)
	}

	rec = httptest.NewRecorder()
	handleDownloadShared(rec, httptest.NewRequest("GET", "/download/"+files[0].ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("descarga: estado %d", rec.Code)
	}
	if rec.Body.String() != "contenido" {
		t.Errorf("contenido inesperado: %q", rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "hola.txt") {
		t.Errorf("Content-Disposition inesperado: %q", cd)
	}
}

func TestSoloSeleccionadosVisibles(t *testing.T) {
	dir := prepararShareTest(t)
	os.WriteFile(filepath.Join(dir, "uno.txt"), []byte("1"), 0644)
	os.WriteFile(filepath.Join(dir, "dos.txt"), []byte("2"), 0644)

	loadShared()
	setShareEnabled(true)
	if err := selectShareFile("uno.txt", true); err != nil {
		t.Fatal(err)
	}
	if err := selectShareFile("dos.txt", true); err != nil {
		t.Fatal(err)
	}
	if err := selectShareFile("uno.txt", false); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	handleListShared(rec, httptest.NewRequest("GET", "/api/files", nil))
	var files []guestFile
	json.Unmarshal(rec.Body.Bytes(), &files)
	if len(files) != 1 || files[0].Name != "dos.txt" {
		t.Fatalf("solo debía quedar dos.txt: %+v", files)
	}

	if err := selectShareFile("uno.txt", true); err != nil {
		t.Fatal(err)
	}
	if err := selectShareFile("no-existe.txt", true); err == nil {
		t.Error("compartir un archivo inexistente debía fallar")
	}
	if err := selectShareFile("..", true); err == nil {
		t.Error("un nombre inválido debía fallar")
	}
}

func TestExternoSeSirveYSeQuita(t *testing.T) {
	prepararShareTest(t)
	extDir := t.TempDir()
	path := filepath.Join(extDir, "externo.bin")
	if err := os.WriteFile(path, []byte("externo"), 0644); err != nil {
		t.Fatal(err)
	}

	sharedMu.Lock()
	loadSharedLocked()
	item, added, err := addSharedPathLocked(path, shareSourceExternal)
	sharedMu.Unlock()
	if err != nil || !added {
		t.Fatalf("no se agregó: added=%t err=%v", added, err)
	}
	setShareEnabled(true)

	rec := httptest.NewRecorder()
	handleDownloadShared(rec, httptest.NewRequest("GET", "/download/"+item.ID, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "externo" {
		t.Fatalf("descarga externa: estado %d cuerpo %q", rec.Code, rec.Body.String())
	}

	if !removeSharedItem(item.ID) {
		t.Fatal("no se pudo quitar el archivo")
	}
	rec = httptest.NewRecorder()
	handleDownloadShared(rec, httptest.NewRequest("GET", "/download/"+item.ID, nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("tras quitarlo se esperaba 404, se obtuvo %d", rec.Code)
	}
}

func TestExternoNombreUnico(t *testing.T) {
	prepararShareTest(t)
	sharedMu.Lock()
	loadSharedLocked()
	sharedMu.Unlock()

	d1, d2 := t.TempDir(), t.TempDir()
	p1, p2 := filepath.Join(d1, "foto.jpg"), filepath.Join(d2, "foto.jpg")
	os.WriteFile(p1, []byte("1"), 0644)
	os.WriteFile(p2, []byte("2"), 0644)

	sharedMu.Lock()
	a, _, err1 := addSharedPathLocked(p1, shareSourceExternal)
	b, _, err2 := addSharedPathLocked(p2, shareSourceExternal)
	sharedMu.Unlock()
	if err1 != nil || err2 != nil {
		t.Fatalf("errores: %v %v", err1, err2)
	}
	if a.Name == b.Name {
		t.Errorf("los nombres deberían ser únicos: %q y %q", a.Name, b.Name)
	}
}

func TestDescargaRechazaIDNoCompartido(t *testing.T) {
	prepararShareTest(t)
	setShareEnabled(true)
	for _, ruta := range []string{"/download/", "/download/abcdef", "/download/a/b", "/download/../config.json"} {
		rec := httptest.NewRecorder()
		handleDownloadShared(rec, httptest.NewRequest("GET", ruta, nil))
		if rec.Code == http.StatusOK {
			t.Errorf("%s no debía servir nada", ruta)
		}
	}
}

func TestPersistenciaSeleccion(t *testing.T) {
	dir := prepararShareTest(t)
	os.WriteFile(filepath.Join(dir, "persistente.txt"), []byte("x"), 0644)
	loadShared()
	if err := selectShareFile("persistente.txt", true); err != nil {
		t.Fatal(err)
	}

	extDir := t.TempDir()
	ext := filepath.Join(extDir, "externo.txt")
	os.WriteFile(ext, []byte("e"), 0644)

	sharedMu.Lock()
	_, _, err := addSharedPathLocked(ext, shareSourceExternal)
	sharedMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}

	// Simula reinicio: se pierde la lista en memoria y se vuelve a leer el JSON.
	sharedMu.Lock()
	sharedItems = nil
	sharedLoaded = false
	sharedMu.Unlock()
	loadShared()

	items := itemsSnapshot()
	if len(items) != 2 {
		t.Fatalf("se esperaban 2 archivos tras recargar: %+v", items)
	}
	nombres := map[string]bool{}
	for _, it := range items {
		nombres[it.Name] = true
	}
	if !nombres["persistente.txt"] || !nombres["externo.txt"] {
		t.Errorf("faltan archivos tras recargar: %+v", items)
	}
}

func TestPickerAgregaExternos(t *testing.T) {
	prepararShareTest(t)
	extDir := t.TempDir()
	path := filepath.Join(extDir, "elegido.txt")
	if err := os.WriteFile(path, []byte("e"), 0644); err != nil {
		t.Fatal(err)
	}

	viejo := pickFilesFunc
	pickFilesFunc = func() ([]string, error) { return []string{path}, nil }
	t.Cleanup(func() { pickFilesFunc = viejo })

	var res struct {
		Added   []sharedView `json:"added"`
		Skipped []string     `json:"skipped"`
		Errors  []string     `json:"errors"`
	}

	rec := httptest.NewRecorder()
	handleSharePick(rec, httptest.NewRequest("POST", "/api/share/pick", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado inesperado: %d (%s)", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 1 || res.Added[0].Name != "elegido.txt" {
		t.Fatalf("agregados inesperados: %+v", res)
	}

	rec = httptest.NewRecorder()
	handleSharePick(rec, httptest.NewRequest("POST", "/api/share/pick", nil))
	json.Unmarshal(rec.Body.Bytes(), &res)
	if len(res.Skipped) != 1 {
		t.Errorf("la segunda vez debía omitirse: %+v", res)
	}
}

func TestPickerDentroDeShareNoDuplica(t *testing.T) {
	dir := prepararShareTest(t)
	path := filepath.Join(dir, "interno.txt")
	if err := os.WriteFile(path, []byte("i"), 0644); err != nil {
		t.Fatal(err)
	}
	loadShared()

	viejo := pickFilesFunc
	pickFilesFunc = func() ([]string, error) { return []string{path}, nil }
	t.Cleanup(func() { pickFilesFunc = viejo })

	var res struct {
		Added   []sharedView `json:"added"`
		Skipped []string     `json:"skipped"`
	}
	rec := httptest.NewRecorder()
	handleSharePick(rec, httptest.NewRequest("POST", "/api/share/pick", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("estado inesperado: %d", rec.Code)
	}
	json.Unmarshal(rec.Body.Bytes(), &res)
	if len(res.Added) != 1 || res.Added[0].Source != shareSourceFolder {
		t.Errorf("el archivo interno debía agregarse como Share/: %+v", res)
	}
	res = struct {
		Added   []sharedView `json:"added"`
		Skipped []string     `json:"skipped"`
	}{}
	rec = httptest.NewRecorder()
	handleSharePick(rec, httptest.NewRequest("POST", "/api/share/pick", nil))
	json.Unmarshal(rec.Body.Bytes(), &res)
	if len(res.Added) != 0 || len(res.Skipped) != 1 {
		t.Errorf("no debía duplicarse: %+v", res)
	}
	if items := itemsSnapshot(); len(items) != 1 || items[0].Source != shareSourceFolder {
		t.Errorf("lista inesperada: %+v", items)
	}
}

func TestDescargaNombreUnicode(t *testing.T) {
	dir := prepararShareTest(t)
	nombre := "ñandú final.txt"
	if err := os.WriteFile(filepath.Join(dir, nombre), []byte("unicode"), 0644); err != nil {
		t.Fatal(err)
	}
	loadShared()
	if err := selectShareFile(nombre, true); err != nil {
		t.Fatal(err)
	}
	setShareEnabled(true)
	items := itemsSnapshot()
	if len(items) != 1 {
		t.Fatalf("items inesperados: %+v", items)
	}

	rec := httptest.NewRecorder()
	handleDownloadShared(rec, httptest.NewRequest("GET", "/download/"+items[0].ID, nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "unicode" {
		t.Fatalf("descarga: estado %d cuerpo %q", rec.Code, rec.Body.String())
	}
	cd := rec.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "filename*=utf-8''") {
		t.Errorf("se esperaba filename* UTF-8, se obtuvo %q", cd)
	}
}

func TestArchivoDesaparecidoNoSeLista(t *testing.T) {
	dir := prepararShareTest(t)
	ruta := filepath.Join(dir, "efimero.txt")
	os.WriteFile(ruta, []byte("x"), 0644)
	loadShared()
	if err := selectShareFile("efimero.txt", true); err != nil {
		t.Fatal(err)
	}
	setShareEnabled(true)
	os.Remove(ruta)

	rec := httptest.NewRecorder()
	handleListShared(rec, httptest.NewRequest("GET", "/api/files", nil))
	var files []guestFile
	json.Unmarshal(rec.Body.Bytes(), &files)
	if len(files) != 0 {
		t.Errorf("un archivo borrado no debía listarse: %+v", files)
	}

	// El Host sí debe seguir viéndolo para poder quitarlo de la lista.
	rec = httptest.NewRecorder()
	handleShareList(rec, httptest.NewRequest("GET", "/api/share", nil))
	var data struct {
		Items []sharedView `json:"items"`
	}
	json.Unmarshal(rec.Body.Bytes(), &data)
	if len(data.Items) != 1 || data.Items[0].Exists {
		t.Errorf("se esperaba un item marcado como inexistente: %+v", data.Items)
	}
}

func TestCompartirDesactivadoPorDefecto(t *testing.T) {
	dir := prepararShareTest(t)
	if err := os.WriteFile(filepath.Join(dir, "auto.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	loadShared()
	if items := itemsSnapshot(); len(items) != 0 {
		t.Fatalf("no se debía importar Share/ automáticamente: %+v", items)
	}
	if err := selectShareFile("auto.txt", true); err != nil {
		t.Fatal(err)
	}
	items := itemsSnapshot()
	if len(items) != 1 {
		t.Fatalf("items inesperados: %+v", items)
	}

	// Desactivado: no se lista ni se descarga aunque haya archivos seleccionados.
	rec := httptest.NewRecorder()
	handleListShared(rec, httptest.NewRequest("GET", "/api/files", nil))
	var files []guestFile
	json.Unmarshal(rec.Body.Bytes(), &files)
	if len(files) != 0 {
		t.Fatalf("desactivado no debía listar: %+v", files)
	}
	rec = httptest.NewRecorder()
	handleDownloadShared(rec, httptest.NewRequest("GET", "/download/"+items[0].ID, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("desactivado no debía descargar: %d", rec.Code)
	}

	activar := func(v string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/share/enabled", strings.NewReader("enabled="+v))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r := httptest.NewRecorder()
		handleShareEnabled(r, req)
		if r.Code != http.StatusOK {
			t.Fatalf("cambiar enabled: %d", r.Code)
		}
	}

	activar("1")
	rec = httptest.NewRecorder()
	handleListShared(rec, httptest.NewRequest("GET", "/api/files", nil))
	json.Unmarshal(rec.Body.Bytes(), &files)
	if len(files) != 1 || files[0].Name != "auto.txt" {
		t.Fatalf("activado debía listar: %+v", files)
	}
	rec = httptest.NewRecorder()
	handleDownloadShared(rec, httptest.NewRequest("GET", "/download/"+items[0].ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("activado debía descargar: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	handleShareList(rec, httptest.NewRequest("GET", "/api/share", nil))
	var data struct {
		Enabled bool         `json:"enabled"`
		Items   []sharedView `json:"items"`
	}
	json.Unmarshal(rec.Body.Bytes(), &data)
	if !data.Enabled || len(data.Items) != 1 {
		t.Fatalf("share list inesperada: %+v", data)
	}

	activar("0")
	rec = httptest.NewRecorder()
	handleListShared(rec, httptest.NewRequest("GET", "/api/files", nil))
	files = nil
	json.Unmarshal(rec.Body.Bytes(), &files)
	if len(files) != 0 {
		t.Fatalf("al desactivar no debía listar: %+v", files)
	}
	rec = httptest.NewRecorder()
	handleDownloadShared(rec, httptest.NewRequest("GET", "/download/"+items[0].ID, nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("al desactivar no debía descargar: %d", rec.Code)
	}

	// Un reinicio de sesión vuelve a dejar la compartición desactivada.
	if err := selectShareFile("auto.txt", true); err != nil {
		t.Fatal(err)
	}
	activar("1")
	viejoPending := pendingDir
	pendingDir = filepath.Join(t.TempDir(), "Pending")
	t.Cleanup(func() { pendingDir = viejoPending })
	initSession()
	sharedMu.Lock()
	habilitado := shareEnabled
	sharedMu.Unlock()
	if habilitado {
		t.Fatal("initSession debía desactivar la compartición")
	}
}
