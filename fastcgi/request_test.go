package fastcgi_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"vbxw/fastcgi"
	"vbxw/vbxhtml"
)

// recordID baut einen FastCGI-Datensatz mit wählbarer Request-ID.
func recordID(id uint16, kind byte, data []byte) []byte {
	out := make([]byte, 8+len(data))
	out[0], out[1] = 1, kind
	binary.BigEndian.PutUint16(out[2:4], id)
	binary.BigEndian.PutUint16(out[4:6], uint16(len(data)))
	copy(out[8:], data)
	return out
}

func writeLength(buf *bytes.Buffer, n int) {
	if n < 128 {
		buf.WriteByte(byte(n))
		return
	}
	var raw [4]byte
	binary.BigEndian.PutUint32(raw[:], uint32(n)|1<<31)
	buf.Write(raw[:])
}

func encodePairs(params map[string]string) []byte {
	var buf bytes.Buffer
	for key, value := range params {
		writeLength(&buf, len(key))
		writeLength(&buf, len(value))
		buf.WriteString(key)
		buf.WriteString(value)
	}
	return buf.Bytes()
}

func fastcgiRequest(id uint16, keepConn bool, params map[string]string, body []byte) []byte {
	var flags byte
	if keepConn {
		flags = 1
	}
	var out bytes.Buffer
	out.Write(recordID(id, 1, []byte{0, 1, flags, 0, 0, 0, 0, 0}))
	out.Write(recordID(id, 4, encodePairs(params)))
	out.Write(recordID(id, 4, nil))
	if len(body) > 0 {
		out.Write(recordID(id, 5, body))
	}
	out.Write(recordID(id, 5, nil))
	return out.Bytes()
}

func baseParams() map[string]string {
	return map[string]string{
		"REQUEST_METHOD":   "GET",
		"REQUEST_URI":      "/",
		"SERVER_PROTOCOL":  "HTTP/1.1",
		"SERVER_NAME":      "example.test",
		"SERVER_PORT":      "80",
		"REMOTE_ADDR":      "127.0.0.1",
		"REMOTE_PORT":      "54321",
		"HTTP_HOST":        "example.test",
		"CONTENT_LENGTH":   "",
		"CONTENT_TYPE":     "",
		"QUERY_STRING":     "",
		"SCRIPT_NAME":      "/",
		"PATH_INFO":        "",
		"HTTPS":            "",
		"HTTP_X_FORWARDED": "",
	}
}

type fcgiResult struct {
	stdout         bytes.Buffer
	stderr         bytes.Buffer
	appStatus      uint32
	protocolStatus byte
}

func readResults(t *testing.T, c net.Conn, ids ...uint16) map[uint16]*fcgiResult {
	t.Helper()
	wanted := make(map[uint16]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	results := make(map[uint16]*fcgiResult, len(ids))
	for len(wanted) > 0 {
		var header [8]byte
		if _, err := io.ReadFull(c, header[:]); err != nil {
			t.Fatalf("FastCGI-Antwort: %v", err)
		}
		if header[0] != 1 {
			t.Fatalf("FastCGI-Version = %d", header[0])
		}
		id := binary.BigEndian.Uint16(header[2:4])
		contentLength := int(binary.BigEndian.Uint16(header[4:6]))
		padding := int(header[6])
		data := make([]byte, contentLength+padding)
		if _, err := io.ReadFull(c, data); err != nil {
			t.Fatalf("FastCGI-Datensatz: %v", err)
		}
		if !wanted[id] {
			continue
		}
		result := results[id]
		if result == nil {
			result = &fcgiResult{}
			results[id] = result
		}
		content := data[:contentLength]
		switch header[1] {
		case 6:
			result.stdout.Write(content)
		case 7:
			result.stderr.Write(content)
		case 3:
			if len(content) >= 8 {
				result.appStatus = binary.BigEndian.Uint32(content[:4])
				result.protocolStatus = content[4]
			}
			// END_REQUEST markiert den Abschluss dieser Request-ID.
			delete(wanted, id)
		}
	}
	return results
}

func sendRequest(t *testing.T, c net.Conn, id uint16, keepConn bool, params map[string]string, body []byte) *fcgiResult {
	t.Helper()
	payload := fastcgiRequest(id, keepConn, params, body)
	writeDone := make(chan error, 1)
	go func() {
		_, err := c.Write(payload)
		writeDone <- err
	}()
	result := readResults(t, c, id)[id]
	if err := <-writeDone; err != nil {
		t.Fatalf("FastCGI-Anfrage: %v", err)
	}
	if result == nil {
		t.Fatal("FastCGI-Antwort fehlt")
	}
	return result
}

func responseBody(stdout string) string {
	_, body, ok := strings.Cut(stdout, "\r\n\r\n")
	if !ok {
		return stdout
	}
	return body
}

type pipeServer struct {
	listener *pipeListener
	finished chan error
}

func startPipeServer(t *testing.T, handler http.Handler, grace time.Duration) *pipeServer {
	t.Helper()
	listener := &pipeListener{connections: make(chan net.Conn, 4), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	server := &pipeServer{listener: listener, finished: finished}
	go func() { finished <- fastcgi.Serve(ctx, listener, handler, grace) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-finished:
		case <-time.After(2 * time.Second):
			t.Error("FastCGI-Server wurde nicht beendet")
		}
	})
	return server
}

func servePipe(t *testing.T, handler http.Handler) net.Conn {
	t.Helper()
	server := startPipeServer(t, handler, 5*time.Second)
	client, srv := net.Pipe()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	server.listener.connections <- srv
	return client
}

func newTestSite(t *testing.T, maxBody int64, files map[string]string) *vbxhtml.Site {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	site, err := vbxhtml.New(dir, vbxhtml.Options{MaxBodyBytes: maxBody})
	if err != nil {
		t.Fatalf("Site: %v", err)
	}
	return site
}

func TestFastCGIHTTPSParameterTrust(t *testing.T) {
	site := newTestSite(t, 0, map[string]string{
		"index.html": `<vbx>web.SessionSet("test", "wert")</vbx>`,
	})
	client := servePipe(t, site)
	defer client.Close()

	cases := []struct {
		name       string
		params     map[string]string
		wantSecure bool
	}{
		{"on", map[string]string{"HTTPS": "on"}, true},
		{"ON", map[string]string{"HTTPS": "ON"}, true},
		{"1", map[string]string{"HTTPS": "1"}, true},
		{"off", map[string]string{"HTTPS": "off"}, false},
		{"leer", map[string]string{"HTTPS": ""}, false},
		{"falsch", map[string]string{"HTTPS": "on "}, false},
		{
			"client-header-ignoriert",
			map[string]string{
				"HTTP_HTTPS":               "on",
				"HTTP_X_FORWARDED_PROTO":   "https",
				"HTTP_X_FORWARDED_SSL":     "on",
				"HTTP_FORWARDED":           "proto=https",
				"REQUEST_SCHEME":           "https",
				"HTTP_X_FORWARDED_PORT":    "443",
				"HTTP_X_FORWARDED_SERVER":  "example.test",
				"HTTP_X_ORIGINAL_PROTOCOL": "https",
			},
			false,
		},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			params := baseParams()
			for key, value := range tc.params {
				params[key] = value
			}
			result := sendRequest(t, client, uint16(i+1), true, params, nil)
			stdout := result.stdout.String()
			if !strings.Contains(stdout, "Set-Cookie: VBXSID=") {
				t.Fatalf("Session-Cookie fehlt: %q", stdout)
			}
			secure := strings.Contains(stdout, "; Secure")
			if secure != tc.wantSecure {
				t.Errorf("Secure = %v, want %v; Antwort: %q", secure, tc.wantSecure, stdout)
			}
		})
	}
}

func TestFastCGIParameterMapping(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		fmt.Fprintf(w, "method=%s|uri=%s|host=%s|remote=%s|proto=%s|tls=%t|body=%s|ct=%s|cookie=%s|header=%s|spoof=%s",
			r.Method, r.URL.RequestURI(), r.Host, r.RemoteAddr, r.Proto, r.TLS != nil,
			body, r.Header.Get("Content-Type"), r.Header.Get("Cookie"),
			headerIgnoreCase(r.Header, "X-Custom-Header"), headerIgnoreCase(r.Header, "HTTPS"))
	})
	client := servePipe(t, handler)
	defer client.Close()

	body := "inhalt"
	params := baseParams()
	params["REQUEST_METHOD"] = "POST"
	params["REQUEST_URI"] = "/seite.html?q=a%20b"
	params["HTTP_HOST"] = "example.test:8080"
	params["REMOTE_ADDR"] = "192.0.2.10"
	params["REMOTE_PORT"] = "5555"
	params["HTTPS"] = "on"
	params["CONTENT_TYPE"] = "text/plain"
	params["CONTENT_LENGTH"] = strconv.Itoa(len(body))
	params["HTTP_COOKIE"] = "a=b"
	params["HTTP_X_CUSTOM_HEADER"] = "wert"
	params["HTTP_HTTPS"] = "on"

	result := sendRequest(t, client, 1, true, params, []byte(body))
	got := responseBody(result.stdout.String())
	want := "method=POST|uri=/seite.html?q=a%20b|host=example.test:8080|remote=192.0.2.10:5555|" +
		"proto=HTTP/1.1|tls=true|body=inhalt|ct=text/plain|cookie=a=b|header=wert|spoof=on"
	if got != want {
		t.Errorf("Mapping:\n got: %q\nwant: %q", got, want)
	}
}

func headerIgnoreCase(h http.Header, name string) string {
	for key, values := range h {
		if strings.EqualFold(key, name) && len(values) > 0 {
			return values[0]
		}
	}
	return ""
}

func TestFastCGIRequestURIPrecedenceAndFallback(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.RequestURI())
	})
	client := servePipe(t, handler)
	defer client.Close()

	cases := []struct {
		name    string
		mutate  func(map[string]string)
		wantURI string
	}{
		{
			"REQUEST_URI-vorrang",
			func(p map[string]string) {
				p["REQUEST_URI"] = "/ziel.html?a=uri"
				p["SCRIPT_NAME"] = "/falsch"
				p["PATH_INFO"] = "/pfad"
				p["QUERY_STRING"] = "a=fallback"
			},
			"/ziel.html?a=uri",
		},
		{
			"fallback-script-path-query",
			func(p map[string]string) {
				p["REQUEST_URI"] = ""
				p["SCRIPT_NAME"] = "/dir"
				p["PATH_INFO"] = "/seite.html"
				p["QUERY_STRING"] = "x=1&y=2"
			},
			"/dir/seite.html?x=1&y=2",
		},
		{
			"fallback-leere-REQUEST_URI",
			func(p map[string]string) {
				p["REQUEST_URI"] = ""
				p["SCRIPT_NAME"] = ""
				p["PATH_INFO"] = "/index.html"
				p["QUERY_STRING"] = ""
			},
			"/index.html",
		},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			params := baseParams()
			tc.mutate(params)
			result := sendRequest(t, client, uint16(i+1), true, params, nil)
			if got := responseBody(result.stdout.String()); got != tc.wantURI {
				t.Errorf("URI = %q, want %q", got, tc.wantURI)
			}
		})
	}
}

func TestFastCGIInvalidRequestsKeepServerUsable(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	})
	client := servePipe(t, handler)
	defer client.Close()

	cases := []struct {
		name   string
		mutate func(map[string]string)
	}{
		{"REQUEST_METHOD-fehlt", func(p map[string]string) { delete(p, "REQUEST_METHOD") }},
		{"SERVER_PROTOCOL-ungueltig", func(p map[string]string) { p["SERVER_PROTOCOL"] = "BOGUS" }},
		{"CONTENT_LENGTH-ungueltig", func(p map[string]string) { p["CONTENT_LENGTH"] = "viele" }},
		{"REQUEST_URI-ungueltig", func(p map[string]string) { p["REQUEST_URI"] = "/%zz" }},
	}
	nextID := uint16(1)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			params := baseParams()
			tc.mutate(params)
			id := nextID
			nextID += 2
			result := sendRequest(t, client, id, true, params, nil)
			stdout := result.stdout.String()
			if !strings.Contains(stdout, "Status: 500") {
				t.Fatalf("Antwort = %q, erwartet 500", stdout)
			}
			followup := sendRequest(t, client, id+1, true, baseParams(), nil)
			if got := responseBody(followup.stdout.String()); got != "ok" {
				t.Errorf("Folgeanfrage = %q, erwartet ok", got)
			}
		})
	}
}

func TestFastCGIBodyLimitAndFollowup(t *testing.T) {
	site := newTestSite(t, 4, map[string]string{
		"index.html": `<vbx>web.Write(web.Body())</vbx>`,
	})
	client := servePipe(t, site)
	defer client.Close()

	tooLarge := "toolong"
	params := baseParams()
	params["REQUEST_METHOD"] = "POST"
	params["CONTENT_TYPE"] = "text/plain"
	params["CONTENT_LENGTH"] = strconv.Itoa(len(tooLarge))
	result := sendRequest(t, client, 1, true, params, []byte(tooLarge))
	stdout := result.stdout.String()
	if !strings.Contains(stdout, "Status: 413") || !strings.Contains(stdout, "Content-Type: text/html; charset=utf-8") || !strings.Contains(stdout, "<!DOCTYPE html>") || !strings.Contains(stdout, "Anfrage") {
		t.Fatalf("Antwort = %q, erwartet 413 mit HTML-Fehlerseite", stdout)
	}

	small := "gut"
	params = baseParams()
	params["REQUEST_METHOD"] = "POST"
	params["CONTENT_TYPE"] = "text/plain"
	params["CONTENT_LENGTH"] = strconv.Itoa(len(small))
	result = sendRequest(t, client, 2, true, params, []byte(small))
	if got := responseBody(result.stdout.String()); got != "gut" {
		t.Errorf("Folgeanfrage = %q, erwartet gut", got)
	}
}

func TestFastCGISiteRequestAttributes(t *testing.T) {
	site := newTestSite(t, 0, map[string]string{
		"seite.html": `<vbx>web.Write(web.Method() & "|" & web.Url() & "|" & web.RemoteIP() & "|" & web.Header("X-Test") & "|" & web.Cookie("c") & "|" & web.Form("f"))</vbx>`,
	})
	client := servePipe(t, site)
	defer client.Close()

	body := "f=formwert"
	params := baseParams()
	params["REQUEST_METHOD"] = "POST"
	params["REQUEST_URI"] = "/seite.html?q=querywert"
	params["QUERY_STRING"] = "q=querywert"
	params["REMOTE_ADDR"] = "203.0.113.7"
	params["REMOTE_PORT"] = "4321"
	params["HTTP_X_TEST"] = "headerwert"
	params["HTTP_COOKIE"] = "c=cookiewert"
	params["CONTENT_TYPE"] = "application/x-www-form-urlencoded"
	params["CONTENT_LENGTH"] = strconv.Itoa(len(body))

	result := sendRequest(t, client, 1, true, params, []byte(body))
	got := responseBody(result.stdout.String())
	want := "POST|/seite.html?q=querywert|203.0.113.7|headerwert|cookiewert|formwert"
	if got != want {
		t.Errorf("Seitenausgabe = %q, want %q", got, want)
	}
}

func TestFastCGIMultiplexing(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		started <- id
		<-release
		_, _ = io.WriteString(w, "antwort-"+id)
	})

	listener := &pipeListener{connections: make(chan net.Conn, 1), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- fastcgi.Serve(ctx, listener, handler, 5*time.Second) }()
	client, srv := net.Pipe()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	listener.connections <- srv

	first := baseParams()
	first["REQUEST_URI"] = "/?id=eins"
	second := baseParams()
	second["REQUEST_URI"] = "/?id=zwei"
	payload := append(fastcgiRequest(1, true, first, nil), fastcgiRequest(2, true, second, nil)...)
	writeDone := make(chan error, 1)
	go func() {
		_, err := client.Write(payload)
		writeDone <- err
	}()

	startedIDs := make(map[string]bool, 2)
	for len(startedIDs) < 2 {
		select {
		case id := <-started:
			startedIDs[id] = true
		case <-time.After(5 * time.Second):
			unblock()
			t.Fatal("beide multiplexte Handler wurden nicht gestartet")
		}
	}
	if !startedIDs["eins"] || !startedIDs["zwei"] {
		unblock()
		t.Fatalf("gestartete IDs = %v", startedIDs)
	}
	unblock()
	results := readResults(t, client, 1, 2)
	if err := <-writeDone; err != nil {
		t.Fatalf("FastCGI-Anfrage: %v", err)
	}
	if got := responseBody(results[1].stdout.String()); got != "antwort-eins" {
		t.Errorf("Antwort 1 = %q", got)
	}
	if got := responseBody(results[2].stdout.String()); got != "antwort-zwei" {
		t.Errorf("Antwort 2 = %q", got)
	}

	_ = client.Close()
	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Server wurde nicht beendet")
	}
}
