package main

import (
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	shareSourceFolder   = "share"
	shareSourceExternal = "external"
	// pickerTimeout es el máximo que puede quedar abierto el selector nativo.
	pickerTimeout = 10 * time.Minute
)

// SharedItem es un archivo que el Host decidió exponer a los invitados.
// En modo "share" solo se guarda el nombre dentro de Share/; en modo
// "external" se guarda la ruta absoluta original (no se copia el archivo).
type SharedItem struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	File   string `json:"file"`
	Source string `json:"source"`
}

type sharedView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
}

type sharedCandidate struct {
	Name     string `json:"name"`
	ID       string `json:"id,omitempty"`
	Selected bool   `json:"selected"`
}

type guestFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

var (
	sharedMu           sync.Mutex
	sharedItems        []SharedItem
	shareEnabled       bool
	sharedLoaded       bool
	sharedFileOverride string
	pickerMu           sync.Mutex
	pickFilesFunc      = pickFiles
)

func sharedFilePath() string {
	if sharedFileOverride != "" {
		return sharedFileOverride
	}
	return appPath("shared.json")
}

func loadShared() {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	loadSharedLocked()
}

// loadSharedLocked carga shared.json. Si no existe o está corrupto, arranca
// sin archivos compartidos: nada se comparte por defecto.
func loadSharedLocked() {
	if sharedLoaded {
		return
	}
	sharedLoaded = true

	if data, err := os.ReadFile(sharedFilePath()); err == nil {
		var items []SharedItem
		if json.Unmarshal(data, &items) == nil {
			sharedItems = normalizeSharedItems(items)
			return
		}
		logf("shared.json inválido: se inicia sin archivos compartidos")
	}
	sharedItems = nil
}

func setShareEnabled(enabled bool) {
	sharedMu.Lock()
	shareEnabled = enabled
	sharedMu.Unlock()
}

func normalizeSharedItems(items []SharedItem) []SharedItem {
	out := make([]SharedItem, 0, len(items))
	ids := map[string]bool{}
	nombres := map[string]bool{}

	for _, it := range items {
		it.Source = strings.ToLower(strings.TrimSpace(it.Source))
		if it.Source != shareSourceFolder && it.Source != shareSourceExternal {
			continue
		}
		it.File = strings.TrimSpace(it.File)
		if it.File == "" {
			continue
		}
		if it.Source == shareSourceFolder {
			it.File = filepath.Base(it.File)
			if esNombreInvalido(it.File) {
				continue
			}
		}
		if it.ID == "" || ids[it.ID] {
			for {
				it.ID = randomHex(8)
				if !ids[it.ID] {
					break
				}
			}
		}
		ids[it.ID] = true

		it.Name = strings.TrimSpace(it.Name)
		if it.Name == "" {
			it.Name = filepath.Base(it.File)
		}
		it.Name = uniqueSharedName(nombres, it.Name)
		out = append(out, it)
	}
	return out
}

func saveSharedLocked() {
	data, err := json.MarshalIndent(sharedItems, "", "  ")
	if err != nil {
		logf("No se pudo preparar shared.json: %v", err)
		return
	}
	ruta := sharedFilePath()
	tmp := ruta + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		logf("No se pudo guardar shared.json: %v", err)
		return
	}
	if err := os.Rename(tmp, ruta); err != nil {
		os.Remove(tmp)
		logf("No se pudo guardar shared.json: %v", err)
	}
}

func esNombreInvalido(name string) bool {
	return name == "" || name == "." || name == ".." || name == string(filepath.Separator)
}

func newSharedIDLocked() string {
	for {
		id := randomHex(8)
		libre := true
		for _, it := range sharedItems {
			if it.ID == id {
				libre = false
				break
			}
		}
		if libre {
			return id
		}
	}
}

func uniqueSharedName(usados map[string]bool, name string) string {
	if !usados[name] {
		usados[name] = true
		return name
	}
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		candidato := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if !usados[candidato] {
			usados[candidato] = true
			return candidato
		}
	}
}

func splitPickerOutput(texto string) []string {
	texto = strings.ReplaceAll(texto, "\r\n", "\n")
	lineas := []string{}
	for _, linea := range strings.Split(texto, "\n") {
		linea = strings.TrimSpace(linea)
		if linea != "" {
			lineas = append(lineas, linea)
		}
	}
	return lineas
}

func shareFolderFiles() ([]string, error) {
	entries, err := os.ReadDir(shareDir)
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	return files, nil
}

func resolveSharedPath(it SharedItem) string {
	if it.Source == shareSourceFolder {
		return filepath.Join(shareDir, filepath.Base(it.File))
	}
	return filepath.Clean(it.File)
}

// addSharedPathLocked agrega un archivo a la lista. Devuelve added=false si
// ya estaba compartido (mismo origen y misma ruta).
func addSharedPathLocked(rawPath, source string) (SharedItem, bool, error) {
	// Si el archivo elegido con el selector ya está dentro de Share/, se trata
	// como archivo de la carpeta para no duplicarlo como externo.
	if source == shareSourceExternal {
		if abs, err := filepath.Abs(strings.TrimSpace(rawPath)); err == nil {
			if base, err := filepath.Abs(shareDir); err == nil {
				if rel, err := filepath.Rel(base, abs); err == nil &&
					rel != "." && rel != ".." &&
					!strings.HasPrefix(rel, ".."+string(filepath.Separator)) &&
					!filepath.IsAbs(rel) && filepath.Dir(rel) == "." {
					source = shareSourceFolder
					rawPath = filepath.Base(abs)
				}
			}
		}
	}

	var file, full string
	if source == shareSourceFolder {
		file = filepath.Base(strings.TrimSpace(rawPath))
		if esNombreInvalido(file) {
			return SharedItem{}, false, fmt.Errorf("nombre inválido")
		}
		full = filepath.Join(shareDir, file)
	} else {
		abs, err := filepath.Abs(strings.TrimSpace(rawPath))
		if err != nil {
			return SharedItem{}, false, err
		}
		file = filepath.Clean(abs)
		full = file
	}

	info, err := os.Stat(full)
	if err != nil {
		return SharedItem{}, false, err
	}
	if info.IsDir() {
		return SharedItem{}, false, fmt.Errorf("es una carpeta")
	}
	if !info.Mode().IsRegular() {
		return SharedItem{}, false, fmt.Errorf("no es un archivo regular")
	}

	for _, it := range sharedItems {
		if it.Source == source && it.File == file {
			return it, false, nil
		}
	}

	usados := make(map[string]bool, len(sharedItems))
	for _, it := range sharedItems {
		usados[it.Name] = true
	}
	item := SharedItem{
		ID:     newSharedIDLocked(),
		Name:   uniqueSharedName(usados, filepath.Base(full)),
		File:   file,
		Source: source,
	}
	sharedItems = append(sharedItems, item)
	saveSharedLocked()
	return item, true, nil
}

func selectShareFile(name string, selected bool) error {
	name = filepath.Base(strings.TrimSpace(name))
	if esNombreInvalido(name) {
		return fmt.Errorf("nombre inválido")
	}

	sharedMu.Lock()
	defer sharedMu.Unlock()
	loadSharedLocked()

	if selected {
		_, _, err := addSharedPathLocked(name, shareSourceFolder)
		return err
	}

	cambio := false
	out := sharedItems[:0]
	for _, it := range sharedItems {
		if it.Source == shareSourceFolder && it.File == name {
			cambio = true
			continue
		}
		out = append(out, it)
	}
	sharedItems = out
	if cambio {
		saveSharedLocked()
	}
	return nil
}

func removeSharedItem(id string) bool {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	loadSharedLocked()

	out := sharedItems[:0]
	removed := false
	for _, it := range sharedItems {
		if it.ID == id {
			removed = true
			continue
		}
		out = append(out, it)
	}
	sharedItems = out
	if removed {
		saveSharedLocked()
	}
	return removed
}

// handleShareList devuelve la selección actual y los archivos de Share/ para
// que el Host marque o desmarque cada uno. Solo se registra en hostOnly.
func handleShareList(w http.ResponseWriter, r *http.Request) {
	sharedMu.Lock()
	loadSharedLocked()

	items := make([]sharedView, 0, len(sharedItems))
	for _, it := range sharedItems {
		path := resolveSharedPath(it)
		_, err := os.Stat(path)
		items = append(items, sharedView{
			ID:     it.ID,
			Name:   it.Name,
			Source: it.Source,
			Path:   path,
			Exists: err == nil,
		})
	}

	archivos, _ := shareFolderFiles()
	seleccionados := map[string]SharedItem{}
	for _, it := range sharedItems {
		if it.Source == shareSourceFolder {
			seleccionados[it.File] = it
		}
	}
	candidates := make([]sharedCandidate, 0, len(archivos))
	for _, name := range archivos {
		c := sharedCandidate{Name: name}
		if it, ok := seleccionados[name]; ok {
			c.ID = it.ID
			c.Selected = true
		}
		candidates = append(candidates, c)
	}
	enabled := shareEnabled
	sharedMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items":      items,
		"candidates": candidates,
		"enabled":    enabled,
	})
}

func handleShareEnabled(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	r.ParseForm()
	enabled := formBool(r.FormValue("enabled"))
	setShareEnabled(enabled)
	if enabled {
		logf("[COMPARTIR] compartición de archivos activada")
	} else {
		logf("[COMPARTIR] compartición de archivos desactivada")
	}
	w.Write([]byte("OK"))
}

func handleShareToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	r.ParseForm()
	name := r.FormValue("name")
	selected := formBool(r.FormValue("selected"))
	if err := selectShareFile(name, selected); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if selected {
		logf("[COMPARTIDO] Share/%s", filepath.Base(name))
	} else {
		logf("[OCULTADO] Share/%s", filepath.Base(name))
	}
	w.Write([]byte("OK"))
}

func handleShareRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	r.ParseForm()
	id := r.FormValue("id")
	if id == "" {
		http.Error(w, "Falta el id", http.StatusBadRequest)
		return
	}
	if !removeSharedItem(id) {
		http.Error(w, "No encontrado", http.StatusNotFound)
		return
	}
	logf("[QUITADO] archivo compartido %s", id)
	w.Write([]byte("OK"))
}

func handleSharePick(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}
	if !pickerMu.TryLock() {
		http.Error(w, "Ya hay un selector de archivos abierto en la PC", http.StatusConflict)
		return
	}
	defer pickerMu.Unlock()

	paths, err := pickFilesFunc()
	if err != nil {
		logf("Selector de archivos: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	agregados := []sharedView{}
	omitidos := []string{}
	errores := []string{}

	sharedMu.Lock()
	loadSharedLocked()
	for _, path := range paths {
		item, added, err := addSharedPathLocked(path, shareSourceExternal)
		if err != nil {
			errores = append(errores, filepath.Base(path)+": "+err.Error())
			continue
		}
		if !added {
			omitidos = append(omitidos, item.Name)
			continue
		}
		agregados = append(agregados, sharedView{
			ID:     item.ID,
			Name:   item.Name,
			Source: item.Source,
			Path:   item.File,
			Exists: true,
		})
		logf("[COMPARTIDO] externo %s", item.File)
	}
	sharedMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"added":   agregados,
		"skipped": omitidos,
		"errors":  errores,
	})
}

// handleListShared es la vista del invitado: solo archivos seleccionados que
// todavía existan. No expone rutas ni datos internos.
func handleListShared(w http.ResponseWriter, r *http.Request) {
	sharedMu.Lock()
	loadSharedLocked()
	files := []guestFile{}
	if shareEnabled {
		for _, it := range sharedItems {
			if _, err := os.Stat(resolveSharedPath(it)); err != nil {
				continue
			}
			files = append(files, guestFile{ID: it.ID, Name: it.Name})
		}
	}
	sharedMu.Unlock()
	writeJSON(w, http.StatusOK, files)
}

func handleDownloadShared(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/download/"), "/")
	if id == "" || strings.Contains(id, "/") {
		http.NotFound(w, r)
		return
	}

	sharedMu.Lock()
	loadSharedLocked()
	var item SharedItem
	found := false
	if shareEnabled {
		for _, it := range sharedItems {
			if it.ID == id {
				item = it
				found = true
				break
			}
		}
	}
	sharedMu.Unlock()

	if !found {
		http.NotFound(w, r)
		return
	}

	path := resolveSharedPath(item)
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	if cd := mime.FormatMediaType("attachment", map[string]string{"filename": item.Name}); cd != "" {
		w.Header().Set("Content-Disposition", cd)
	}
	http.ServeFile(w, r, path)
}
