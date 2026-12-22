//go:build windows

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
)

const eventSourceKey = `SYSTEM\CurrentControlSet\Services\EventLog\Application\` + Name

// IsService meldet, ob der Prozess vom Windows-Dienstmanager gestartet wurde.
func IsService() bool {
	isService, err := svc.IsWindowsService()
	return err == nil && isService
}

// Install registriert VBXW als automatisch startenden Windows-Dienst. Der
// vollständige Konfigurationspfad wird in der Dienstkommandozeile hinterlegt.
func Install(opts InstallOptions) error {
	exe, err := executable(opts)
	if err != nil {
		return err
	}
	cfg, err := configPath(opts)
	if err != nil {
		return err
	}

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("Dienstmanager: %w", err)
	}
	defer m.Disconnect()

	if existing, err := m.OpenService(Name); err == nil {
		existing.Close()
		return fmt.Errorf("Dienst %q existiert bereits", Name)
	}

	args := []string{"-config", cfg}
	if opts.fastCGI() {
		args = append(args, "-mode", "fastcgi")
	}
	s, err := m.CreateService(Name, exe, mgr.Config{
		DisplayName: DisplayName,
		Description: Description,
		StartType:   mgr.StartAutomatic,
	}, args...)
	if err != nil {
		return fmt.Errorf("Dienst anlegen: %w", err)
	}
	defer s.Close()

	// Eine eigene Ereignisquelle erlaubt die Protokollierung im
	// Windows-Ereignisprotokoll. Die Registrierung ist idempotent und
	// repariert auch ältere, unvollständige Einträge. Ein Fehler ist kein
	// Installationshindernis; der Dienst schreibt dann auf die
	// Standardausgabe.
	if err := ensureEventSource(); err != nil {
		fmt.Printf("Hinweis: Ereignisquelle %q konnte nicht registriert werden: %v\n", Name, err)
	}
	return nil
}

// Uninstall stoppt und entfernt den Dienst samt Ereignisquelle.
func Uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("Dienstmanager: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(Name)
	if err != nil {
		return fmt.Errorf("Dienst %q: %w", Name, err)
	}
	defer s.Close()

	status, err := s.Query()
	if err != nil {
		return err
	}
	if status.State != svc.Stopped {
		_, _ = s.Control(svc.Stop)
		if err := waitState(s, svc.Stopped, 15*time.Second); err != nil {
			return err
		}
	}
	if err := s.Delete(); err != nil {
		return fmt.Errorf("Dienst löschen: %w", err)
	}
	_ = eventlog.Remove(Name)
	return nil
}

// Start startet den Dienst und wartet auf den Zustand Running.
func Start() error {
	s, m, err := open(Name)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()

	status, err := s.Query()
	if err != nil {
		return fmt.Errorf("Dienst %q: Zustand nicht abrufbar: %w", Name, err)
	}
	if status.State == svc.Running {
		return nil
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("Dienst starten: %w", err)
	}
	return waitState(s, svc.Running, 30*time.Second)
}

// Stop stoppt den Dienst und wartet auf den Zustand Stopped.
func Stop() error {
	s, m, err := open(Name)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	_, _ = s.Control(svc.Stop)
	return waitState(s, svc.Stopped, 30*time.Second)
}

// Status liefert den Zustand des Dienstes als Text.
func Status() (string, error) {
	s, m, err := open(Name)
	if err != nil {
		// Die reine Statusabfrage ist auch ohne Administratorrechte möglich.
		if state, qerr := queryStatus(Name); qerr == nil {
			return state, nil
		} else if errors.Is(qerr, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return "", fmt.Errorf("Dienst %q existiert nicht", Name)
		}
		return "", err
	}
	defer m.Disconnect()
	defer s.Close()
	status, err := s.Query()
	if err != nil {
		return "", err
	}
	return stateString(status.State), nil
}

// Run meldet den Lebenszyklus an den Dienstmanager und ruft Run auf. Wird der
// Prozess nicht als Dienst gestartet, läuft Run direkt im Vordergrund.
func Run(opts RunOptions) error {
	isService, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if !isService {
		return opts.Run(context.Background())
	}
	return svc.Run(opts.name(), &handler{opts: opts})
}

// handler übersetzt Steuerbefehle des Dienstmanagers in den Server-Lebenszyklus.
type handler struct {
	opts RunOptions
}

func (h *handler) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	logger := h.opts.logger()
	const accepted = svc.AcceptStop | svc.AcceptShutdown

	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- h.opts.Run(ctx)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: accepted}
	current := svc.Status{State: svc.Running, Accepts: accepted}

	stop := func() (bool, uint32) {
		changes <- svc.Status{State: svc.StopPending}
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("Server beendet mit Fehler", "err", err)
			}
		case <-time.After(60 * time.Second):
			logger.Error("Server hat die Beendigungsfrist überschritten")
		}
		changes <- svc.Status{State: svc.Stopped}
		return false, 0
	}

	for {
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				logger.Error("Serverfehler", "err", err)
				changes <- svc.Status{State: svc.Stopped}
				return false, 1
			}
			changes <- svc.Status{State: svc.Stopped}
			return false, 0
		case req, ok := <-requests:
			if !ok {
				return stop()
			}
			switch req.Cmd {
			case svc.Interrogate:
				changes <- current
			case svc.Stop, svc.Shutdown:
				return stop()
			}
		}
	}
}

func open(name string) (*mgr.Service, *mgr.Mgr, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, fmt.Errorf("Dienstmanager: %w", err)
	}
	s, err := m.OpenService(name)
	if err != nil {
		m.Disconnect()
		return nil, nil, fmt.Errorf("Dienst %q: %w", name, err)
	}
	return s, m, nil
}

func queryStatus(name string) (string, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return "", err
	}
	defer windows.CloseServiceHandle(scm)
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return "", err
	}
	h, err := windows.OpenService(scm, ptr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return "", err
	}
	defer windows.CloseServiceHandle(h)
	var status windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(h, &status); err != nil {
		return "", err
	}
	return stateString(svc.State(status.CurrentState)), nil
}

func waitState(s *mgr.Service, want svc.State, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		status, err := s.Query()
		if err != nil {
			return err
		}
		if status.State == want {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("Dienst hat den Zustand %s nicht innerhalb von %s erreicht", stateString(want), timeout)
}

func stateString(state svc.State) string {
	switch state {
	case svc.Stopped:
		return "Stopped"
	case svc.StartPending:
		return "StartPending"
	case svc.StopPending:
		return "StopPending"
	case svc.Running:
		return "Running"
	case svc.ContinuePending:
		return "ContinuePending"
	case svc.PausePending:
		return "PausePending"
	case svc.Paused:
		return "Paused"
	default:
		return "Unknown"
	}
}

// Logger liefert im Dienstbetrieb einen Logger für das Windows-
// Ereignisprotokoll, sonst einen Konsolenlogger.
func Logger(level slog.Level) (*slog.Logger, io.Closer, error) {
	if !IsService() {
		return consoleLogger(level), nopCloser{}, nil
	}
	// RegisterEventSource akzeptiert auch nicht registrierte Quellen. Ohne
	// Registrierung kann Windows die Ereignis-ID aber nicht auflösen und zeigt
	// stattdessen den Systemtext der ID (bei ID 1 „Unzulässige Funktion.“).
	// Deshalb die Quelle bei jedem Dienststart bestmöglich sicherstellen.
	_ = ensureEventSource()
	log, err := eventlog.Open(Name)
	if err != nil {
		// Ohne registrierte Ereignisquelle bleibt der Dienst lauffähig; die
		// Ausgabe geht dann auf die Standardfehlerausgabe.
		return consoleLogger(level), nopCloser{}, nil
	}
	return slog.New(&eventHandler{log: log, level: level}), log, nil
}

// ensureEventSource registriert die Ereignisquelle idempotent mit
// EventCreate.exe als Nachrichtendatei. Dessen Nachrichtentabelle bildet die
// IDs 1 bis 1000 auf %1 ab; die Ereignisbeschreibung zeigt damit den von VBXW
// übergebenen Text. Eine vorhandene, defekte Registrierung wird korrigiert.
func ensureEventSource() error {
	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE, eventSourceKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetDWordValue("CustomSource", 1); err != nil {
		return err
	}
	if err := key.SetExpandStringValue("EventMessageFile", `%SystemRoot%\System32\EventCreate.exe`); err != nil {
		return err
	}
	return key.SetDWordValue("TypesSupported", eventlog.Info|eventlog.Warning|eventlog.Error)
}

func consoleLogger(level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

// eventHandler schreibt slog-Einträge in das Windows-Ereignisprotokoll.
type eventHandler struct {
	log   *eventlog.Log
	level slog.Level

	attrs  []slog.Attr
	groups []string
}

func (h *eventHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level
}

func (h *eventHandler) Handle(_ context.Context, record slog.Record) error {
	var b strings.Builder
	b.WriteString(record.Message)
	appendAttr := func(attr slog.Attr) bool {
		attr.Value = attr.Value.Resolve()
		if attr.Equal(slog.Attr{}) {
			return true
		}
		b.WriteString(" ")
		for _, group := range h.groups {
			b.WriteString(group)
			b.WriteString(".")
		}
		b.WriteString(attr.Key)
		b.WriteString("=")
		b.WriteString(attr.Value.String())
		return true
	}
	for _, attr := range h.attrs {
		appendAttr(attr)
	}
	record.Attrs(appendAttr)

	msg := b.String()
	switch {
	case record.Level >= slog.LevelError:
		return h.log.Error(3, msg)
	case record.Level >= slog.LevelWarn:
		return h.log.Warning(2, msg)
	default:
		return h.log.Info(1, msg)
	}
}

func (h *eventHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	clone := *h
	clone.attrs = append(append([]slog.Attr(nil), h.attrs...), attrs...)
	return &clone
}

func (h *eventHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	clone := *h
	clone.groups = append(append([]string(nil), h.groups...), name)
	return &clone
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }
