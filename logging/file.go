// Package logging stellt die dateibasierte Protokollierung von VBXW bereit.
//
// Eine Logdatei kann optional rotiert werden: nach Größe (type "size") oder
// täglich um Mitternacht lokaler Zeit (type "daily"). Archive behalten den
// Zeitpunkt der Rotation im Namen und enden auf ".bak". Ohne
// Rotationsangabe wird die Datei unbegrenzt fortgeschrieben.
package logging

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultMaxFiles ist die Standardzahl aufbewahrter Archive.
const DefaultMaxFiles = 5

const (
	archiveTimeLayout = "20060102_150405"
	dayLayout         = "20060102"
	defaultCheckEvery = time.Minute
)

// Rotation beschreibt die automatische Rotation einer Logdatei.
type Rotation struct {
	// Type ist "size" oder "daily".
	Type string `json:"type"`

	// MaxFileSize ist die maximale Größe der aktiven Datei in Bytes und nur
	// bei type "size" zulässig.
	MaxFileSize int64 `json:"max_file_size,omitempty"`

	// MaxFiles ist die Zahl aufbewahrter Archive. 0 bedeutet DefaultMaxFiles.
	MaxFiles int `json:"max_files,omitempty"`
}

// Validate prüft und normalisiert die Rotation. Der Typ wird klein
// geschrieben; fehlende max_files werden auf DefaultMaxFiles gesetzt.
func (r *Rotation) Validate() error {
	if r == nil {
		return nil
	}
	r.Type = strings.ToLower(strings.TrimSpace(r.Type))
	switch r.Type {
	case "size", "daily":
	default:
		return fmt.Errorf("type %q ist ungültig (erwartet: size oder daily)", r.Type)
	}
	if r.MaxFileSize < 0 {
		return errors.New("max_file_size darf nicht negativ sein")
	}
	if r.Type == "size" && r.MaxFileSize == 0 {
		return errors.New("max_file_size fehlt (bei type size erforderlich)")
	}
	if r.Type == "daily" && r.MaxFileSize != 0 {
		return errors.New("max_file_size ist nur bei type size zulässig")
	}
	if r.MaxFiles < 0 {
		return errors.New("max_files darf nicht negativ sein")
	}
	if r.MaxFiles == 0 {
		r.MaxFiles = DefaultMaxFiles
	}
	return nil
}

// FileOptions legt Stufe, Pfad und optionale Rotation einer Logdatei fest.
type FileOptions struct {
	Level    slog.Level
	Path     string
	Rotation *Rotation
}

// NewFileLogger öffnet die Logdatei (Elternverzeichnisse werden angelegt)
// und liefert einen slog-Logger sowie den Closer zum Freigeben der Datei.
func NewFileLogger(opts FileOptions) (*slog.Logger, io.Closer, error) {
	path := strings.TrimSpace(opts.Path)
	if path == "" {
		return nil, nil, errors.New("Logdateipfad fehlt")
	}
	var rotation *Rotation
	if opts.Rotation != nil {
		copied := *opts.Rotation
		if err := copied.Validate(); err != nil {
			return nil, nil, fmt.Errorf("Rotation: %w", err)
		}
		rotation = &copied
	}
	writer, err := openRotatingFile(path, rotation)
	if err != nil {
		return nil, nil, err
	}
	logger := slog.New(slog.NewTextHandler(writer, &slog.HandlerOptions{Level: opts.Level}))
	return logger, writer, nil
}

// rotatingFile ist ein io.Writer, der vor dem Schreiben rotiert und Archive
// nach der Aufbewahrungsgrenze bereinigt. Alle Zugriffe sind serialisiert.
type rotatingFile struct {
	path     string
	rotation *Rotation

	mu     sync.Mutex
	file   *os.File
	day    string
	closed bool

	lastErr string

	stop       chan struct{}
	done       chan struct{}
	closeOnce  sync.Once
	checkEvery time.Duration
	now        func() time.Time
}

func openRotatingFile(path string, rotation *Rotation) (*rotatingFile, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("Logverzeichnis %q: %w", dir, err)
		}
	}
	file, err := openLogFile(path)
	if err != nil {
		return nil, err
	}
	w := &rotatingFile{
		path:       path,
		rotation:   rotation,
		file:       file,
		checkEvery: defaultCheckEvery,
		now:        time.Now,
	}
	if info, err := file.Stat(); err == nil {
		w.day = info.ModTime().Local().Format(dayLayout)
	} else {
		w.day = w.now().Local().Format(dayLayout)
	}
	if rotation != nil && rotation.Type == "daily" {
		w.stop = make(chan struct{})
		w.done = make(chan struct{})
		go w.dailyLoop()
	}
	return w, nil
}

func openLogFile(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("Logdatei %q: %w", path, err)
	}
	return file, nil
}

// Write schreibt einen Logdatensatz und rotiert ihn bei Bedarf vorher.
func (w *rotatingFile) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.file == nil {
		return 0, os.ErrClosed
	}

	now := w.now()
	if w.rotation != nil {
		switch w.rotation.Type {
		case "size":
			if info, err := w.file.Stat(); err == nil && info.Size() > 0 &&
				info.Size()+int64(len(p)) > w.rotation.MaxFileSize {
				if err := w.rotateLocked(now); err != nil {
					w.reportErrorLocked(err)
				}
			}
		case "daily":
			if now.Local().Format(dayLayout) != w.day {
				if err := w.rotateLocked(now); err != nil {
					w.reportErrorLocked(err)
				}
			}
		}
	}

	if w.file == nil {
		return 0, errors.New("Logdatei ist nicht geöffnet")
	}
	return w.file.Write(p)
}

// rotateLocked archiviert die aktive Datei und legt eine neue an. Eine leere
// Datei wird nicht archiviert; bei täglicher Rotation wird nur der Tag
// fortgeschrieben. Der Aufrufer hält w.mu.
func (w *rotatingFile) rotateLocked(now time.Time) error {
	if w.file == nil {
		return errors.New("Logdatei ist nicht geöffnet")
	}
	info, err := w.file.Stat()
	if err != nil {
		return err
	}
	day := now.Local().Format(dayLayout)
	if info.Size() == 0 {
		w.day = day
		w.lastErr = ""
		return nil
	}

	if err := w.file.Close(); err != nil {
		// Ohne schließbare Datei kann nicht sicher umbenannt werden.
		if reopened, openErr := openLogFile(w.path); openErr == nil {
			w.file = reopened
		}
		return err
	}
	w.file = nil

	archive := w.nextArchiveName(now)
	if err := os.Rename(w.path, archive); err != nil {
		reopened, openErr := openLogFile(w.path)
		w.file = reopened
		if openErr != nil {
			return errors.Join(err, openErr)
		}
		return err
	}

	reopened, err := openLogFile(w.path)
	if err != nil {
		return err
	}
	w.file = reopened
	w.day = day
	w.lastErr = ""

	w.removeOldArchivesLocked()
	return nil
}

// reportErrorLocked schreibt einen Rotationsfehler direkt in die aktive
// Datei, ohne erneut zu rotieren. Dieselbe Störung erscheint nur einmal.
func (w *rotatingFile) reportErrorLocked(err error) {
	if err == nil || w.file == nil {
		return
	}
	msg := err.Error()
	if msg == w.lastErr {
		return
	}
	if _, writeErr := w.file.WriteString(w.now().Local().Format(time.RFC3339) +
		" level=ERROR msg=\"Logrotation fehlgeschlagen\" err=" + strconv.Quote(msg) + "\n"); writeErr != nil {
		return
	}
	w.lastErr = msg
}

// removeOldArchivesLocked löscht die ältesten Archive, bis max_files
// eingehalten ist. Die aktive Datei gehört nicht zu den Archiven.
func (w *rotatingFile) removeOldArchivesLocked() {
	if w.rotation == nil || w.rotation.MaxFiles <= 0 {
		return
	}
	archives, err := w.archiveNames()
	if err != nil {
		w.reportErrorLocked(fmt.Errorf("Archive auflisten: %w", err))
		return
	}
	for len(archives) > w.rotation.MaxFiles {
		oldest := archives[0]
		if err := os.Remove(oldest); err != nil && !errors.Is(err, fs.ErrNotExist) {
			w.reportErrorLocked(fmt.Errorf("Archiv %s entfernen: %w", filepath.Base(oldest), err))
			return
		}
		archives = archives[1:]
	}
}

func (w *rotatingFile) archiveNames() ([]string, error) {
	dir := filepath.Dir(w.path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	prefix, suffix := w.archivePattern()
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			names = append(names, filepath.Join(dir, name))
		}
	}
	sort.Strings(names)
	return names, nil
}

func (w *rotatingFile) archivePattern() (prefix, suffix string) {
	base := filepath.Base(w.path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	return stem + "_", ext + ".bak"
}

func (w *rotatingFile) nextArchiveName(now time.Time) string {
	dir := filepath.Dir(w.path)
	base := filepath.Base(w.path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	stamp := now.Local().Format(archiveTimeLayout)

	candidate := filepath.Join(dir, stem+"_"+stamp+ext+".bak")
	for counter := 1; ; counter++ {
		if _, err := os.Lstat(candidate); errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
		candidate = filepath.Join(dir, fmt.Sprintf("%s_%s_%03d%s.bak", stem, stamp, counter, ext))
	}
}

func (w *rotatingFile) dailyLoop() {
	defer close(w.done)
	ticker := time.NewTicker(w.checkEvery)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			return
		case now := <-ticker.C:
			w.mu.Lock()
			if !w.closed && w.file != nil && w.rotation != nil &&
				w.rotation.Type == "daily" && now.Local().Format(dayLayout) != w.day {
				if err := w.rotateLocked(now); err != nil {
					w.reportErrorLocked(err)
				}
			}
			w.mu.Unlock()
		}
	}
}

// Close beendet eine mögliche Rotationsschleife und schließt die Datei.
// Mehrfaches Close ist zulässig.
func (w *rotatingFile) Close() error {
	var err error
	w.closeOnce.Do(func() {
		w.mu.Lock()
		closed := w.closed
		w.mu.Unlock()
		if !closed && w.stop != nil {
			close(w.stop)
			<-w.done
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.closed || w.file == nil {
			w.closed = true
			return
		}
		w.closed = true
		err = w.file.Close()
		w.file = nil
	})
	return err
}
