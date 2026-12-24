package vbxw

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDockerDefaultWebsite(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("www", "index.html"))
	if err != nil {
		t.Fatalf("Standard-Website fehlt: %v", err)
	}
	if !strings.Contains(string(data), "Willkommen bei VBXW") {
		t.Fatal("Standard-Website enthält nicht den erwarteten Willkommenstext")
	}
}

func TestDockerDefaultErrorPagesMatchEmbedded(t *testing.T) {
	embeddedDir := filepath.Join("vbxhtml", "errorpages")
	errorsDir := "errors"

	embedded, err := os.ReadDir(embeddedDir)
	if err != nil {
		t.Fatalf("eingebettete Fehlerseiten nicht lesbar: %v", err)
	}
	if len(embedded) == 0 {
		t.Fatal("keine eingebetteten Fehlerseiten gefunden")
	}

	for _, entry := range embedded {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		want, err := os.ReadFile(filepath.Join(embeddedDir, name))
		if err != nil {
			t.Fatalf("eingebettete Fehlerseite %s: %v", name, err)
		}
		got, err := os.ReadFile(filepath.Join(errorsDir, name))
		if err != nil {
			t.Fatalf("Docker-Fehlerseite %s fehlt: %v", name, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("Docker-Fehlerseite %s weicht von der eingebetteten Fassung ab", name)
		}
	}
}
