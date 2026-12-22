package vbxw

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewAppliesDefaults(t *testing.T) {
	server, err := New(Config{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cfg := server.Config()
	if cfg.Addr != DefaultAddr {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.ShutdownTimeout != 10*time.Second {
		t.Errorf("ShutdownTimeout = %s", cfg.ShutdownTimeout)
	}
}

func TestConfigValidateRejectsBadAddr(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Addr = "ohne-port"
	if err := cfg.Validate(); err == nil {
		t.Error("ungültige Adresse wurde akzeptiert")
	}
}

func TestConfigValidateRejectsHalfTLS(t *testing.T) {
	cfg := DefaultConfig()
	cfg.TLS = TLSConfig{CertFile: "nur-zertifikat.pem"}
	if err := cfg.Validate(); err == nil {
		t.Error("unvollständiges TLS wurde akzeptiert")
	}
}

func TestTLSValidateAcceptsFiles(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "cert.pem")
	key := filepath.Join(dir, "key.pem")
	for _, file := range []string{cert, key} {
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := (TLSConfig{CertFile: cert, KeyFile: key}).Validate(); err != nil {
		t.Errorf("TLSValidate: %v", err)
	}
}
