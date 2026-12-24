package configfile

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var containerEnvNames = []string{
	EnvBind,
	EnvHTTPPort,
	EnvHTTPSPort,
	EnvWebRoot,
	EnvTLSEnabled,
	EnvTLSCert,
	EnvTLSKey,
	EnvTLSPQC,
	EnvLogLevel,
	EnvLogTarget,
	EnvLogDir,
	EnvRequestMaxConcurrent,
	EnvFastCGINetwork,
	EnvFastCGIAddress,
	EnvFastCGISocketMode,
}

// clearContainerEnv setzt alle Docker-Variablen auf leer, damit die Tests
// unabhängig von der Umgebung des Testrechners sind.
func clearContainerEnv(t *testing.T) {
	t.Helper()
	for _, name := range containerEnvNames {
		t.Setenv(name, "")
	}
}

// containerRoot liefert ein vorhandenes Dokumentenverzeichnis.
func containerRoot(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func TestContainerDefaultWebrootLayout(t *testing.T) {
	if defaultContainerRoot != "/var/html/vbxw/www" {
		t.Fatalf("defaultContainerRoot = %q, want /var/html/vbxw/www", defaultContainerRoot)
	}
}

func TestInContainer(t *testing.T) {
	t.Setenv(ContainerEnv, "1")
	if !InContainer() {
		t.Fatal("VBXW_CONTAINER=1 wurde nicht erkannt")
	}
	for _, value := range []string{"", "0", "true", "ja"} {
		t.Setenv(ContainerEnv, value)
		if InContainer() {
			t.Errorf("VBXW_CONTAINER=%q wurde als Containerbetrieb erkannt", value)
		}
	}
}

func TestLoadContainerDefaults(t *testing.T) {
	clearContainerEnv(t)
	root := containerRoot(t)
	t.Setenv(EnvWebRoot, root)

	cfg, err := LoadContainer()
	if err != nil {
		t.Fatalf("LoadContainer: %v", err)
	}
	if !cfg.Container {
		t.Error("Container-Kennzeichnung fehlt")
	}
	if cfg.Server.Address != defaultAddress {
		t.Errorf("address = %q", cfg.Server.Address)
	}
	if cfg.Server.Root != filepath.Clean(root) {
		t.Errorf("root = %q", cfg.Server.Root)
	}
	if cfg.HTTPPort != defaultContainerHTTPPort || cfg.HTTPSPort != defaultContainerHTTPSPort {
		t.Errorf("ports = %d/%d", cfg.HTTPPort, cfg.HTTPSPort)
	}
	if cfg.HTTPPort != 80 || cfg.HTTPSPort != 443 {
		t.Errorf("Standardports = %d/%d, want 80/443", cfg.HTTPPort, cfg.HTTPSPort)
	}
	if cfg.LogTarget != defaultContainerLogTarget {
		t.Errorf("log target = %q", cfg.LogTarget)
	}
	if cfg.Level().String() != "INFO" {
		t.Errorf("level = %s", cfg.Level())
	}
	if cfg.LogDirectory() != "logs" || cfg.AccessLogPath() != filepath.Join("logs", "access.log") {
		t.Errorf("log directory = %q, access log = %q", cfg.LogDirectory(), cfg.AccessLogPath())
	}
	if cfg.Request.MaxConcurrent != 64 {
		t.Errorf("request.max_concurrent = %d", cfg.Request.MaxConcurrent)
	}
	if !cfg.Security.SSRF.Enabled {
		t.Error("SSRF-Schutz ist im Container nicht standardmäßig aktiv")
	}
	if cfg.Security.Net.MaxResponseSize != "10mb" || cfg.Security.Net.MaxDownloadSize != "10mb" {
		t.Errorf("security.net im Container = %+v, erwartet Standard 10mb", cfg.Security.Net)
	}

	listeners := cfg.Listeners()
	if len(listeners) != 1 {
		t.Fatalf("Listener = %d, want 1", len(listeners))
	}
	if got, want := listeners[0].Addr, "0.0.0.0:80"; got != want {
		t.Errorf("Listener-Adresse = %q, want %q", got, want)
	}
	if listeners[0].TLS.Enabled {
		t.Error("HTTP-Listener hat TLS")
	}
}

func TestLoadContainerExplicitValues(t *testing.T) {
	clearContainerEnv(t)
	root := containerRoot(t)
	t.Setenv(EnvBind, "127.0.0.1")
	t.Setenv(EnvHTTPPort, "8081")
	t.Setenv(EnvHTTPSPort, "8443")
	t.Setenv(EnvWebRoot, root)
	t.Setenv(EnvTLSEnabled, "false")
	t.Setenv(EnvTLSCert, "/run/secrets/vbxw_cert")
	t.Setenv(EnvTLSKey, "/run/secrets/vbxw_key")
	t.Setenv(EnvLogLevel, "debug")
	t.Setenv(EnvLogTarget, "stderr")
	t.Setenv(EnvLogDir, "/var/log/vbxw")
	t.Setenv(EnvRequestMaxConcurrent, "8")

	cfg, err := LoadContainer()
	if err != nil {
		t.Fatalf("LoadContainer: %v", err)
	}
	if cfg.Server.Address != "127.0.0.1" {
		t.Errorf("address = %q", cfg.Server.Address)
	}
	if cfg.Server.TLS.Cert != "" || cfg.Server.TLS.Key != "" {
		t.Error("TLS-Dateien wurden bei deaktiviertem TLS übernommen")
	}
	if cfg.Level().String() != "DEBUG" {
		t.Errorf("level = %s", cfg.Level())
	}
	if cfg.LogTarget != "stderr" {
		t.Errorf("log target = %q", cfg.LogTarget)
	}
	if got, want := cfg.AccessLogPath(), filepath.Join("/var/log/vbxw", "access.log"); got != want {
		t.Errorf("access log = %q, want %q", got, want)
	}
	if cfg.Request.MaxConcurrent != 8 {
		t.Errorf("request.max_concurrent = %d", cfg.Request.MaxConcurrent)
	}
	listeners := cfg.Listeners()
	if len(listeners) != 1 {
		t.Fatalf("Listener = %d, want 1", len(listeners))
	}
	if got, want := listeners[0].Addr, "127.0.0.1:8081"; got != want {
		t.Errorf("Listener-Adresse = %q, want %q", got, want)
	}
}

func TestLoadContainerTLSRequiresFiles(t *testing.T) {
	clearContainerEnv(t)
	root := containerRoot(t)
	t.Setenv(EnvWebRoot, root)
	t.Setenv(EnvTLSEnabled, "true")

	_, err := LoadContainer()
	if err == nil {
		t.Fatal("TLS ohne Zertifikat und Schlüssel wurde akzeptiert")
	}
	if !strings.Contains(err.Error(), EnvTLSCert) {
		t.Errorf("Fehlermeldung = %v", err)
	}
}

func TestLoadContainerRejectsEqualPortsWithTLS(t *testing.T) {
	clearContainerEnv(t)
	root := containerRoot(t)
	t.Setenv(EnvWebRoot, root)
	t.Setenv(EnvTLSEnabled, "true")
	t.Setenv(EnvHTTPPort, "8443")
	t.Setenv(EnvHTTPSPort, "8443")

	_, err := LoadContainer()
	if err == nil {
		t.Fatal("gleiche Ports bei aktiviertem TLS wurden akzeptiert")
	}
}

func TestLoadContainerInvalidValues(t *testing.T) {
	cases := []struct {
		name  string
		key   string
		value string
	}{
		{"Port keine Zahl", EnvHTTPPort, "http"},
		{"Port zu groß", EnvHTTPSPort, "70000"},
		{"Wahrheitswert", EnvTLSEnabled, "vielleicht"},
		{"Log-Stufe", EnvLogLevel, "laut"},
		{"Log-Ziel", EnvLogTarget, "datei"},
		{"Parallelität", EnvRequestMaxConcurrent, "0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearContainerEnv(t)
			t.Setenv(EnvWebRoot, containerRoot(t))
			t.Setenv(tc.key, tc.value)
			if _, err := LoadContainer(); err == nil {
				t.Fatalf("%s=%q wurde akzeptiert", tc.key, tc.value)
			}
		})
	}
}

func TestLoadContainerRejectsMissingRoot(t *testing.T) {
	clearContainerEnv(t)
	t.Setenv(EnvWebRoot, filepath.Join(t.TempDir(), "fehlt"))
	if _, err := LoadContainer(); err == nil {
		t.Fatal("fehlendes Dokumentenverzeichnis wurde akzeptiert")
	}
}

func TestListenersContainerWithTLS(t *testing.T) {
	cfg := Default()
	cfg.Container = true
	cfg.Server.Address = "0.0.0.0"
	cfg.HTTPPort = 8080
	cfg.HTTPSPort = 8443
	cfg.Server.TLS = TLSConfig{Enabled: true, Cert: "/run/secrets/cert", Key: "/run/secrets/key"}

	listeners := cfg.Listeners()
	if len(listeners) != 2 {
		t.Fatalf("Listener = %d, want 2", len(listeners))
	}
	if got, want := listeners[0].Addr, "0.0.0.0:8080"; got != want {
		t.Errorf("HTTP-Listener = %q, want %q", got, want)
	}
	if listeners[0].TLS.Enabled {
		t.Error("HTTP-Listener hat TLS")
	}
	if got, want := listeners[1].Addr, "0.0.0.0:8443"; got != want {
		t.Errorf("HTTPS-Listener = %q, want %q", got, want)
	}
	if !listeners[1].TLS.Enabled {
		t.Error("HTTPS-Listener hat kein TLS")
	}
}

func TestListenersNative(t *testing.T) {
	cfg := Default()
	if listeners := cfg.Listeners(); len(listeners) != 1 || listeners[0].Addr != "0.0.0.0:80" {
		t.Fatalf("HTTP-Listener = %+v", listeners)
	}

	cfg.Server.TLS = TLSConfig{Enabled: true, Cert: "cert.pem", Key: "key.pem"}
	listeners := cfg.Listeners()
	if len(listeners) != 1 {
		t.Fatalf("Listener = %d, want 1", len(listeners))
	}
	if got, want := listeners[0].Addr, "0.0.0.0:443"; got != want {
		t.Errorf("HTTPS-Listener = %q, want %q", got, want)
	}
	if !listeners[0].TLS.Enabled {
		t.Error("HTTPS-Listener hat kein TLS")
	}
}

func TestLoadContainerPQCOptional(t *testing.T) {
	certFile, keyFile := writeContainerCertificate(t)
	cases := []struct {
		name  string
		value string
		want  *bool
	}{
		{"fehlt", "", nil},
		{"true", "true", boolPointer(true)},
		{"false", "false", boolPointer(false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearContainerEnv(t)
			t.Setenv(EnvWebRoot, containerRoot(t))
			t.Setenv(EnvTLSEnabled, "true")
			t.Setenv(EnvTLSCert, certFile)
			t.Setenv(EnvTLSKey, keyFile)
			t.Setenv(EnvTLSPQC, tc.value)

			cfg, err := LoadContainer()
			if err != nil {
				t.Fatalf("LoadContainer: %v", err)
			}
			got := cfg.Server.TLS.PQC
			switch {
			case tc.want == nil && got != nil:
				t.Errorf("PQC = %v, erwartet nil", *got)
			case tc.want != nil && got == nil:
				t.Errorf("PQC fehlt, erwartet %v", *tc.want)
			case tc.want != nil && *got != *tc.want:
				t.Errorf("PQC = %v, erwartet %v", *got, *tc.want)
			}
		})
	}
}

func TestLoadContainerRejectsInvalidPQC(t *testing.T) {
	certFile, keyFile := writeContainerCertificate(t)
	clearContainerEnv(t)
	t.Setenv(EnvWebRoot, containerRoot(t))
	t.Setenv(EnvTLSEnabled, "true")
	t.Setenv(EnvTLSCert, certFile)
	t.Setenv(EnvTLSKey, keyFile)
	t.Setenv(EnvTLSPQC, "vielleicht")

	if _, err := LoadContainer(); err == nil {
		t.Fatal("ungültiger PQC-Wert wurde akzeptiert")
	}
}

func TestLoadContainerIgnoresPQCWithoutTLS(t *testing.T) {
	clearContainerEnv(t)
	t.Setenv(EnvWebRoot, containerRoot(t))
	t.Setenv(EnvTLSPQC, "vielleicht")

	cfg, err := LoadContainer()
	if err != nil {
		t.Fatalf("LoadContainer: %v", err)
	}
	if cfg.Server.TLS.PQC != nil {
		t.Errorf("PQC wurde ohne TLS übernommen: %v", *cfg.Server.TLS.PQC)
	}
}

func TestLoadContainerFastCGIDefaults(t *testing.T) {
	clearContainerEnv(t)
	t.Setenv(EnvWebRoot, containerRoot(t))

	cfg, err := LoadContainer()
	if err != nil {
		t.Fatalf("LoadContainer: %v", err)
	}
	if !cfg.FastCGIConfigured() {
		t.Error("FastCGI im Container nicht als konfiguriert gemeldet")
	}
	if cfg.FastCGI.Network != "unix" {
		t.Errorf("network = %q", cfg.FastCGI.Network)
	}
	if cfg.FastCGI.Address != defaultContainerFastCGIAddress {
		t.Errorf("address = %q", cfg.FastCGI.Address)
	}
	if cfg.FastCGISocketPerm() != 0o600 {
		t.Errorf("socket_mode = %#o", cfg.FastCGISocketPerm())
	}
}

func TestLoadContainerFastCGIEnv(t *testing.T) {
	clearContainerEnv(t)
	t.Setenv(EnvWebRoot, containerRoot(t))
	t.Setenv(EnvFastCGINetwork, "tcp")
	t.Setenv(EnvFastCGIAddress, "127.0.0.1:9100")
	t.Setenv(EnvFastCGISocketMode, "0660")

	cfg, err := LoadContainer()
	if err != nil {
		t.Fatalf("LoadContainer: %v", err)
	}
	if cfg.FastCGI.Network != "tcp" || cfg.FastCGI.Address != "127.0.0.1:9100" {
		t.Errorf("fastcgi = %+v", cfg.FastCGI)
	}
	if cfg.FastCGISocketPerm() != 0o660 {
		t.Errorf("socket_mode = %#o", cfg.FastCGISocketPerm())
	}
}

func TestLoadContainerFastCGIInherit(t *testing.T) {
	clearContainerEnv(t)
	t.Setenv(EnvWebRoot, containerRoot(t))
	t.Setenv(EnvFastCGINetwork, "inherit")

	cfg, err := LoadContainer()
	if err != nil {
		t.Fatalf("LoadContainer: %v", err)
	}
	if cfg.FastCGI.Network != "inherit" || cfg.FastCGI.Address != "" {
		t.Errorf("fastcgi = %+v", cfg.FastCGI)
	}
}

func TestLoadContainerFastCGIRejectsPublicTCP(t *testing.T) {
	clearContainerEnv(t)
	t.Setenv(EnvWebRoot, containerRoot(t))
	t.Setenv(EnvFastCGINetwork, "tcp")
	t.Setenv(EnvFastCGIAddress, "0.0.0.0:9000")

	if _, err := LoadContainer(); err == nil {
		t.Fatal("öffentliche FastCGI-Bindung wurde akzeptiert")
	}
}

// writeContainerCertificate erzeugt ein temporäres TLS-Paar für Tests.
func writeContainerCertificate(t *testing.T) (certFile, keyFile string) {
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
