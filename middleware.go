package vbxw

import (
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"sort"
	"strings"
	"time"
)

// Recover fängt Paniken aus nachfolgenden Handlern ab, protokolliert sie mit
// Aufrufstapel und antwortet mit 500, sofern noch keine Antwort begonnen hat.
func Recover(logger *slog.Logger) Middleware {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			recorder := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
			defer func() {
				value := recover()
				if value == nil {
					return
				}
				if value == http.ErrAbortHandler {
					panic(value)
				}
				logger.Error("Panik im Handler",
					"method", r.Method,
					"path", r.URL.Path,
					"panic", value,
					"stack", string(debug.Stack()))
				if !recorder.wroteHeader {
					Error(recorder, r, http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(recorder, r)
		})
	}
}

// LogRequests protokolliert Methode, Pfad, Status, Größe und Dauer jeder
// Anfrage.
func LogRequests(logger *slog.Logger) Middleware {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			recorder := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(recorder, r)
			attrs := []any{
				"method", r.Method,
				"path", redactedRequestURI(r.URL),
				"status", recorder.status,
				"bytes", recorder.bytes,
				"duration", time.Since(start),
				"remote", clientIP(r.RemoteAddr),
			}
			if r.TLS != nil {
				attrs = append(attrs,
					"tls_version", tls.VersionName(r.TLS.Version),
					"tls_curve", r.TLS.CurveID.String())
			}
			logger.Info("Anfrage", attrs...)
		})
	}
}

// clientIP entfernt den Port aus einer Absenderadresse.
func clientIP(remote string) string {
	if remote == "" {
		return ""
	}
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return remote
	}
	return host
}

// redactedRequestURI maskiert vertrauliche Query-Parameter für das
// Zugriffsprotokoll. Die Werte werden nicht gespeichert; der Parametername
// bleibt erkennbar.
func redactedRequestURI(u *url.URL) string {
	if u == nil {
		return ""
	}
	if u.RawQuery == "" {
		return u.RequestURI()
	}
	values := u.Query()
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	parts := make([]string, 0, len(names))
	changed := false
	for _, name := range names {
		if sensitiveQueryName(name) {
			parts = append(parts, url.QueryEscape(name)+"=***")
			changed = true
			continue
		}
		for _, value := range values[name] {
			parts = append(parts, url.QueryEscape(name)+"="+url.QueryEscape(value))
		}
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if !changed {
		return u.RequestURI()
	}
	return path + "?" + strings.Join(parts, "&")
}

// sensitiveQueryName erkennt Parameter, deren Werte nicht im Klartext in ein
// Protokoll gelangen sollen. Die Liste ist bewusst konservativ und deckt die
// üblichen Passwort-, Token- und Schlüsselnamen ab.
func sensitiveQueryName(name string) bool {
	lower := strings.ToLower(name)
	for _, marker := range []string{
		"pass", "pwd", "secret", "token",
		"api_key", "apikey", "access_key", "private_key",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// responseRecorder merkt sich Status und Größe der Antwort.
type responseRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
}

func (r *responseRecorder) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	r.status = status
	r.wroteHeader = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(data []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	n, err := r.ResponseWriter.Write(data)
	r.bytes += int64(n)
	return n, err
}

// Unwrap gibt den ursprünglichen Writer für http.ResponseController frei.
func (r *responseRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// Flush reicht Flush an den ursprünglichen Writer weiter. Ein Flush vor dem
// ersten Schreiben legt den Status 200 fest.
func (r *responseRecorder) Flush() {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
