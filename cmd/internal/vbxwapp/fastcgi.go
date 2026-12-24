package vbxwapp

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"

	"vbxw"
	"vbxw/configfile"
	"vbxw/fastcgi"
)

// FastCGIListener öffnet den in der Konfiguration festgelegten
// FastCGI-Endpunkt. "inherit" übernimmt einen von stdin übergebenen Listener.
func FastCGIListener(cfg *configfile.File) (net.Listener, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.FastCGI.Network)) {
	case "inherit":
		return fastcgi.Inherited(os.Stdin)
	case "unix", "tcp":
		return fastcgi.Listen(fastcgi.ListenConfig{
			Network:    cfg.FastCGI.Network,
			Address:    cfg.FastCGI.Address,
			SocketMode: cfg.FastCGISocketPerm(),
		})
	default:
		return nil, fmt.Errorf("fastcgi.network %q ist ungültig (erwartet: unix, tcp oder inherit)", cfg.FastCGI.Network)
	}
}

// FastCGIHandler umschließt die gemeinsame Seitenverarbeitung mit denselben
// Schutz- und Protokollierungs-Middlewares wie der Standalone-Betrieb. Der
// Access-Logger ist vom Betriebslogging getrennt; ohne Logger werden
// Access-Zeilen verworfen, damit sie nie im allgemeinen Log landen.
func FastCGIHandler(site http.Handler, logger, accessLogger *slog.Logger) http.Handler {
	if accessLogger == nil {
		accessLogger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return vbxw.Chain(site, vbxw.Recover(logger), vbxw.LogRequests(accessLogger))
}

// RunFastCGI startet den gemeinsamen VBXW-Core als FastCGI-Responder und
// beendet ihn geordnet, sobald ctx endet.
func RunFastCGI(ctx context.Context, cfg *configfile.File, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	accessLogger, accessCloser, err := AccessLogger(cfg)
	if err != nil {
		return err
	}
	defer accessCloser.Close()
	site, err := NewSite(cfg, logger)
	if err != nil {
		return err
	}
	defer site.Close()
	listener, err := FastCGIListener(cfg)
	if err != nil {
		return err
	}
	defer listener.Close()
	handler := FastCGIHandler(http.HandlerFunc(site.ServeHTTP), logger, accessLogger)
	logger.Info("FastCGI gestartet",
		"network", listener.Addr().Network(),
		"address", listener.Addr().String())
	if err := fastcgi.Serve(ctx, listener, handler, cfg.ShutdownTimeout()); err != nil {
		return fmt.Errorf("FastCGI: %w", err)
	}
	logger.Info("FastCGI beendet")
	return nil
}
