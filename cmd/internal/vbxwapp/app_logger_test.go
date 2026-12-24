package vbxwapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vbxw/configfile"
)

func TestLoggerWritesConfiguredFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "www"), 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.json")
	content := `{
  "server": {"root": "www", "address": "127.0.0.1", "port": 9080},
  "logging": {
    "level": "debug",
    "file": "logs/vbxw.log",
    "rotation": {"type": "size", "max_file_size": 4096, "max_files": 2}
  }
}`
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := configfile.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	logger, closer, err := Logger(cfg)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("Dateiprotokoll aktiv", "test", true)
	logger.Debug("Debugzeile")
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cfg.Logging.File)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "msg=\"Dateiprotokoll aktiv\"") {
		t.Errorf("Infozeile fehlt: %q", text)
	}
	if !strings.Contains(text, "msg=Debugzeile") {
		t.Errorf("Debugzeile fehlt: %q", text)
	}
}

func TestAccessLoggerSeparateFromGeneralLog(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "www"), 0o755); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(dir, "config.json")
	content := `{
  "server": {"root": "www", "address": "127.0.0.1", "port": 9080},
  "logging": {
    "level": "info",
    "file": "logs/vbxw.log"
  }
}`
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := configfile.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	general, generalCloser, err := Logger(cfg)
	if err != nil {
		t.Fatal(err)
	}
	access, accessCloser, err := AccessLogger(cfg)
	if err != nil {
		t.Fatal(err)
	}
	general.Info("Server gestartet")
	access.Info("Anfrage", "method", "GET", "path", "/", "status", 200, "bytes", 2, "duration", "0.10ms")
	if err := generalCloser.Close(); err != nil {
		t.Fatal(err)
	}
	if err := accessCloser.Close(); err != nil {
		t.Fatal(err)
	}
	generalData, err := os.ReadFile(cfg.Logging.File)
	if err != nil {
		t.Fatal(err)
	}
	accessPath := filepath.Join(dir, "logs", "access.log")
	if cfg.AccessLogPath() != accessPath {
		t.Fatalf("AccessLogPath = %q, want %q", cfg.AccessLogPath(), accessPath)
	}
	accessData, err := os.ReadFile(accessPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(generalData), "msg=Anfrage") {
		t.Errorf("Access-Zeile im allgemeinen Log: %q", generalData)
	}
	if !strings.Contains(string(generalData), "Server gestartet") {
		t.Errorf("Betriebsmeldung fehlt: %q", generalData)
	}
	if strings.Contains(string(accessData), "Server gestartet") {
		t.Errorf("Betriebsmeldung im Access-Log: %q", accessData)
	}
	if !strings.Contains(string(accessData), "msg=Anfrage") || !strings.Contains(string(accessData), "path=/") {
		t.Errorf("Access-Zeile fehlt: %q", accessData)
	}
}

func TestAccessLoggerSeparateInstances(t *testing.T) {
	base := t.TempDir()
	var paths []string
	for _, name := range []string{"website-a", "website-b"} {
		dir := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Join(dir, "www"), 0o755); err != nil {
			t.Fatal(err)
		}
		configPath := filepath.Join(dir, "config.json")
		if err := os.WriteFile(configPath, []byte(`{"server": {"root": "www"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := configfile.Load(configPath)
		if err != nil {
			t.Fatal(err)
		}
		access, closer, err := AccessLogger(cfg)
		if err != nil {
			t.Fatal(err)
		}
		access.Info("Anfrage", "method", "GET", "path", "/"+name, "status", 200, "bytes", 0, "duration", "0.00ms")
		if err := closer.Close(); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(dir, "logs", "access.log")
		if cfg.AccessLogPath() != want {
			t.Fatalf("%s: AccessLogPath = %q, want %q", name, cfg.AccessLogPath(), want)
		}
		paths = append(paths, want)
	}
	for i, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(data), "/website-") {
			t.Errorf("Access-Log %d = %q", i, data)
		}
		other := []string{"a", "b"}[1-i]
		if strings.Contains(string(data), "/website-"+other) {
			t.Errorf("Access-Log %d enthält fremde Instanz: %q", i, data)
		}
	}
}

func TestAccessLoggerError(t *testing.T) {
	if _, _, err := AccessLogger(nil); err == nil {
		t.Error("nil-Konfiguration wurde akzeptiert")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "datei")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := configfile.Default()
	cfg.Logging.Directory = file
	if _, _, err := AccessLogger(&cfg); err == nil {
		t.Error("Datei als Logverzeichnis wurde akzeptiert")
	}
}

func TestLoggerRespectsConfiguredLevel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "vbxw.log")
	logger, closer, err := Logger(&configfile.File{
		Logging: configfile.LoggingConfig{Level: "warning", File: path},
	})
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("unterdrückt")
	logger.Warn("sichtbar")
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "unterdrückt") {
		t.Errorf("Infozeile trotz Stufe warning geschrieben: %q", data)
	}
	if !strings.Contains(string(data), "sichtbar") {
		t.Errorf("Warnzeile fehlt: %q", data)
	}
}
