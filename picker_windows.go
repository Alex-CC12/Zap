//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const pickerTimeout = 10 * time.Minute

// pickFiles abre el selector nativo de Windows en la PC del Host. Escribe las
// rutas elegidas en un archivo temporal UTF-8 para no depender de la consola
// (el programa se compila con -H windowsgui y no tiene stdout visible).
func pickFiles() ([]string, error) {
	tmp, err := os.CreateTemp("", "zap-pick-*.txt")
	if err != nil {
		return nil, err
	}
	outPath := tmp.Name()
	tmp.Close()
	defer os.Remove(outPath)

	const script = `Add-Type -AssemblyName System.Windows.Forms
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class ZapPicker {
    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    static extern IntPtr FindWindow(string lpClassName, string lpWindowName);
    [DllImport("user32.dll")]
    static extern bool SetWindowPos(IntPtr hWnd, IntPtr hWndInsertAfter, int X, int Y, int cx, int cy, uint uFlags);
    [DllImport("user32.dll")]
    static extern bool SetForegroundWindow(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool BringWindowToTop(IntPtr hWnd);
    [DllImport("user32.dll")]
    static extern bool ShowWindow(IntPtr hWnd, int nCmdShow);
    [DllImport("user32.dll")]
    static extern IntPtr GetForegroundWindow();
    [DllImport("user32.dll")]
    static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint processId);
    [DllImport("user32.dll")]
    static extern bool AttachThreadInput(uint idAttach, uint idAttachTo, bool fAttach);
    [DllImport("kernel32.dll")]
    static extern uint GetCurrentThreadId();

    const uint SWP_NOSIZE = 0x0001;
    const uint SWP_NOMOVE = 0x0002;
    const uint SWP_SHOWWINDOW = 0x0040;
    static readonly IntPtr HWND_TOPMOST = new IntPtr(-1);

    public static bool ForceFront(string title) {
        IntPtr h = FindWindow(null, title);
        if (h == IntPtr.Zero) return false;
        ShowWindow(h, 9);
        SetWindowPos(h, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOSIZE | SWP_NOMOVE | SWP_SHOWWINDOW);
        uint processId = 0;
        uint foregroundThread = 0;
        IntPtr foreground = GetForegroundWindow();
        if (foreground != IntPtr.Zero) {
            foregroundThread = GetWindowThreadProcessId(foreground, out processId);
        }
        uint currentThread = GetCurrentThreadId();
        bool attached = false;
        if (foregroundThread != 0 && foregroundThread != currentThread) {
            attached = AttachThreadInput(currentThread, foregroundThread, true);
        }
        BringWindowToTop(h);
        SetForegroundWindow(h);
        if (attached) AttachThreadInput(currentThread, foregroundThread, false);
        return GetForegroundWindow() == h;
    }
}
'@
$d = New-Object System.Windows.Forms.OpenFileDialog
$d.Title = 'Elegir archivos para compartir'
$d.Multiselect = $true
$d.CheckFileExists = $true
$d.RestoreDirectory = $true
$script:zapIntentos = 0
$script:zapTimer = New-Object System.Windows.Forms.Timer
$script:zapTimer.Interval = 200
$script:zapTimer.Add_Tick({
  $script:zapIntentos++
  if ([ZapPicker]::ForceFront('Elegir archivos para compartir') -or $script:zapIntentos -ge 50) {
    $script:zapTimer.Stop()
  }
})
$script:zapTimer.Start()
if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) {
  [System.IO.File]::WriteAllLines($env:ZAP_PICK_OUT, $d.FileNames, (New-Object System.Text.UTF8Encoding($false)))
} else {
  [System.IO.File]::WriteAllText($env:ZAP_PICK_OUT, '', (New-Object System.Text.UTF8Encoding($false)))
}
$script:zapTimer.Dispose()`

	ctx, cancel := context.WithTimeout(context.Background(), pickerTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-STA", "-Command", script)
	cmd.Env = append(os.Environ(), "ZAP_PICK_OUT="+outPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var stderr strings.Builder
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("el selector de archivos estuvo abierto demasiado tiempo")
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("no se pudo abrir el selector: %s", msg)
	}

	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	return splitPickerOutput(string(data)), nil
}
