// vbxw-fcgi betreibt den gemeinsamen VBXW-Core als FastCGI-Responder.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"vbxw/cmd/internal/vbxwapp"
	"vbxw/configfile"
)

// Version wird beim Build gesetzt.
var Version = "dev"

func main() { os.Exit(run(os.Args[1:])) }

func run(args []string) int {
	flags := flag.NewFlagSet("vbxw-fcgi", flag.ContinueOnError)
	configPath := flags.String("config", configfile.DefaultName, "Konfigurationsdatei")
	version := flags.Bool("version", false, "Version anzeigen")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "vbxw-fcgi: unerwartete Argumente")
		return 2
	}
	if *version {
		fmt.Println("vbxw-fcgi " + Version)
		return 0
	}
	cfg, err := vbxwapp.LoadConfig(*configPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vbxw-fcgi:", err)
		return 1
	}
	// Alte Konfigurationen ohne fastcgi-Bereich verwendeten bei vbxw-fcgi
	// immer den von stdin übergebenen Listener. Dieses Verhalten bleibt
	// erhalten; ein konfigurierter fastcgi-Bereich hat Vorrang.
	if !cfg.Container && !cfg.FastCGIConfigured() {
		cfg.FastCGI.Network = "inherit"
		cfg.FastCGI.Address = ""
	}
	logger, closer, err := vbxwapp.Logger(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vbxw-fcgi:", err)
		return 1
	}
	defer closer.Close()
	slog.SetDefault(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := vbxwapp.RunFastCGI(ctx, cfg, logger); err != nil {
		logger.Error("FastCGI beendet mit Fehler", "err", err)
		return 1
	}
	return 0
}
