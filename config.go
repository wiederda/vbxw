package vbxw

import (
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"time"
)

const (
	// DefaultAddr bindet den Server standardmäßig nur an localhost.
	DefaultAddr = "127.0.0.1:8080"
)

// TLSConfig beschreibt ein Serverzertifikat für HTTPS. Sind beide Felder
// leer, läuft der Server über HTTP. Ein einzelnes Feld ist ein Fehler.
type TLSConfig struct {
	CertFile string
	KeyFile  string

	// PQC steuert den hybriden Schlüsselaustausch. Nil lässt das
	// Standardverhalten von Go unverändert. true bietet die von Go
	// unterstützten hybriden Verfahren an, false beschränkt sich auf
	// klassische Verfahren.
	PQC *bool
}

// Enabled meldet, ob TLS konfiguriert ist.
func (t TLSConfig) Enabled() bool {
	return t.CertFile != "" || t.KeyFile != ""
}

// curvePreferences übersetzt die PQC-Einstellung in tls.Config.CurvePreferences.
// Nil bedeutet, dass die Go-Standardwerte unverändert gelten.
func (t TLSConfig) curvePreferences() []tls.CurveID {
	if t.PQC == nil {
		return nil
	}
	classical := []tls.CurveID{
		tls.X25519,
		tls.CurveP256,
		tls.CurveP384,
		tls.CurveP521,
	}
	if !*t.PQC {
		return classical
	}
	// Hybride Verfahren nach Go-Standard; die Reihenfolge wertet crypto/tls
	// intern aus. Klassische Verfahren bleiben als Rückfall verfügbar.
	return append([]tls.CurveID{
		tls.X25519MLKEM768,
		tls.SecP256r1MLKEM768,
		tls.SecP384r1MLKEM1024,
	}, classical...)
}

// Validate prüft, ob Zertifikat und Schlüssel vollständig und lesbar sind.
func (t TLSConfig) Validate() error {
	if !t.Enabled() {
		return nil
	}
	if t.CertFile == "" || t.KeyFile == "" {
		return errors.New("TLS benötigt sowohl Zertifikat als auch Schlüssel")
	}
	for _, file := range []string{t.CertFile, t.KeyFile} {
		info, err := os.Stat(file)
		if err != nil {
			return fmt.Errorf("TLS-Datei %s: %w", file, err)
		}
		if info.IsDir() {
			return fmt.Errorf("TLS-Datei %s ist ein Verzeichnis", file)
		}
	}
	return nil
}

// Config steuert den Webserver. Nullwerte werden durch DefaultConfig ersetzt.
type Config struct {
	// Addr ist die Bind-Adresse im Format host:port.
	Addr string

	// TLS aktiviert HTTPS, sobald Zertifikat und Schlüssel gesetzt sind.
	TLS TLSConfig

	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration

	// ShutdownTimeout begrenzt das geordnete Beenden.
	ShutdownTimeout time.Duration

	// Logger ist der Ziel-Logger. Nil bedeutet slog.Default.
	Logger *slog.Logger
}

// DefaultConfig liefert die Standardwerte. Die Bindung an localhost ist
// absichtlich restriktiv.
func DefaultConfig() Config {
	return Config{
		Addr:              DefaultAddr,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
		ShutdownTimeout:   10 * time.Second,
	}
}

// applyDefaults füllt Nullwerte mit den Standardwerten.
func (c *Config) applyDefaults() {
	def := DefaultConfig()
	if strings.TrimSpace(c.Addr) == "" {
		c.Addr = def.Addr
	}
	if c.ReadHeaderTimeout <= 0 {
		c.ReadHeaderTimeout = def.ReadHeaderTimeout
	}
	if c.ReadTimeout <= 0 {
		c.ReadTimeout = def.ReadTimeout
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = def.WriteTimeout
	}
	if c.IdleTimeout <= 0 {
		c.IdleTimeout = def.IdleTimeout
	}
	if c.ShutdownTimeout <= 0 {
		c.ShutdownTimeout = def.ShutdownTimeout
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
}

// Validate prüft Adresse und TLS-Angaben.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Addr) == "" {
		return errors.New("addr fehlt")
	}
	if _, _, err := net.SplitHostPort(c.Addr); err != nil {
		return fmt.Errorf("addr %q ist keine gültige Adresse host:port: %w", c.Addr, err)
	}
	if err := c.TLS.Validate(); err != nil {
		return err
	}
	if c.ShutdownTimeout <= 0 {
		return errors.New("shutdown_timeout muss größer als 0 sein")
	}
	return nil
}
