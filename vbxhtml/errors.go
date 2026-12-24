package vbxhtml

import (
	"embed"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"vbxw/internal/files"
	"vbxw/web"
)

// embeddedErrorPages enthält die Standard-Fehlerseiten der Anwendung. Sie
// werden beim Start einzeln in das globale Fehlerseitenverzeichnis entpackt
// und zur Laufzeit nicht direkt als Fehlerseiten ausgeliefert.
//
//go:embed errorpages/*.html
var embeddedErrorPages embed.FS

// standardErrorPages ordnet jedem mitgelieferten HTTP-Status die eingebettete
// Datei im Fehlerseitenverzeichnis zu.
var standardErrorPages = map[int]string{
	http.StatusBadRequest:          "400.html",
	http.StatusUnauthorized:        "401.html",
	http.StatusForbidden:           "403.html",
	http.StatusNotFound:            "404.html",
	http.StatusMethodNotAllowed:    "405.html",
	413:                            "413.html",
	http.StatusTooManyRequests:     "429.html",
	http.StatusInternalServerError: "500.html",
	http.StatusBadGateway:          "502.html",
	http.StatusServiceUnavailable:  "503.html",
	http.StatusGatewayTimeout:      "504.html",
}

// standardErrorStatuses legt die Entpackreihenfolge der Standardseiten fest.
var standardErrorStatuses = []int{
	http.StatusBadRequest,
	http.StatusUnauthorized,
	http.StatusForbidden,
	http.StatusNotFound,
	http.StatusMethodNotAllowed,
	413,
	http.StatusTooManyRequests,
	http.StatusInternalServerError,
	http.StatusBadGateway,
	http.StatusServiceUnavailable,
	http.StatusGatewayTimeout,
}

// resolveErrorsDir bestimmt das websitebezogene Fehlerseitenverzeichnis. Ein
// explizit gesetztes Verzeichnis hat Vorrang. Ohne Angabe liegt es bei einem
// Dokumentenverzeichnis namens "www" als Geschwisterverzeichnis daneben (wie
// in der Instanzstruktur vorgesehen), ansonsten im Dokumentenverzeichnis.
func resolveErrorsDir(rootDir, configured string) string {
	if configured = strings.TrimSpace(configured); configured != "" {
		if filepath.IsAbs(configured) {
			return filepath.Clean(configured)
		}
		return filepath.Join(rootDir, configured)
	}
	if strings.EqualFold(filepath.Base(rootDir), "www") {
		return filepath.Join(filepath.Dir(rootDir), "errors")
	}
	return filepath.Join(rootDir, "errors")
}

// resolveGlobalErrorsDir bestimmt das globale Fehlerverzeichnis der
// VBXW-Installation. Ohne explizite Angabe liegt es neben der ausführbaren
// Datei (z. B. C:\Program Files\vbx\errors bei C:\Program Files\vbx\vbxw.exe)
// und ist damit unabhängig vom aktuellen Arbeitsverzeichnis. Ein expliziter
// relativer Pfad wird relativ zum Arbeitsverzeichnis aufgelöst.
func resolveGlobalErrorsDir(configured string) string {
	if configured = strings.TrimSpace(configured); configured != "" {
		if absolute, err := filepath.Abs(configured); err == nil {
			return filepath.Clean(absolute)
		}
		return filepath.Clean(configured)
	}
	executable, err := os.Executable()
	if err != nil || strings.TrimSpace(executable) == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	return filepath.Join(filepath.Dir(executable), "errors")
}

// websiteErrorPrefix liefert den websitebezogenen relativen Pfad des
// Fehlerseitenverzeichnisses, wenn es innerhalb des Dokumentenverzeichnisses
// liegt. In diesem Fall muss der direkte HTTP-Zugriff darauf gesperrt werden.
func websiteErrorPrefix(rootDir, errorsDir string) string {
	if strings.TrimSpace(rootDir) == "" || strings.TrimSpace(errorsDir) == "" {
		return ""
	}
	rel, err := filepath.Rel(rootDir, errorsDir)
	if err != nil || rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ""
	}
	return filepath.ToSlash(rel)
}

// validErrorDirectory prüft, ob der Fehlerseitenpfad ein echtes Verzeichnis und
// keine Verknüpfung ist.
func validErrorDirectory(info os.FileInfo, dir, label string, logger *slog.Logger) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		if logger != nil {
			logger.Error(label+" ist eine Verknüpfung", "dir", dir)
		}
		return false
	}
	if !info.IsDir() {
		if logger != nil {
			logger.Error(label+" ist kein Verzeichnis", "dir", dir)
		}
		return false
	}
	return true
}

// openWebsiteErrorPages öffnet ein vorhandenes websitebezogenes
// Fehlerseitenverzeichnis ausschließlich lesend. Fehlende Verzeichnisse werden
// nicht angelegt; Verknüpfungen, Nicht-Verzeichnisse und nicht lesbare Pfade
// werden protokolliert und nicht verwendet.
func openWebsiteErrorPages(dir, label string, logger *slog.Logger) *files.Root {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	info, err := os.Lstat(dir)
	if err != nil {
		if !os.IsNotExist(err) && logger != nil {
			logger.Error(label+" nicht lesbar", "dir", dir, "err", err)
		}
		return nil
	}
	if !validErrorDirectory(info, dir, label, logger) {
		return nil
	}
	root, err := files.Open(dir)
	if err != nil {
		if logger != nil {
			logger.Error(label+" konnte nicht geöffnet werden", "dir", dir, "err", err)
		}
		return nil
	}
	return root
}

// prepareGlobalErrorPages legt das globale Fehlerseitenverzeichnis an, falls
// es fehlt, entpackt jede fehlende Standardseite einzeln aus den
// eingebetteten Dateien und öffnet das Verzeichnis anschließend lesend.
// Bereits vorhandene Dateien werden weder überschrieben noch verändert.
func prepareGlobalErrorPages(dir, label string, logger *slog.Logger) *files.Root {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	info, err := os.Lstat(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			if logger != nil {
				logger.Error(label+" nicht lesbar", "dir", dir, "err", err)
			}
			return nil
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			if logger != nil {
				logger.Error(label+" konnte nicht angelegt werden", "dir", dir, "err", err)
			}
			return nil
		}
		info, err = os.Lstat(dir)
		if err != nil {
			if logger != nil {
				logger.Error(label+" nicht lesbar", "dir", dir, "err", err)
			}
			return nil
		}
	}
	if !validErrorDirectory(info, dir, label, logger) {
		return nil
	}
	root, err := files.Open(dir)
	if err != nil {
		if logger != nil {
			logger.Error(label+" konnte nicht geöffnet werden", "dir", dir, "err", err)
		}
		return nil
	}
	extractStandardErrorPages(root.Dir(), logger)
	return root
}

// extractStandardErrorPages legt jede fehlende Standardseite einzeln im
// globalen Fehlerseitenverzeichnis ab. Vorhandene Dateien bleiben unberührt,
// damit eigene Anpassungen über Neustarts und Updates erhalten bleiben.
func extractStandardErrorPages(dir string, logger *slog.Logger) {
	for _, status := range standardErrorStatuses {
		name, ok := standardErrorPages[status]
		if !ok {
			if logger != nil {
				logger.Error("Standard-Fehlerseite nicht zugeordnet", "status", status)
			}
			continue
		}
		target := filepath.Join(dir, name)
		if _, err := os.Lstat(target); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			if logger != nil {
				logger.Error("Standard-Fehlerseite nicht prüfbar", "file", target, "err", err)
			}
			continue
		}
		data, ok := readEmbeddedErrorPage(status)
		if !ok {
			if logger != nil {
				logger.Error("eingebettete Standard-Fehlerseite fehlt", "status", status, "file", name)
			}
			continue
		}
		if err := writeNewErrorPage(target, data); err != nil {
			if os.IsExist(err) {
				continue
			}
			if logger != nil {
				logger.Error("Standard-Fehlerseite konnte nicht entpackt werden", "file", target, "err", err)
			}
		}
	}
}

// writeNewErrorPage legt eine neue Fehlerseite exklusiv an. Eine bestehende
// Datei wird durch O_EXCL niemals überschrieben.
func writeNewErrorPage(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	n, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr == nil && n != len(data) {
		writeErr = io.ErrShortWrite
	}
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(path)
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	return nil
}

// readEmbeddedErrorPage liest eine eingebettete Standardseite. Der zweite
// Rückgabewert meldet, ob die Seite verfügbar und nicht leer ist.
func readEmbeddedErrorPage(status int) ([]byte, bool) {
	name, ok := standardErrorPages[status]
	if !ok {
		return nil, false
	}
	data, err := embeddedErrorPages.ReadFile("errorpages/" + name)
	if err != nil || len(data) == 0 {
		return nil, false
	}
	return data, true
}

// readErrorPageFromRoot liest die website- bzw. globale Fehlerseite für einen
// Status. Ungültige, außerhalb des Verzeichnisses liegende, nicht reguläre
// oder nicht lesbare Dateien werden als nicht verfügbar behandelt.
func readErrorPageFromRoot(root *files.Root, status int) ([]byte, bool) {
	if root == nil {
		return nil, false
	}
	name := strconv.Itoa(status) + ".html"
	candidate := filepath.Join(root.Dir(), name)
	real, ok := root.Within(candidate)
	if !ok {
		return nil, false
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	data, err := os.ReadFile(real)
	if err != nil {
		return nil, false
	}
	return data, true
}

// readCustomErrorPage sucht die Fehlerseite in der Reihenfolge
// Website-Verzeichnis, globales VBXW-Verzeichnis.
func (s *Site) readCustomErrorPage(status int) ([]byte, bool) {
	if s == nil {
		return nil, false
	}
	if data, ok := readErrorPageFromRoot(s.errorRoot, status); ok {
		return data, true
	}
	return readErrorPageFromRoot(s.globalErrorRoot, status)
}

// errorPageResponse baut eine statische HTML-Fehlerantwort. Der Inhalt wird
// unverändert übernommen; es findet keine VBX-Verarbeitung statt.
func errorPageResponse(status int, data []byte) *web.Response {
	resp := web.NewResponse()
	resp.SetStatus(status)
	resp.SetHeader("Content-Type", "text/html; charset=utf-8")
	resp.SetHeader("X-Content-Type-Options", "nosniff")
	resp.WriteBytes(data)
	return resp
}

// statusOnlyErrorResponse liefert ausschließlich den ursprünglichen
// HTTP-Status ohne HTML-Inhalt, wenn keine Fehlerseite verfügbar ist.
func statusOnlyErrorResponse(status int) *web.Response {
	resp := web.NewResponse()
	resp.SetStatus(status)
	return resp
}

// errorResponse liefert die statische Fehlerseite aus dem websitebezogenen
// oder globalen Verzeichnis. Ist keine Seite verfügbar, bleibt nur der
// ursprüngliche Status ohne HTML-Inhalt. Fehler beim Laden lösen keinen
// weiteren Seitenaufruf aus.
func (s *Site) errorResponse(status int) *web.Response {
	if data, ok := s.readCustomErrorPage(status); ok {
		return errorPageResponse(status, data)
	}
	return statusOnlyErrorResponse(status)
}

// pathHasPrefix prüft, ob ein relativer Slash-Pfad mit dem angegebenen
// Verzeichnispräfix beginnt. Unter Windows wird Groß-/Kleinschreibung
// unabhängig vom Dateisystem berücksichtigt.
func pathHasPrefix(name, prefix string) bool {
	name = strings.TrimPrefix(filepath.ToSlash(name), "/")
	prefix = strings.Trim(filepath.ToSlash(prefix), "/")
	if prefix == "" {
		return false
	}
	nameParts := strings.Split(name, "/")
	prefixParts := strings.Split(prefix, "/")
	if len(nameParts) < len(prefixParts) {
		return false
	}
	for i := range prefixParts {
		if runtime.GOOS == "windows" {
			if !strings.EqualFold(nameParts[i], prefixParts[i]) {
				return false
			}
		} else if nameParts[i] != prefixParts[i] {
			return false
		}
	}
	return true
}

// isWebsiteErrorPath meldet, ob eine Anfrage auf eine Datei im
// websitebezogenen oder globalen Fehlerseitenverzeichnis zeigt. Solche
// Dateien dürfen nicht direkt über HTTP ausgeliefert oder als Seite
// ausgeführt werden; betroffen sind sowohl URL-Pfade als auch symbolische
// Verknüpfungen, die auf ein Fehlerseitenverzeichnis zeigen.
func (s *Site) isWebsiteErrorPath(urlPath, resolvedFile string) bool {
	if s == nil || s.root == nil {
		return false
	}
	for _, root := range []*files.Root{s.errorRoot, s.globalErrorRoot} {
		if root == nil {
			continue
		}
		if _, ok := root.Within(resolvedFile); ok {
			return true
		}
	}
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+urlPath)), "/")
	for _, prefix := range []string{s.websiteErrorPrefix, s.globalErrorPrefix} {
		if prefix == "" {
			continue
		}
		if pathHasPrefix(clean, prefix) {
			return true
		}
		if resolvedFile != "" {
			if rel, err := filepath.Rel(s.root.Dir(), resolvedFile); err == nil && pathHasPrefix(filepath.ToSlash(rel), prefix) {
				return true
			}
		}
	}
	return false
}
