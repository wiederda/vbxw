package web

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// SessionCookieName ist der Name des Cookies, das die Session-ID trägt.
const SessionCookieName = "VBXSID"

// Standardwerte der Session-Verwaltung.
const (
	DefaultSessionTTL = 30 * time.Minute
	DefaultMaxSession = 4096
)

// Session ist ein serverseitiger Zustand, der über mehrere Anfragen hinweg
// über eine Cookie-ID zugeordnet wird. Die Werte sind Zeichenketten; die
// VBX-Funktionen wandeln beliebige Werte vor dem Speichern um.
type Session struct {
	ID      string
	created time.Time
	touched time.Time
	values  map[string]string
}

// SessionStore hält Sessions im Arbeitsspeicher. Alle Zugriffe sind gegen
// Nebenläufigkeit abgesichert; Sessions werden nach Ablauf der Lebensdauer
// verworfen und nie auf die Festplatte geschrieben.
type SessionStore struct {
	mu       sync.Mutex
	ttl      time.Duration
	max      int
	sessions map[string]*Session
	now      func() time.Time
}

// NewSessionStore erzeugt einen Store. ttl <= 0 setzt DefaultSessionTTL ein.
func NewSessionStore(ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	return &SessionStore{
		ttl:      ttl,
		max:      DefaultMaxSession,
		sessions: map[string]*Session{},
		now:      time.Now,
	}
}

// TTL liefert die Lebensdauer neuer Sessions.
func (s *SessionStore) TTL() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ttl
}

// SetTTL setzt die Lebensdauer für neue Sessions.
func (s *SessionStore) SetTTL(ttl time.Duration) {
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	s.mu.Lock()
	s.ttl = ttl
	s.mu.Unlock()
}

// SetMax begrenzt die Zahl gehaltener Sessions.
func (s *SessionStore) SetMax(n int) {
	if n <= 0 {
		n = DefaultMaxSession
	}
	s.mu.Lock()
	s.max = n
	s.mu.Unlock()
}

// Create legt eine neue Session an und liefert ihre ID.
func (s *SessionStore) Create() (string, error) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()

	s.sweepLocked(now)
	if len(s.sessions) >= s.max {
		// Älteste Session verdrängen, statt unbegrenzt Speicher zu belegen.
		var oldestID string
		var oldest time.Time
		for id, sess := range s.sessions {
			if oldestID == "" || sess.touched.Before(oldest) {
				oldestID, oldest = id, sess.touched
			}
		}
		delete(s.sessions, oldestID)
	}
	id, err := newSessionID()
	if err != nil {
		return "", err
	}
	s.sessions[id] = &Session{
		ID:      id,
		values:  map[string]string{},
		created: now,
		touched: now,
	}
	return id, nil
}

// Exists prüft, ob eine Session gültig ist, und verlängert ihre Frist
// (sliding expiration).
func (s *SessionStore) Exists(id string) bool {
	return s.touch(id)
}

// Value liefert einen Session-Wert.
func (s *SessionStore) Value(id, key string) (string, bool) {
	if !s.touch(id) {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return "", false
	}
	v, ok := sess.values[key]
	return v, ok
}

// SetValue speichert einen Session-Wert.
func (s *SessionStore) SetValue(id, key, value string) bool {
	if !s.touch(id) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return false
	}
	if sess.values == nil {
		sess.values = map[string]string{}
	}
	sess.values[key] = value
	return true
}

// DeleteValue entfernt einen Session-Wert.
func (s *SessionStore) DeleteValue(id, key string) bool {
	if !s.touch(id) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return false
	}
	delete(sess.values, key)
	return true
}

// Clear entfernt alle Werte einer Session, behält aber die ID.
func (s *SessionStore) Clear(id string) bool {
	if !s.touch(id) {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return false
	}
	sess.values = map[string]string{}
	return true
}

// Regenerate vergibt eine neue Session-ID und behält die Werte. Das verhindert
// Session-Fixation: Eine vor der Anmeldung bekannte ID wird ungültig.
func (s *SessionStore) Regenerate(id string) (string, bool) {
	if id == "" {
		return "", false
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return "", false
	}
	if now.Sub(sess.touched) > s.ttl {
		delete(s.sessions, id)
		return "", false
	}
	newID, err := newSessionID()
	if err != nil {
		return "", false
	}
	delete(s.sessions, id)
	sess.ID = newID
	sess.touched = now
	s.sessions[newID] = sess
	return newID, true
}

// Destroy verwirft die ganze Session.
func (s *SessionStore) Destroy(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.sessions[id]; !ok {
		return false
	}
	delete(s.sessions, id)
	return true
}

// Count liefert die Zahl gültiger Sessions.
func (s *SessionStore) Count() int {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepLocked(now)
	return len(s.sessions)
}

// Values liefert eine Kopie aller Werte einer Session.
func (s *SessionStore) Values(id string) map[string]string {
	if !s.touch(id) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return nil
	}
	out := make(map[string]string, len(sess.values))
	for k, v := range sess.values {
		out[k] = v
	}
	return out
}

// touch prüft die Frist und verlängert sie.
func (s *SessionStore) touch(id string) bool {
	if id == "" {
		return false
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[id]
	if !ok {
		return false
	}
	if now.Sub(sess.touched) > s.ttl {
		delete(s.sessions, id)
		return false
	}
	sess.touched = now
	return true
}

// sweepLocked entfernt abgelaufene Sessions. Der Aufrufer hält das Lock.
func (s *SessionStore) sweepLocked(now time.Time) {
	for id, sess := range s.sessions {
		if now.Sub(sess.touched) > s.ttl {
			delete(s.sessions, id)
		}
	}
}

var (
	defaultStoreMu sync.Mutex
	defaultStore   *SessionStore
)

// Sessions liefert den prozessweiten Session-Store.
func Sessions() *SessionStore {
	defaultStoreMu.Lock()
	defer defaultStoreMu.Unlock()
	if defaultStore == nil {
		defaultStore = NewSessionStore(DefaultSessionTTL)
	}
	return defaultStore
}

// newSessionID erzeugt eine zufällige, nicht erratbare ID.
func newSessionID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("Session-ID konnte nicht erzeugt werden: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
