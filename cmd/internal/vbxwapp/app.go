// Package vbxwapp bündelt die Initialisierung der VBXW-Startprogramme.
package vbxwapp

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"vbxw/configfile"
	"vbxw/logging"
	"vbxw/service"
	"vbxw/vbxhtml"
)

func LoadConfig(path string) (*configfile.File, error) {
	if configfile.InContainer() {
		return configfile.LoadContainer()
	}
	return configfile.Load(path)
}

func Logger(cfg *configfile.File) (*slog.Logger, io.Closer, error) {
	if cfg.Container {
		return ContainerLogger(cfg.Level(), cfg.LogTarget)
	}
	if strings.TrimSpace(cfg.Logging.File) != "" {
		return fileLogger(cfg)
	}
	return service.Logger(cfg.Level())
}

// AccessLogger öffnet die instanzbezogene Access-Logdatei
// (<Logverzeichnis>/access.log) und liefert einen eigenständigen Logger,
// getrennt vom allgemeinen Betriebslogging.
func AccessLogger(cfg *configfile.File) (*slog.Logger, io.Closer, error) {
	if cfg == nil {
		return nil, nil, fmt.Errorf("Konfiguration fehlt")
	}
	path := cfg.AccessLogPath()
	logger, closer, err := logging.NewAccessLogger(path, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("Access-Log %q: %w", path, err)
	}
	return logger, closer, nil
}

// fileLogger schreibt alle Meldungen der konfigurierten Stufe in die
// Logdatei. Zusätzlich bleibt das bisherige Ziel erhalten: im
// Vordergrundbetrieb die Konsole (bzw. das Journal), im Windows-Dienst das
// Ereignisprotokoll. Im Dienst werden dort nur noch Warnungen und Fehler
// ergänzt, damit das Ereignisprotokoll nicht mit Zugriffszeilen geflutet wird.
func fileLogger(cfg *configfile.File) (*slog.Logger, io.Closer, error) {
	filePart, fileCloser, err := logging.NewFileLogger(logging.FileOptions{
		Level:    cfg.Level(),
		Path:     cfg.Logging.File,
		Rotation: cfg.Logging.Rotation,
	})
	if err != nil {
		return nil, nil, err
	}
	secondaryLevel := cfg.Level()
	if service.IsService() && secondaryLevel < slog.LevelWarn {
		secondaryLevel = slog.LevelWarn
	}
	secondary, secondaryCloser, err := service.Logger(secondaryLevel)
	if err != nil {
		_ = fileCloser.Close()
		return nil, nil, err
	}
	handler := &multiHandler{handlers: []slog.Handler{filePart.Handler(), secondary.Handler()}}
	return slog.New(handler), multiCloser{closers: []io.Closer{fileCloser, secondaryCloser}}, nil
}

type multiCloser struct {
	closers []io.Closer
}

func (m multiCloser) Close() error {
	var first error
	for _, closer := range m.closers {
		if closer == nil {
			continue
		}
		if err := closer.Close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

func ContainerLogger(level slog.Level, target string) (*slog.Logger, io.Closer, error) {
	var out io.Writer
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "", "stdout":
		out = os.Stdout
	case "stderr":
		out = os.Stderr
	default:
		return nil, nil, fmt.Errorf("%s %q ist ungültig (erwartet: stdout oder stderr)", configfile.EnvLogTarget, target)
	}
	return slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level})), nopCloser{}, nil
}

func NewSite(cfg *configfile.File, logger *slog.Logger) (*vbxhtml.Site, error) {
	var preload []string
	if cfg.Preload.Enabled {
		preload = cfg.Preload.Patterns
	}
	site, err := vbxhtml.New(cfg.Server.Root, vbxhtml.Options{
		MaxBodyBytes:  cfg.Request.MaxBody,
		MaxConcurrent: cfg.Request.MaxConcurrent,
		Logger:        logger,
		SessionTTL:    cfg.SessionTimeout(),
		RequireCSRF:   cfg.Request.CSRF,
		SSRF:          &cfg.Security.SSRF,
		NetLimit:      &cfg.Security.Net,
		Preload:       preload,
		ErrorsDir:     errorsDirForConfig(cfg),
	})
	if err != nil {
		return nil, fmt.Errorf("Dokumentenverzeichnis: %w", err)
	}
	return site, nil
}

// errorsDirForConfig liefert das instanzbezogene Fehlerseitenverzeichnis neben
// der config.json. Ohne bekannten Konfigurationspfad (z. B. Containerbetrieb)
// übernimmt vbxhtml die Standardableitung aus dem Dokumentenverzeichnis.
func errorsDirForConfig(cfg *configfile.File) string {
	if cfg == nil || strings.TrimSpace(cfg.BaseDir) == "" {
		return ""
	}
	return filepath.Join(cfg.BaseDir, "errors")
}
