// Package files bildet URL-Pfade sicher auf Dateien eines freigegebenen
// Verzeichnisses ab. Es wird vom statischen Dateidienst und von der
// HTML-Verarbeitung in vbxw/vbxhtml gemeinsam genutzt.
package files

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// Root ist ein freigegebenes Verzeichnis. Alle Pfade werden aufgelöst und
// gegen das Verzeichnis geprüft; symbolische Verknüpfungen dürfen es nicht
// verlassen.
type Root struct {
	dir string
}

// Open prüft das Verzeichnis und löst symbolische Verknüpfungen des Pfades
// selbst auf.
func Open(dir string) (*Root, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q ist kein Verzeichnis", dir)
	}
	real, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return nil, err
	}
	return &Root{dir: real}, nil
}

// Dir liefert den aufgelösten Verzeichnispfad.
func (r *Root) Dir() string { return r.dir }

// Resolve bildet einen URL-Pfad auf eine vorhandene Datei ab. Ein Verzeichnis
// wird ausschließlich über eine vorhandene index.html bedient.
func (r *Root) Resolve(urlPath string) (string, bool) {
	clean := path.Clean("/" + urlPath)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		return r.index(r.dir)
	}
	for _, segment := range strings.Split(rel, "/") {
		if !SafeSegment(segment) {
			return "", false
		}
	}
	real, ok := r.Within(filepath.Join(r.dir, filepath.FromSlash(rel)))
	if !ok {
		return "", false
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", false
	}
	if info.IsDir() {
		return r.index(real)
	}
	return real, true
}

func (r *Root) index(dir string) (string, bool) {
	real, ok := r.Within(filepath.Join(dir, "index.html"))
	if !ok {
		return "", false
	}
	info, err := os.Stat(real)
	if err != nil || info.IsDir() {
		return "", false
	}
	return real, true
}

// Within löst symbolische Verknüpfungen auf und prüft, dass das Ergebnis
// innerhalb des freigegebenen Verzeichnisses liegt.
func (r *Root) Within(file string) (string, bool) {
	real, err := filepath.EvalSymlinks(file)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(r.dir, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return real, true
}

// SafeSegment prüft ein URL-Pfadsegment. Dotfiles, Rückwärtsschrägstriche
// sowie unter Windows Laufwerksangaben und Gerätenamen werden abgelehnt.
func SafeSegment(segment string) bool {
	if segment == "" || strings.HasPrefix(segment, ".") {
		return false
	}
	if strings.ContainsRune(segment, '\\') {
		return false
	}
	if runtime.GOOS == "windows" {
		if strings.ContainsRune(segment, ':') {
			return false
		}
		// Windows ignoriert abschließende Punkte und Leerzeichen und ordnet
		// Gerätenamen unabhängig vom Verzeichnis zu.
		if strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") {
			return false
		}
		name := segment
		if i := strings.IndexByte(name, '.'); i >= 0 {
			name = name[:i]
		}
		name = strings.TrimRight(name, " ")
		switch strings.ToUpper(name) {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "CLOCK$",
			"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
			"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
			return false
		}
	}
	return true
}
