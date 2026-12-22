package logging

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRotationValidate(t *testing.T) {
	cases := []struct {
		name    string
		input   Rotation
		want    Rotation
		wantErr bool
	}{
		{"size", Rotation{Type: "SIZE", MaxFileSize: 1024}, Rotation{Type: "size", MaxFileSize: 1024, MaxFiles: 5}, false},
		{"daily", Rotation{Type: "daily", MaxFiles: 2}, Rotation{Type: "daily", MaxFiles: 2}, false},
		{"type fehlt", Rotation{MaxFileSize: 1024}, Rotation{}, true},
		{"type falsch", Rotation{Type: "hourly"}, Rotation{Type: "hourly"}, true},
		{"size ohne groesse", Rotation{Type: "size"}, Rotation{Type: "size"}, true},
		{"size negativ", Rotation{Type: "size", MaxFileSize: -1}, Rotation{Type: "size", MaxFileSize: -1}, true},
		{"daily mit groesse", Rotation{Type: "daily", MaxFileSize: 100}, Rotation{Type: "daily", MaxFileSize: 100}, true},
		{"max_files negativ", Rotation{Type: "daily", MaxFiles: -1}, Rotation{Type: "daily", MaxFiles: -1}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rotation := tc.input
			err := rotation.Validate()
			if tc.wantErr {
				if err == nil {
					t.Fatal("Fehler erwartet")
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate: %v", err)
			}
			if rotation != tc.want {
				t.Errorf("Rotation = %+v, want %+v", rotation, tc.want)
			}
		})
	}
	var nilRotation *Rotation
	if err := nilRotation.Validate(); err != nil {
		t.Errorf("nil-Rotation: %v", err)
	}
}

func TestSizeRotationArchivesAndRetention(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "logs", "vbxw.log")
	rotation := &Rotation{Type: "size", MaxFileSize: 50, MaxFiles: 2}
	if err := rotation.Validate(); err != nil {
		t.Fatal(err)
	}
	w, err := openRotatingFile(path, rotation)
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 12, 22, 7, 30, 0, 0, time.Local)
	w.now = func() time.Time { return fixed }

	line := []byte("1234567890123456789012345678901234567890\n") // 41 Bytes
	for i := 0; i < 5; i++ {
		if _, err := w.Write(line); err != nil {
			t.Fatalf("Write %d: %v", i, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	archives, err := filepath.Glob(filepath.Join(dir, "logs", "vbxw_*.log.bak"))
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 2 {
		t.Fatalf("Archive = %v, erwartet 2", archives)
	}
	for _, archive := range archives {
		if !strings.HasPrefix(filepath.Base(archive), "vbxw_20261222_073000") {
			t.Errorf("Archivname ohne Zeitstempel: %s", archive)
		}
	}
	active, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) == 0 || len(active) > 41*2 {
		t.Errorf("aktive Datei hat unerwartete Größe %d", len(active))
	}
}

func TestMultipleRotationsInSameSecond(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vbxw.log")
	rotation := &Rotation{Type: "size", MaxFileSize: 10, MaxFiles: 10}
	if err := rotation.Validate(); err != nil {
		t.Fatal(err)
	}
	w, err := openRotatingFile(path, rotation)
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 12, 22, 7, 30, 0, 0, time.Local)
	w.now = func() time.Time { return fixed }
	for i := 0; i < 4; i++ {
		if _, err := w.Write([]byte("123456789\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	archives, err := filepath.Glob(filepath.Join(dir, "vbxw_*.log.bak"))
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) != 3 {
		t.Fatalf("Archive = %v, erwartet 3", archives)
	}
	want := []string{
		"vbxw_20261222_073000.log.bak",
		"vbxw_20261222_073000_001.log.bak",
		"vbxw_20261222_073000_002.log.bak",
	}
	for i, archive := range archives {
		if base := filepath.Base(archive); base != want[i] {
			t.Errorf("Archiv %d = %s, want %s", i, base, want[i])
		}
	}
}

func TestDailyRotationSkipsEmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vbxw.log")
	rotation := &Rotation{Type: "daily"}
	if err := rotation.Validate(); err != nil {
		t.Fatal(err)
	}
	w, err := openRotatingFile(path, rotation)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	day1 := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	w.now = func() time.Time { return day1 }
	w.mu.Lock()
	err = w.rotateLocked(day1)
	w.day = "20261222"
	w.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	archives, _ := filepath.Glob(filepath.Join(dir, "vbxw_*.log.bak"))
	if len(archives) != 0 {
		t.Fatalf("leere Datei wurde archiviert: %v", archives)
	}

	if _, err := w.Write([]byte("erster Tag\n")); err != nil {
		t.Fatal(err)
	}
	day2 := day1.Add(24 * time.Hour)
	w.now = func() time.Time { return day2 }
	w.mu.Lock()
	if err := w.rotateLocked(day2); err != nil {
		w.mu.Unlock()
		t.Fatal(err)
	}
	w.mu.Unlock()

	archives, _ = filepath.Glob(filepath.Join(dir, "vbxw_*.log.bak"))
	if len(archives) != 1 {
		t.Fatalf("Archive = %v, erwartet 1", archives)
	}
	data, err := os.ReadFile(archives[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "erster Tag\n" {
		t.Errorf("Archivinhalt = %q", data)
	}
	active, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Errorf("aktive Datei nicht leer: %q", active)
	}
}

func TestNoRotationWithoutConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vbxw.log")
	w, err := openRotatingFile(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(strings.Repeat("x", 1024))); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	archives, _ := filepath.Glob(filepath.Join(dir, "vbxw_*.bak"))
	if len(archives) != 0 {
		t.Fatalf("unerwartete Archive: %v", archives)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 1024 {
		t.Errorf("Größe = %d, erwartet 1024", info.Size())
	}
}

func TestNewFileLoggerCreatesDirectoryAndWrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tiefer", "logs", "vbxw.log")
	logger, closer, err := NewFileLogger(FileOptions{
		Level:    slog.LevelDebug,
		Path:     path,
		Rotation: &Rotation{Type: "daily"},
	})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("Testeintrag", "wert", 42)
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "msg=Testeintrag") || !strings.Contains(text, "wert=42") {
		t.Errorf("Loginhalt = %q", text)
	}
	// Zweites Schließen ist zulässig.
	if err := closer.Close(); err != nil {
		t.Errorf("zweites Close: %v", err)
	}
}

func TestNewFileLoggerRejectsInvalidOptions(t *testing.T) {
	if _, _, err := NewFileLogger(FileOptions{Path: ""}); err == nil {
		t.Error("leerer Pfad wurde akzeptiert")
	}
	if _, _, err := NewFileLogger(FileOptions{Path: filepath.Join(t.TempDir(), "x.log"), Rotation: &Rotation{Type: "size"}}); err == nil {
		t.Error("ungültige Rotation wurde akzeptiert")
	}
}
