package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vbxw/cmd/internal/vbxwapp"
	"vbxw/configfile"
)

func TestParseArgsDefaults(t *testing.T) {
	opts, err := parseArgs(nil)
	if err != nil {
		t.Fatalf("parseArgs: %v", err)
	}
	if opts.command != "" {
		t.Errorf("command = %q", opts.command)
	}
	if opts.configPath != defaultConfig {
		t.Errorf("configPath = %q", opts.configPath)
	}
	if opts.mode != modeStandalone {
		t.Errorf("mode = %q, want %q", opts.mode, modeStandalone)
	}
}

func TestParseArgsMode(t *testing.T) {
	for _, args := range [][]string{
		{"-mode", "fastcgi"},
		{"--mode=FASTCGI"},
		{"-config", "eigene.json", "-mode", "fastcgi"},
	} {
		opts, err := parseArgs(args)
		if err != nil {
			t.Fatalf("parseArgs(%v): %v", args, err)
		}
		if opts.mode != modeFastCGI {
			t.Errorf("parseArgs(%v).mode = %q", args, opts.mode)
		}
		if opts.configPath == "" {
			t.Errorf("parseArgs(%v): configPath fehlt", args)
		}
	}
}

func TestParseArgsCommandAndConfig(t *testing.T) {
	for _, args := range [][]string{
		{"-config", "eigene.json", "install"},
		{"install", "-config", "eigene.json"},
		{"install", "--config=eigene.json"},
	} {
		opts, err := parseArgs(args)
		if err != nil {
			t.Fatalf("parseArgs(%v): %v", args, err)
		}
		if opts.command != "install" || opts.configPath != "eigene.json" {
			t.Errorf("parseArgs(%v) = %+v", args, opts)
		}
	}
}

func TestParseArgsInstallFastCGI(t *testing.T) {
	for _, args := range [][]string{
		{"install", "-config", "eigene.json", "-mode", "fastcgi"},
		{"-mode", "fastcgi", "install", "-config=eigene.json"},
	} {
		opts, err := parseArgs(args)
		if err != nil {
			t.Fatalf("parseArgs(%v): %v", args, err)
		}
		if opts.command != "install" || opts.mode != modeFastCGI || opts.configPath != "eigene.json" {
			t.Errorf("parseArgs(%v) = %+v", args, opts)
		}
	}
}

func TestParseArgsHelpAndVersion(t *testing.T) {
	opts, err := parseArgs([]string{"-h"})
	if err != nil || !opts.showHelp {
		t.Fatalf("help: %+v, %v", opts, err)
	}
	opts, err = parseArgs([]string{"-version"})
	if err != nil || !opts.showVersion {
		t.Fatalf("version: %+v, %v", opts, err)
	}
}

func TestParseArgsErrors(t *testing.T) {
	for _, args := range [][]string{
		{"-config"},
		{"-unbekannt"},
		{"install", "extra"},
		{"-config="},
		{"-mode"},
		{"-mode", "turbo"},
		{"start", "-mode", "fastcgi"},
		{"status", "-mode", "fastcgi"},
		{"-mode", "fastcgi", "uninstall"},
	} {
		if _, err := parseArgs(args); err == nil {
			t.Errorf("parseArgs(%v) wurde akzeptiert", args)
		}
	}
}

func TestUsageListsCommands(t *testing.T) {
	for _, want := range []string{"install", "uninstall", "start", "stop", "status", "-config", "-mode", "fastcgi"} {
		if !strings.Contains(usage(), want) {
			t.Errorf("Hilfe enthält %q nicht", want)
		}
	}
}

// clearContainerEnv entfernt alle Docker-Variablen aus der Testumgebung.
func clearContainerEnv(t *testing.T) {
	t.Helper()
	for _, name := range []string{
		configfile.ContainerEnv,
		configfile.EnvBind,
		configfile.EnvHTTPPort,
		configfile.EnvHTTPSPort,
		configfile.EnvWebRoot,
		configfile.EnvTLSEnabled,
		configfile.EnvTLSCert,
		configfile.EnvTLSKey,
		configfile.EnvLogLevel,
		configfile.EnvLogTarget,
		configfile.EnvLogDir,
		configfile.EnvFastCGINetwork,
		configfile.EnvFastCGIAddress,
		configfile.EnvFastCGISocketMode,
	} {
		t.Setenv(name, "")
	}
}

func TestLoadConfigContainerIgnoresConfigFile(t *testing.T) {
	clearContainerEnv(t)
	t.Setenv(configfile.ContainerEnv, "1")
	t.Setenv(configfile.EnvWebRoot, t.TempDir())

	cfg, err := vbxwapp.LoadConfig(filepath.Join(t.TempDir(), "fehlt.json"))
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if !cfg.Container {
		t.Error("Containerbetrieb wurde nicht erkannt")
	}
}

func TestLoadConfigNativeUsesConfigFile(t *testing.T) {
	clearContainerEnv(t)
	if _, err := vbxwapp.LoadConfig(filepath.Join(t.TempDir(), "fehlt.json")); err == nil {
		t.Fatal("fehlende config.json wurde im nativen Betrieb akzeptiert")
	}
}

func TestContainerLoggerTargets(t *testing.T) {
	for _, target := range []string{"", "stdout", "stderr"} {
		logger, closer, err := vbxwapp.ContainerLogger(slog.LevelInfo, target)
		if err != nil || logger == nil || closer == nil {
			t.Errorf("vbxwapp.ContainerLogger(%q) = %v, %v, %v", target, logger, closer, err)
		}
	}
	if _, _, err := vbxwapp.ContainerLogger(slog.LevelInfo, "datei"); err == nil {
		t.Error("unbekanntes Log-Ziel wurde akzeptiert")
	}
}

func TestHealthHandler(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	healthHandler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Errorf("Status = %d", recorder.Code)
	}
	if got := recorder.Body.String(); got != "ok\n" {
		t.Errorf("Body = %q", got)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
		t.Errorf("Content-Type = %q", got)
	}
}

// freePort liefert einen kurzfristig freien TCP-Port für Testserver.
func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func TestStartServerContainerHealthAndShutdown(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<p>Hallo</p>"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := configfile.Default()
	cfg.Container = true
	cfg.Server.Address = "127.0.0.1"
	cfg.Server.Root = root
	cfg.HTTPPort = freePort(t)
	cfg.HTTPSPort = freePort(t)
	cfg.Server.Port = cfg.HTTPPort
	cfg.Logging.Directory = t.TempDir()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- startServer(ctx, &cfg, logger) }()

	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", cfg.HTTPPort)
	deadline := time.Now().Add(5 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		response, err := http.Get(url)
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				lastErr = nil
				break
			}
			lastErr = fmt.Errorf("Status %d", response.StatusCode)
		} else {
			lastErr = err
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lastErr != nil {
		cancel()
		t.Fatalf("Healthcheck: %v", lastErr)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("startServer: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Server wurde nach dem Beenden nicht freigegeben")
	}
	accessData, err := os.ReadFile(cfg.AccessLogPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(accessData), "path=/healthz") || !strings.Contains(string(accessData), "status=200") {
		t.Errorf("Healthcheck fehlt im Access-Log: %q", accessData)
	}
}
