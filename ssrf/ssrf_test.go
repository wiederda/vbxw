package ssrf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestParseAllowEntry(t *testing.T) {
	valid := map[string]string{
		"127.0.0.1:8080":        "127.0.0.1:8080",
		"192.168.178.10:5432":   "192.168.178.10:5432",
		"[::1]:8080":            "[::1]:8080",
		"[::ffff:127.0.0.1]:80": "127.0.0.1:80",
		"8.8.8.8:65535":         "8.8.8.8:65535",
		"0.0.0.0:1":             "0.0.0.0:1",
	}
	for raw, want := range valid {
		entry, err := ParseAllowEntry(raw)
		if err != nil {
			t.Errorf("ParseAllowEntry(%q): %v", raw, err)
			continue
		}
		if got := entry.String(); got != want {
			t.Errorf("ParseAllowEntry(%q).String() = %q, want %q", raw, got, want)
		}
	}

	invalid := []string{
		"",
		" ",
		" 127.0.0.1:80",
		"127.0.0.1:80 ",
		"localhost:80",
		"example.com:443",
		"127.0.0.1",
		"127.0.0.1:0",
		"127.0.0.1:65536",
		"127.0.0.1:-1",
		"127.0.0.1:abc",
		"*:80",
		"127.0.0.1:*",
		"10.0.0.0/8:80",
		"127.0.0.1:80/24",
		"[::1]",
		"[::1]:0",
		"::1:80",
		"[127.0.0.1]:80",
		"[fe80::1%eth0]:80",
		"[::1]:80:90",
		"user:pass@127.0.0.1:80",
	}
	for _, raw := range invalid {
		if entry, err := ParseAllowEntry(raw); err == nil {
			t.Errorf("ParseAllowEntry(%q) wurde akzeptiert: %+v", raw, entry)
		}
	}
}

func TestIsProtectedIP(t *testing.T) {
	protected := []string{
		"0.0.0.0", "10.0.0.1", "100.100.100.200", "127.0.0.1", "127.255.255.254",
		"168.63.129.16", "169.254.169.254", "169.254.170.2", "172.16.0.1",
		"192.0.0.192", "192.0.2.1", "192.168.1.1", "198.18.0.1", "198.51.100.1",
		"203.0.113.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "64:ff9b::127.0.0.1", "64:ff9b:1::1", "100::1",
		"2001::1", "2001:db8::1", "2002::1", "3fff::1", "5f00::1",
		"fc00::1", "fd00:ec2::254", "fe80::1", "fec0::1", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254",
	}
	for _, raw := range protected {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("Testadresse %q ist ungültig", raw)
		}
		if !IsProtectedIP(ip) {
			t.Errorf("IsProtectedIP(%s) = false, want true", raw)
		}
	}

	public := []string{
		"1.1.1.1", "8.8.8.8", "93.184.216.34",
		"2606:4700:4700::1111", "2001:4860:4860::8888", "::ffff:8.8.8.8",
	}
	for _, raw := range public {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("Testadresse %q ist ungültig", raw)
		}
		if IsProtectedIP(ip) {
			t.Errorf("IsProtectedIP(%s) = true, want false", raw)
		}
	}
}

func TestParseAllowlistReportsEntry(t *testing.T) {
	if _, err := ParseAllowlist([]string{"127.0.0.1:80", "localhost:90"}); err == nil {
		t.Fatal("ungültiger Allowlist-Eintrag wurde akzeptiert")
	} else if !strings.Contains(err.Error(), "Eintrag 2") {
		t.Errorf("Fehlermeldung nennt den Eintrag nicht: %v", err)
	}
}

func TestDialContextBlocksProtectedAndPinsResolvedIP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	addr := ln.Addr().String()
	_, portText, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(portText)

	// Ohne Allowlist wird der lokale Listener abgelehnt.
	blocked, err := NewPolicy(Config{Enabled: true}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if conn, err := blocked.DialContext(context.Background(), "tcp", addr); err == nil {
		conn.Close()
		t.Fatal("lokales Ziel wurde ohne Allowlist verbunden")
	} else if got := StatusCodeFromMessage(err.Error()); got != http.StatusForbidden {
		t.Fatalf("Status = %d, err = %v", got, err)
	}

	// Mit exakter IP:Port-Freigabe wird der Hostname einmal aufgelöst und die
	// geprüfte IP-Adresse direkt verwendet. Ein zweiter (abweichender)
	// DNS-Aufruf darf nicht stattfinden.
	allowed, err := NewPolicy(Config{Enabled: true, Allow: []string{addr}}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	var lookups atomic.Int32
	allowed.lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		n := lookups.Add(1)
		if n == 1 {
			return []net.IP{net.ParseIP("127.0.0.1")}, nil
		}
		return []net.IP{net.ParseIP("10.0.0.1")}, nil
	}
	conn, err := allowed.DialContext(context.Background(), "tcp", net.JoinHostPort("rebind.test", portText))
	if err != nil {
		t.Fatalf("erlaubtes Ziel: %v", err)
	}
	conn.Close()
	if got := lookups.Load(); got != 1 {
		t.Fatalf("DNS-Auflösungen = %d, want 1", got)
	}

	// Ein einzelnes nicht freigegebenes Ziel in der DNS-Antwort blockiert die
	// gesamte Verbindung, auch wenn eine andere Adresse freigegeben wäre.
	mixed, err := NewPolicy(Config{Enabled: true, Allow: []string{addr}}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	mixed.lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("10.0.0.1")}, nil
	}
	if conn, err := mixed.DialContext(context.Background(), "tcp", net.JoinHostPort("mixed.test", strconv.Itoa(port))); err == nil {
		conn.Close()
		t.Fatal("Ziel mit nicht freigegebener Zusatzadresse wurde verbunden")
	} else if got := StatusCodeFromMessage(err.Error()); got != http.StatusForbidden {
		t.Fatalf("Status = %d, err = %v", got, err)
	}

	// Öffentliche Adressen benötigen keine Allowlist.
	allowed.lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}
	addrs, err := allowed.validateHostPort(context.Background(), "public.test", 443)
	if err != nil {
		t.Fatalf("öffentliches Ziel: %v", err)
	}
	if len(addrs) != 1 || addrs[0] != netip.MustParseAddr("93.184.216.34") {
		t.Fatalf("Adressen = %v", addrs)
	}
}

func TestPolicyHTTPClientUsesCheckedIPWithoutSecondLookup(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, "pinned")
	}))
	defer server.Close()

	listenHost, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	policy, err := NewPolicy(Config{Enabled: true, Allow: []string{server.Listener.Addr().String()}}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	var lookups atomic.Int32
	policy.lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		if host != "pin.test" {
			return nil, fmt.Errorf("unerwarteter Lookup für %q", host)
		}
		if lookups.Add(1) == 1 {
			return []net.IP{net.ParseIP(listenHost)}, nil
		}
		// Würde der Transport erneut auflösen, liefe die Verbindung gegen
		// diese andere Adresse statt gegen die zuvor geprüfte.
		return []net.IP{net.ParseIP("10.0.0.1")}, nil
	}

	resp, err := policy.HTTPClient(2 * time.Second).Get("http://pin.test:" + portText + "/")
	if err != nil {
		t.Fatalf("HTTP-Aufruf: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "pinned" {
		t.Fatalf("Body = %q", body)
	}
	if got := lookups.Load(); got != 1 {
		t.Fatalf("DNS-Auflösungen = %d, want 1", got)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("Server-Treffer = %d, want 1", got)
	}
}

func TestValidateResolvedIPs(t *testing.T) {
	p, err := NewPolicy(Config{Enabled: true}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.ValidateResolvedIPs([]net.IP{net.ParseIP("8.8.8.8"), net.ParseIP("2606:4700:4700::1111")}); err != nil {
		t.Fatalf("öffentliche Adressen abgelehnt: %v", err)
	}
	for _, raw := range []string{"127.0.0.1", "::1", "::ffff:10.0.0.1"} {
		err := p.ValidateResolvedIPs([]net.IP{net.ParseIP("8.8.8.8"), net.ParseIP(raw)})
		if err == nil {
			t.Errorf("geschützte Adresse %s wurde akzeptiert", raw)
			continue
		}
		if got := StatusCodeFromMessage(err.Error()); got != http.StatusForbidden {
			t.Errorf("Status für %s = %d, err = %v", raw, got, err)
		}
	}
}

func TestPolicyHTTPRedirectRevalidatesTarget(t *testing.T) {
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

	onlySource, err := NewPolicy(Config{Enabled: true, Allow: []string{sourceAddr}}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	client := onlySource.HTTPClient(2 * time.Second)
	if resp, err := client.Get(source.URL + "/"); err == nil {
		resp.Body.Close()
		t.Fatal("Weiterleitung auf nicht freigegebenes Ziel wurde zugelassen")
	} else if got := StatusCodeFromMessage(err.Error()); got != http.StatusForbidden {
		t.Fatalf("Redirect-Status = %d, err = %v", got, err)
	}
	if targetHits.Load() != 0 {
		t.Fatal("nicht freigegebenes Redirect-Ziel wurde kontaktiert")
	}

	both, err := NewPolicy(Config{Enabled: true, Allow: []string{sourceAddr, targetAddr}}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	resp, err := both.HTTPClient(2 * time.Second).Get(source.URL + "/")
	if err != nil {
		t.Fatalf("erlaubte Weiterleitung: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "ziel" || targetHits.Load() == 0 {
		t.Fatalf("Body = %q, Hits = %d", body, targetHits.Load())
	}
}

func TestPolicyHTTPClientErrorsAndIPv4Mapped(t *testing.T) {
	// Timeout wird als 504 markiert.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, "spät")
	}))
	defer slow.Close()
	pSlow, err := NewPolicy(Config{Enabled: true, Allow: []string{slow.Listener.Addr().String()}}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := pSlow.HTTPClient(40 * time.Millisecond).Get(slow.URL + "/"); err == nil {
		resp.Body.Close()
		t.Fatal("Timeout wurde nicht gemeldet")
	} else if got := StatusCodeFromMessage(err.Error()); got != http.StatusGatewayTimeout {
		t.Fatalf("Timeout-Status = %d, err = %v", got, err)
	}

	// Verbindungsfehler wird als 502 markiert.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.Addr().String()
	_ = ln.Close()
	pConn, err := NewPolicy(Config{Enabled: true, Allow: []string{closedAddr}}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := pConn.HTTPClient(2 * time.Second).Get("http://" + closedAddr + "/"); err == nil {
		resp.Body.Close()
		t.Fatal("Verbindungsfehler wurde nicht gemeldet")
	} else if got := StatusCodeFromMessage(err.Error()); got != http.StatusBadGateway {
		t.Fatalf("Verbindungsstatus = %d, err = %v", got, err)
	}

	// IPv4-mapped IPv6-Adressen werden wie IPv4 geschützt.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "lokal")
	}))
	defer server.Close()
	port := server.Listener.Addr().(*net.TCPAddr).Port
	pBlocked, err := NewPolicy(Config{Enabled: true}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	mappedURL := "http://[::ffff:127.0.0.1]:" + strconv.Itoa(port) + "/"
	if resp, err := pBlocked.HTTPClient(2 * time.Second).Get(mappedURL); err == nil {
		resp.Body.Close()
		t.Fatal("IPv4-mapped Loopback-Adresse wurde zugelassen")
	} else if got := StatusCodeFromMessage(err.Error()); got != http.StatusForbidden {
		t.Fatalf("Mapped-Status = %d, err = %v", got, err)
	}
}

func TestPolicyLogStartup(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	available := ln.Addr().String()

	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	unavailable := closedLn.Addr().String()
	_ = closedLn.Close()

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	p, err := NewPolicy(Config{Enabled: true, Allow: []string{available, unavailable}}, logger)
	if err != nil {
		t.Fatal(err)
	}
	p.probeTimeout = 200 * time.Millisecond
	p.LogStartup()
	logged := buf.String()
	for _, want := range []string{
		"SSRF Protection: enabled",
		"SSRF Allowlist: " + available + " AVAILABLE",
		"SSRF Allowlist: " + unavailable + " UNAVAILABLE",
	} {
		if !strings.Contains(logged, want) {
			t.Errorf("Log enthält %q nicht: %s", want, logged)
		}
	}

	buf.Reset()
	disabled, err := NewPolicy(Config{Enabled: false, Allow: []string{"127.0.0.1:80"}}, logger)
	if err != nil {
		t.Fatal(err)
	}
	disabled.LogStartup()
	if !strings.Contains(buf.String(), "SSRF Protection: disabled") {
		t.Errorf("Deaktivierung nicht protokolliert: %s", buf.String())
	}
}

func TestPolicyDisabledKeepsOldBehavior(t *testing.T) {
	p, err := NewPolicy(Config{Enabled: false}, discardLogger())
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}()
	conn, err := p.DialContext(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("deaktivierte Richtlinie blockiert: %v", err)
	}
	conn.Close()
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("unerwarteter Timeout")
	}
}
