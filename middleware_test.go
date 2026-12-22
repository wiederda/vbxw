package vbxw

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestRedactedRequestURI(t *testing.T) {
	cases := []struct {
		name   string
		target string
		want   string
		absent string
	}{
		{
			name:   "ohne Query",
			target: "/seite.html",
			want:   "/seite.html",
		},
		{
			name:   "harmlose Query",
			target: "/suche?q=wort&seite=2",
			want:   "/suche?q=wort&seite=2",
		},
		{
			name:   "Passwort",
			target: "/login?user=anna&password=geheim123",
			absent: "geheim123",
		},
		{
			name:   "Token",
			target: "/?access_token=abc123&view=1",
			absent: "abc123",
		},
		{
			name:   "Api-Key",
			target: "/?api_key=key456",
			absent: "key456",
		},
		{
			name:   "verschachtelter Name",
			target: "/?user_password=pass789",
			absent: "pass789",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := url.Parse(tc.target)
			if err != nil {
				t.Fatal(err)
			}
			got := redactedRequestURI(parsed)
			if tc.want != "" && got != tc.want {
				t.Errorf("redactedRequestURI(%q) = %q, erwartet %q", tc.target, got, tc.want)
			}
			if tc.absent != "" && strings.Contains(got, tc.absent) {
				t.Errorf("redactedRequestURI(%q) enthält den Wert %q: %q", tc.target, tc.absent, got)
			}
		})
	}
}

func TestRedactedRequestURINil(t *testing.T) {
	if got := redactedRequestURI(nil); got != "" {
		t.Errorf("redactedRequestURI(nil) = %q", got)
	}
}

func TestLogRequestsRedactsSensitiveQuery(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	handler := LogRequests(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/login?user=anna&password=geheim123", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	logged := logBuf.String()
	if !strings.Contains(logged, "/login") {
		t.Errorf("Pfad fehlt im Protokoll: %q", logged)
	}
	if strings.Contains(logged, "geheim123") {
		t.Errorf("Protokoll enthält das Passwort: %q", logged)
	}
	if !strings.Contains(logged, "***") {
		t.Errorf("Maskierung fehlt im Protokoll: %q", logged)
	}
}
