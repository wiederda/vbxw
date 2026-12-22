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
