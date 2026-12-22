package vbxw

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Addr = "127.0.0.1:0"
	cfg.Logger = testLogger()
	server, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	server.Router().Get("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	return server
}

func waitForAddr(t *testing.T, server *Server) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for server.Addr() == "127.0.0.1:0" {
		if time.Now().After(deadline) {
			t.Fatal("Server wurde nicht rechtzeitig gestartet")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return server.Addr()
}

func TestServerStartShutdown(t *testing.T) {
	server := newTestServer(t)
	if err := server.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	addr := waitForAddr(t, server)

	response, err := http.Get("http://" + addr + "/")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("Antwort = %d %q", response.StatusCode, body)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestServerServeStopsOnContext(t *testing.T) {
	server := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()

	addr := waitForAddr(t, server)
	response, err := http.Get("http://" + addr + "/")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	response.Body.Close()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve wurde nicht beendet")
	}
}

func TestServerCanRestart(t *testing.T) {
	server := newTestServer(t)
	for i := 0; i < 2; i++ {
		if err := server.Start(); err != nil {
			t.Fatalf("Start %d: %v", i, err)
		}
		addr := waitForAddr(t, server)
		response, err := http.Get("http://" + addr + "/")
		if err != nil {
			t.Fatalf("GET %d: %v", i, err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("Status %d = %d", i, response.StatusCode)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := server.Shutdown(ctx); err != nil {
			cancel()
			t.Fatalf("Shutdown %d: %v", i, err)
		}
		cancel()
	}
}

func TestShutdownKeepsRestartedServer(t *testing.T) {
	server := newTestServer(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	server.Router().Get("/block", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		_, _ = io.WriteString(w, "ok")
	}))

	if err := server.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	addr := waitForAddr(t, server)

	requestDone := make(chan struct{})
	go func() {
		defer close(requestDone)
		response, err := http.Get("http://" + addr + "/block")
		if err != nil {
			return
		}
		_, _ = io.Copy(io.Discard, response.Body)
		response.Body.Close()
	}()
	<-entered

	shutdownDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownDone <- server.Shutdown(ctx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		server.mu.Lock()
		started := server.started
		server.mu.Unlock()
		if !started {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Shutdown hat den Server nicht als beendet markiert")
		}
		time.Sleep(time.Millisecond)
	}

	if err := server.Start(); err != nil {
		t.Fatalf("Neustart während Shutdown: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	newAddr := waitForAddr(t, server)

	unblock()
	if err := <-shutdownDone; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	<-requestDone

	if got := server.Addr(); got != newAddr {
		t.Fatalf("Addr nach altem Shutdown = %q, erwartet %q", got, newAddr)
	}
	response, err := http.Get("http://" + newAddr + "/")
	if err != nil {
		t.Fatalf("GET auf neuen Server: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("Antwort des neuen Servers = %d %q", response.StatusCode, body)
	}
}

func TestServerRecoversPanic(t *testing.T) {
	server := newTestServer(t)
	server.Router().Get("/panik", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("interner Fehler")
	}))
	if err := server.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	addr := waitForAddr(t, server)

	response, err := http.Get("http://" + addr + "/panik")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusInternalServerError {
		t.Errorf("Status = %d, erwartet 500", response.StatusCode)
	}
	if string(body) == "" {
		t.Error("leere Fehlerantwort")
	}
}

func TestServerTLS(t *testing.T) {
	certFile, keyFile := writeTestCertificate(t)
	cfg := DefaultConfig()
	cfg.Addr = "127.0.0.1:0"
	cfg.Logger = testLogger()
	cfg.TLS = TLSConfig{CertFile: certFile, KeyFile: keyFile}
	server, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	server.Router().Get("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "sicher")
	}))
	if err := server.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()

	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}}
	response, err := client.Get("https://" + waitForAddr(t, server) + "/")
	if err != nil {
		t.Fatalf("HTTPS GET: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || string(body) != "sicher" {
		t.Errorf("Antwort = %d %q", response.StatusCode, body)
	}
}

func boolPtr(value bool) *bool { return &value }

// newTLSServer startet einen HTTPS-Server mit der gewünschten PQC-Einstellung.
// nil lässt das Standardverhalten von Go unverändert.
func newTLSServer(t *testing.T, pqc *bool) string {
	t.Helper()
	certFile, keyFile := writeTestCertificate(t)
	cfg := DefaultConfig()
	cfg.Addr = "127.0.0.1:0"
	cfg.Logger = testLogger()
	cfg.TLS = TLSConfig{CertFile: certFile, KeyFile: keyFile, PQC: pqc}
	server, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	server.Router().Get("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "sicher")
	}))
	if err := server.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	})
	return waitForAddr(t, server)
}

// httpsClient erzeugt einen TLS-Client mit festgelegten Schlüsselaustausch-
// verfahren. Eine leere Liste lässt die Go-Standardwerte gelten.
func httpsClient(curves []tls.CurveID, minVersion, maxVersion uint16) *http.Client {
	return &http.Client{Transport: &http.Transport{
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			CurvePreferences:   curves,
			MinVersion:         minVersion,
			MaxVersion:         maxVersion,
		},
	}}
}

// getTLS führt eine HTTPS-Anfrage aus und liefert den ausgehandelten
// TLS-Zustand.
func getTLS(t *testing.T, client *http.Client, addr string) *tls.ConnectionState {
	t.Helper()
	response, err := client.Get("https://" + addr + "/")
	if err != nil {
		t.Fatalf("HTTPS GET: %v", err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	if response.StatusCode != http.StatusOK || string(body) != "sicher" {
		t.Fatalf("Antwort = %d %q", response.StatusCode, body)
	}
	if response.TLS == nil {
		t.Fatal("Antwort enthält keinen TLS-Zustand")
	}
	return response.TLS
}

func TestTLSConfigCurvePreferences(t *testing.T) {
	if got := (TLSConfig{}).curvePreferences(); got != nil {
		t.Errorf("fehlendes PQC liefert %v, erwartet nil", got)
	}

	classical := (TLSConfig{PQC: boolPtr(false)}).curvePreferences()
	if len(classical) == 0 {
		t.Fatal("klassische Verfahren fehlen")
	}
	for _, curve := range classical {
		if isPostQuantumCurve(curve) {
			t.Errorf("PQC-Verfahren %s ist bei pqc=false enthalten", curve)
		}
	}

	hybrid := (TLSConfig{PQC: boolPtr(true)}).curvePreferences()
	if !containsCurve(hybrid, tls.X25519MLKEM768) {
		t.Errorf("X25519MLKEM768 fehlt bei pqc=true: %v", hybrid)
	}
	for _, curve := range classical {
		if !containsCurve(hybrid, curve) {
			t.Errorf("klassisches Verfahren %s fehlt bei pqc=true", curve)
		}
	}
}

func TestServerPQCEnabledNegotiatesHybrid(t *testing.T) {
	addr := newTLSServer(t, boolPtr(true))
	client := httpsClient([]tls.CurveID{tls.X25519MLKEM768}, tls.VersionTLS13, tls.VersionTLS13)
	state := getTLS(t, client, addr)
	if state.CurveID != tls.X25519MLKEM768 {
		t.Errorf("ausgehandeltes Verfahren = %s, erwartet X25519MLKEM768", state.CurveID)
	}
	if state.Version != tls.VersionTLS13 {
		t.Errorf("TLS-Version = %s, erwartet TLS 1.3", tls.VersionName(state.Version))
	}
}

func TestServerPQCEnabledAllowsClassicalClient(t *testing.T) {
	addr := newTLSServer(t, boolPtr(true))
	client := httpsClient([]tls.CurveID{tls.CurveP256}, tls.VersionTLS12, tls.VersionTLS12)
	state := getTLS(t, client, addr)
	if state.CurveID != tls.CurveP256 {
		t.Errorf("ausgehandeltes Verfahren = %s, erwartet CurveP256", state.CurveID)
	}
	if state.Version != tls.VersionTLS12 {
		t.Errorf("TLS-Version = %s, erwartet TLS 1.2", tls.VersionName(state.Version))
	}
}

func TestServerPQCDisabledRejectsHybridOnlyClient(t *testing.T) {
	hybrids := []tls.CurveID{
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
		tls.SecP384r1MLKEM1024,
	}
	for _, hybrid := range hybrids {
		t.Run(hybrid.String(), func(t *testing.T) {
			addr := newTLSServer(t, boolPtr(false))
			client := httpsClient([]tls.CurveID{hybrid}, tls.VersionTLS13, tls.VersionTLS13)
			response, err := client.Get("https://" + addr + "/")
			if err == nil {
				response.Body.Close()
				t.Fatalf("%s wurde bei pqc=false akzeptiert", hybrid)
			}
		})
	}
}

func TestServerPQCDisabledAllowsClassicalClient(t *testing.T) {
	addr := newTLSServer(t, boolPtr(false))
	client := httpsClient([]tls.CurveID{tls.X25519, tls.CurveP256}, tls.VersionTLS12, tls.VersionTLS13)
	state := getTLS(t, client, addr)
	if isPostQuantumCurve(state.CurveID) {
		t.Errorf("PQC-Verfahren %s wurde bei pqc=false ausgehandelt", state.CurveID)
	}
}

func TestServerPQCDefaultKeepsHybrid(t *testing.T) {
	addr := newTLSServer(t, nil)
	client := httpsClient([]tls.CurveID{tls.X25519MLKEM768}, tls.VersionTLS13, tls.VersionTLS13)
	state := getTLS(t, client, addr)
	if state.CurveID != tls.X25519MLKEM768 {
		t.Errorf("ausgehandeltes Verfahren = %s, erwartet Go-Standard X25519MLKEM768", state.CurveID)
	}
}

func TestServerPQCDefaultAllowsClassicalClient(t *testing.T) {
	addr := newTLSServer(t, nil)
	client := httpsClient([]tls.CurveID{tls.CurveP256}, tls.VersionTLS12, tls.VersionTLS12)
	state := getTLS(t, client, addr)
	if state.CurveID != tls.CurveP256 {
		t.Errorf("ausgehandeltes Verfahren = %s, erwartet CurveP256", state.CurveID)
	}
}

func TestServerPQCEnabledAcceptsDefaultClient(t *testing.T) {
	addr := newTLSServer(t, boolPtr(true))
	// Ein Client ohne eigene CurvePreferences entspricht dem Standardverhalten
	// aktueller Browser und Go-Anwendungen.
	state := getTLS(t, httpsClient(nil, 0, 0), addr)
	if state.Version < tls.VersionTLS12 {
		t.Errorf("TLS-Version = %s, erwartet mindestens TLS 1.2", tls.VersionName(state.Version))
	}
}

func isPostQuantumCurve(curve tls.CurveID) bool {
	switch curve {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024, tls.MLKEM1024:
		return true
	default:
		return false
	}
}

func containsCurve(curves []tls.CurveID, want tls.CurveID) bool {
	for _, curve := range curves {
		if curve == want {
			return true
		}
	}
	return false
}

func TestServerUseAfterStartPanics(t *testing.T) {
	server := newTestServer(t)
	if err := server.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	defer func() {
		if recover() == nil {
			t.Error("Use nach Start wurde ohne Panik akzeptiert")
		}
	}()
	server.Use(LogRequests(testLogger()))
}

func writeTestCertificate(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	certFile = filepath.Join(dir, "cert.pem")
	keyFile = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}
