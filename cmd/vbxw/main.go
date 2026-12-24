// vbxw ist ein eigenständiger Webserver für HTML-Seiten mit eingebettetem
// VBX-Code.
//
// Der Befehl ist unabhängig von VBXD. Er liefert die Dateien eines
// Verzeichnisses aus und führt die VBX-Codeblöcke in HTML-/HTM-Seiten
// serverseitig aus. Anfrage- und Antwortdaten stellt das Modul "web" bereit;
// der HTTP-Server liegt in vbxw, die Seitenverarbeitung in
// vbxw/vbxhtml. Alle Servereinstellungen stehen in einer config.json.
// Im Containerbetrieb (VBXW_CONTAINER=1) werden sie stattdessen aus den
// VBXW_*-Umgebungsvariablen gelesen.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"vbxw"
	"vbxw/cmd/internal/vbxwapp"
	"vbxw/configfile"
	"vbxw/service"
)

// Version wird beim Build per -ldflags "-X main.Version=..." gesetzt.
var Version = "dev"

const defaultConfig = configfile.DefaultName

func usage() string {
	return fmt.Sprintf(`vbxw %s — Webserver für HTML-Seiten mit VBX-Code

Aufruf:
  vbxw [-config <datei>] [-mode standalone|fastcgi]
  vbxw [-config <datei>] [-mode fastcgi] install
  vbxw uninstall|start|stop|status
  vbxw -h
  vbxw -version

Ohne Befehl wird der Server gestartet. Alle Servereinstellungen stehen in
einer config.json (Standard: config.json im aktuellen Verzeichnis). Relative
Pfade in der Datei beziehen sich auf das Verzeichnis der Datei. Im Modus
fastcgi nimmt VBXW Anfragen eines externen Webservers (Apache, nginx) am
Bereich "fastcgi" der Konfiguration entgegen; ohne -mode bleibt der
bisherige Standalone-Betrieb unverändert.

Die Seiten liegen im Verzeichnis von server.root. HTML- und HTM-Dateien
dürfen VBX-Codeblöcke enthalten:

  <h1>Hallo</h1>
  <vbx>
      web.Write("<p>Name: " & web.Html(web.Query("name", "Welt")) & "</p>")
  </vbx>

Das HTML außerhalb der Blöcke bleibt unverändert; jeder Block wird
serverseitig ausgeführt und seine Ausgabe ersetzt den Block. Alle übrigen
Dateien werden statisch ausgeliefert.

Optionen:
  -config <datei>   Konfigurationsdatei (Standard %s)
  -mode <modus>     Servermodus: standalone (Standard) oder fastcgi
  -version          Version anzeigen
  -h                Hilfe anzeigen

Befehle:
  install           Betriebssystemdienst installieren (Windows, systemd, launchd)
  uninstall         Betriebssystemdienst entfernen
  start             Dienst starten
  stop              Dienst stoppen
  status            Dienststatus anzeigen

Dienstbefehle benötigen in der Regel erhöhte Rechte. Die Installation
hinterlegt den vollständigen Pfad der Konfigurationsdatei dauerhaft. Mit
"-mode fastcgi" wird der Dienst als FastCGI-Responder eingerichtet; ohne
-mode bleibt es beim Standalone-Betrieb.

Hinweise:
  - Seiten werden beim ersten Zugriff übersetzt und bei Änderung der Datei
    automatisch neu übersetzt.
  - Der VBX-Code wird pro Anfrage in einer eigenen VM ausgeführt. Bis zur
    Grenze request.max_concurrent laufen Anfragen parallel; ein langsamer
    Netzaufruf blockiert andere Anfragen nicht. Jede Anfrage erhält eigene
    Seitenvariablen.
  - Ist VBXW_CONTAINER=1 gesetzt, liest VBXW die Einstellungen aus den
    VBXW_*-Umgebungsvariablen. Eine config.json wird dann nicht verwendet;
    -config bleibt ohne Wirkung.
  - Eine Dienstdatei (.vbb) wird nicht benötigt.`, Version, defaultConfig)
}

const (
	modeStandalone = "standalone"
	modeFastCGI    = "fastcgi"
)

type cliOptions struct {
	command     string
	configPath  string
	mode        string
	showHelp    bool
	showVersion bool
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	opts, err := parseArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "vbxw: %v\n\n%s\n", err, usage())
		return 2
	}
	if opts.showHelp {
		fmt.Println(usage())
		return 0
	}
	if opts.showVersion {
		fmt.Println("vbxw " + Version)
		return 0
	}

	switch opts.command {
	case "":
		return serve(opts.configPath, opts.mode)
	case "install":
		return install(opts.configPath, opts.mode)
	case "uninstall", "start", "stop", "status":
		return manage(opts.command)
	default:
		fmt.Fprintf(os.Stderr, "vbxw: unbekannter Befehl %q\n\n%s\n", opts.command, usage())
		return 2
	}
}

// parseArgs liest Optionen und einen optionalen Befehl in beliebiger
// Reihenfolge. Es gibt genau einen Befehl.
func parseArgs(args []string) (cliOptions, error) {
	opts := cliOptions{configPath: defaultConfig, mode: modeStandalone}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help" || arg == "-help":
			opts.showHelp = true
		case arg == "-version" || arg == "--version":
			opts.showVersion = true
		case arg == "-config" || arg == "--config":
			if i+1 >= len(args) {
				return opts, errors.New("Option -config benötigt einen Dateinamen")
			}
			i++
			opts.configPath = args[i]
		case strings.HasPrefix(arg, "-config=") || strings.HasPrefix(arg, "--config="):
			opts.configPath = arg[strings.IndexByte(arg, '=')+1:]
		case arg == "-mode" || arg == "--mode":
			if i+1 >= len(args) {
				return opts, errors.New("Option -mode benötigt einen Wert (standalone oder fastcgi)")
			}
			i++
			opts.mode = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "-mode=") || strings.HasPrefix(arg, "--mode="):
			opts.mode = strings.ToLower(strings.TrimSpace(arg[strings.IndexByte(arg, '=')+1:]))
		case strings.HasPrefix(arg, "-"):
			return opts, fmt.Errorf("unbekannte Option %q", arg)
		default:
			if opts.command != "" {
				return opts, fmt.Errorf("unerwarteter Parameter %q", arg)
			}
			opts.command = strings.ToLower(arg)
		}
	}
	if strings.TrimSpace(opts.configPath) == "" {
		return opts, errors.New("Konfigurationsdatei fehlt")
	}
	switch opts.mode {
	case modeStandalone, modeFastCGI:
	default:
		return opts, fmt.Errorf("unbekannter Modus %q (erwartet: standalone oder fastcgi)", opts.mode)
	}
	if opts.command != "" && opts.mode != modeStandalone && opts.command != "install" {
		return opts, errors.New("Option -mode ist nur beim Serverstart und bei install zulässig")
	}
	return opts, nil
}

// serve lädt die Konfiguration und startet den Webserver im gewählten Modus.
func serve(configPath, mode string) int {
	cfg, err := vbxwapp.LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "vbxw: %v\n", err)
		return 1
	}
	logger, closer, err := vbxwapp.Logger(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "vbxw: Protokollierung: %v\n", err)
		return 1
	}
	defer closer.Close()
	slog.SetDefault(logger)

	runServer := func(ctx context.Context) error {
		if mode == modeFastCGI {
			return vbxwapp.RunFastCGI(ctx, cfg, logger)
		}
		return startServer(ctx, cfg, logger)
	}

	if service.IsService() {
		if err := service.Run(service.RunOptions{Logger: logger, Run: runServer}); err != nil {
			logger.Error("Dienst beendet mit Fehler", "err", err)
			return 1
		}
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runServer(ctx); err != nil {
		logger.Error("Server beendet mit Fehler", "err", err)
		return 1
	}
	return 0
}

// healthHandler beantwortet den Healthcheck. Der Aufruf durchläuft den
// vollständigen HTTP-Pfad und belegt damit, dass der Server Anfragen annimmt.
func healthHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok\n")
	})
}

// startServer baut Seitenverarbeitung und alle konfigurierten HTTP-/HTTPS-
// Listener auf. Der Health-Endpunkt steht nur im Containerbetrieb bereit.
func startServer(ctx context.Context, cfg *configfile.File, logger *slog.Logger) error {
	accessLogger, accessCloser, err := vbxwapp.AccessLogger(cfg)
	if err != nil {
		return err
	}
	defer accessCloser.Close()

	site, err := vbxwapp.NewSite(cfg, logger)
	if err != nil {
		return err
	}
	defer site.Close()

	listeners := cfg.Listeners()
	servers := make([]*vbxw.Server, 0, len(listeners))
	for _, listener := range listeners {
		serverCfg := vbxw.DefaultConfig()
		serverCfg.Addr = listener.Addr
		serverCfg.TLS = vbxw.TLSConfig{
			CertFile: listener.TLS.Cert,
			KeyFile:  listener.TLS.Key,
			PQC:      listener.TLS.PQC,
		}
		serverCfg.ShutdownTimeout = cfg.ShutdownTimeout()
		serverCfg.Logger = logger

		server, err := vbxw.New(serverCfg)
		if err != nil {
			return fmt.Errorf("Serverkonfiguration %s: %w", listener.Addr, err)
		}
		server.Use(vbxw.LogRequests(accessLogger))
		if cfg.Container {
			server.Router().Get("/healthz", healthHandler())
		}
		server.Router().Any("/*pfad", site)
		servers = append(servers, server)
	}

	for i, server := range servers {
		if err := server.Start(); err != nil {
			if shutdownErr := shutdownServers(servers[:i], cfg.ShutdownTimeout()); shutdownErr != nil {
				logger.Error("Server beenden", "err", shutdownErr)
			}
			return err
		}
	}

	<-ctx.Done()
	return shutdownServers(servers, cfg.ShutdownTimeout())
}

// shutdownServers beendet alle Server gemeinsam innerhalb einer Frist.
func shutdownServers(servers []*vbxw.Server, timeout time.Duration) error {
	if len(servers) == 0 {
		return nil
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	errs := make([]error, len(servers))
	var wg sync.WaitGroup
	for i, server := range servers {
		wg.Add(1)
		go func(i int, server *vbxw.Server) {
			defer wg.Done()
			errs[i] = server.Shutdown(shutdownCtx)
		}(i, server)
	}
	wg.Wait()
	return errors.Join(errs...)
}

// install prüft die Konfiguration und registriert den Betriebssystemdienst.
func install(configPath, mode string) int {
	cfg, err := configfile.Load(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "vbxw: %v\n", err)
		return 1
	}
	if err := service.Install(service.InstallOptions{ConfigPath: cfg.Path, Mode: mode}); err != nil {
		fmt.Fprintf(os.Stderr, "vbxw: %v\n", err)
		return 1
	}
	fmt.Printf("Dienst %q installiert.\n", service.Name)
	return 0
}

// manage führt einen Dienstbefehl aus.
func manage(command string) int {
	var (
		state string
		err   error
	)
	switch command {
	case "uninstall":
		err = service.Uninstall()
	case "start":
		err = service.Start()
	case "stop":
		err = service.Stop()
	case "status":
		state, err = service.Status()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "vbxw: %v\n", err)
		return 1
	}
	if command == "status" {
		fmt.Printf("Dienst %q: %s\n", service.Name, state)
		return 0
	}
	fmt.Printf("Dienst %q: %s ausgeführt.\n", service.Name, command)
	return 0
}
