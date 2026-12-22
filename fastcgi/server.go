// Package fastcgi betreibt einen VBXW-Handler über einen FastCGI-Listener.
package fastcgi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/fcgi"
	"sync"
	"time"
)

// drainDelay ist das kurze Auslaufintervall nach Abschluss aller Handler,
// bevor verbliebene Leerlauf-/Keep-Alive-Verbindungen geschlossen werden.
// In dieser Zeit schreibt net/http/fcgi die letzte Antwort samt
// END_REQUEST-Datensatz zu Ende.
const drainDelay = 100 * time.Millisecond

// Serve übernimmt den Listener und beendet den Betrieb bei Abbruch von ctx.
// Der Handler verwendet dieselbe Site wie der Standalone-Server.
func Serve(ctx context.Context, listener net.Listener, handler http.Handler, grace time.Duration) error {
	if listener == nil || handler == nil {
		return errors.New("fastcgi: Listener und Handler sind erforderlich")
	}
	if grace <= 0 {
		return errors.New("fastcgi: Shutdown-Frist muss positiv sein")
	}
	tracked := &trackedListener{
		Listener:    listener,
		connections: make(map[*trackedConn]struct{}),
		idle:        make(chan struct{}),
		drained:     make(chan struct{}),
	}
	guard := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !tracked.beginRequest() {
			http.Error(w, "Server wird beendet", http.StatusServiceUnavailable)
			return
		}
		defer tracked.endRequest()
		handler.ServeHTTP(w, r)
	})
	served := make(chan error, 1)
	go func() { served <- fcgi.Serve(tracked, guard) }()
	select {
	case err := <-served:
		tracked.stop()
		tracked.closeConnections()
		return fmt.Errorf("fastcgi: Serve: %w", err)
	case <-ctx.Done():
	}
	tracked.stop()
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-tracked.idle:
	case <-timer.C:
		tracked.closeConnections()
		return fmt.Errorf("fastcgi: Shutdown-Frist abgelaufen: %w", context.DeadlineExceeded)
	}
	// Alle Handler sind beendet. Verbindungen, die inzwischen geschlossen
	// wurden, müssen nicht mehr auslaufen.
	select {
	case <-tracked.drained:
		return nil
	default:
	}
	// Keep-Alive-/Leerlaufverbindungen schließen, nachdem die letzte Antwort
	// vollständig geschrieben wurde. Die shutdown-Frist begrenzt nur aktive
	// Handler; das Auslaufintervall bleibt kurz und fest.
	drain := time.NewTimer(drainDelay)
	defer drain.Stop()
	select {
	case <-tracked.drained:
	case <-drain.C:
		tracked.closeConnections()
	}
	return nil
}

type trackedListener struct {
	net.Listener
	mu          sync.Mutex
	connections map[*trackedConn]struct{}
	requests    int
	stopping    bool
	idle        chan struct{}
	idleOnce    sync.Once
	drained     chan struct{}
	drainOnce   sync.Once
}

func (l *trackedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopping {
		_ = c.Close()
		return nil, net.ErrClosed
	}
	tracked := &trackedConn{Conn: c, owner: l}
	l.connections[tracked] = struct{}{}
	return tracked, nil
}

func (l *trackedListener) beginRequest() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopping {
		return false
	}
	l.requests++
	return true
}

func (l *trackedListener) endRequest() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.requests--
	l.checkDrained()
}

func (l *trackedListener) stop() {
	l.mu.Lock()
	l.stopping = true
	l.checkDrained()
	l.mu.Unlock()
	_ = l.Listener.Close()
}

// checkDrained wird unter l.mu aufgerufen. idle meldet, dass keine Handler
// mehr laufen; drained zusätzlich, dass auch keine Verbindungen mehr offen
// sind.
func (l *trackedListener) checkDrained() {
	if l.stopping && l.requests == 0 {
		l.idleOnce.Do(func() { close(l.idle) })
		if len(l.connections) == 0 {
			l.drainOnce.Do(func() { close(l.drained) })
		}
	}
}

func (l *trackedListener) closeConnections() {
	l.mu.Lock()
	connections := make([]*trackedConn, 0, len(l.connections))
	for c := range l.connections {
		connections = append(connections, c)
	}
	l.mu.Unlock()
	for _, c := range connections {
		_ = c.Close()
	}
}

type trackedConn struct {
	net.Conn
	owner *trackedListener
	once  sync.Once
}

func (c *trackedConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() {
		c.owner.mu.Lock()
		delete(c.owner.connections, c)
		c.owner.checkDrained()
		c.owner.mu.Unlock()
	})
	return err
}
