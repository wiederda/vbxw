//go:build darwin

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	launchdDir = "/Library/LaunchDaemons"
	plistName  = Label + ".plist"
	launchdLog = "/var/log/" + Name + ".log"
)

func plistPath() string { return filepath.Join(launchdDir, plistName) }

// IsService meldet unter macOS immer false. launchd startet VBXW im
// Vordergrund und beendet es über Signale.
func IsService() bool { return false }

// Run führt den Server im Vordergrund aus. Die Signalbehandlung übernimmt die
// Kommandozeile.
func Run(opts RunOptions) error { return opts.Run(context.Background()) }

// Install schreibt einen launchd-Daemon und lädt ihn beim Systemstart.
func Install(opts InstallOptions) error {
	if os.Geteuid() != 0 {
		return errors.New("Installation als root erforderlich (z. B. sudo vbxw install)")
	}
	exe, err := executable(opts)
	if err != nil {
		return err
	}
	cfg, err := configPath(opts)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	b.WriteString("<dict>\n")
	b.WriteString("  <key>Label</key><string>" + xmlEscape(Label) + "</string>\n")
	b.WriteString("  <key>ProgramArguments</key>\n  <array>\n")
	b.WriteString("    <string>" + xmlEscape(exe) + "</string>\n")
	b.WriteString("    <string>-config</string>\n")
	b.WriteString("    <string>" + xmlEscape(cfg) + "</string>\n")
	if opts.fastCGI() {
		b.WriteString("    <string>-mode</string>\n")
		b.WriteString("    <string>fastcgi</string>\n")
	}
	b.WriteString("  </array>\n")
	b.WriteString("  <key>WorkingDirectory</key><string>" + xmlEscape(filepath.Dir(cfg)) + "</string>\n")
	if user := strings.TrimSpace(opts.User); user != "" {
		b.WriteString("  <key>UserName</key><string>" + xmlEscape(user) + "</string>\n")
	}
	b.WriteString("  <key>RunAtLoad</key><true/>\n")
	b.WriteString("  <key>KeepAlive</key><true/>\n")
	b.WriteString("  <key>StandardOutPath</key><string>" + xmlEscape(launchdLog) + "</string>\n")
	b.WriteString("  <key>StandardErrorPath</key><string>" + xmlEscape(launchdLog) + "</string>\n")
	b.WriteString("</dict>\n")
	b.WriteString("</plist>\n")

	f, err := os.OpenFile(plistPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("Dienst %q ist bereits installiert (%s)", Name, plistPath())
		}
		return fmt.Errorf("launchd-Datei schreiben: %w", err)
	}
	_, writeErr := io.WriteString(f, b.String())
	closeErr := f.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		_ = os.Remove(plistPath())
		return fmt.Errorf("launchd-Datei schreiben: %w", writeErr)
	}
	if out, err := exec.Command("launchctl", "bootstrap", "system", plistPath()).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl bootstrap: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Uninstall entlädt und entfernt den launchd-Daemon.
func Uninstall() error {
	if os.Geteuid() != 0 {
		return errors.New("Deinstallation als root erforderlich (z. B. sudo vbxw uninstall)")
	}
	_, _ = exec.Command("launchctl", "bootout", "system/"+Label).CombinedOutput()
	if err := os.Remove(plistPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Start lädt den Daemon und startet ihn.
func Start() error {
	bootstrapErr := launchctl("bootstrap", "system", plistPath())
	if err := launchctl("kickstart", "-k", "system/"+Label); err != nil {
		if bootstrapErr != nil {
			return bootstrapErr
		}
		return err
	}
	return nil
}

// Stop entlädt den Daemon. KeepAlive startet ihn danach nicht erneut.
func Stop() error {
	return launchctl("bootout", "system/"+Label)
}

// Status meldet Running, wenn launchd den Daemon kennt.
func Status() (string, error) {
	if _, err := os.Stat(plistPath()); err != nil {
		return "", fmt.Errorf("Dienst %q ist nicht installiert", Name)
	}
	out, err := exec.Command("launchctl", "print", "system/"+Label).CombinedOutput()
	if err != nil {
		if strings.Contains(strings.ToLower(string(out)), "could not find") {
			return "Stopped", nil
		}
		return "Stopped", nil
	}
	return "Running", nil
}

// Logger schreibt auf die Standardfehlerausgabe. launchd leitet sie in die
// konfigurierte Protokolldatei.
func Logger(level slog.Level) (*slog.Logger, io.Closer, error) {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})), nopCloser{}, nil
}

func launchctl(args ...string) error {
	out, err := exec.Command("launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func xmlEscape(value string) string {
	return strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	).Replace(value)
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }
