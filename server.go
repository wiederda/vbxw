package vbxw

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
)

// Server ist ein konfigurierter HTTP- oder HTTPS-Server.
type Server struct {
	cfg    Config
	logger *slog.Logger
	router *Router

	mu          sync.Mutex
	middlewares []Middleware
	httpSrv     *http.Server
	ln          net.Listener
	started     bool

	handlerMu sync.RWMutex
	handler   http.Handler
}

// New erzeugt einen Server aus der Konfiguration. Fehlende Werte werden durch
// Standardwerte ersetzt.
func New(cfg Config) (*Server, error) {
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{cfg: cfg, logger: logger, router: NewRouter()}
	s.rebuild()
	return s, nil
}

// newHTTPServer erzeugt den net/http-Server aus der Konfiguration. Für jeden
// Start entsteht ein frischer Server, damit ein Server nach dem Beenden nicht
// mit einem verbrauchten http.Server weiterarbeitet.
func (s *Server) newHTTPServer() *http.Server {
	return &http.Server{
		Addr: s.cfg.Addr,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.handlerFor().ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: s.cfg.ReadHeaderTimeout,
		ReadTimeout:       s.cfg.ReadTimeout,
		WriteTimeout:      s.cfg.WriteTimeout,
		IdleTimeout:       s.cfg.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(s.logger.Handler(), slog.LevelWarn),
	}
}

// Router liefert den Router des Servers.
func (s *Server) Router() *Router { return s.router }

// Handler liefert die vollständige Handler-Kette einschließlich Middleware.
func (s *Server) Handler() http.Handler { return s.handlerFor() }

// Use hängt Middleware an. Die zuerst übergebene Middleware liegt außen.
// Use muss vor Start aufgerufen werden.
func (s *Server) Use(mw ...Middleware) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		panic("vbxw: Use nach Start")
	}
	s.middlewares = append(s.middlewares, mw...)
	s.rebuild()
}

// rebuild setzt die Handler-Kette neu zusammen. Recover liegt immer außen.
func (s *Server) rebuild() {
	chain := make([]Middleware, 0, len(s.middlewares)+1)
	chain = append(chain, Recover(s.logger))
	chain = append(chain, s.middlewares...)
	handler := Chain(s.router, chain...)
	s.handlerMu.Lock()
	s.handler = handler
	s.handlerMu.Unlock()
}

func (s *Server) handlerFor() http.Handler {
	s.handlerMu.RLock()
	defer s.handlerMu.RUnlock()
	return s.handler
}

// Start öffnet die Bind-Adresse und bedient Anfragen in einer Goroutine.
// Bei konfiguriertem TLS wird die Verbindung mit TLS gesichert.
func (s *Server) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return errors.New("vbxw: Server läuft bereits")
	}

	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("vbxw: listen %s: %w", s.cfg.Addr, err)
	}
	if s.cfg.TLS.Enabled() {
		certificate, err := tls.LoadX509KeyPair(s.cfg.TLS.CertFile, s.cfg.TLS.KeyFile)
		if err != nil {
			ln.Close()
			return fmt.Errorf("vbxw: TLS: %w", err)
		}
		ln = tls.NewListener(ln, &tls.Config{
			Certificates:     []tls.Certificate{certificate},
			MinVersion:       tls.VersionTLS12,
			CurvePreferences: s.cfg.TLS.curvePreferences(),
		})
	}

	srv := s.newHTTPServer()
	s.httpSrv = srv
	s.ln = ln
	s.started = true
	scheme := "http"
	if s.cfg.TLS.Enabled() {
		scheme = "https"
	}
	s.logger.Info("vbxw: Server gestartet", "scheme", scheme, "addr", ln.Addr().String())

	go func(srv *http.Server, listener net.Listener) {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.logger.Error("vbxw: Serverfehler", "err", err)
		}
	}(srv, ln)
	return nil
}

// Serve startet den Server und wartet, bis ctx endet. Danach wird innerhalb
// von cfg.ShutdownTimeout geordnet beendet.
func (s *Server) Serve(ctx context.Context) error {
	if err := s.Start(); err != nil {
		return err
	}
	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
	defer cancel()
	if err := s.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("vbxw: Shutdown: %w", err)
	}
	return nil
}

// Shutdown beendet den Server geordnet. Mehrfache Aufrufe sind unschädlich.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpSrv
	started := s.started
	s.started = false
	s.mu.Unlock()
	if !started || srv == nil {
		return nil
	}
	err := srv.Shutdown(ctx)
	if err != nil {
		// Nach Ablauf der Frist bleiben Verbindungen offen. Close gibt den
		// Lauschsocket frei, damit der Prozess beendet werden kann.
		_ = srv.Close()
	}
	s.mu.Lock()
	// Ein paralleler Start kann bereits einen neuen Server gesetzt haben.
	// Nur den eigenen Zustand zurücksetzen.
	if s.httpSrv == srv {
		s.ln = nil
		s.httpSrv = nil
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.logger.Info("vbxw: Server beendet")
	return nil
}

// Addr liefert die tatsächliche Bind-Adresse. Bei Port 0 ist das erst nach
// Start die vom Betriebssystem vergebene Adresse.
func (s *Server) Addr() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ln != nil {
		return s.ln.Addr().String()
	}
	return s.cfg.Addr
}

// Config liefert die wirksame Konfiguration.
func (s *Server) Config() Config { return s.cfg }
