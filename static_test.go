package vbxw

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func staticTestHandler(t *testing.T, dir string) http.Handler {
	t.Helper()
	middleware, err := StaticFiles(dir)
	if err != nil {
		t.Fatalf("StaticFiles: %v", err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Fallback", "ja")
		_, _ = io.WriteString(w, "fallback")
	})
	return middleware(next)
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStaticFilesServesFiles(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "index.html"), "startseite")
	writeTestFile(t, filepath.Join(dir, "stil.css"), "body{}")
	writeTestFile(t, filepath.Join(dir, "unter", "index.html"), "unterseite")
	writeTestFile(t, filepath.Join(dir, ".geheim"), "nein")
	writeTestFile(t, filepath.Join(filepath.Dir(dir), "aussen.txt"), "aussen")

	handler := staticTestHandler(t, dir)

	cases := map[string]string{
		"/":                         "startseite",
		"/stil.css":                 "body{}",
		"/unter/":                   "unterseite",
		"/unter":                    "unterseite",
		"/fehlt.css":                "fallback",
		"/.geheim":                  "fallback",
		"/%2e%2e/aussen.txt":        "fallback",
		"/a%5C..%5C..%5Caussen.txt": "fallback",
		"/CON":                      "fallback",
	}
	for target, want := range cases {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		if got := recorder.Body.String(); got != want {
			t.Errorf("%s: Body = %q, erwartet %q", target, got, want)
		}
	}
}

func TestStaticFilesPostFallsThrough(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "datei.txt"), "inhalt")
	handler := staticTestHandler(t, dir)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/datei.txt", nil))

	if recorder.Body.String() != "fallback" {
		t.Errorf("POST wurde nicht weitergegeben: %q", recorder.Body.String())
	}
}

func TestStaticFilesHeadHasNoBody(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "datei.txt"), "inhalt")
	handler := staticTestHandler(t, dir)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodHead, "/datei.txt", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("Status = %d", recorder.Code)
	}
	if recorder.Body.Len() != 0 {
		t.Errorf("HEAD lieferte einen Body: %q", recorder.Body.String())
	}
}

func TestStaticFilesRejectsSymlinkEscape(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "aussen.txt")
	writeTestFile(t, outside, "geheim")
	link := filepath.Join(dir, "verknuepfung.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("Symbolische Verknüpfungen nicht verfügbar: %v", err)
	}
	handler := staticTestHandler(t, dir)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/verknuepfung.txt", nil))

	if recorder.Body.String() != "fallback" {
		t.Errorf("Symlink-Ausbruch wurde ausgeliefert: %q", recorder.Body.String())
	}
}

func TestStaticFilesRequiresDirectory(t *testing.T) {
	file := filepath.Join(t.TempDir(), "datei.txt")
	writeTestFile(t, file, "x")
	if _, err := StaticFiles(file); err == nil {
		t.Error("Datei wurde als statisches Verzeichnis akzeptiert")
	}
	if _, err := StaticFiles(filepath.Join(t.TempDir(), "fehlt")); err == nil {
		t.Error("fehlendes Verzeichnis wurde akzeptiert")
	}
}
