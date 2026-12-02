package main

import (
	"bytes"
	"image/png"
	"strings"
	"testing"
)

func TestQREstructura(t *testing.T) {
	mods, err := qrGenerateMatrix("http://192.168.1.23:8080")
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 25 {
		t.Fatalf("se esperaba versión 2 (25x25), se obtuvo %dx%d", len(mods), len(mods))
	}
	if !mods[3][3] || !mods[3][len(mods)-4] || !mods[len(mods)-4][3] || !mods[len(mods)-8][8] {
		t.Error("faltan patrones de búsqueda o módulo oscuro")
	}
	if mods[3][5] {
		t.Error("el anillo interior del patrón de búsqueda debe ser claro")
	}
}

func TestQRPng(t *testing.T) {
	b, err := qrPNG("http://192.168.1.23:8080", 12, 4)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Dx(); got != (25+8)*12 {
		t.Fatalf("ancho inesperado: %d", got)
	}
}

func TestQRTextoLargo(t *testing.T) {
	if _, err := qrGenerateMatrix(strings.Repeat("x", 500)); err == nil {
		t.Error("se esperaba error para texto demasiado largo")
	}
}
