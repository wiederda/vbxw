package vbxhtml

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// errCacheClosed meldet Zugriffe auf einen bereits beendeten Übersetzungscache.
var errCacheClosed = errors.New("Übersetzungscache geschlossen")

// cacheEntry ist ein übersetztes Programm samt seiner Quelldateien. Der
// Eintrag wird von allen Anfragen eines Prozesses gemeinsam genutzt, die
// Ausführung erfolgt weiterhin in einer eigenen VM je Anfrage.
type cacheEntry struct {
	page *page
	err  error

	// deps bildet alle gelesenen Dateien (Seite und Includes) auf ihren
	// Stand ab. Ändert sich eine davon, wird die Seite neu übersetzt.
	deps map[string]depStamp

	// refs zählt laufende Anfragen, die diese Fassung verwenden. Eine
	// ersetzte Fassung gibt ihren JIT-Speicher erst frei, wenn keine Anfrage
	// mehr darauf zugreift. Alle Felder werden über Site.mu geschützt.
	refs    int
	retired bool
}

// depStamp beschreibt den Zustand einer Abhängigkeit. exists=false merkt sich
// eine fehlende Datei, damit die Seite neu übersetzt wird, sobald sie
// auftaucht. Der Inhalts-Hash erkennt Änderungen auch bei gleicher Größe und
// Änderungszeit.
type depStamp struct {
	exists  bool
	modTime time.Time
	size    int64
	hash    [sha256.Size]byte
}

func stampBytes(data []byte, modTime time.Time) depStamp {
	return depStamp{
		exists:  true,
		modTime: modTime,
		size:    int64(len(data)),
		hash:    sha256.Sum256(data),
	}
}

func stampOf(file string) depStamp {
	info, err := os.Stat(file)
	if err != nil || info.IsDir() {
		return depStamp{}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return depStamp{}
	}
	return stampBytes(data, info.ModTime())
}

func (d depStamp) equal(other depStamp) bool {
	return d.exists == other.exists &&
		d.size == other.size &&
		d.modTime.Equal(other.modTime) &&
		d.hash == other.hash
}

// compileFlight koordiniert gleichzeitige Erstzugriffe auf dieselbe Datei.
// Nur der erste Zugriff übersetzt; weitere Zugriffe warten auf das Ergebnis
// und verwenden anschließend den Cache.
type compileFlight struct {
	done chan struct{}
}

// load liefert die aktuelle Fassung einer Seite und hält sie für die Dauer
// der Anfrage fest. Hat sich die Datei geändert, wird neu übersetzt. Das
// Lesen und Übersetzen erfolgt außerhalb von Site.mu, damit unterschiedliche
// Dateien unabhängig und ohne globale Serialisierung übersetzt werden können.
func (s *Site) load(file string) (*cacheEntry, error) {
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, errCacheClosed
		}
		if entry, ok := s.cache[file]; ok {
			entry.refs++
			s.mu.Unlock()
			if entry.valid() {
				return entry, entry.err
			}
			s.mu.Lock()
			if s.cache[file] == entry {
				delete(s.cache, file)
				s.retire(entry)
			}
			s.mu.Unlock()
			s.release(entry)
			continue
		}
		if flight, ok := s.flights[file]; ok {
			s.mu.Unlock()
			<-flight.done
			continue
		}
		flight := &compileFlight{done: make(chan struct{})}
		s.flights[file] = flight
		s.mu.Unlock()

		entry := s.compileEntry(file)

		s.mu.Lock()
		delete(s.flights, file)
		var result *cacheEntry
		closed := s.closed
		if closed {
			closePage(entry.page)
			entry.page = nil
			entry.retired = true
		} else {
			if previous, ok := s.cache[file]; ok {
				s.retire(previous)
			}
			entry.refs = 1
			s.cache[file] = entry
			result = entry
		}
		close(flight.done)
		s.mu.Unlock()
		if closed {
			return nil, errCacheClosed
		}
		return result, result.err
	}
}

// compileEntry liest die Seite und ihre Includes und übersetzt sie. Es wird
// ausschließlich übersetzt, kein VBX-Code ausgeführt.
func (s *Site) compileEntry(file string) *cacheEntry {
	deps := make(map[string]depStamp)
	info, err := os.Stat(file)
	if err != nil {
		deps[file] = depStamp{}
		return &cacheEntry{err: err, deps: deps}
	}
	if info.IsDir() {
		deps[file] = depStamp{}
		return &cacheEntry{err: fmt.Errorf("%q ist ein Verzeichnis", file), deps: deps}
	}
	data, err := os.ReadFile(file)
	if err != nil {
		deps[file] = depStamp{}
		return &cacheEntry{err: err, deps: deps}
	}
	deps[file] = stampBytes(data, info.ModTime())
	compiled, compileErr := s.compile(file, string(data), s.includeResolver(deps))
	return &cacheEntry{page: compiled, err: compileErr, deps: deps}
}

// valid meldet, ob Seite und alle eingebundenen Dateien unverändert sind.
func (e *cacheEntry) valid() bool {
	if e == nil || len(e.deps) == 0 {
		return false
	}
	for file, stamp := range e.deps {
		if !stamp.equal(stampOf(file)) {
			return false
		}
	}
	return true
}

// release gibt eine von load gehaltene Fassung wieder frei.
func (s *Site) release(entry *cacheEntry) {
	if entry == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.refs > 0 {
		entry.refs--
	}
	if entry.refs == 0 && entry.retired {
		s.closeEntry(entry)
	}
}

// retire kennzeichnet eine ersetzte Fassung. Der JIT-Speicher wird erst
// freigegeben, wenn keine Anfrage mehr darauf zugreift.
func (s *Site) retire(entry *cacheEntry) {
	if entry == nil || entry.retired {
		return
	}
	entry.retired = true
	if entry.refs <= 0 {
		s.closeEntry(entry)
	}
}

// closeEntry gibt den ausführbaren Speicher einer Seite frei. Der Aufruf
// erfolgt unter Site.mu und nur, wenn keine Anfrage mehr zugreift.
func (s *Site) closeEntry(entry *cacheEntry) {
	closePage(entry.page)
	entry.page = nil
}

// closePage gibt die JIT-Programme einer Seite und ihrer Fragmente frei.
// Der Aufruf erfolgt unter Site.mu und nur, wenn keine Anfrage mehr zugreift.
func closePage(p *page) {
	if p == nil {
		return
	}
	for _, fragment := range p.fragments {
		closePage(fragment)
	}
	p.fragments = nil
	if p.prog != nil {
		p.prog.Close()
		p.prog = nil
	}
}

// Close beendet den Übersetzungscache dieses Prozesses. Alle Cache-Einträge
// werden entfernt; Fassungen, die noch von laufenden Anfragen verwendet
// werden, werden erst nach deren Freigabe geschlossen.
func (s *Site) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	for file, entry := range s.cache {
		delete(s.cache, file)
		s.retire(entry)
	}
	preloadDone := s.preloadDone
	s.mu.Unlock()
	if preloadDone != nil {
		<-preloadDone
	}
	return nil
}

// preload übersetzt alle konfigurierten Preload-Dateien im Hintergrund. Es
// wird ausschließlich übersetzt, kein VBX-Code ausgeführt. Fehler einzelner
// Dateien werden protokolliert; der normale Lazy-Loading-Pfad bleibt erhalten.
func (s *Site) preload() error {
	files, err := s.preloadFiles()
	if err != nil {
		return err
	}
	for _, file := range files {
		entry, loadErr := s.load(file)
		if entry != nil {
			s.release(entry)
		}
		if loadErr == nil {
			continue
		}
		if errors.Is(loadErr, errCacheClosed) {
			return loadErr
		}
		s.logger.Error("Seite vorladen fehlgeschlagen", "page", s.relative(file), "err", loadErr)
	}
	return nil
}

// preloadFiles löst die konfigurierten Muster relativ zum
// Dokumentenverzeichnis auf. Nur HTML-/HTM-Dateien innerhalb des
// Dokumentenverzeichnisses werden berücksichtigt.
func (s *Site) preloadFiles() ([]string, error) {
	seen := make(map[string]bool)
	var files []string
	for _, raw := range s.preloadPatterns {
		pattern := strings.TrimSpace(raw)
		if pattern == "" {
			continue
		}
		portable := strings.ReplaceAll(pattern, `\`, "/")
		if filepath.IsAbs(pattern) || strings.HasPrefix(portable, "/") || filepath.VolumeName(pattern) != "" {
			return nil, fmt.Errorf("Preload %q: absolute Pfade sind nicht erlaubt", raw)
		}
		clean := path.Clean(portable)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return nil, fmt.Errorf("Preload %q liegt außerhalb des Dokumentenverzeichnisses", raw)
		}
		matches, err := filepath.Glob(filepath.Join(s.root.Dir(), filepath.FromSlash(clean)))
		if err != nil {
			return nil, fmt.Errorf("Preload %q: %w", raw, err)
		}
		for _, match := range matches {
			real, ok := s.root.Within(match)
			if !ok || !isPage(real) {
				continue
			}
			info, err := os.Stat(real)
			if err != nil || info.IsDir() {
				continue
			}
			if !seen[real] {
				seen[real] = true
				files = append(files, real)
			}
		}
	}
	sort.Strings(files)
	return files, nil
}
