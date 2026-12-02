package main

import (
	"net"
	"testing"
)

func TestGetLocalIPs(t *testing.T) {
	ips := getLocalIPs()

	vistos := map[string]bool{}
	for _, texto := range ips {
		ip := net.ParseIP(texto)
		if ip == nil || ip.To4() == nil {
			t.Errorf("%q no es una IPv4 válida", texto)
			continue
		}
		if ip.IsLoopback() {
			t.Errorf("%q es loopback y no debería incluirse", texto)
		}
		if vistos[texto] {
			t.Errorf("%q está duplicada", texto)
		}
		vistos[texto] = true
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	activas := 0
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp != 0 && iface.Flags&net.FlagLoopback == 0 {
			activas++
		}
	}
	if activas > 0 && len(ips) == 0 {
		t.Error("hay interfaces activas pero no se detectaron IPs")
	}
}

func TestDefaultIP(t *testing.T) {
	if got := defaultIP([]string{}); got != "" {
		t.Errorf("sin IPs se esperaba vacío, se obtuvo %q", got)
	}
	if got := defaultIP([]string{"192.168.0.5", "10.0.0.4"}); got != "192.168.0.5" {
		t.Errorf("se esperaba la primera IP, se obtuvo %q", got)
	}
}

func TestUpdateURLsUsaIPConfigurada(t *testing.T) {
	anterior := cfg
	defer func() {
		cfg = anterior
		updateURLs()
	}()

	cfg.IP = "10.20.30.40"
	cfg.Port = 8123
	cfg.Key = ""
	updateURLs()

	if currentIP != "10.20.30.40" {
		t.Errorf("IP actual inesperada: %q", currentIP)
	}
	if baseURL != "http://10.20.30.40:8123" {
		t.Errorf("baseURL inesperada: %q", baseURL)
	}
	if guestURL != "http://10.20.30.40:8123/" {
		t.Errorf("guestURL inesperada: %q", guestURL)
	}
}
