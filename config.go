package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
)

// Config guarda las preferencias elegidas en la pantalla de configuración inicial.
type Config struct {
	Port       int    `json:"port"`
	MaxDevices int    `json:"max_devices"`
	Key        string `json:"key"`
	AutoAccept bool   `json:"auto_accept"`
	IP         string `json:"ip"`
}

func defaultConfig() Config {
	return Config{Port: 8080, MaxDevices: 5, Key: ""}
}

func configPath() string {
	dir := "."
	if exe, err := os.Executable(); err == nil {
		dir = filepath.Dir(exe)
	}
	return filepath.Join(dir, "config.json")
}

// loadConfig devuelve la configuración y si el archivo existe y es válido.
func loadConfig() (Config, bool) {
	data, err := os.ReadFile(configPath())
	if err != nil {
		return defaultConfig(), false
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return defaultConfig(), false
	}
	if c.Port < 1 || c.Port > 65535 {
		c.Port = 8080
	}
	if c.MaxDevices < 0 || c.MaxDevices > 100 {
		c.MaxDevices = 5
	}
	return c, true
}

func saveConfig(c Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(configPath(), data, 0644)
}

func portString() string {
	return strconv.Itoa(cfg.Port)
}
