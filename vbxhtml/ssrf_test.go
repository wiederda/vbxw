package vbxhtml

import (
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"vbxw/ssrf"
)

func ssrfTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func pageForURL(rawURL string) string {
	return fmt.Sprintf("<vbx>\n#use net\nweb.Write(net.Get(%q))\n</vbx>", rawURL)
}

func TestSSRFDefaultBlocksLocalTarget(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "lokal")
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, Options{Logger: ssrfTestLogger()}, map[string]string{
		"index.html": pageForURL(upstream.URL + "/"),
	})
	resp, err := site.Handle(coreRequest(http.MethodGet, "/index.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusForbidden {
		t.Fatalf("Status = %d, erwartet 403; Body: %s", resp.Status(), resp.Body())
	}
	if hits.Load() != 0 {
		t.Fatal("lokales Ziel wurde trotz fehlender Freigabe kontaktiert")
	}
}

func TestSSRFAllowlistMatchesExactIPAndPort(t *testing.T) {
	var allowedHits, blockedHits atomic.Int32
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allowedHits.Add(1)
		_, _ = io.WriteString(w, "erlaubt")
	}))
	defer allowed.Close()
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		blockedHits.Add(1)
		_, _ = io.WriteString(w, "gesperrt")
	}))
	defer blocked.Close()

	site := newSiteWithOptions(t, Options{
		Logger: ssrfTestLogger(),
		SSRF: &ssrf.Config{
			Enabled: true,
			Allow:   []string{allowed.Listener.Addr().String()},
		},
	}, map[string]string{
		"allowed.html": pageForURL(allowed.URL + "/"),
		"blocked.html": pageForURL(blocked.URL + "/"),
	})
	resp, err := site.Handle(coreRequest(http.MethodGet, "/allowed.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusOK || resp.Body() != "erlaubt" {
		t.Fatalf("erlaubtes Ziel = %d %q", resp.Status(), resp.Body())
	}
	resp, err = site.Handle(coreRequest(http.MethodGet, "/blocked.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusForbidden {
		t.Fatalf("gesperrter Port = %d, erwartet 403; Body: %s", resp.Status(), resp.Body())
	}
	if allowedHits.Load() != 1 || blockedHits.Load() != 0 {
		t.Fatalf("Hits erlaubt/gesperrt = %d/%d", allowedHits.Load(), blockedHits.Load())
	}
}

func TestSSRFRedirectIsRevalidated(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		_, _ = io.WriteString(w, "ziel")
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/ok", http.StatusFound)
	}))
	defer source.Close()

	sourceAddr := source.Listener.Addr().String()
	targetAddr := target.Listener.Addr().String()

	blockedSite := newSiteWithOptions(t, Options{
		Logger: ssrfTestLogger(),
		SSRF:   &ssrf.Config{Enabled: true, Allow: []string{sourceAddr}},
	}, map[string]string{
		"index.html": pageForURL(source.URL + "/"),
	})
	resp, err := blockedSite.Handle(coreRequest(http.MethodGet, "/index.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusForbidden {
		t.Fatalf("Redirect-Status = %d, erwartet 403; Body: %s", resp.Status(), resp.Body())
	}
	if targetHits.Load() != 0 {
		t.Fatal("Redirect-Ziel ohne Freigabe wurde kontaktiert")
	}

	allowedSite := newSiteWithOptions(t, Options{
		Logger: ssrfTestLogger(),
		SSRF:   &ssrf.Config{Enabled: true, Allow: []string{sourceAddr, targetAddr}},
	}, map[string]string{
		"index.html": pageForURL(source.URL + "/"),
	})
	resp, err = allowedSite.Handle(coreRequest(http.MethodGet, "/index.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusOK || resp.Body() != "ziel" {
		t.Fatalf("erlaubter Redirect = %d %q", resp.Status(), resp.Body())
	}
}

func TestSSRFConnectionFailureReturns502(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	site := newSiteWithOptions(t, Options{
		Logger: ssrfTestLogger(),
		SSRF:   &ssrf.Config{Enabled: true, Allow: []string{addr}},
	}, map[string]string{
		"index.html": pageForURL("http://" + addr + "/"),
	})
	resp, err := site.Handle(coreRequest(http.MethodGet, "/index.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusBadGateway {
		t.Fatalf("Status = %d, erwartet 502; Body: %s", resp.Status(), resp.Body())
	}
}

func TestSSRFStatusMessages(t *testing.T) {
	cases := map[int]string{
		http.StatusForbidden:           "Zugriff blockiert",
		http.StatusBadGateway:          "Netzwerkfehler",
		http.StatusGatewayTimeout:      "Zeitüberschreitung",
		http.StatusInternalServerError: "interner Fehler",
	}
	for status, want := range cases {
		if got := runtimeErrorMessage(status); got != want {
			t.Errorf("runtimeErrorMessage(%d) = %q, want %q", status, got, want)
		}
	}
	for status, marker := range map[int]string{
		http.StatusForbidden:      "SSRF-Schutz [403]",
		http.StatusBadGateway:     "SSRF-Schutz [502]",
		http.StatusGatewayTimeout: "SSRF-Schutz [504]",
	} {
		if got := ssrf.StatusCodeFromMessage("net.Get: " + marker + ": Test"); got != status {
			t.Errorf("StatusCodeFromMessage(%s) = %d, want %d", marker, got, status)
		}
	}
}
