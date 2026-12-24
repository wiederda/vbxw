package configfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoggingFileRelativePathAndRotation(t *testing.T) {
	dir, path := writeConfig(t, `{
  "logging": {
    "level": "debug",
    "file": "logs/vbxw.log",
    "rotation": {"type": "SIZE", "max_file_size": 2048}
  }
}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := filepath.Join(dir, "logs", "vbxw.log")
	if cfg.Logging.File != want {
		t.Errorf("logging.file = %q, want %q", cfg.Logging.File, want)
	}
	if cfg.Logging.Rotation == nil {
		t.Fatal("logging.rotation fehlt")
	}
	if cfg.Logging.Rotation.Type != "size" || cfg.Logging.Rotation.MaxFileSize != 2048 || cfg.Logging.Rotation.MaxFiles != 5 {
		t.Errorf("Rotation = %+v", cfg.Logging.Rotation)
	}
}

func TestLoggingDailyRotation(t *testing.T) {
	_, path := writeConfig(t, `{
  "logging": {
    "file": "vbxw.log",
    "rotation": {"type": "daily", "max_files": 3}
  }
}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Logging.Rotation == nil || cfg.Logging.Rotation.Type != "daily" || cfg.Logging.Rotation.MaxFiles != 3 {
		t.Fatalf("Rotation = %+v", cfg.Logging.Rotation)
	}
}

func TestLoggingValidation(t *testing.T) {
	cases := []struct {
		name string
		json string
	}{
		{"rotation ohne datei", `{"logging": {"rotation": {"type": "daily"}}}`},
		{"unbekannter typ", `{"logging": {"file": "a.log", "rotation": {"type": "hourly"}}}`},
		{"size ohne groesse", `{"logging": {"file": "a.log", "rotation": {"type": "size"}}}`},
		{"daily mit groesse", `{"logging": {"file": "a.log", "rotation": {"type": "daily", "max_file_size": 100}}}`},
		{"negative archive", `{"logging": {"file": "a.log", "rotation": {"type": "daily", "max_files": -1}}}`},
		{"unbekanntes feld", `{"logging": {"file": "a.log", "rotation": {"type": "daily", "unbekannt": 1}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, path := writeConfig(t, tc.json)
			if _, err := Load(path); err == nil {
				t.Fatal("ungültige Protokollierung wurde akzeptiert")
			}
		})
	}
}

func TestLoggingDirectoryAndAccessLogPath(t *testing.T) {
	dir, path := writeConfig(t, `{"logging": {"directory": "logs"}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	wantDir := filepath.Join(dir, "logs")
	if cfg.LogDirectory() != wantDir {
		t.Errorf("LogDirectory = %q, want %q", cfg.LogDirectory(), wantDir)
	}
	if got, want := cfg.AccessLogPath(), filepath.Join(wantDir, "access.log"); got != want {
		t.Errorf("AccessLogPath = %q, want %q", got, want)
	}
}

func TestLoggingAccessLogPathDerivation(t *testing.T) {
	dir, path := writeConfig(t, `{"logging": {"file": "protokolle/vbxw.log"}}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := filepath.Join(dir, "protokolle", "access.log")
	if cfg.AccessLogPath() != want {
		t.Errorf("AccessLogPath = %q, want %q", cfg.AccessLogPath(), want)
	}

	dir, path = writeConfig(t, `{}`)
	cfg, err = Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(dir, "logs", "access.log"); cfg.AccessLogPath() != want {
		t.Errorf("AccessLogPath ohne Angabe = %q, want %q", cfg.AccessLogPath(), want)
	}

	dir, path = writeConfig(t, `{"logging": {"directory": "   "}}`)
	cfg, err = Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(dir, "logs", "access.log"); cfg.AccessLogPath() != want {
		t.Errorf("AccessLogPath bei leerem directory = %q, want %q", cfg.AccessLogPath(), want)
	}
}

func TestLoggingDirectoryRejectsFile(t *testing.T) {
	_, path := writeConfig(t, `{"logging": {"directory": "www/index.html"}}`)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "www", "index.html"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Datei als logging.directory wurde akzeptiert")
	}
}

func TestLoggingFileRejectsDirectory(t *testing.T) {
	dir, path := writeConfig(t, `{"logging": {"file": "www"}}`)
	if filepath.Clean(dir) == "" {
		t.Fatal("unreachable")
	}
	if info, err := os.Stat(filepath.Join(dir, "www")); err != nil || !info.IsDir() {
		t.Fatal("Testverzeichnis fehlt")
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Verzeichnis als logging.file wurde akzeptiert")
	}
}
