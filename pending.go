package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

const pendingTimeout = 60 * time.Second

type PendingRequest struct {
	ID         string    `json:"id"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	IP         string    `json:"ip"`
	Filename   string    `json:"filename"`
	Size       int64     `json:"size"`
	Age        int       `json:"age"`
	Status     string    `json:"status"`
	SavedName  string    `json:"saved_name"`
	Created    time.Time `json:"-"`
	Staged     string    `json:"-"`
}

var (
	pendingMu sync.Mutex
	pending   = map[string]*PendingRequest{}
)

// clearPending descarta las solicitudes y limpia el directorio de espera.
func clearPending() {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	for _, pr := range pending {
		if pr.Staged != "" {
			os.Remove(pr.Staged)
		}
	}
	pending = map[string]*PendingRequest{}
	os.RemoveAll(pendingDir)
	os.MkdirAll(pendingDir, os.ModePerm)
}

func addPending(pr *PendingRequest) {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	pending[pr.ID] = pr
}

func getPendingStatus(id string) (string, string, bool) {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	pr, ok := pending[id]
	if !ok {
		return "", "", false
	}
	return pr.Status, pr.SavedName, true
}

func listPending() []PendingRequest {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	pruneExpiredLocked()

	now := time.Now()
	result := make([]PendingRequest, 0, len(pending))
	for _, pr := range pending {
		if pr.Status != "pending" {
			continue
		}
		v := *pr
		v.Age = int(now.Sub(pr.Created).Seconds())
		result = append(result, v)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Created.Before(result[j].Created)
	})
	return result
}

func rejectLocked(pr *PendingRequest) {
	if pr.Status != "pending" {
		return
	}
	if pr.Staged != "" {
		os.Remove(pr.Staged)
		pr.Staged = ""
	}
	pr.Status = "rejected"
	logf("[RECHAZADO] %s de %s", pr.Filename, pr.DeviceName)
}

func deleteLocked(pr *PendingRequest, accept bool) (string, error) {
	if pr.Status != "pending" {
		return pr.Status, nil
	}
	if !accept {
		rejectLocked(pr)
		return pr.Status, nil
	}
	if pr.Staged == "" {
		return "", fmt.Errorf("archivo temporal no disponible")
	}

	src, err := os.Open(pr.Staged)
	if err != nil {
		return "", err
	}
	dst, finalName, err := createUniqueFile(receivedDir, pr.Filename)
	if err != nil {
		src.Close()
		return "", err
	}
	_, err = io.Copy(dst, src)
	dst.Close()
	src.Close()
	if err != nil {
		return "", err
	}

	os.Remove(pr.Staged)
	pr.Staged = ""
	pr.Status = "accepted"
	pr.SavedName = finalName
	logf("[ACEPTADO] %s de %s → %s", pr.Filename, pr.DeviceName, finalName)
	return pr.Status, nil
}

func pruneExpiredLocked() {
	now := time.Now()
	for _, pr := range pending {
		if pr.Status == "pending" && now.Sub(pr.Created) > pendingTimeout {
			rejectLocked(pr)
		}
	}
}

func decidePending(id string, accept bool) (string, error) {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	pr, ok := pending[id]
	if !ok {
		return "", fmt.Errorf("solicitud no encontrada")
	}
	return deleteLocked(pr, accept)
}

func decideAllPending(accept bool) (int, int) {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	pruneExpiredLocked()

	aceptados, rechazados := 0, 0
	for _, pr := range pending {
		if pr.Status != "pending" {
			continue
		}
		if _, err := deleteLocked(pr, accept); err != nil {
			logf("No se pudo resolver %s: %v", pr.ID, err)
			if accept {
				rechazados++
			}
			continue
		}
		if accept {
			aceptados++
		} else {
			rechazados++
		}
	}
	return aceptados, rechazados
}

func schedulePendingTimeout(id string) {
	time.AfterFunc(pendingTimeout, func() {
		decidePending(id, false)
	})
}

// handleUploadStatus informa al invitado del resultado de su solicitud.
func handleUploadStatus(w http.ResponseWriter, r *http.Request) {
	status, saved, ok := getPendingStatus(r.URL.Query().Get("id"))
	if !ok {
		http.Error(w, "Solicitud no encontrada", http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]string{"status": status, "saved": saved})
}

func writePendingAccepted(w http.ResponseWriter, id string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	fmt.Fprintf(w, "{\"id\":%q,\"status\":\"pending\"}\n", id)
}
