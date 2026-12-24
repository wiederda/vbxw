package logging

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestNewAccessLoggerWritesUTCKeyValueLine(t *testing.T) {
	previousLocal := time.Local
	time.Local = time.FixedZone("TestZone", 2*60*60)
	t.Cleanup(func() { time.Local = previousLocal })

	path := filepath.Join(t.TempDir(), "logs", AccessLogName)
	logger, closer, err := NewAccessLogger(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	logger.Info("Anfrage", "method", "GET", "path", "/", "status", 200, "bytes", 4686, "duration", "82.12ms")
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	line := string(data)
	if strings.Count(line, "\n") != 1 {
		t.Fatalf("erwartet eine Zeile: %q", line)
	}
	if !regexp.MustCompile(`^time=\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?Z level=INFO msg=Anfrage method=GET path=/ status=200 bytes=4686 duration=82\.12ms\n$`).MatchString(line) {
		t.Errorf("unerwartetes Format: %q", line)
	}
}

func TestNewAccessLoggerRotationAndValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "access.log")
	rotation := &Rotation{Type: "size", MaxFileSize: 100, MaxFiles: 2}
	logger, closer, err := NewAccessLogger(path, rotation)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 6; i++ {
		logger.Info("Anfrage", "path", "/", "status", 200, "bytes", 1, "duration", "0.01ms")
	}
	if err := closer.Close(); err != nil {
		t.Fatal(err)
	}
	archives, err := filepath.Glob(filepath.Join(dir, "access_*.log.bak"))
	if err != nil {
		t.Fatal(err)
	}
	if len(archives) == 0 || len(archives) > 2 {
		t.Fatalf("Rotationsarchive = %v, erwartet 1 bis 2", archives)
	}
	if _, _, err := NewAccessLogger("", nil); err == nil {
		t.Error("leerer Pfad wurde akzeptiert")
	}
	if _, _, err := NewAccessLogger(filepath.Join(dir, "x.log"), &Rotation{Type: "size"}); err == nil {
		t.Error("ungültige Rotation wurde akzeptiert")
	}
}
