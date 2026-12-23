// vbxweb führt eine VBX-Maschinencode-Datei als eigenständigen Webserver aus.
//
// Der Befehl ist bewusst unabhängig von VBXD: Er lädt die .vbb, führt das
// Hauptprogramm einmal aus und ruft für jede HTTP-Anfrage die konfigurierte
// Handlerprozedur auf. Anfrage- und Antwortdaten stellt das Modul "web" bereit
// (vbxw); dieser Befehl ist der einzige Teil, der net/http kennt.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"vbx-core/bytecode"
	"vbx-core/jit"
	"vbx-core/value"
	"vbx-core/vm"
	_ "vbxw/namespaces/web"
	webpkg "vbxw/web"
)

// Version wird beim Build per -ldflags "-X main.Version=..." gesetzt.
var Version = "dev"

func usage() string {
	return fmt.Sprintf(`vbxweb %s — Webserver für VBX-Programme

Aufruf:
  vbxweb [Optionen] <datei.vbb>

Der Handler ist eine Procedure ohne Parameter, die über die web.*-Funktionen
auf die Anfrage zugreift und die Antwort schreibt:

  #use web
  Sub OnRequest()
      web.SetContentType("text/html; charset=utf-8")
      web.Write("<h1>Hallo</h1>")
  End Sub

Optionen:
  -addr <adresse>        Bind-Adresse (Standard 127.0.0.1:8080)
  -handler <name>        Name der Handlerprozedur (Standard OnRequest)
  -static <verzeichnis>  Dateien aus diesem Verzeichnis zuerst ausliefern
  -session-timeout <d>   Lebensdauer von Sessions (Standard 30m)
  -max-body <bytes>      Maximale Größe des Anfragetexts (Standard 1048576)
  -max-concurrent <n>    Gleichzeitig ausgeführte Anfragen (Standard 64)
  -shutdown <d>          Frist für das geordnete Beenden (Standard 10s)
  -version               Version anzeigen

Hinweise:
  - Die Datei muss mit "vbxc build" erzeugt worden sein und im interaktiven
    Modus vorliegen; Dienstprogramme (.vbb für VBXD) werden abgelehnt.
  - Optionale Prozeduren OnWebStart und OnWebStop werden beim Start
    beziehungsweise beim Beenden aufgerufen. OnStart/OnStop gehören zu VBXD
    und werden nicht verwendet.
  - Anfragen werden parallel in eigenen VMs ausgeführt; höchstens
    -max-concurrent Anfragen laufen gleichzeitig.`, Version)
}

// defaultMaxConcurrent begrenzt die gleichzeitig ausgeführten Anfragen.
const defaultMaxConcurrent = 64

// app bündelt VM und Konfiguration des Webservers.
type app struct {
	vm      *vm.VM
	handler string
	static  string
	maxBody int64
	sem     chan struct{}
	logger  *log.Logger
}

func main() {
	var (
		addr          string
		handler       string
		static        string
		sessionTTL    time.Duration
		maxBody       int64
		maxConcurrent int
		shutdownTTL   time.Duration
		showVersion   bool
	)

	flag.StringVar(&addr, "addr", "127.0.0.1:8080", "Bind-Adresse")
	flag.StringVar(&handler, "handler", "OnRequest", "Name der Handlerprozedur")
	flag.StringVar(&static, "static", "", "Verzeichnis für statische Dateien")
	flag.DurationVar(&sessionTTL, "session-timeout", webpkg.DefaultSessionTTL, "Lebensdauer von Sessions")
	flag.Int64Var(&maxBody, "max-body", 1<<20, "Maximale Größe des Anfragetexts in Bytes")
	flag.IntVar(&maxConcurrent, "max-concurrent", defaultMaxConcurrent, "Gleichzeitig ausgeführte Anfragen")
	flag.DurationVar(&shutdownTTL, "shutdown", 10*time.Second, "Frist für das geordnete Beenden")
	flag.BoolVar(&showVersion, "version", false, "Version anzeigen")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, usage()) }

	if len(os.Args) == 1 {
		fmt.Fprintln(os.Stderr, usage())
		os.Exit(2)
	}
	flag.Parse()

	if showVersion {
		fmt.Println("vbxweb " + Version)
		return
	}
	args := flag.Args()
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, usage())
		os.Exit(2)
	}
	if maxBody <= 0 {
		maxBody = 1 << 20
	}
	if maxConcurrent <= 0 {
		maxConcurrent = defaultMaxConcurrent
	}
	if sessionTTL > 0 {
		webpkg.SetSessionTimeout(sessionTTL)
	}

	logger := log.New(os.Stderr, "vbxweb: ", log.LstdFlags)

	chunk, prog, err := load(args[0])
	if err != nil {
		logger.Fatal(err)
	}
	if prog == nil {
		logger.Fatal("Datei enthält keinen vorab erzeugten Maschinencode; bitte mit 'vbxc build' erzeugen")
	}

	machine := vm.New()
	machine.SetJIT(prog)
	if err := machine.Run(chunk); err != nil {
		logger.Fatalf("Start fehlgeschlagen: %v", err)
	}
	if !machine.HasProc(handler) {
		logger.Fatalf("Prozedur %q nicht gefunden; mit -handler den Namen angeben", handler)
	}
	if machine.HasProc("OnWebStart") {
		if _, err := machine.CallProc("OnWebStart", nil); err != nil {
			logger.Fatalf("OnWebStart: %v", err)
		}
	}

	a := &app{
		vm:      machine,
		handler: handler,
		static:  static,
		maxBody: maxBody,
		sem:     make(chan struct{}, maxConcurrent),
		logger:  logger,
	}

	var staticDir string
	if a.static != "" {
		abs, err := filepath.Abs(a.static)
		if err != nil {
			logger.Fatalf("statisches Verzeichnis: %v", err)
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			logger.Fatalf("statisches Verzeichnis %q nicht gefunden", a.static)
		}
		staticDir = abs
		a.static = abs
	}

	server := &http.Server{
		Addr:              addr,
		Handler:           a,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       90 * time.Second,
	}

	shutdownCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	done := make(chan struct{})
	go func() {
		<-shutdownCtx.Done()
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTTL)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			logger.Printf("Beenden: %v", err)
		}
		close(done)
	}()

	logger.Printf("lauscht auf http://%s (Handler %s)", addr, handler)
	if staticDir != "" {
		logger.Printf("statische Dateien aus %s", staticDir)
	}

	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Fatal(err)
	}
	<-done

	if machine.HasProc("OnWebStop") {
		if _, err := machine.CallProc("OnWebStop", nil); err != nil {
			logger.Printf("OnWebStop: %v", err)
		}
	}
	logger.Print("beendet")
}

// load liest eine .vbb-Datei und prüft den Laufzeitmodus.
func load(name string) (*bytecode.Chunk, *jit.Program, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()

	chunk, prog, err := jit.LoadRunFile(f)
	if err != nil {
		return nil, nil, err
	}
	switch chunk.RuntimeMode() {
	case bytecode.ModeInteractive:
	case bytecode.ModeService:
		return nil, nil, fmt.Errorf("%s ist für den Dienstbetrieb kompiliert und kann nur mit vbxd ausgeführt werden", name)
	default:
		return nil, nil, fmt.Errorf("unbekannter Laufzeitmodus %q; bitte mit vbxc neu erzeugen", chunk.Mode)
	}
	return chunk, prog, nil
}

// ServeHTTP verarbeitet eine Anfrage: zuerst statische Dateien, sonst VBX.
func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.serveStatic(w, r) {
		return
	}

	body, err := readBody(r.Body, a.maxBody)
	if err != nil {
		if errors.Is(err, errBodyTooLarge) {
			http.Error(w, "Anfragetext zu groß", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Anfragetext nicht lesbar", http.StatusBadRequest)
		return
	}

	req := webpkg.NewRequest()
	req.Method = r.Method
	req.Path = r.URL.Path
	req.RawQuery = r.URL.RawQuery
	req.Headers = r.Header
	req.Body = body
	req.RemoteIP = clientIP(r.RemoteAddr)
	req.Proto = r.Proto
	req.Host = r.Host
	req.Secure = r.TLS != nil
	req.Cookies = webpkg.ParseCookieHeader(r.Header.Get("Cookie"))
	if err := req.ParseQuery(); err != nil {
		http.Error(w, "ungültiger Query-String", http.StatusBadRequest)
		return
	}
	if err := req.ParseForm(); err != nil {
		http.Error(w, "ungültige Formulardaten", http.StatusBadRequest)
		return
	}

	resp := webpkg.NewResponse()
	ctx := webpkg.NewContext(req, resp)
	ctx.Secure = req.Secure

	var result value.Value
	caller := a.vm.NewCaller()
	caller.SetExecContext(ctx)
	a.sem <- struct{}{}
	err = func() error {
		defer func() { <-a.sem }()
		var callErr error
		result, callErr = caller.CallProc(a.handler, nil)
		return callErr
	}()
	if err != nil {
		a.logger.Printf("%s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "interner Fehler", http.StatusInternalServerError)
		return
	}
	applyResult(result, resp)

	status, headers, cookies, out := resp.Snapshot()
	if headers["Content-Type"] == "" {
		headers["Content-Type"] = webpkg.DefaultContentType
	}
	for k, v := range headers {
		w.Header().Set(k, v)
	}
	for _, c := range cookies {
		w.Header().Add("Set-Cookie", c.String())
	}
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = io.WriteString(w, out)
	}
}

// applyResult übernimmt das Ergebnis der Handlerprozedur in die Antwort.
//
// Ein String ersetzt den Inhalt; eine Map kann status, headers, contentType und
// body liefern. Alles andere lässt die über web.* aufgebaute Antwort stehen.
func applyResult(result value.Value, resp *webpkg.Response) {
	switch result.Kind {
	case value.KindStr:
		if result.Str != "" {
			resp.SetBody(result.Str)
		}
	case value.KindMap:
		if m := result.Map; m != nil {
			if v, ok := m["status"]; ok {
				resp.SetStatus(int(value.ToNum(v)))
			}
			if v, ok := m["contentType"]; ok {
				if ct := value.ToString(v); ct != "" {
					resp.SetContentType(ct)
				}
			}
			if v, ok := m["headers"]; ok && v.Kind == value.KindMap {
				for k, hv := range v.Map {
					resp.SetHeader(k, value.ToString(hv))
				}
			}
			if v, ok := m["body"]; ok {
				resp.SetBody(value.ToString(v))
			}
		}
	}
}

// serveStatic liefert eine Datei aus dem statischen Verzeichnis, wenn sie
// existiert. Andernfalls übernimmt der VBX-Handler.
func (a *app) serveStatic(w http.ResponseWriter, r *http.Request) bool {
	if a.static == "" {
		return false
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	clean := path.Clean("/" + r.URL.Path)
	for _, seg := range strings.Split(strings.TrimPrefix(clean, "/"), "/") {
		if strings.HasPrefix(seg, ".") {
			return false // Dotfiles nicht ausliefern
		}
	}
	file := filepath.Join(a.static, filepath.FromSlash(clean))
	info, err := os.Stat(file)
	if err != nil || info.IsDir() {
		return false
	}
	http.ServeFile(w, r, file)
	return true
}

// errBodyTooLarge meldet einen zu großen Anfragetext.
var errBodyTooLarge = errors.New("Anfragetext überschreitet die Größenbegrenzung")

// readBody liest höchstens limit Bytes und meldet Überschreitungen.
func readBody(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errBodyTooLarge
	}
	return data, nil
}

// clientIP entfernt den Port aus RemoteAddr.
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
