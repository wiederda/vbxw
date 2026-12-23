package configfile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// writeConfig legt eine Konfigurationsdatei im temporären Verzeichnis an und
// liefert ein vorhandenes Dokumentenverzeichnis dazu.
func writeConfig(t *testing.T, content string) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "www"), 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

func TestLoadDefaults(t *testing.T) {
	dir, path := writeConfig(t, `{}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Server.Address != "0.0.0.0" {
		t.Errorf("address = %q", cfg.Server.Address)
	}
	if got, want := cfg.EffectivePort(), 80; got != want {
		t.Errorf("port = %d, want %d", got, want)
	}
	if cfg.Server.Root != filepath.Join(dir, "www") {
		t.Errorf("root = %q", cfg.Server.Root)
	}
	if cfg.SessionTimeout() != 30*time.Minute {
		t.Errorf("session.timeout = %s", cfg.SessionTimeout())
	}
	if cfg.ShutdownTimeout() != 10*time.Second {
		t.Errorf("shutdown.timeout = %s", cfg.ShutdownTimeout())
	}
	if cfg.Request.MaxBody != 1048576 {
		t.Errorf("request.max_body = %d", cfg.Request.MaxBody)
	}
	if cfg.Request.MaxConcurrent != 64 {
		t.Errorf("request.max_concurrent = %d", cfg.Request.MaxConcurrent)
	}
	if !cfg.Request.CSRF {
		t.Error("request.csrf muss standardmäßig aktiv sein")
	}
	if !cfg.Security.SSRF.Enabled {
		t.Error("security.ssrf.enabled muss standardmäßig aktiv sein")
	}
	if len(cfg.Security.SSRF.Allow) != 0 {
		t.Errorf("security.ssrf.allow = %v, erwartet leer", cfg.Security.SSRF.Allow)
	}
	if cfg.Security.Net.MaxResponseSize != "10mb" {
		t.Errorf("security.net.max_response_size = %q, erwartet 10mb", cfg.Security.Net.MaxResponseSize)
	}
	if cfg.Security.Net.MaxDownloadSize != "10mb" {
		t.Errorf("security.net.max_download_size = %q, erwartet 10mb", cfg.Security.Net.MaxDownloadSize)
	}
	if cfg.Level().String() != "INFO" {
		t.Errorf("level = %s", cfg.Level())
	}
}

func TestLoadExplicitValues(t *testing.T) {
	_, path := writeConfig(t, `{
  "server": {"root": "www", "address": "127.0.0.1", "port": 8080},
  "session": {"timeout": "5m"},
  "request": {"max_body": 2048, "max_concurrent": 16, "csrf": true},
  "shutdown": {"timeout": "3s"},
  "logging": {"level": "debug"}
}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.BindAddr() != "127.0.0.1:8080" {
		t.Errorf("BindAddr = %q", cfg.BindAddr())
	}
	if cfg.SessionTimeout() != 5*time.Minute {
		t.Errorf("session.timeout = %s", cfg.SessionTimeout())
	}
	if cfg.ShutdownTimeout() != 3*time.Second {
		t.Errorf("shutdown.timeout = %s", cfg.ShutdownTimeout())
	}
	if cfg.Request.MaxBody != 2048 || cfg.Request.MaxConcurrent != 16 || !cfg.Request.CSRF {
		t.Errorf("request = %+v", cfg.Request)
	}
	if cfg.Level().String() != "DEBUG" {
		t.Errorf("level = %s", cfg.Level())
	}
}

func TestEffectivePortUsesTLS(t *testing.T) {
	cfg := Default()
	if got := cfg.EffectivePort(); got != 80 {
		t.Errorf("HTTP-Port = %d", got)
	}
	cfg.Server.TLS.Enabled = true
	if got := cfg.EffectivePort(); got != 443 {
		t.Errorf("HTTPS-Port = %d", got)
	}
	cfg.Server.Port = 8443
	if got := cfg.EffectivePort(); got != 8443 {
		t.Errorf("ausdrücklicher Port = %d", got)
	}
}

func TestLoadSSRFExplicitValues(t *testing.T) {
	_, path := writeConfig(t, `{
  "security": {"ssrf": {"enabled": false, "allow": ["127.0.0.1:8080", "[::1]:8081", "192.168.1.10:5432"]}}
}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Security.SSRF.Enabled {
		t.Error("security.ssrf.enabled wurde nicht übernommen")
	}
	if len(cfg.Security.SSRF.Allow) != 3 {
		t.Fatalf("security.ssrf.allow = %v", cfg.Security.SSRF.Allow)
	}
}

func TestLoadSSRFAllowlistKeepsDefaultEnabled(t *testing.T) {
	_, path := writeConfig(t, `{"security": {"ssrf": {"allow": ["127.0.0.1:8080"]}}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.Security.SSRF.Enabled {
		t.Error("security.ssrf.enabled muss bei fehlendem Feld aktiv bleiben")
	}
	if len(cfg.Security.SSRF.Allow) != 1 || cfg.Security.SSRF.Allow[0] != "127.0.0.1:8080" {
		t.Errorf("security.ssrf.allow = %v", cfg.Security.SSRF.Allow)
	}
}

func TestLoadRejectsInvalidSSRFAllowlist(t *testing.T) {
	invalid := []string{
		`"localhost:8080"`,
		`"127.0.0.1:0"`,
		`"127.0.0.1:70000"`,
		`"10.0.0.0/8:80"`,
		`"*:80"`,
		`"::1:8080"`,
		`"127.0.0.1:abc"`,
	}
	for _, entry := range invalid {
		_, path := writeConfig(t, `{"security": {"ssrf": {"enabled": false, "allow": [`+entry+`]}}}`)
		if _, err := Load(path); err == nil {
			t.Errorf("ungültiger Allowlist-Eintrag %s wurde akzeptiert", entry)
		}
	}
}

func TestLoadNetLimitExplicitValues(t *testing.T) {
	_, path := writeConfig(t, `{
  "security": {"net": {"max_response_size": "2kb", "max_download_size": 4194304}}
}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Security.Net.MaxResponseSize != "2kb" {
		t.Errorf("max_response_size = %q", cfg.Security.Net.MaxResponseSize)
	}
	if cfg.Security.Net.MaxDownloadSize != "4194304" {
		t.Errorf("max_download_size = %q", cfg.Security.Net.MaxDownloadSize)
	}
}

func TestLoadNetLimitPartialKeepsDefaults(t *testing.T) {
	_, path := writeConfig(t, `{"security": {"net": {"max_response_size": "1 MB"}}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Security.Net.MaxResponseSize != "1 MB" {
		t.Errorf("max_response_size = %q", cfg.Security.Net.MaxResponseSize)
	}
	if cfg.Security.Net.MaxDownloadSize != "10mb" {
		t.Errorf("max_download_size = %q, erwartet Standard 10mb", cfg.Security.Net.MaxDownloadSize)
	}
}

func TestLoadRejectsInvalidNetLimit(t *testing.T) {
	invalid := []string{
		`"max_response_size": ""`,
		`"max_response_size": "0"`,
		`"max_response_size": "-1"`,
		`"max_response_size": "-1mb"`,
		`"max_response_size": "1tb"`,
		`"max_response_size": "abc"`,
		`"max_response_size": 0`,
		`"max_response_size": -10`,
		`"max_download_size": ""`,
		`"max_download_size": "0kb"`,
		`"max_download_size": "1.5mb"`,
	}
	for _, field := range invalid {
		_, path := writeConfig(t, `{"security": {"net": {`+field+`}}}`)
		if _, err := Load(path); err == nil {
			t.Errorf("ungültige Einstellung security.net.%s wurde akzeptiert", field)
		}
	}
	_, path := writeConfig(t, `{"security": {"net": {"unbekannt": "1kb"}}}`)
	if _, err := Load(path); err == nil {
		t.Error("unbekanntes Feld in security.net wurde akzeptiert")
	}
}

func TestLoadRejectsUnknownField(t *testing.T) {
	_, path := writeConfig(t, `{"server": {"unbekannt": true}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("unbekanntes Feld wurde akzeptiert")
	}
}

func TestLoadRejectsTrailingData(t *testing.T) {
	_, path := writeConfig(t, `{} {}`)
	if _, err := Load(path); err == nil {
		t.Fatal("weitere Daten wurden akzeptiert")
	}
}

func TestLoadRejectsMissingRoot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"server": {"root": "fehlt"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("fehlendes Dokumentenverzeichnis wurde akzeptiert")
	}
}

func TestLoadRejectsIncompleteTLS(t *testing.T) {
	_, path := writeConfig(t, `{"server": {"tls": {"enabled": true, "cert": "cert.pem"}}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("unvollständiges TLS wurde akzeptiert")
	}
}

func TestLoadRejectsDisabledTLSWithFiles(t *testing.T) {
	_, path := writeConfig(t, `{"server": {"tls": {"enabled": false, "cert": "cert.pem", "key": "key.pem"}}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("deaktiviertes TLS mit Dateien wurde akzeptiert")
	}
}

func TestLoadRejectsInvalidTLSFiles(t *testing.T) {
	dir, path := writeConfig(t, `{"server": {"tls": {"enabled": true, "cert": "cert.pem", "key": "key.pem"}}}`)
	for _, name := range []string{"cert.pem", "key.pem"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("kein PEM"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, err := Load(path)
	if err == nil {
		t.Fatal("fehlerhafte TLS-Dateien wurden akzeptiert")
	}
	if !strings.Contains(err.Error(), "server.tls") {
		t.Errorf("Fehlermeldung = %v", err)
	}
}

func TestLoadPQCOptional(t *testing.T) {
	cases := []struct {
		name  string
		field string
		want  *bool
	}{
		{"fehlt", "", nil},
		{"true", `"pqc": true,`, boolPointer(true)},
		{"false", `"pqc": false,`, boolPointer(false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, path := writeConfig(t, `{"server": {"tls": {`+tc.field+`"enabled": false}}}`)
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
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

func TestLoadRejectsInvalidPQC(t *testing.T) {
	_, path := writeConfig(t, `{"server": {"tls": {"pqc": "ja"}}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("ungültiger PQC-Wert wurde akzeptiert")
	}
}

func boolPointer(value bool) *bool { return &value }

func TestLoadRejectsInvalidAddress(t *testing.T) {
	_, path := writeConfig(t, `{"server": {"address": "keine ip!"}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("ungültige Adresse wurde akzeptiert")
	}
}

func TestLoadRejectsInvalidPort(t *testing.T) {
	_, path := writeConfig(t, `{"server": {"port": 70000}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("ungültiger Port wurde akzeptiert")
	}
}

func TestLoadRejectsInvalidDuration(t *testing.T) {
	_, path := writeConfig(t, `{"session": {"timeout": "bald"}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("ungültige Dauer wurde akzeptiert")
	}
}

func TestLoadRejectsInvalidLevel(t *testing.T) {
	_, path := writeConfig(t, `{"logging": {"level": "laut"}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("ungültige Protokollierungsstufe wurde akzeptiert")
	}
}

func TestLoadRejectsInvalidBodyLimit(t *testing.T) {
	_, path := writeConfig(t, `{"request": {"max_body": 0}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("ungültige Größenbegrenzung wurde akzeptiert")
	}
}

func TestLoadRejectsInvalidMaxConcurrent(t *testing.T) {
	_, path := writeConfig(t, `{"request": {"max_concurrent": 0}}`)
	if _, err := Load(path); err == nil {
		t.Fatal("ungültiges Parallelitätslimit wurde akzeptiert")
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "fehlt.json")); err == nil {
		t.Fatal("fehlende Datei wurde akzeptiert")
	}
}

func TestLoadFastCGIDefaults(t *testing.T) {
	dir, path := writeConfig(t, `{}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.FastCGIConfigured() {
		t.Error("fastcgi wurde ohne Sektion als konfiguriert gemeldet")
	}
	if cfg.FastCGISocketPerm() != 0o600 {
		t.Errorf("socket_mode = %#o, want 0600", cfg.FastCGISocketPerm())
	}
	if runtime.GOOS == "windows" {
		if cfg.FastCGI.Network != "tcp" || cfg.FastCGI.Address != "127.0.0.1:9000" {
			t.Errorf("Windows-Standard = %+v", cfg.FastCGI)
		}
		return
	}
	if cfg.FastCGI.Network != "unix" {
		t.Errorf("network = %q, want unix", cfg.FastCGI.Network)
	}
	if want := filepath.Join(dir, "vbxw-fcgi.sock"); cfg.FastCGI.Address != want {
		t.Errorf("address = %q, want %q", cfg.FastCGI.Address, want)
	}
}

func TestLoadFastCGIExplicitUnix(t *testing.T) {
	dir, path := writeConfig(t, `{"fastcgi": {"network": "unix", "address": "run/fcgi.sock", "socket_mode": "0660"}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !cfg.FastCGIConfigured() {
		t.Error("fastcgi wurde nicht als konfiguriert erkannt")
	}
	if cfg.FastCGI.Network != "unix" {
		t.Errorf("network = %q", cfg.FastCGI.Network)
	}
	if want := filepath.Join(dir, "run", "fcgi.sock"); cfg.FastCGI.Address != want {
		t.Errorf("address = %q, want %q", cfg.FastCGI.Address, want)
	}
	if cfg.FastCGISocketPerm() != 0o660 {
		t.Errorf("socket_mode = %#o, want 0660", cfg.FastCGISocketPerm())
	}
}

func TestLoadFastCGINetworkDefaults(t *testing.T) {
	cases := []struct {
		name    string
		content string
		network string
		address string
		wantAdr string
	}{
		{"inherit", `{"fastcgi": {"network": "inherit"}}`, "inherit", "", ""},
		{"tcp", `{"fastcgi": {"network": "tcp"}}`, "tcp", "127.0.0.1:9000", "127.0.0.1:9000"},
		{"tcp-ipv6", `{"fastcgi": {"network": "tcp", "address": "[::1]:9001"}}`, "tcp", "[::1]:9001", "[::1]:9001"},
		{"unix-default", `{"fastcgi": {"network": "unix"}}`, "unix", "vbxw-fcgi.sock", ""},
		{"upper-case", `{"fastcgi": {"network": "TCP"}}`, "tcp", "127.0.0.1:9000", "127.0.0.1:9000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir, path := writeConfig(t, tc.content)
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.FastCGI.Network != tc.network {
				t.Errorf("network = %q, want %q", cfg.FastCGI.Network, tc.network)
			}
			want := tc.wantAdr
			if want == "" && tc.network == "unix" {
				want = filepath.Join(dir, tc.address)
			}
			if cfg.FastCGI.Address != want {
				t.Errorf("address = %q, want %q", cfg.FastCGI.Address, want)
			}
		})
	}
}

func TestLoadFastCGIRejectsUnsafe(t *testing.T) {
	cases := map[string]string{
		"network":             `{"fastcgi": {"network": "http"}}`,
		"tcp-alle":            `{"fastcgi": {"network": "tcp", "address": "0.0.0.0:9000"}}`,
		"tcp-ipv6-alle":       `{"fastcgi": {"network": "tcp", "address": "[::]:9000"}}`,
		"tcp-lan":             `{"fastcgi": {"network": "tcp", "address": "192.168.1.10:9000"}}`,
		"tcp-hostname":        `{"fastcgi": {"network": "tcp", "address": "localhost:9000"}}`,
		"tcp-ohne-port":       `{"fastcgi": {"network": "tcp", "address": "127.0.0.1"}}`,
		"tcp-port-null":       `{"fastcgi": {"network": "tcp", "address": "127.0.0.1:0"}}`,
		"tcp-port-gross":      `{"fastcgi": {"network": "tcp", "address": "127.0.0.1:70000"}}`,
		"unix-leer":           `{"fastcgi": {"network": "unix", "address": ""}}`,
		"inherit-adresse":     `{"fastcgi": {"network": "inherit", "address": "127.0.0.1:9000"}}`,
		"mode-andere":         `{"fastcgi": {"network": "unix", "socket_mode": "0644"}}`,
		"mode-ausfuehrbar":    `{"fastcgi": {"network": "unix", "socket_mode": "0601"}}`,
		"mode-ohne-schreiben": `{"fastcgi": {"network": "unix", "socket_mode": "0400"}}`,
		"mode-ungueltig":      `{"fastcgi": {"network": "unix", "socket_mode": "abc"}}`,
		"mode-zu-gross":       `{"fastcgi": {"network": "unix", "socket_mode": "06000"}}`,
		"unbekanntes-feld":    `{"fastcgi": {"network": "unix", "listen": "ja"}}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			_, path := writeConfig(t, content)
			if _, err := Load(path); err == nil {
				t.Fatalf("Konfiguration wurde akzeptiert: %s", content)
			}
		})
	}
}
