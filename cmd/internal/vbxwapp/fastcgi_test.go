package vbxwapp

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vbxw/configfile"
)

func TestFastCGIListenerUnix(t *testing.T) {
	dir, err := os.MkdirTemp("", "vfc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	cfg := configfile.Default()
	cfg.FastCGI.Network = "unix"
	cfg.FastCGI.Address = filepath.Join(dir, "s.sock")

	listener, err := FastCGIListener(&cfg)
	if err != nil {
		t.Fatalf("FastCGIListener: %v", err)
	}
	defer listener.Close()
	if listener.Addr().Network() != "unix" {
		t.Errorf("Netzwerk = %q", listener.Addr().Network())
	}
}

func TestFastCGIListenerTCP(t *testing.T) {
	cfg := configfile.Default()
	cfg.FastCGI.Network = "tcp"
	cfg.FastCGI.Address = "127.0.0.1:0"

	listener, err := FastCGIListener(&cfg)
	if err != nil {
		t.Fatalf("FastCGIListener: %v", err)
	}
	defer listener.Close()
	if listener.Addr().Network() != "tcp" {
		t.Errorf("Netzwerk = %q", listener.Addr().Network())
	}
}

func TestFastCGIListenerRejectsInvalidNetwork(t *testing.T) {
	cfg := configfile.Default()
	cfg.FastCGI.Network = "http"
	if _, err := FastCGIListener(&cfg); err == nil {
		t.Fatal("ungültiges Netzwerk wurde akzeptiert")
	}
}

func TestFastCGIHandlerRecoversAndLogs(t *testing.T) {
	var logs, access bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	accessLogger := slog.New(slog.NewTextHandler(&access, &slog.HandlerOptions{Level: slog.LevelDebug}))

	panicHandler := FastCGIHandler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("Testpanik")
	}), logger, accessLogger)
	recorder := httptest.NewRecorder()
	panicHandler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/kaputt", nil))
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("Panik-Status = %d, erwartet 500", recorder.Code)
	}
	if !strings.Contains(logs.String(), "Panik im Handler") {
		t.Errorf("Panik wurde nicht protokolliert: %q", logs.String())
	}
	if strings.Contains(logs.String(), "msg=Anfrage") {
		t.Errorf("Access-Zeile im allgemeinen Log: %q", logs.String())
	}
	if !strings.Contains(access.String(), "path=/kaputt") || !strings.Contains(access.String(), "status=500") {
		t.Errorf("Panik-Anfrage fehlt im Access-Log: %q", access.String())
	}
	if strings.Contains(access.String(), "Panik") {
		t.Errorf("Panik landete im Access-Log: %q", access.String())
	}

	logs.Reset()
	access.Reset()
	okHandler := FastCGIHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}), logger, accessLogger)
	recorder = httptest.NewRecorder()
	okHandler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/seite?token=geheim", nil))
	if recorder.Code != http.StatusOK || recorder.Body.String() != "ok" {
		t.Fatalf("Antwort = %d %q", recorder.Code, recorder.Body.String())
	}
	if logs.Len() != 0 {
		t.Errorf("betriebsfremde Ausgabe im allgemeinen Log: %q", logs.String())
	}
	logged := access.String()
	if !strings.Contains(logged, "msg=Anfrage") || !strings.Contains(logged, "path=/seite") ||
		!strings.Contains(logged, "status=200") || !strings.Contains(logged, "bytes=2") {
		t.Errorf("Zugriffsprotokoll unvollständig: %q", logged)
	}
	if strings.Contains(logged, "geheim") || strings.Contains(logged, "?token") {
		t.Errorf("Zugriffsprotokoll enthält Query-Daten: %q", logged)
	}
}

// fcgiRequest baut eine einfache FastCGI-GET-Anfrage ohne Keep-Alive.
func fcgiRequest(uri string) []byte {
	params := map[string]string{
		"REQUEST_METHOD":  "GET",
		"REQUEST_URI":     uri,
		"SERVER_PROTOCOL": "HTTP/1.1",
		"HTTP_HOST":       "example.test",
	}
	var pairs bytes.Buffer
	for key, value := range params {
		pairs.WriteByte(byte(len(key)))
		pairs.WriteByte(byte(len(value)))
		pairs.WriteString(key)
		pairs.WriteString(value)
	}
	var out bytes.Buffer
	writeRecord := func(kind byte, data []byte) {
		var header [8]byte
		header[0], header[1] = 1, kind
		header[3] = 1
		binary.BigEndian.PutUint16(header[4:6], uint16(len(data)))
		out.Write(header[:])
		out.Write(data)
	}
	writeRecord(1, []byte{0, 1, 0, 0, 0, 0, 0, 0})
	writeRecord(4, pairs.Bytes())
	writeRecord(4, nil)
	writeRecord(5, nil)
	return out.Bytes()
}

func readFastCGIResponse(t *testing.T, conn net.Conn) string {
	t.Helper()
	var stdout bytes.Buffer
	for {
		var header [8]byte
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			t.Fatalf("FastCGI-Antwort: %v", err)
		}
		contentLength := int(binary.BigEndian.Uint16(header[4:6]))
		padding := int(header[6])
		data := make([]byte, contentLength+padding)
		if _, err := io.ReadFull(conn, data); err != nil {
			t.Fatalf("FastCGI-Datensatz: %v", err)
		}
		switch header[1] {
		case 6:
			stdout.Write(data[:contentLength])
		case 3:
			return stdout.String()
		}
	}
}

func TestRunFastCGIUnixSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "vfc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte(`<vbx>web.Write("hallo-fcgi")</vbx>`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := configfile.Default()
	cfg.Server.Root = root
	cfg.FastCGI.Network = "unix"
	cfg.FastCGI.Address = filepath.Join(dir, "s.sock")
	cfg.FastCGI.SocketMode = "0600"
	cfg.Logging.Directory = t.TempDir()

	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- RunFastCGI(ctx, &cfg, logger) }()

	var conn net.Conn
	deadline := time.Now().Add(5 * time.Second)
	for {
		conn, err = net.Dial("unix", cfg.FastCGI.Address)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("FastCGI-Socket nicht erreichbar: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write(fcgiRequest("/index.html")); err != nil {
		_ = conn.Close()
		cancel()
		t.Fatalf("FastCGI-Anfrage: %v", err)
	}
	response := readFastCGIResponse(t, conn)
	_ = conn.Close()
	if !strings.Contains(response, "hallo-fcgi") {
		t.Fatalf("Antwort = %q", response)
	}

	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("RunFastCGI: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("RunFastCGI wurde nicht beendet")
	}
	if _, err := os.Lstat(cfg.FastCGI.Address); !os.IsNotExist(err) {
		t.Errorf("Unix-Socket wurde nicht entfernt: %v", err)
	}
	logged := logs.String()
	if !strings.Contains(logged, "FastCGI gestartet") {
		t.Errorf("Protokoll fehlt: %q", logged)
	}
	if strings.Contains(logged, "msg=Anfrage") {
		t.Errorf("Access-Zeile im allgemeinen Log: %q", logged)
	}
	accessData, err := os.ReadFile(cfg.AccessLogPath())
	if err != nil {
		t.Fatal(err)
	}
	accessText := string(accessData)
	if !strings.Contains(accessText, "msg=Anfrage") ||
		!strings.Contains(accessText, "method=GET") ||
		!strings.Contains(accessText, "path=/index.html") ||
		!strings.Contains(accessText, "status=200") {
		t.Errorf("Access-Log unvollständig: %q", accessText)
	}
	if strings.Contains(accessText, "FastCGI gestartet") {
		t.Errorf("Betriebsmeldung im Access-Log: %q", accessText)
	}
}
