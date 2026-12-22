package files

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSafeSegment(t *testing.T) {
	invalid := []string{"", ".", "..", ".hidden", `a\b`}
	if runtime.GOOS == "windows" {
		invalid = append(invalid,
			"CON", "con", "CON.txt", "CON ", "CON.", "CON .txt",
			"NUL.txt", "COM1", "COM1.log", "LPT9 ", "CONIN$", "CONOUT$", "CLOCK$",
			"C:", "foo.", "foo ",
		)
	}
	for _, segment := range invalid {
		if SafeSegment(segment) {
			t.Errorf("SafeSegment(%q) = true, erwartet false", segment)
		}
	}

	valid := []string{"index.html", "bild-1.png", "a_b", "Umlaut.txt"}
	for _, segment := range valid {
		if !SafeSegment(segment) {
			t.Errorf("SafeSegment(%q) = false, erwartet true", segment)
		}
	}
}

func TestRootResolveRejectsUnsafePaths(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/.hidden", `/\index.html`} {
		if file, ok := root.Resolve(target); ok {
			t.Errorf("Resolve(%q) = %q, erwartet Ablehnung", target, file)
		}
	}
	if file, ok := root.Resolve("/index.html"); !ok || filepath.Base(file) != "index.html" {
		t.Errorf("Resolve(/index.html) = %q, %v", file, ok)
	}
	// Übergeordnete Segmente werden vor der Prüfung normalisiert.
	if file, ok := root.Resolve("/../index.html"); !ok || filepath.Base(file) != "index.html" {
		t.Errorf("Resolve(/../index.html) = %q, %v", file, ok)
	}
}
