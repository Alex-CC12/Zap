package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateUniqueFile(t *testing.T) {
	dir := t.TempDir()
	entradas := []string{"x.txt", "x.txt", "x.txt", "y.pdf"}
	esperados := []string{"x.txt", "x (2).txt", "x (3).txt", "y.pdf"}

	for i, nombre := range entradas {
		f, guardado, err := createUniqueFile(dir, nombre)
		if err != nil {
			t.Fatal(err)
		}
		if guardado != esperados[i] {
			t.Errorf("para %q se esperaba %q, se obtuvo %q", nombre, esperados[i], guardado)
		}
		io.WriteString(f, nombre)
		f.Close()
	}

	entradasReales, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entradasReales) != len(esperados) {
		t.Fatalf("se esperaban %d archivos, hay %d", len(esperados), len(entradasReales))
	}
	for _, nombre := range esperados {
		if _, err := os.Stat(filepath.Join(dir, nombre)); err != nil {
			t.Errorf("falta el archivo %q: %v", nombre, err)
		}
	}
}

func TestCreateUniqueFileSanitiza(t *testing.T) {
	dir := t.TempDir()
	f, guardado, err := createUniqueFile(dir, "..")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if guardado != "archivo" {
		t.Fatalf("se esperaba 'archivo', se obtuvo %q", guardado)
	}

	f2, guardado2, err := createUniqueFile(dir, filepath.Join("..", "carpeta", "informe.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	f2.Close()
	if guardado2 != "informe.pdf" {
		t.Fatalf("se esperaba 'informe.pdf', se obtuvo %q", guardado2)
	}
}
