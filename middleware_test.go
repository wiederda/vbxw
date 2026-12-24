package vbxw

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func newBufferedLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func TestLogRequestsWritesAccessFieldsAndRedactsPrivateData(t *testing.T) {
	var access bytes.Buffer
	accessLogger := newBufferedLogger(&access)
	handler := LogRequests(accessLogger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer geheim-token" {
			t.Errorf("Authorization fehlt im Handler: %q", got)
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, strings.Repeat("x", 128))
	}))

	req := httptest.NewRequest(http.MethodPost, "http://example.test/login?user=anna&password=geheim123", strings.NewReader("passwort=formgeheim"))
	req.RemoteAddr = "203.0.113.7:54321"
	req.Header.Set("User-Agent", "GeheimerBrowser/1.0")
	req.Header.Set("Referer", "https://example.test/geheim")
	req.Header.Set("Cookie", "session=geheime-session")
	req.Header.Set("Authorization", "Bearer geheim-token")
	req.Header.Set("X-Forwarded-For", "198.51.100.9")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	logged := access.String()
	if strings.Count(logged, "\n") != 1 {
		t.Fatalf("erwartet genau eine Access-Logzeile: %q", logged)
	}
	for _, want := range []string{
		"level=INFO",
		"msg=Anfrage",
		"method=POST",
		"path=/login",
		"status=403",
		"bytes=128",
	} {
		if !strings.Contains(logged, want) {
			t.Errorf("Access-Log enthält %q nicht: %q", want, logged)
		}
	}
	if !regexp.MustCompile(`\btime=\S+`).MatchString(logged) {
		t.Errorf("Zeitstempel fehlt: %q", logged)
	}
	if !regexp.MustCompile(`\bduration=[0-9]+\.[0-9]{2}ms`).MatchString(logged) {
		t.Errorf("Dauer in Millisekunden fehlt: %q", logged)
	}
	for _, forbidden := range []string{
		"?", "user=anna", "password", "geheim123", "formgeheim",
		"203.0.113.7", "198.51.100.9", "GeheimerBrowser", "User-Agent",
		"Referer", "example.test/geheim", "Cookie", "geheime-session",
		"Authorization", "geheim-token", "remote=", "tls_version",
	} {
		if strings.Contains(logged, forbidden) {
			t.Errorf("Access-Log enthält %q: %q", forbidden, logged)
		}
	}
}

func TestLogRequestsWritesOneLinePerRequest(t *testing.T) {
	var access bytes.Buffer
	added := 0
	handler := LogRequests(newBufferedLogger(&access))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fehlt":
			w.WriteHeader(http.StatusNotFound)
			return
		case "/fehler":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "err")
			return
		}
		added++
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))

	for _, target := range []string{"/index.html", "/fehlt", "/fehler", "/index.html"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	}
	logged := access.String()
	lines := strings.Split(strings.TrimSuffix(logged, "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("Zeilen = %d, erwartet 4: %q", len(lines), logged)
	}
	for i, want := range []string{
		"path=/index.html status=200 bytes=2",
		"path=/fehlt status=404 bytes=0",
		"path=/fehler status=500 bytes=3",
		"path=/index.html status=200 bytes=2",
	} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("Zeile %d = %q, enthält %q nicht", i, lines[i], want)
		}
	}
	if added != 2 {
		t.Errorf("Handlerzähler = %d, erwartet 2", added)
	}
}

func TestLogRequestsEscapesSpecialCharacters(t *testing.T) {
	var access bytes.Buffer
	handler := LogRequests(newBufferedLogger(&access))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.URL.Path = "/a b\"c\nd"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	logged := access.String()
	if strings.Count(logged, "\n") != 1 {
		t.Fatalf("Sonderzeichen erzeugten mehrere Zeilen: %q", logged)
	}
	if !strings.Contains(logged, "path=/a%20b%22c%0Ad") {
		t.Errorf("Pfad nicht korrekt maskiert: %q", logged)
	}
}

func TestLogRequestsLogsPanicOnceWithStatus500(t *testing.T) {
	var general, access bytes.Buffer
	handler := Chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("Testpanik")
	}), Recover(newBufferedLogger(&general)), LogRequests(newBufferedLogger(&access)))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/kaputt", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("Status = %d, erwartet 500", rec.Code)
	}
	lines := strings.Split(strings.TrimSuffix(access.String(), "\n"), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "path=/kaputt") || !strings.Contains(lines[0], "status=500") {
		t.Errorf("Access-Log bei Panik = %q", access.String())
	}
	if !strings.Contains(general.String(), "Panik im Handler") {
		t.Errorf("Panik fehlt im Betriebslog: %q", general.String())
	}
	if strings.Contains(general.String(), "msg=Anfrage") {
		t.Errorf("Access-Zeile landete im Betriebslog: %q", general.String())
	}
	if strings.Contains(access.String(), "Panik") {
		t.Errorf("Panik landete im Access-Log: %q", access.String())
	}
}
