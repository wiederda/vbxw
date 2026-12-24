package configfile

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Umgebungsvariablen des Containerbetriebs. Sie werden ausschließlich
// ausgewertet, wenn VBXW_CONTAINER den Wert "1" hat. Im nativen Betrieb
// bleiben sie unberücksichtigt; dort gilt weiterhin die config.json.
const (
	ContainerEnv = "VBXW_CONTAINER"

	EnvBind       = "VBXW_BIND"
	EnvHTTPPort   = "VBXW_HTTP_PORT"
	EnvHTTPSPort  = "VBXW_HTTPS_PORT"
	EnvWebRoot    = "VBXW_WEBROOT"
	EnvTLSEnabled = "VBXW_TLS_ENABLED"
	EnvTLSCert    = "VBXW_TLS_CERT"
	EnvTLSKey     = "VBXW_TLS_KEY"
	EnvTLSPQC     = "VBXW_TLS_PQC"
	EnvLogLevel   = "VBXW_LOG_LEVEL"
	EnvLogTarget  = "VBXW_LOG_TARGET"
	EnvLogDir     = "VBXW_LOG_DIR"

	EnvRequestMaxConcurrent = "VBXW_REQUEST_MAX_CONCURRENT"

	EnvFastCGINetwork    = "VBXW_FASTCGI_NETWORK"
	EnvFastCGIAddress    = "VBXW_FASTCGI_ADDRESS"
	EnvFastCGISocketMode = "VBXW_FASTCGI_SOCKET_MODE"

	// Interne Standardports wie im nativen Betrieb. Compose erlaubt dem
	// unprivilegierten Containerbenutzer das Binden über
	// net.ipv4.ip_unprivileged_port_start=0. Die Host-Portfreigaben sind
	// davon unabhängig. Das Dokumentenverzeichnis liegt unterhalb von
	// /var/html/vbxw, damit das Geschwisterverzeichnis /var/html/vbxw/errors
	// die Standard-Fehlerseiten aufnehmen kann.
	defaultContainerRoot           = "/var/html/vbxw/www"
	defaultContainerHTTPPort       = 80
	defaultContainerHTTPSPort      = 443
	defaultContainerLogTarget      = "stdout"
	defaultContainerFastCGINetwork = "unix"
	defaultContainerFastCGIAddress = "/var/lib/vbxw/fastcgi.sock"
)

// Listener beschreibt einen internen HTTP- oder HTTPS-Listener.
type Listener struct {
	Addr string
	TLS  TLSConfig
}

// InContainer meldet, ob VBXW im Containerbetrieb läuft. Nur der ausdrückliche
// Wert "1" aktiviert ihn; jeder andere Wert gilt als nativer Betrieb.
func InContainer() bool {
	return strings.TrimSpace(os.Getenv(ContainerEnv)) == "1"
}

// LoadContainer liest die Konfiguration des Containerbetriebs ausschließlich
// aus den VBXW_*-Umgebungsvariablen. Nicht gesetzte Variablen verwenden die
// festgelegten Standardwerte. Eine config.json wird nicht herangezogen.
func LoadContainer() (*File, error) {
	cfg := Default()
	cfg.Container = true
	cfg.fastcgiConfigured = true
	cfg.Server.Address = envOrDefault(EnvBind, defaultAddress)
	cfg.Server.Root = filepath.Clean(envOrDefault(EnvWebRoot, defaultContainerRoot))

	httpPort, err := envPort(EnvHTTPPort, defaultContainerHTTPPort)
	if err != nil {
		return nil, err
	}
	httpsPort, err := envPort(EnvHTTPSPort, defaultContainerHTTPSPort)
	if err != nil {
		return nil, err
	}
	cfg.HTTPPort = httpPort
	cfg.HTTPSPort = httpsPort

	tlsEnabled, err := envBool(EnvTLSEnabled, false)
	if err != nil {
		return nil, err
	}
	cfg.Server.TLS.Enabled = tlsEnabled
	if tlsEnabled {
		if httpPort == httpsPort {
			return nil, fmt.Errorf("%s und %s dürfen bei aktiviertem TLS nicht gleich sein (beide %d)", EnvHTTPPort, EnvHTTPSPort, httpPort)
		}
		cfg.Server.TLS.Cert = envOrDefault(EnvTLSCert, "")
		cfg.Server.TLS.Key = envOrDefault(EnvTLSKey, "")
		if cfg.Server.TLS.Cert == "" || cfg.Server.TLS.Key == "" {
			return nil, fmt.Errorf("TLS ist aktiviert, aber %s oder %s fehlt", EnvTLSCert, EnvTLSKey)
		}
		pqc, err := envOptionalBool(EnvTLSPQC)
		if err != nil {
			return nil, err
		}
		cfg.Server.TLS.PQC = pqc
		cfg.Server.Port = httpsPort
	} else {
		// Ohne TLS werden Zertifikat und Schlüssel nicht verwendet. Die
		// Variablen dürfen gesetzt bleiben, damit eine Compose-Datei für
		// Betrieb hinter einem Reverse Proxy unverändert bleibt.
		cfg.Server.TLS.Cert = ""
		cfg.Server.TLS.Key = ""
		cfg.Server.TLS.PQC = nil
		cfg.Server.Port = httpPort
	}

	cfg.Logging.Level = envOrDefault(EnvLogLevel, defaultLogLevel)
	cfg.Logging.Directory = envOrDefault(EnvLogDir, "logs")
	cfg.LogTarget = envOrDefault(EnvLogTarget, defaultContainerLogTarget)
	if err := validateLogTarget(cfg.LogTarget); err != nil {
		return nil, err
	}

	maxConcurrent, err := envPositiveInt(EnvRequestMaxConcurrent, defaultMaxConcurrent)
	if err != nil {
		return nil, err
	}
	cfg.Request.MaxConcurrent = maxConcurrent

	fastcgiNetwork := strings.ToLower(strings.TrimSpace(envOrDefault(EnvFastCGINetwork, defaultContainerFastCGINetwork)))
	cfg.FastCGI.Network = fastcgiNetwork
	switch fastcgiNetwork {
	case "inherit":
		cfg.FastCGI.Address = strings.TrimSpace(os.Getenv(EnvFastCGIAddress))
	case "tcp":
		cfg.FastCGI.Address = envOrDefault(EnvFastCGIAddress, "127.0.0.1:9000")
	default:
		cfg.FastCGI.Address = envOrDefault(EnvFastCGIAddress, defaultContainerFastCGIAddress)
	}
	cfg.FastCGI.SocketMode = envOrDefault(EnvFastCGISocketMode, defaultFastCGISocketMode)

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Listeners liefert die internen Listener. Im nativen Betrieb ist es genau
// einer. Im Containerbetrieb lauscht VBXW auf dem HTTP-Port und bei
// aktiviertem TLS zusätzlich auf dem HTTPS-Port, damit Host-Portfreigaben,
// Healthcheck und Reverse-Proxy-Betrieb unabhängig voneinander bleiben.
func (f *File) Listeners() []Listener {
	if !f.Container {
		return []Listener{{Addr: f.BindAddr(), TLS: f.Server.TLS}}
	}

	httpPort := f.HTTPPort
	if httpPort <= 0 {
		httpPort = defaultContainerHTTPPort
	}
	out := []Listener{{
		Addr: net.JoinHostPort(f.Server.Address, strconv.Itoa(httpPort)),
	}}
	if f.Server.TLS.Enabled {
		httpsPort := f.HTTPSPort
		if httpsPort <= 0 {
			httpsPort = defaultContainerHTTPSPort
		}
		out = append(out, Listener{
			Addr: net.JoinHostPort(f.Server.Address, strconv.Itoa(httpsPort)),
			TLS:  f.Server.TLS,
		})
	}
	return out
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envPort(name string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s %q ist keine Portnummer", name, raw)
	}
	if value == 0 {
		return fallback, nil
	}
	if value < 0 || value > 65535 {
		return 0, fmt.Errorf("%s %d liegt außerhalb von 1 bis 65535", name, value)
	}
	return value, nil
}

func envPositiveInt(name string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("%s %q ist keine ganze Zahl", name, raw)
	}
	if value <= 0 {
		return 0, fmt.Errorf("%s %d muss größer als 0 sein", name, value)
	}
	return value, nil
}

func envBool(name string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s %q ist kein Wahrheitswert (erwartet: true oder false)", name, raw)
	}
	return value, nil
}

// envOptionalBool liest einen optionalen Wahrheitswert. Eine nicht gesetzte
// oder leere Variable liefert nil und lässt damit das Standardverhalten
// unverändert.
func envOptionalBool(name string) (*bool, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return nil, fmt.Errorf("%s %q ist kein Wahrheitswert (erwartet: true oder false)", name, raw)
	}
	return &value, nil
}

func validateLogTarget(value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "stdout", "stderr":
		return nil
	default:
		return fmt.Errorf("%s %q ist ungültig (erwartet: stdout oder stderr)", EnvLogTarget, value)
	}
}
