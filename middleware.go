package vbxw

import (
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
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

// LogRequests protokolliert jede abgeschlossene HTTP-Anfrage als genau eine
// Zeile im Access-Log: Methode, URL-Pfad ohne Query-String, Status, Größe und
// Dauer. Vertrauliche Angaben wie Query-Parameter, Cookies, Session-IDs,
// Authorization-Header, POST-/Formulardaten, Client-IP, User-Agent oder
// Referer werden nicht erfasst.
func LogRequests(logger *slog.Logger) Middleware {
	if logger == nil {
		logger = slog.Default()
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			recorder := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
			defer func() {
				if value := recover(); value != nil {
					status := recorder.status
					if !recorder.wroteHeader {
						status = http.StatusInternalServerError
					}
					logRequest(logger, r, status, recorder.bytes, time.Since(start))
					panic(value)
				}
				logRequest(logger, r, recorder.status, recorder.bytes, time.Since(start))
			}()
			next.ServeHTTP(recorder, r)
		})
	}
}

// logRequest schreibt eine Access-Logzeile mit den festgelegten Feldern.
func logRequest(logger *slog.Logger, r *http.Request, status int, bytes int64, duration time.Duration) {
	method := ""
	if r != nil {
		method = r.Method
	}
	logger.Info("Anfrage",
		"method", method,
		"path", requestPath(r),
		"status", status,
		"bytes", bytes,
		"duration", formatDuration(duration))
}

// requestPath liefert den URL-Pfad ohne Query-String.
func requestPath(r *http.Request) string {
	if r == nil || r.URL == nil {
		return ""
	}
	path := r.URL.EscapedPath()
	if path == "" {
		return "/"
	}
	return path
}

// formatDuration gibt die Bearbeitungsdauer in Millisekunden mit zwei
// Nachkommastellen und Einheit aus.
func formatDuration(d time.Duration) string {
	ms := float64(d) / float64(time.Millisecond)
	if ms < 0 {
		ms = 0
	}
	return strconv.FormatFloat(ms, 'f', 2, 64) + "ms"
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
