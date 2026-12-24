package vbxhtml

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newErrorPageTestSite(t *testing.T, opts Options, files map[string]string) (*Site, string, string) {
	t.Helper()
	dir := t.TempDir()
	writeCacheFiles(t, dir, files)
	if strings.TrimSpace(opts.GlobalErrorsDir) == "" {
		opts.GlobalErrorsDir = filepath.Join(t.TempDir(), "global-errors")
	}
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = DefaultMaxBodyBytes
	}
	site, err := New(dir, opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = site.Close() })
	return site, dir, opts.GlobalErrorsDir
}

func errorPageBody(t *testing.T, status int) string {
	t.Helper()
	data, ok := readEmbeddedErrorPage(status)
	if !ok {
		t.Fatalf("eingebettete Fehlerseite %d fehlt", status)
	}
	return string(data)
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

func TestEmbeddedStandardErrorPagesCoverExpectedStatuses(t *testing.T) {
	want := []int{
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
	if len(standardErrorPages) != len(want) {
		t.Fatalf("Standardseiten = %d, erwartet %d", len(standardErrorPages), len(want))
	}
	seen := map[string]bool{}
	for _, status := range want {
		name, ok := standardErrorPages[status]
		if !ok {
			t.Fatalf("Standardseite f�r Status %d fehlt", status)
		}
		if seen[name] {
			t.Fatalf("Dateiname %q wird mehrfach verwendet", name)
		}
		seen[name] = true
		data, ok := readEmbeddedErrorPage(status)
		if !ok || len(data) == 0 {
			t.Fatalf("eingebettete Seite f�r Status %d fehlt oder ist leer", status)
		}
		if !strings.Contains(string(data), "<!DOCTYPE html>") {
			t.Fatalf("eingebettete Seite f�r Status %d ist kein HTML-Dokument", status)
		}
	}
}

func TestGlobalErrorPagesExtractedOnStart(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{"index.html": "ok"})
	global := filepath.Join(t.TempDir(), "nicht", "vorhanden", "errors")

	site, err := New(dir, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()

	if got, want := site.ErrorsDir(), filepath.Join(dir, "errors"); got != want {
		t.Fatalf("ErrorsDir = %q, erwartet %q", got, want)
	}
	if got, want := site.GlobalErrorsDir(), filepath.Clean(global); got != want {
		t.Fatalf("GlobalErrorsDir = %q, erwartet %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "errors")); !os.IsNotExist(err) {
		t.Fatalf("websitebezogenes errors-Verzeichnis wurde automatisch angelegt: %v", err)
	}
	entries, err := os.ReadDir(global)
	if err != nil {
		t.Fatalf("globales errors-Verzeichnis wurde nicht angelegt: %v", err)
	}
	if len(entries) != len(standardErrorPages) {
		t.Fatalf("Dateien im globalen errors-Verzeichnis = %d, erwartet %d", len(entries), len(standardErrorPages))
	}
	for _, status := range standardErrorStatuses {
		name := standardErrorPages[status]
		data, err := os.ReadFile(filepath.Join(global, name))
		if err != nil {
			t.Fatalf("Standardseite %s fehlt: %v", name, err)
		}
		if got, want := string(data), errorPageBody(t, status); got != want {
			t.Fatalf("Standardseite %s weicht von der eingebetteten Datei ab", name)
		}
	}
}

func TestGlobalErrorPagesPreserveExistingAndRestoreMissing(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{"index.html": "ok"})
	global := filepath.Join(t.TempDir(), "global-errors")
	writeTestFile(t, filepath.Join(global, "404.html"), "<!DOCTYPE html><p>EIGENE-404</p>")
	writeTestFile(t, filepath.Join(global, "401.html"), "")
	writeTestFile(t, filepath.Join(global, "eigene.html"), "eigene Datei")

	first, err := New(dir, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(global, "404.html")); err != nil || string(data) != "<!DOCTYPE html><p>EIGENE-404</p>" {
		t.Fatalf("vorhandene 404.html wurde ver�ndert: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(global, "401.html")); err != nil || len(data) != 0 {
		t.Fatalf("vorhandene leere 401.html wurde ver�ndert: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(global, "eigene.html")); err != nil || string(data) != "eigene Datei" {
		t.Fatalf("eigene Datei wurde ver�ndert: %q, %v", data, err)
	}
	restored := filepath.Join(global, "403.html")
	if data, err := os.ReadFile(restored); err != nil || string(data) != errorPageBody(t, http.StatusForbidden) {
		t.Fatalf("fehlende 403.html wurde nicht aus der ausf�hrbaren Datei entpackt: %q, %v", data, err)
	}

	if err := os.Remove(restored); err != nil {
		t.Fatal(err)
	}
	second, err := New(dir, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New nach L�schen: %v", err)
	}
	defer second.Close()
	if data, err := os.ReadFile(restored); err != nil || string(data) != errorPageBody(t, http.StatusForbidden) {
		t.Fatalf("gel�schte 403.html wurde nicht wiederhergestellt: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(global, "404.html")); err != nil || string(data) != "<!DOCTYPE html><p>EIGENE-404</p>" {
		t.Fatalf("404.html wurde beim Neustart ver�ndert: %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(global, "401.html")); err != nil || len(data) != 0 {
		t.Fatalf("401.html wurde beim Neustart ver�ndert: %q, %v", data, err)
	}
	entries, err := os.ReadDir(global)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(standardErrorPages)+1 {
		t.Fatalf("Dateien nach Neustart = %d, erwartet %d", len(entries), len(standardErrorPages)+1)
	}
}

func TestErrorPagesSearchWebsiteThenGlobal(t *testing.T) {
	instance := t.TempDir()
	www := filepath.Join(instance, "www")
	writeCacheFiles(t, www, map[string]string{"index.html": "ok"})
	global := filepath.Join(t.TempDir(), "global-errors")
	writeTestFile(t, filepath.Join(global, "403.html"), "<!DOCTYPE html><p>GLOBAL-403</p>")
	writeTestFile(t, filepath.Join(global, "404.html"), "<!DOCTYPE html><p>GLOBAL-404</p>")
	writeTestFile(t, filepath.Join(instance, "errors", "404.html"), "<!DOCTYPE html><p>WEBSITE-404</p>")

	site, err := New(www, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()
	if got, want := site.ErrorsDir(), filepath.Join(instance, "errors"); got != want {
		t.Fatalf("ErrorsDir = %q, erwartet %q", got, want)
	}
	if got, want := site.GlobalErrorsDir(), filepath.Clean(global); got != want {
		t.Fatalf("GlobalErrorsDir = %q, erwartet %q", got, want)
	}
	entries, err := os.ReadDir(filepath.Join(instance, "errors"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "404.html" {
		t.Fatalf("websitebezogenes errors-Verzeichnis wurde ver�ndert: %v", entries)
	}

	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound || resp.Body() != "<!DOCTYPE html><p>WEBSITE-404</p>" {
		t.Fatalf("404 = %d %q, erwartet Website-Seite", resp.Status(), resp.Body())
	}

	resp = site.errorResponse(http.StatusForbidden)
	if resp.Status() != http.StatusForbidden || resp.Body() != "<!DOCTYPE html><p>GLOBAL-403</p>" {
		t.Fatalf("403 = %d %q, erwartet globale Seite", resp.Status(), resp.Body())
	}

	resp = site.errorResponse(http.StatusBadRequest)
	if resp.Status() != http.StatusBadRequest || resp.Body() != errorPageBody(t, http.StatusBadRequest) {
		t.Fatalf("400 = %d %q, erwartet entpackte Standardseite", resp.Status(), resp.Body())
	}
}

func TestUnusableWebsitePageFallsBackToGlobalAndThenStatusOnly(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{"index.html": "ok"})
	if err := os.MkdirAll(filepath.Join(dir, "errors", "404.html"), 0o755); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(t.TempDir(), "global-errors")
	writeTestFile(t, filepath.Join(global, "404.html"), "<!DOCTYPE html><p>GLOBAL-404</p>")
	writeTestFile(t, filepath.Join(global, "403.html"), "<!DOCTYPE html><p>GLOBAL-403</p>")

	site, err := New(dir, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()

	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound || resp.Body() != "<!DOCTYPE html><p>GLOBAL-404</p>" {
		t.Fatalf("Fallback = %d %q, erwartet globale Seite", resp.Status(), resp.Body())
	}

	if err := os.Remove(filepath.Join(global, "404.html")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(global, "403.html")); err != nil {
		t.Fatal(err)
	}
	resp, err = site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle ohne globale Seite: %v", err)
	}
	if resp.Status() != http.StatusNotFound || resp.Body() != "" {
		t.Fatalf("ohne Fehlerseite = %d %q, erwartet 404 ohne Inhalt", resp.Status(), resp.Body())
	}
	forbidden := site.errorResponse(http.StatusForbidden)
	if forbidden.Status() != http.StatusForbidden || forbidden.Body() != "" {
		t.Fatalf("ohne Fehlerseite 403 = %d %q, erwartet 403 ohne Inhalt", forbidden.Status(), forbidden.Body())
	}
}

func TestErrorPageOutsideErrorsDirectoryIsNotServed(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{"index.html": "ok"})
	if err := os.MkdirAll(filepath.Join(dir, "errors"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "aussen.html")
	writeTestFile(t, outside, "<!DOCTYPE html><p>GEHEIM-AUSSERHALB</p>")
	if err := os.Symlink(outside, filepath.Join(dir, "errors", "404.html")); err != nil {
		t.Skipf("Symbolische Verkn�pfungen nicht verf�gbar: %v", err)
	}
	global := filepath.Join(t.TempDir(), "global-errors")
	if err := os.MkdirAll(global, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(global, "403.html")); err != nil {
		t.Skipf("Symbolische Verkn�pfungen nicht verf�gbar: %v", err)
	}

	site, err := New(dir, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()
	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound || strings.Contains(resp.Body(), "GEHEIM-AUSSERHALB") {
		t.Fatalf("Fehlerseite au�erhalb des Verzeichnisses wurde ausgeliefert: %q", resp.Body())
	}
	if resp.Body() != errorPageBody(t, http.StatusNotFound) {
		t.Fatalf("Fallback nutzt nicht die entpackte 404-Seite")
	}
	forbidden := site.errorResponse(http.StatusForbidden)
	if forbidden.Status() != http.StatusForbidden || forbidden.Body() != "" {
		t.Fatalf("globale Symlink-Fehlerseite wurde ausgeliefert: %d %q", forbidden.Status(), forbidden.Body())
	}
}

func TestErrorDirectorySymlinkIsNotUsed(t *testing.T) {
	realErrors := filepath.Join(t.TempDir(), "echte-fehler")
	writeTestFile(t, filepath.Join(realErrors, "404.html"), "<!DOCTYPE html><p>VERLINKT</p>")
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{"index.html": "ok"})
	if err := os.Symlink(realErrors, filepath.Join(dir, "errors")); err != nil {
		t.Skipf("Symbolische Verkn�pfungen nicht verf�gbar: %v", err)
	}
	site, err := New(dir, Options{GlobalErrorsDir: filepath.Join(t.TempDir(), "global-errors")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()
	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound || resp.Body() != errorPageBody(t, http.StatusNotFound) || strings.Contains(resp.Body(), "VERLINKT") {
		t.Fatalf("verlinktes Fehlerverzeichnis wurde verwendet: %d %q", resp.Status(), resp.Body())
	}
}

func TestGlobalErrorDirectorySymlinkIsNotUsed(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{"index.html": "ok"})
	realGlobal := filepath.Join(t.TempDir(), "echte-globale-fehler")
	writeTestFile(t, filepath.Join(realGlobal, "404.html"), "<!DOCTYPE html><p>VERLINKT-GLOBAL</p>")
	global := filepath.Join(t.TempDir(), "global-errors")
	if err := os.Symlink(realGlobal, global); err != nil {
		t.Skipf("Symbolische Verkn�pfungen nicht verf�gbar: %v", err)
	}

	site, err := New(dir, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()
	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound || resp.Body() != "" {
		t.Fatalf("verlinktes globales Verzeichnis wurde verwendet: %d %q", resp.Status(), resp.Body())
	}
	entries, err := os.ReadDir(realGlobal)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "404.html" {
		t.Fatalf("in das verlinkte Verzeichnis wurden Dateien entpackt: %v", entries)
	}
}

func TestCustomErrorPagesAreStaticWithoutVBX(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{"index.html": "ok"})
	website := `<!DOCTYPE html><html><body><h1>Eigene 404</h1><vbx>web.Write("AUS" & "GEFUEHRT")</vbx></body></html>`
	writeTestFile(t, filepath.Join(dir, "errors", "404.html"), website)
	global := filepath.Join(t.TempDir(), "global-errors")
	globalPage := `<!DOCTYPE html><html><body><h1>Globale 403</h1><vbx>web.Write("GLOBAL" & "AUSGEFUEHRT")</vbx></body></html>`
	writeTestFile(t, filepath.Join(global, "403.html"), globalPage)

	site, err := New(dir, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()
	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound {
		t.Fatalf("Status = %d, erwartet 404", resp.Status())
	}
	if got := resp.Header("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := resp.Header("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if resp.Body() != website || strings.Contains(resp.Body(), "AUSGEFUEHRT") {
		t.Fatalf("Website-Fehlerseite wurde ver�ndert oder ausgef�hrt: %q", resp.Body())
	}
	forbidden := site.errorResponse(http.StatusForbidden)
	if forbidden.Status() != http.StatusForbidden || forbidden.Body() != globalPage || strings.Contains(forbidden.Body(), "GLOBALAUSGEFUEHRT") {
		t.Fatalf("globale Fehlerseite wurde ver�ndert oder ausgef�hrt: %q", forbidden.Body())
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/fehlt.html", nil)
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || rec.Body.String() != website {
		t.Fatalf("ServeHTTP = %d %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("ServeHTTP Content-Type = %q", got)
	}
}

func TestErrorPagesPreserveAllSupportedStatusCodes(t *testing.T) {
	site, _, _ := newErrorPageTestSite(t, Options{MaxBodyBytes: 4}, map[string]string{
		"index.html": `<vbx>Dim x = 1 / 0</vbx>`,
		"style.css":  "x",
	})
	for status := range standardErrorPages {
		resp := site.errorResponse(status)
		if resp.Status() != status {
			t.Errorf("Status %d wurde als %d ausgeliefert", status, resp.Status())
		}
		if got := resp.Header("Content-Type"); got != "text/html; charset=utf-8" {
			t.Errorf("Status %d: Content-Type = %q", status, got)
		}
		if got := resp.Header("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("Status %d: X-Content-Type-Options = %q", status, got)
		}
		if resp.Body() != errorPageBody(t, status) {
			t.Errorf("Status %d: Body weicht von der Standardseite ab", status)
		}
	}

	resp, _ := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if resp.Status() != http.StatusNotFound {
		t.Errorf("404-Auslieferung = %d", resp.Status())
	}
	tooLarge := coreRequest(http.MethodPost, "/", "")
	tooLarge.Body = []byte("zu gro�")
	resp, _ = site.Handle(tooLarge)
	if resp.Status() != http.StatusRequestEntityTooLarge {
		t.Errorf("413-Auslieferung = %d", resp.Status())
	}
	badQuery, _ := site.Handle(coreRequest(http.MethodGet, "/", "x=%zz"))
	if badQuery.Status() != http.StatusBadRequest {
		t.Errorf("400-Auslieferung = %d", badQuery.Status())
	}
	compileError, _ := site.Handle(coreRequest(http.MethodGet, "/", ""))
	if compileError.Status() != http.StatusInternalServerError {
		t.Errorf("500-Auslieferung = %d", compileError.Status())
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/style.css", nil)
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("405-Auslieferung = %d", rec.Code)
	}
	if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("405 Allow = %q", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("405 Content-Type = %q", got)
	}
}

func TestErrorPageLoadFailureDoesNotLoop(t *testing.T) {
	site, _, global := newErrorPageTestSite(t, Options{}, map[string]string{
		"index.html":      "ok",
		"errors/404.html": "<!DOCTYPE html><p>EIGENE-404</p>",
	})
	errorsDir := filepath.Join(site.Root(), "errors")
	if err := os.RemoveAll(errorsDir); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, errorsDir, "blockiert")
	if err := os.RemoveAll(global); err != nil {
		t.Fatal(err)
	}

	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound {
		t.Fatalf("Status = %d, erwartet 404", resp.Status())
	}
	if resp.Body() != "" {
		t.Fatalf("Fehlerantwort ohne verf�gbare Seite enth�lt Inhalt: %q", resp.Body())
	}
}

func TestNewWithBrokenErrorsPathsStillServesStatusOnly(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{"index.html": "ok"})
	if err := os.WriteFile(filepath.Join(dir, "errors"), []byte("keine directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(t.TempDir(), "global-errors")
	if err := os.WriteFile(global, []byte("keine directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	site, err := New(dir, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()
	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound || resp.Body() != "" {
		t.Fatalf("Fallback = %d %q, erwartet 404 ohne Inhalt", resp.Status(), resp.Body())
	}
	forbidden := site.errorResponse(http.StatusForbidden)
	if forbidden.Status() != http.StatusForbidden || forbidden.Body() != "" {
		t.Fatalf("403 = %d %q, erwartet 403 ohne Inhalt", forbidden.Status(), forbidden.Body())
	}
}

func TestTwoInstancesUseSeparateWebsiteErrorPagesAndSharedGlobalPage(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	writeCacheFiles(t, rootA, map[string]string{
		"index.html":      "A",
		"errors/404.html": "<!DOCTYPE html><p>Fehler A</p>",
	})
	writeCacheFiles(t, rootB, map[string]string{
		"index.html":      "B",
		"errors/404.html": "<!DOCTYPE html><p>Fehler B</p>",
	})
	global := filepath.Join(t.TempDir(), "global-errors")
	writeTestFile(t, filepath.Join(global, "403.html"), "<!DOCTYPE html><p>Global 403</p>")

	siteA, err := New(rootA, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New A: %v", err)
	}
	defer siteA.Close()
	siteB, err := New(rootB, Options{GlobalErrorsDir: global})
	if err != nil {
		t.Fatalf("New B: %v", err)
	}
	defer siteB.Close()
	if siteA.ErrorsDir() == siteB.ErrorsDir() {
		t.Fatalf("beide Instanzen verwenden dasselbe Fehlerseitenverzeichnis: %q", siteA.ErrorsDir())
	}
	if siteA.GlobalErrorsDir() != siteB.GlobalErrorsDir() {
		t.Fatalf("globale Fehlerseitenverzeichnisse unterscheiden sich: %q / %q", siteA.GlobalErrorsDir(), siteB.GlobalErrorsDir())
	}

	respA, _ := siteA.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	respB, _ := siteB.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if respA.Status() != http.StatusNotFound || respA.Body() != "<!DOCTYPE html><p>Fehler A</p>" {
		t.Fatalf("Instanz A = %d %q", respA.Status(), respA.Body())
	}
	if respB.Status() != http.StatusNotFound || respB.Body() != "<!DOCTYPE html><p>Fehler B</p>" {
		t.Fatalf("Instanz B = %d %q", respB.Status(), respB.Body())
	}
	for name, site := range map[string]*Site{"A": siteA, "B": siteB} {
		resp := site.errorResponse(http.StatusForbidden)
		if resp.Status() != http.StatusForbidden || resp.Body() != "<!DOCTYPE html><p>Global 403</p>" {
			t.Fatalf("Instanz %s: globale Seite = %d %q", name, resp.Status(), resp.Body())
		}
	}
}

func TestConfiguredErrorsDirIsUsed(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{
		"index.html":             "ok",
		"custom-errors/404.html": "<!DOCTYPE html><p>KONFIGURIERT</p>",
		"custom-errors/403.html": "<!DOCTYPE html><p>GEHEIM-403</p>",
	})
	site, err := New(dir, Options{
		ErrorsDir:       "custom-errors",
		GlobalErrorsDir: filepath.Join(t.TempDir(), "global-errors"),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()
	if got, want := site.ErrorsDir(), filepath.Join(dir, "custom-errors"); got != want {
		t.Fatalf("ErrorsDir = %q, erwartet %q", got, want)
	}
	resp, _ := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if resp.Status() != http.StatusNotFound || resp.Body() != "<!DOCTYPE html><p>KONFIGURIERT</p>" {
		t.Fatalf("Antwort = %d %q", resp.Status(), resp.Body())
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/custom-errors/403.html", nil)
	site.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "GEHEIM-403") {
		t.Fatalf("Fehlerseitenverzeichnis ist direkt erreichbar: %d %q", rec.Code, rec.Body.String())
	}
}

func TestErrorsDirectoryIsNotDirectlyReachableOverHTTP(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{
		"index.html":      "ok",
		"errors/403.html": "<!DOCTYPE html><p>GEHEIM-403</p>",
		"errors/404.html": "<!DOCTYPE html><p>OEFENTLICHE-404</p>",
	})
	site, err := New(dir, Options{GlobalErrorsDir: filepath.Join(t.TempDir(), "global-errors")})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer site.Close()

	for _, path := range []string{"/errors/403.html", "/errors/404.html", "/errors"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		site.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			t.Fatalf("%s wurde direkt mit 200 ausgeliefert", path)
		}
		if strings.Contains(rec.Body.String(), "GEHEIM-403") {
			t.Fatalf("%s hat die 403-Seite direkt ausgeliefert", path)
		}
	}
	resp, err := site.Handle(coreRequest(http.MethodGet, "/errors/403.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() == http.StatusOK || strings.Contains(resp.Body(), "GEHEIM-403") {
		t.Fatalf("Fehlerseite wurde über Handle ausgeliefert: %d %q", resp.Status(), resp.Body())
	}

	link := filepath.Join(dir, "link.html")
	if err := os.Symlink(filepath.Join(dir, "errors", "403.html"), link); err == nil {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/link.html", nil)
		site.ServeHTTP(rec, req)
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), "GEHEIM-403") {
			t.Fatalf("verlinkte Fehlerseite wurde direkt ausgeliefert: %d %q", rec.Code, rec.Body.String())
		}
	}
}

func TestGlobalErrorsDirDefaultsToExecutableDirectory(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Skipf("ausf�hrbare Datei nicht bestimmbar: %v", err)
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	want := filepath.Join(filepath.Dir(executable), "errors")
	if got := resolveGlobalErrorsDir(""); got != want {
		t.Fatalf("Standard-GlobalErrorsDir = %q, erwartet %q", got, want)
	}
	original, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(original)
	if got := resolveGlobalErrorsDir(""); got != want {
		t.Fatalf("Standard-GlobalErrorsDir ist vom Arbeitsverzeichnis abh�ngig: %q, erwartet %q", got, want)
	}
}

func TestNoErrorPageReturnsStatusWithoutHTML(t *testing.T) {
	site, _, global := newErrorPageTestSite(t, Options{}, map[string]string{"index.html": "ok"})
	if err := os.RemoveAll(global); err != nil {
		t.Fatal(err)
	}
	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound || resp.Body() != "" {
		t.Fatalf("Antwort ohne Fehlerseite = %d %q, erwartet 404 ohne HTML-Inhalt", resp.Status(), resp.Body())
	}
	if resp.Header("Content-Type") != "" {
		t.Fatalf("Content-Type ohne Fehlerseite = %q, erwartet leer", resp.Header("Content-Type"))
	}
	for _, status := range []int{http.StatusBadRequest, http.StatusForbidden, http.StatusTeapot} {
		only := site.errorResponse(status)
		if only.Status() != status || only.Body() != "" {
			t.Fatalf("Status %d ohne Fehlerseite = %d %q, erwartet Status ohne Inhalt", status, only.Status(), only.Body())
		}
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/fehlt.html", nil)
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 {
		t.Fatalf("ServeHTTP ohne Fehlerseite = %d %q, erwartet 404 ohne Inhalt", rec.Code, rec.Body.String())
	}
}
