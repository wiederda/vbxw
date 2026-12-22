package vbxw

import (
	"fmt"
	"net/http"
)

// Error schreibt eine schlichte Fehlerantwort ohne interne Einzelheiten.
// Bei HEAD bleibt der Text aus, die Header entsprechen einer GET-Antwort.
func Error(w http.ResponseWriter, r *http.Request, status int) {
	if status < 100 || status > 599 {
		status = http.StatusInternalServerError
	}
	text := http.StatusText(status)
	if text == "" {
		text = "Fehler"
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if r != nil && r.Method == http.MethodHead {
		return
	}
	fmt.Fprintf(w, "%d %s\n", status, text)
}
