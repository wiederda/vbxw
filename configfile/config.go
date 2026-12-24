// Package configfile liest die zentrale config.json von VBXW.
//
// Die Datei enthält alle Servereinstellungen. Relative Pfade (Dokumenten-
// verzeichnis, TLS-Dateien) beziehen sich auf das Verzeichnis der
// Konfigurationsdatei, damit ein Dienst unabhängig vom Arbeitsverzeichnis
// gestartet werden kann.
package configfile

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"vbxw/logging"
	"vbxw/netlimit"
	"vbxw/ssrf"
)

const (
	// DefaultName ist der standardmäßig verwendete Dateiname.
	DefaultName = "config.json"

	defaultAddress        = "0.0.0.0"
	defaultHTTPPort       = 80
	defaultHTTPSPort      = 443
	defaultRoot           = "./www"
	defaultSessionTimeout = 30 * time.Minute
	defaultMaxBody        = 1048576
	defaultMaxConcurrent  = 64
	defaultShutdown       = 10 * time.Second
	defaultLogLevel       = "info"

	defaultFastCGISocketMode = "0600"
)

// File ist der vollständige Inhalt der config.json.
type File struct {
	Server   ServerConfig   `json:"server"`
	Session  SessionConfig  `json:"session"`
	Request  RequestConfig  `json:"request"`
	Security SecurityConfig `json:"security"`
	Shutdown ShutdownConfig `json:"shutdown"`
	Logging  LoggingConfig  `json:"logging"`
	FastCGI  FastCGIConfig  `json:"fastcgi"`
	Preload  PreloadConfig  `json:"preload"`

	// Path ist der absolute Pfad der geladenen Datei.
	Path string `json:"-"`

	// BaseDir ist das Verzeichnis der geladenen Datei.
	BaseDir string `json:"-"`

	// Container kennzeichnet den Containerbetrieb. Die folgenden Felder
	// gelten nur dort und werden nicht aus der config.json gelesen.
	Container bool   `json:"-"`
	HTTPPort  int    `json:"-"`
	HTTPSPort int    `json:"-"`
	LogTarget string `json:"-"`

	sessionTimeout  time.Duration
	shutdownTimeout time.Duration

	// fastcgiConfigured zeigt an, ob die Konfigurationsdatei einen Bereich
	// "fastcgi" enthielt. vbxw-fcgi nutzt das, um bei alten Konfigurationen
	// ohne diesen Bereich weiterhin stdin zu übernehmen.
	fastcgiConfigured bool
}

// FastCGIConfigured meldet, ob der FastCGI-Endpunkt ausdrücklich konfiguriert
// wurde. Im Containerbetrieb gilt er immer als konfiguriert.
func (f *File) FastCGIConfigured() bool {
	return f.fastcgiConfigured
}

// ServerConfig beschreibt Dokumentenverzeichnis, Bind-Adresse und TLS.
type ServerConfig struct {
	Root    string    `json:"root"`
	Address string    `json:"address"`
	Port    int       `json:"port"`
	TLS     TLSConfig `json:"tls"`
}

// TLSConfig steuert HTTPS. Cert und Key sind PEM-Dateien.
type TLSConfig struct {
	Enabled bool   `json:"enabled"`
	Cert    string `json:"cert"`
	Key     string `json:"key"`

	// PQC steuert den hybriden Schlüsselaustausch. Nil bedeutet, dass das
	// bisherige TLS-Verhalten unverändert bleibt.
	PQC *bool `json:"pqc,omitempty"`
}

// SessionConfig steuert die Lebensdauer von Sessions.
type SessionConfig struct {
	Timeout string `json:"timeout"`
}

// RequestConfig begrenzt Anfragen und schaltet die CSRF-Prüfung ein.
type RequestConfig struct {
	MaxBody       int64 `json:"max_body"`
	MaxConcurrent int   `json:"max_concurrent"`
	CSRF          bool  `json:"csrf"`
}

// SecurityConfig bündelt sicherheitsrelevante Einstellungen der Instanz.
type SecurityConfig struct {
	SSRF SSRFConfig `json:"ssrf"`
	Net  NetConfig  `json:"net"`
}

// NetConfig steuert die Größenbegrenzung ausgehender HTTP-Antworten. Die
// Standardwerte sind 10mb für Antworten im Speicher und für Downloads.
type NetConfig = netlimit.Config

// SSRFConfig steuert den SSRF-Schutz einer VBXW-Instanz. Der Schutz ist
// standardmäßig aktiv; Ausnahmen werden ausschließlich als exakte IP:Port-Paare
// in Allow freigegeben. Der Alias entspricht dem Konfigurationstyp der
// SSRF-Richtlinie.
type SSRFConfig = ssrf.Config

// ShutdownConfig begrenzt das geordnete Beenden.
type ShutdownConfig struct {
	Timeout string `json:"timeout"`
}

// LoggingConfig legt Protokollierungsstufe, optionale Logdatei und deren
// Rotation fest. Directory ist das instanzbezogene Log-Verzeichnis für
// separate Protokolle wie access.log; ohne Angabe wird bei gesetzter
// Logdatei deren Verzeichnis, sonst logs/ neben der config.json verwendet.
// Ohne Datei bleibt das bisherige Ziel erhalten (im Windows-Dienst das
// Ereignisprotokoll, sonst die Standardfehlerausgabe).
type LoggingConfig struct {
	Level     string            `json:"level"`
	File      string            `json:"file,omitempty"`
	Directory string            `json:"directory,omitempty"`
	Rotation  *logging.Rotation `json:"rotation,omitempty"`
}

// PreloadConfig steuert das optionale Vorladen des Übersetzungscaches. Es
// werden nur Übersetzungen erstellt; VBX-Code wird dabei nicht ausgeführt.
// Patterns sind Glob-Muster relativ zum Dokumentenverzeichnis. Ohne Angabe
// von Patterns werden bei aktiviertem Preloading *.html und *.htm im
// Wurzelverzeichnis vorgeladen.
type PreloadConfig struct {
	Enabled  bool     `json:"enabled"`
	Patterns []string `json:"patterns,omitempty"`
}

// FastCGIConfig beschreibt den FastCGI-Endpunkt. Sicherheitsstandard ist ein
// Unix-Domain-Socket bzw. auf Windows ein TCP-Listener ausschließlich an
// Loopback. Eine öffentliche Bind-Adresse ist nicht zulässig.
type FastCGIConfig struct {
	// Network ist "unix", "tcp" oder "inherit". "inherit" übernimmt einen
	// bereits geöffneten Listener von stdin (z. B. Apache fcgistarter).
	Network string `json:"network"`

	// Address ist bei "unix" der Socket-Pfad (relativ zur config.json),
	// bei "tcp" host:port mit Loopback-Adresse und bei "inherit" leer.
	Address string `json:"address"`

	// SocketMode legt die Dateirechte eines selbst angelegten Unix-Sockets
	// als Oktalwert fest (Standard 0600). Zugriff für andere Benutzer ("o")
	// und Ausführungsrechte sind nicht zulässig.
	SocketMode string `json:"socket_mode"`
}

// defaultFastCGI liefert den sicheren Standard-Endpunkt der jeweiligen
// Plattform. Auf Unix-Systemen ist das ein Unix-Socket im Verzeichnis der
// Konfiguration, auf Windows ein TCP-Listener nur an Loopback.
func defaultFastCGI() FastCGIConfig {
	if runtime.GOOS == "windows" {
		return defaultFastCGIFor("tcp")
	}
	return defaultFastCGIFor("unix")
}

// defaultFastCGIFor liefert die Standardadresse für ein Netzwerk. Damit
// funktioniert eine Konfiguration, die nur fastcgi.network angibt, ohne dass
// eine Adresse des anderen Netzwerks übernommen wird.
func defaultFastCGIFor(network string) FastCGIConfig {
	switch strings.ToLower(strings.TrimSpace(network)) {
	case "tcp":
		return FastCGIConfig{
			Network:    "tcp",
			Address:    "127.0.0.1:9000",
			SocketMode: defaultFastCGISocketMode,
		}
	case "inherit":
		return FastCGIConfig{
			Network:    "inherit",
			SocketMode: defaultFastCGISocketMode,
		}
	default:
		return FastCGIConfig{
			Network:    "unix",
			Address:    "vbxw-fcgi.sock",
			SocketMode: defaultFastCGISocketMode,
		}
	}
}

// Default liefert die Standardwerte der Konfiguration.
func Default() File {
	return File{
		Server: ServerConfig{
			Root:    defaultRoot,
			Address: defaultAddress,
			Port:    0,
		},
		Session: SessionConfig{Timeout: defaultSessionTimeout.String()},
		Request: RequestConfig{MaxBody: defaultMaxBody, MaxConcurrent: defaultMaxConcurrent, CSRF: true},
		Security: SecurityConfig{
			SSRF: SSRFConfig{Enabled: true},
			Net:  netlimit.DefaultConfig(),
		},
		Shutdown: ShutdownConfig{Timeout: defaultShutdown.String()},
		Logging:  LoggingConfig{Level: defaultLogLevel},
		FastCGI:  defaultFastCGI(),
		Preload:  PreloadConfig{Enabled: false},
	}
}

// Load liest, ergänzt und prüft eine Konfigurationsdatei. Fehlende Werte
// werden durch Standardwerte ersetzt; unbekannte Felder und ungültige
// Einstellungen werden abgelehnt.
func Load(path string) (*File, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("Konfigurationspfad %q: %w", path, err)
	}
	data, err := os.ReadFile(absolute)
	if err != nil {
		return nil, fmt.Errorf("Konfiguration %s: %w", path, err)
	}

	cfg := Default()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("Konfiguration %s: %w", path, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("Konfiguration %s: unerwartete weitere Daten", path)
		}
		return nil, fmt.Errorf("Konfiguration %s: %w", path, err)
	}

	// Ergänzt eine nur teilweise angegebene fastcgi-Sektion um die zum
	// gewählten Netzwerk passende Standardadresse.
	cfg.applyFastCGIProbe(data)

	cfg.Path = absolute
	cfg.BaseDir = filepath.Dir(absolute)
	cfg.resolvePaths()
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("Konfiguration %s: %w", path, err)
	}
	return &cfg, nil
}

// applyFastCGIProbe erkennt, welche fastcgi-Felder die Datei tatsächlich
// enthält, und wendet für nicht angegebene Felder netzwerkabhängige
// Standardwerte an. Ohne diesen Schritt würde z. B. fastcgi.network "tcp" auf
// Linux die Unix-Standardadresse erben.
func (f *File) applyFastCGIProbe(data []byte) {
	var probe struct {
		FastCGI map[string]json.RawMessage `json:"fastcgi"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return
	}
	if probe.FastCGI == nil {
		return
	}
	f.fastcgiConfigured = true
	_, networkSet := probe.FastCGI["network"]
	_, addressSet := probe.FastCGI["address"]
	network := strings.ToLower(strings.TrimSpace(f.FastCGI.Network))
	if network != "unix" && network != "tcp" && network != "inherit" {
		// Ungültige Netzwerke bleiben unverändert, damit Validate sie ablehnt.
		return
	}
	defaults := defaultFastCGIFor(network)
	if !networkSet && !addressSet {
		f.FastCGI = defaults
		return
	}
	if networkSet {
		f.FastCGI.Network = defaults.Network
		if !addressSet {
			f.FastCGI.Address = defaults.Address
		}
	}
	if !addressSet && defaults.Network == "inherit" {
		f.FastCGI.Address = ""
	}
	if strings.TrimSpace(f.FastCGI.SocketMode) == "" {
		f.FastCGI.SocketMode = defaultFastCGISocketMode
	}
}

// resolvePaths macht relative Pfade relativ zur Konfigurationsdatei absolut.
func (f *File) resolvePaths() {
	if f.Server.Root != "" {
		f.Server.Root = resolvePath(f.BaseDir, f.Server.Root)
	}
	if f.Server.TLS.Cert != "" {
		f.Server.TLS.Cert = resolvePath(f.BaseDir, f.Server.TLS.Cert)
	}
	if f.Server.TLS.Key != "" {
		f.Server.TLS.Key = resolvePath(f.BaseDir, f.Server.TLS.Key)
	}
	if f.BaseDir != "" && strings.EqualFold(strings.TrimSpace(f.FastCGI.Network), "unix") && f.FastCGI.Address != "" {
		f.FastCGI.Address = resolvePath(f.BaseDir, f.FastCGI.Address)
	}
	if f.Logging.File != "" && f.BaseDir != "" {
		f.Logging.File = resolvePath(f.BaseDir, f.Logging.File)
	}
	if dir := strings.TrimSpace(f.Logging.Directory); dir != "" {
		if f.BaseDir != "" {
			dir = resolvePath(f.BaseDir, dir)
		}
		f.Logging.Directory = dir
	} else {
		f.Logging.Directory = ""
	}
}

func resolvePath(baseDir, value string) string {
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Join(baseDir, value)
}

// Validate prüft alle Einstellungen und lehnt fehlerhafte Werte ab.
func (f *File) Validate() error {
	if strings.TrimSpace(f.Server.Address) == "" {
		return errors.New("server.address fehlt")
	}
	if net.ParseIP(f.Server.Address) == nil && !strings.EqualFold(f.Server.Address, "localhost") {
		return fmt.Errorf("server.address %q ist keine gültige IP-Adresse", f.Server.Address)
	}
	if f.Server.Port < 0 || f.Server.Port > 65535 {
		return fmt.Errorf("server.port %d liegt außerhalb von 0 bis 65535", f.Server.Port)
	}
	if err := f.validateTLS(); err != nil {
		return err
	}
	if strings.TrimSpace(f.Server.Root) == "" {
		return errors.New("server.root fehlt")
	}
	info, err := os.Stat(f.Server.Root)
	if err != nil {
		return fmt.Errorf("server.root %q: %w", f.Server.Root, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("server.root %q ist kein Verzeichnis", f.Server.Root)
	}

	session, err := parseDuration("session.timeout", f.Session.Timeout, defaultSessionTimeout)
	if err != nil {
		return err
	}
	shutdown, err := parseDuration("shutdown.timeout", f.Shutdown.Timeout, defaultShutdown)
	if err != nil {
		return err
	}
	f.sessionTimeout = session
	f.shutdownTimeout = shutdown

	if f.Request.MaxBody <= 0 {
		return fmt.Errorf("request.max_body muss größer als 0 sein (ist %d)", f.Request.MaxBody)
	}
	if f.Request.MaxConcurrent <= 0 {
		return fmt.Errorf("request.max_concurrent muss größer als 0 sein (ist %d)", f.Request.MaxConcurrent)
	}
	if _, err := ssrf.ParseAllowlist(f.Security.SSRF.Allow); err != nil {
		return fmt.Errorf("security.ssrf.allow: %w", err)
	}
	if _, err := netlimit.ParseSize(f.Security.Net.MaxResponseSize); err != nil {
		return fmt.Errorf("security.net.max_response_size: %w", err)
	}
	if _, err := netlimit.ParseSize(f.Security.Net.MaxDownloadSize); err != nil {
		return fmt.Errorf("security.net.max_download_size: %w", err)
	}
	if _, err := ParseLevel(f.Logging.Level); err != nil {
		return err
	}
	if err := f.validateLogging(); err != nil {
		return err
	}
	if err := f.validateFastCGI(); err != nil {
		return err
	}
	if err := f.validatePreload(); err != nil {
		return err
	}
	return nil
}

func (f *File) validatePreload() error {
	if !f.Preload.Enabled {
		return nil
	}
	if len(f.Preload.Patterns) == 0 {
		f.Preload.Patterns = []string{"*.html", "*.htm"}
		return nil
	}
	for i, raw := range f.Preload.Patterns {
		pattern := strings.TrimSpace(raw)
		if pattern == "" {
			return fmt.Errorf("preload.patterns[%d] darf nicht leer sein", i)
		}
		portable := strings.ReplaceAll(pattern, `\`, "/")
		if filepath.IsAbs(pattern) || strings.HasPrefix(portable, "/") || filepath.VolumeName(pattern) != "" {
			return fmt.Errorf("preload.patterns[%d] %q: absolute Pfade sind nicht erlaubt", i, raw)
		}
		clean := path.Clean(portable)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("preload.patterns[%d] %q liegt außerhalb des Dokumentenverzeichnisses", i, raw)
		}
		if _, err := path.Match(clean, "x"); err != nil {
			return fmt.Errorf("preload.patterns[%d] %q: %w", i, raw, err)
		}
		f.Preload.Patterns[i] = portable
	}
	return nil
}

func (f *File) validateLogging() error {
	f.Logging.Directory = strings.TrimSpace(f.Logging.Directory)
	if f.Logging.Directory != "" {
		if info, err := os.Stat(f.Logging.Directory); err == nil && !info.IsDir() {
			return fmt.Errorf("logging.directory %q ist kein Verzeichnis", f.Logging.Directory)
		}
	}
	file := strings.TrimSpace(f.Logging.File)
	if file == "" {
		if f.Logging.Rotation != nil {
			return errors.New("logging.rotation benötigt logging.file")
		}
		return nil
	}
	f.Logging.File = file
	if info, err := os.Stat(file); err == nil && info.IsDir() {
		return fmt.Errorf("logging.file %q ist ein Verzeichnis", file)
	}
	if f.Logging.Rotation != nil {
		if err := f.Logging.Rotation.Validate(); err != nil {
			return fmt.Errorf("logging.rotation: %w", err)
		}
	}
	return nil
}

// LogDirectory liefert das instanzbezogene Verzeichnis für separate
// Protokolle wie access.log. Vorrang hat logging.directory; ohne Angabe wird
// das Verzeichnis der allgemeinen Logdatei oder logs/ neben der Konfiguration
// verwendet (im Container das Arbeitsverzeichnis).
func (f *File) LogDirectory() string {
	if f == nil {
		return ""
	}
	if dir := strings.TrimSpace(f.Logging.Directory); dir != "" {
		return dir
	}
	if file := strings.TrimSpace(f.Logging.File); file != "" {
		return filepath.Dir(file)
	}
	if base := strings.TrimSpace(f.BaseDir); base != "" {
		return filepath.Join(base, "logs")
	}
	return "logs"
}

// AccessLogPath liefert den Pfad der instanzbezogenen Access-Logdatei.
func (f *File) AccessLogPath() string {
	return filepath.Join(f.LogDirectory(), "access.log")
}

func (f *File) validateFastCGI() error {
	network := strings.ToLower(strings.TrimSpace(f.FastCGI.Network))
	switch network {
	case "unix", "tcp", "inherit":
	default:
		return fmt.Errorf("fastcgi.network %q ist ungültig (erwartet: unix, tcp oder inherit)", f.FastCGI.Network)
	}
	f.FastCGI.Network = network
	switch network {
	case "inherit":
		if strings.TrimSpace(f.FastCGI.Address) != "" {
			return errors.New("fastcgi.address muss bei fastcgi.network \"inherit\" leer sein")
		}
	case "unix":
		if strings.TrimSpace(f.FastCGI.Address) == "" {
			return errors.New("fastcgi.address fehlt")
		}
		if _, err := parseSocketMode(f.FastCGI.SocketMode); err != nil {
			return err
		}
	case "tcp":
		if err := validateFastCGITCPAddress(f.FastCGI.Address); err != nil {
			return err
		}
	}
	return nil
}

func parseSocketMode(value string) (os.FileMode, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		raw = defaultFastCGISocketMode
	}
	parsed, err := strconv.ParseUint(raw, 8, 32)
	if err != nil || parsed > 0o777 {
		return 0, fmt.Errorf("fastcgi.socket_mode %q ist kein gültiger Oktalwert (z. B. 0600)", value)
	}
	mode := os.FileMode(parsed)
	if mode&0o600 != 0o600 {
		return 0, fmt.Errorf("fastcgi.socket_mode %q muss dem Eigentümer Lesen und Schreiben erlauben", value)
	}
	if mode&0o111 != 0 {
		return 0, fmt.Errorf("fastcgi.socket_mode %q darf keine Ausführungsrechte enthalten", value)
	}
	if mode&0o007 != 0 {
		return 0, fmt.Errorf("fastcgi.socket_mode %q darf keinen Zugriff für andere Benutzer erlauben", value)
	}
	return mode, nil
}

// FastCGISocketPerm liefert die Dateirechte für einen selbst angelegten
// Unix-Socket. Ungültige Werte sind bereits in Validate abgelehnt worden;
// andernfalls gilt der sichere Standardwert 0600.
func (f *File) FastCGISocketPerm() os.FileMode {
	mode, err := parseSocketMode(f.FastCGI.SocketMode)
	if err != nil {
		return 0o600
	}
	return mode
}

func validateFastCGITCPAddress(address string) error {
	host, portText, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil {
		return fmt.Errorf("fastcgi.address %q: %w", address, err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("fastcgi.address %q muss an eine Loopback-Adresse binden (127.0.0.0/8 oder ::1)", address)
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("fastcgi.address %q hat keine gültige Portnummer (1 bis 65535)", address)
	}
	return nil
}

func (f *File) validateTLS() error {
	tlsCfg := f.Server.TLS
	if !tlsCfg.Enabled {
		if tlsCfg.Cert != "" || tlsCfg.Key != "" {
			return errors.New("server.tls ist deaktiviert, aber cert oder key ist gesetzt")
		}
		return nil
	}
	if tlsCfg.Cert == "" || tlsCfg.Key == "" {
		return errors.New("server.tls benötigt sowohl cert als auch key")
	}
	for _, file := range []struct {
		field string
		path  string
	}{
		{"server.tls.cert", tlsCfg.Cert},
		{"server.tls.key", tlsCfg.Key},
	} {
		info, err := os.Stat(file.path)
		if err != nil {
			return fmt.Errorf("%s %q: %w", file.field, file.path, err)
		}
		if info.IsDir() {
			return fmt.Errorf("%s %q ist ein Verzeichnis", file.field, file.path)
		}
	}
	if _, err := tls.LoadX509KeyPair(tlsCfg.Cert, tlsCfg.Key); err != nil {
		return fmt.Errorf("server.tls: Zertifikat und Schlüssel: %w", err)
	}
	return nil
}

func parseDuration(name, value string, fallback time.Duration) (time.Duration, error) {
	if strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s %q: %w", name, value, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s muss größer als 0 sein", name)
	}
	return d, nil
}

// ParseLevel übersetzt die konfigurierte Protokollierungsstufe.
func ParseLevel(value string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warning", "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("logging.level %q ist ung├╝ltig (erwartet: debug, info, warning, error)", value)
	}
}

// EffectivePort liefert den tats├ñchlichen Port. Bei 0 entscheidet TLS.
func (f *File) EffectivePort() int {
	if f.Server.Port != 0 {
		return f.Server.Port
	}
	if f.Server.TLS.Enabled {
		return defaultHTTPSPort
	}
	return defaultHTTPPort
}

// BindAddr liefert die Bind-Adresse im Format host:port.
func (f *File) BindAddr() string {
	return net.JoinHostPort(f.Server.Address, strconv.Itoa(f.EffectivePort()))
}

// Scheme liefert "http" oder "https".
func (f *File) Scheme() string {
	if f.Server.TLS.Enabled {
		return "https"
	}
	return "http"
}

// SessionTimeout liefert die Lebensdauer einer Session.
func (f *File) SessionTimeout() time.Duration {
	if f.sessionTimeout <= 0 {
		return defaultSessionTimeout
	}
	return f.sessionTimeout
}

// ShutdownTimeout liefert die Frist f├╝r das geordnete Beenden.
func (f *File) ShutdownTimeout() time.Duration {
	if f.shutdownTimeout <= 0 {
		return defaultShutdown
	}
	return f.shutdownTimeout
}

// Level liefert die konfigurierte Protokollierungsstufe. Ein ung├╝ltiger Wert
// ist bereits in Validate abgelehnt worden; hier gilt dann info.
func (f *File) Level() slog.Level {
	level, err := ParseLevel(f.Logging.Level)
	if err != nil {
		return slog.LevelInfo
	}
	return level
}
