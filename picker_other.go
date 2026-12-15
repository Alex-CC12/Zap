//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const pickerTimeout = 10 * time.Minute

func pickFiles() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), pickerTimeout)
	defer cancel()

	if runtime.GOOS == "darwin" {
		return pickFilesMac(ctx)
	}
	return pickFilesLinux(ctx)
}

func pickFilesMac(ctx context.Context) ([]string, error) {
	const script = `set fs to choose file with multiple selections allowed
set salida to ""
repeat with f in fs
  set salida to salida & POSIX path of f & linefeed
end repeat
return salida`

	out, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("el selector de archivos estuvo abierto demasiado tiempo")
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) && strings.Contains(string(ee.Stderr), "-128") {
			return nil, nil // cancelado por el usuario
		}
		return nil, fmt.Errorf("no se pudo abrir el selector: %v", err)
	}
	return splitPickerOutput(string(out)), nil
}

func pickFilesLinux(ctx context.Context) ([]string, error) {
	intentos := []struct {
		nombre string
		args   []string
	}{
		{"zenity", []string{"--file-selection", "--multiple", "--separator=\n", "--title=Elegir archivos para compartir"}},
		{"kdialog", []string{"--getopenfilename", "--multiple", "--separate-output", "."}},
	}

	for _, intento := range intentos {
		out, err := exec.CommandContext(ctx, intento.nombre, intento.args...).Output()
		if err == nil {
			return splitPickerOutput(string(out)), nil
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			// zenity/kdialog devuelven 1 cuando el usuario cancela.
			return nil, nil
		}
	}

	if ctx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("el selector de archivos estuvo abierto demasiado tiempo")
	}
	return nil, fmt.Errorf("no se encontró zenity ni kdialog para abrir el selector")
}
