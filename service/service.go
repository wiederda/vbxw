// Package service kapselt die Betriebssystemintegration von VBXW.
//
// Der Webserver selbst kennt keinen Dienstmanager. Dieses Paket registriert,
// startet und stoppt den Dienst und meldet auf Windows den Lebenszyklus an den
// Service Control Manager. Auf Linux und macOS startet der Dienstmanager die
// Binary im Vordergrund.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const (
	// Name ist der interne Dienstname.
	Name = "vbxw"

	// DisplayName und Description werden im Dienstmanager angezeigt.
	DisplayName = "VBXW Webserver"
	Description = "Eigenständiger Webserver für HTML-Seiten mit eingebettetem VBX-Code."

	// Label ist der launchd-Bezeichner unter macOS.
	Label = "com.vbx.vbxw"
)

// InstallOptions steuert die Dienstinstallation.
type InstallOptions struct {
	// ExePath ist der Pfad der vbxw-Binary. Leer bedeutet laufende Binary.
	ExePath string

	// ConfigPath ist die dauerhaft hinterlegte Konfigurationsdatei.
	ConfigPath string

	// User ist unter Linux und macOS der Benutzer, unter dem der Dienst
	// laufen soll. Leer bedeutet root.
	User string

	// Mode ist der Startmodus: "" oder "standalone" für den Standardbetrieb,
	// "fastcgi" für den FastCGI-Responder.
	Mode string
}

// fastCGI meldet, ob der Dienst im FastCGI-Modus gestartet werden soll.
func (o InstallOptions) fastCGI() bool {
	return strings.EqualFold(strings.TrimSpace(o.Mode), "fastcgi")
}

// RunOptions steuert den Dienstbetrieb.
type RunOptions struct {
	// Name ist der Dienstname. Leer bedeutet Name.
	Name string

	// Logger nimmt Meldungen des Dienstmanagers auf. Nil bedeutet
	// slog.Default.
	Logger *slog.Logger

	// Run startet den Server und kehrt zurück, sobald ctx endet oder ein
	// Fehler auftritt.
	Run func(ctx context.Context) error
}

func (o RunOptions) name() string {
	if strings.TrimSpace(o.Name) != "" {
		return o.Name
	}
	return Name
}

func (o RunOptions) logger() *slog.Logger {
	if o.Logger != nil {
		return o.Logger
	}
	return slog.Default()
}

// executable liefert den Pfad der zu installierenden Binary.
func executable(opts InstallOptions) (string, error) {
	exe := opts.ExePath
	if strings.TrimSpace(exe) == "" {
		running, err := os.Executable()
		if err != nil {
			return "", err
		}
		exe = running
	}
	absolute, err := filepath.Abs(exe)
	if err != nil {
		return "", err
	}
	return absolute, nil
}

// configPath prüft den dauerhaft zu hinterlegenden Konfigurationspfad.
func configPath(opts InstallOptions) (string, error) {
	if strings.TrimSpace(opts.ConfigPath) == "" {
		return "", errors.New("Konfigurationspfad fehlt")
	}
	absolute, err := filepath.Abs(opts.ConfigPath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", fmt.Errorf("Konfiguration %q: %w", absolute, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("Konfiguration %q ist ein Verzeichnis", absolute)
	}
	return absolute, nil
}
