package fastcgi_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vbxw/fastcgi"
	"vbxw/vbxhtml"
)

// pipeListener ermöglicht FastCGI-Integrationstests ohne Netzwerklistener.
type pipeListener struct {
	connections chan net.Conn
	done        chan struct{}
	once        sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.connections:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.done) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr{} }

type pipeAddr struct{}

func (pipeAddr) Network() string { return "pipe" }
func (pipeAddr) String() string  { return "test" }

// record ist ein festes Testpaket für eine FastCGI-Anfrage.
func record(kind byte, data []byte) []byte {
	out := make([]byte, 8+len(data))
	out[0], out[1], out[3] = 1, kind, 1
	binary.BigEndian.PutUint16(out[4:6], uint16(len(data)))
	copy(out[8:], data)
	return out
}

func exchange(t *testing.T, c net.Conn, method, query, body string) string {
	return exchangeContent(t, c, method, query, body, "application/x-www-form-urlencoded")
}

func exchangeContent(t *testing.T, c net.Conn, method, query, body, contentType string) string {
	t.Helper()
	input := requestRecords(method, query, body, contentType)
	writeDone := make(chan error, 1)
	go func() { _, err := c.Write(input); writeDone <- err }()
	var output bytes.Buffer
	for {
		var header [8]byte
		if _, err := io.ReadFull(c, header[:]); err != nil {
			t.Fatalf("FastCGI-Antwort: %v", err)
		}
		data := make([]byte, int(binary.BigEndian.Uint16(header[4:6]))+int(header[6]))
		if _, err := io.ReadFull(c, data); err != nil {
			t.Fatalf("FastCGI-Datensatz: %v", err)
		}
		if header[1] == 6 {
			output.Write(data[:len(data)-int(header[6])])
		}
		if header[1] == 3 {
			break
		}
	}
	if err := <-writeDone; err != nil {
		t.Fatalf("FastCGI-Anfrage: %v", err)
	}
	return output.String()
}

func requestRecords(method, query, body, contentType string) []byte {
	params := map[string]string{
		"REQUEST_METHOD": method, "REQUEST_URI": "/?" + query,
		"QUERY_STRING": query, "SCRIPT_NAME": "/", "SERVER_PROTOCOL": "HTTP/1.1",
		"SERVER_NAME": "example.test", "SERVER_PORT": "80", "REMOTE_ADDR": "127.0.0.1",
	}
	if body != "" {
		params["CONTENT_TYPE"] = contentType
		params["CONTENT_LENGTH"] = fmt.Sprint(len(body))
	}
	var pairs bytes.Buffer
	for key, value := range params {
		pairs.WriteByte(byte(len(key)))
		pairs.WriteByte(byte(len(value)))
		pairs.WriteString(key)
		pairs.WriteString(value)
	}
	var input bytes.Buffer
	input.Write(record(1, []byte{0, 1, 1, 0, 0, 0, 0, 0}))
	input.Write(record(4, pairs.Bytes()))
	input.Write(record(4, nil))
	if body != "" {
		input.Write(record(5, []byte(body)))
	}
	input.Write(record(5, nil))
	return input.Bytes()
}

func TestFastCGISiteAndFollowupRequests(t *testing.T) {
	dir := t.TempDir()
	page := `<vbx>
web.SetStatus(201)
web.SetHeader("X-Test", "ok")
web.SetCookie("test", "wert")
web.Write(web.Query("q") & "/" & web.Form("f"))
</vbx>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	site, err := vbxhtml.New(dir, vbxhtml.Options{})
	if err != nil {
		t.Fatal(err)
	}
	listener := &pipeListener{connections: make(chan net.Conn, 2), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- fastcgi.Serve(ctx, listener, site, time.Second) }()
	client, server := net.Pipe()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	listener.connections <- server
	first := exchange(t, client, "POST", "q=wert", "f=form")
	if !strings.Contains(first, "Status: 201") || !strings.Contains(first, "X-Test: ok") ||
		!strings.Contains(first, "Set-Cookie:") || !strings.Contains(first, "wert/form") {
		t.Fatalf("erste Antwort = %q", first)
	}
	multipartBody := "--test\r\nContent-Disposition: form-data; name=\"f\"\r\n\r\nmehrteilig\r\n--test--\r\n"
	multipart := exchangeContent(t, client, "POST", "q=wert", multipartBody, "multipart/form-data; boundary=test")
	if !strings.Contains(multipart, "wert/mehrteilig") {
		t.Fatalf("Multipart-Antwort = %q", multipart)
	}
	head := exchange(t, client, "HEAD", "q=wert", "")
	_, headBody, found := strings.Cut(head, "\r\n\r\n")
	if !found || headBody != "" {
		t.Fatalf("HEAD enthält Body: %q", head)
	}
	_ = client.Close()
	cancel()
	if err := <-finished; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestServeDrainsParallelConnections(t *testing.T) {
	listener := &pipeListener{connections: make(chan net.Conn, 2), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		started <- struct{}{}
		<-release
		_, _ = io.WriteString(w, "fertig")
	})
	finished := make(chan error, 1)
	go func() { finished <- fastcgi.Serve(ctx, listener, handler, time.Second) }()
	clients := make([]net.Conn, 0, 2)
	responses := make(chan string, 2)
	for i := 0; i < 2; i++ {
		client, server := net.Pipe()
		clients = append(clients, client)
		_ = client.SetDeadline(time.Now().Add(5 * time.Second))
		listener.connections <- server
		go func() { responses <- exchange(t, client, "GET", "", "") }()
	}
	for range clients {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatal("Handler wurde nicht gestartet")
		}
	}
	cancel()
	select {
	case err := <-finished:
		t.Fatalf("Shutdown vor Abschluss der Handler: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	for range clients {
		if response := <-responses; !strings.Contains(response, "fertig") {
			t.Errorf("Antwort = %q", response)
		}
	}
	for _, client := range clients {
		_ = client.Close()
	}
	if err := <-finished; err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
}

func TestServeShutdownClosesIdleKeepAlive(t *testing.T) {
	listener := &pipeListener{connections: make(chan net.Conn, 1), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "antwort")
	})
	finished := make(chan error, 1)
	go func() { finished <- fastcgi.Serve(ctx, listener, handler, 5*time.Second) }()
	client, server := net.Pipe()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	listener.connections <- server

	response := exchange(t, client, "GET", "", "")
	if !strings.Contains(response, "antwort") {
		t.Fatalf("Antwort = %q", response)
	}
	// Verbindung bleibt als Keep-Alive-Verbindung offen.
	cancel()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown wartete auf eine Leerlaufverbindung")
	}
	var b [1]byte
	if _, err := client.Read(b[:]); err == nil {
		t.Fatal("Leerlaufverbindung wurde nicht geschlossen")
	}
}

func TestServeShutdownFinishesActiveResponse(t *testing.T) {
	listener := &pipeListener{connections: make(chan net.Conn, 1), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	body := strings.Repeat("x", 100_000)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, body)
	})
	finished := make(chan error, 1)
	go func() { finished <- fastcgi.Serve(ctx, listener, handler, 5*time.Second) }()
	client, server := net.Pipe()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	listener.connections <- server
	response := make(chan string, 1)
	go func() { response <- exchange(t, client, "GET", "", "") }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("Handler wurde nicht gestartet")
	}
	cancel()
	select {
	case err := <-finished:
		t.Fatalf("Shutdown vor Abschluss der Antwort: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(release)
	select {
	case got := <-response:
		if !strings.Contains(got, body) {
			t.Fatalf("Antwort unvollständig (%d Bytes)", len(got))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Antwort wurde nicht empfangen")
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown wurde nicht abgeschlossen")
	}
}

func TestServeRejectsNewRequestsWith503AfterShutdownStarts(t *testing.T) {
	listener := &pipeListener{connections: make(chan net.Conn, 2), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("block") == "1" {
			close(started)
			<-release
		}
		_, _ = io.WriteString(w, "ok")
	})
	finished := make(chan error, 1)
	go func() { finished <- fastcgi.Serve(ctx, listener, handler, 5*time.Second) }()

	idleClient, idleServer := net.Pipe()
	defer idleClient.Close()
	_ = idleClient.SetDeadline(time.Now().Add(5 * time.Second))
	activeClient, activeServer := net.Pipe()
	defer activeClient.Close()
	_ = activeClient.SetDeadline(time.Now().Add(5 * time.Second))
	listener.connections <- idleServer
	listener.connections <- activeServer

	if response := exchange(t, idleClient, "GET", "", ""); !strings.Contains(response, "ok") {
		t.Fatalf("erste Leerlaufanfrage = %q", response)
	}
	activeResponse := make(chan string, 1)
	go func() { activeResponse <- exchange(t, activeClient, "GET", "block=1", "") }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("blockierender Handler wurde nicht gestartet")
	}

	cancel()
	select {
	case <-listener.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Listener wurde nicht geschlossen")
	}

	rejected := exchange(t, idleClient, "GET", "", "")
	if !strings.Contains(rejected, "Status: 503") || !strings.Contains(rejected, "Server wird beendet") {
		t.Fatalf("Anfrage nach Shutdown-Beginn = %q", rejected)
	}

	close(release)
	if response := <-activeResponse; !strings.Contains(response, "ok") {
		t.Fatalf("laufende Anfrage = %q", response)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown wurde nicht abgeschlossen")
	}
}

func TestServeShutdownDeadlineClosesConnection(t *testing.T) {
	listener := &pipeListener{connections: make(chan net.Conn, 1), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	})
	finished := make(chan error, 1)
	go func() { finished <- fastcgi.Serve(ctx, listener, handler, 30*time.Millisecond) }()
	client, server := net.Pipe()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	listener.connections <- server
	go func() { _, _ = client.Write(requestRecords("GET", "", "", "")) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("Handler wurde nicht gestartet")
	}
	cancel()
	if err := <-finished; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Shutdown-Fehler = %v", err)
	}
	var b [1]byte
	if _, err := client.Read(b[:]); err == nil {
		t.Fatal("Verbindung ist nach Ablauf der Frist noch offen")
	}
	select {
	case <-listener.done:
	default:
		t.Fatal("Listener wurde nicht geschlossen")
	}
}
