package vbxhtml

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"vbx-core/stdlib"
	"vbx-core/vm"
	"vbxw/internal/files"
	"vbxw/netlimit"
	"vbxw/ssrf"
	"vbxw/web"
)

// DefaultMaxBodyBytes begrenzt den Anfragetext auf 1 MiB.
const DefaultMaxBodyBytes int64 = 1 << 20

// DefaultMaxConcurrent begrenzt die gleichzeitig ausgeführte Seitenanzahl.
const DefaultMaxConcurrent = 64

// Options steuert die Seitenverarbeitung.
type Options struct {
	// MaxBodyBytes begrenzt den Anfragetext. Null bedeutet 1 MiB.
	MaxBodyBytes int64

	// MaxConcurrent begrenzt die gleichzeitig ausgeführten Seitenanfragen.
	// Null oder negativ bedeutet DefaultMaxConcurrent.
	MaxConcurrent int

	// Logger ist der Ziel-Logger. Nil bedeutet slog.Default.
	Logger *slog.Logger

	// SessionTTL setzt die Lebensdauer neuer Sessions. Null lässt den
	// Standardwert des web-Moduls unverändert.
	SessionTTL time.Duration

	// RequireCSRF erzwingt einen gültigen CSRF-Token bei verändernden
	// Methoden (POST, PUT, PATCH, DELETE). Seiten liefern den Token mit
	// web.CSRFField() in ihrem Formular aus.
	RequireCSRF bool

	// SSRF konfiguriert den SSRF-Schutz dieser Instanz. Nil bedeutet: Schutz
	// aktiviert mit leerer Allowlist (sichere Standardeinstellung).
	SSRF *ssrf.Config

	// NetLimit konfiguriert die Größenbegrenzung ausgehender HTTP-Antworten.
	// Nil bedeutet: max_response_size und max_download_size jeweils 10mb.
	NetLimit *netlimit.Config

	// Preload nennt optionale HTML-/HTM-Dateien oder Globs relativ zum
	// Dokumentenverzeichnis, die beim Start im Hintergrund übersetzt werden.
	// Es wird dabei kein VBX-Code ausgeführt.
	Preload []string

	// ErrorsDir nennt das websitebezogene Fehlerseitenverzeichnis. Ein
	// relativer Pfad bezieht sich auf das Dokumentenverzeichnis. Ohne Angabe
	// wird bei einem Dokumentenverzeichnis "www" das Geschwisterverzeichnis
	// "errors" verwendet, ansonsten "<root>/errors". Standardfehlerseiten
	// werden dort nicht automatisch abgelegt.
	ErrorsDir string

	// GlobalErrorsDir nennt das globale Fehlerseitenverzeichnis der
	// VBXW-Installation. Ohne Angabe wird "errors" neben der ausführbaren
	// Datei verwendet; fehlende Standardseiten werden beim Start dorthin
	// entpackt. Websitebezogene Fehlerseiten haben Vorrang.
	GlobalErrorsDir string

	// compilePage ist ein interner Testhaken für die Übersetzung.
	compilePage func(name, src string, resolve includeResolver) (*page, error)
}

// Site liefert die Dateien eines Verzeichnisses aus und verarbeitet
// HTML-/HTM-Seiten mit eingebettetem VBX-Code.
//
// Seiten werden beim ersten Zugriff übersetzt und bei Änderung der Datei
// erneut übersetzt. Jede Anfrage erhält eine eigene VM mit eigenem
// Ausführungskontext und eigenen Seitenvariablen; bis zu MaxConcurrent
// Anfragen laufen gleichzeitig, weitere warten bis zur Freigabe eines Platzes.
type Site struct {
	root               *files.Root
	errorRoot          *files.Root
	globalErrorRoot    *files.Root
	errorsDir          string
	globalErrorsDir    string
	websiteErrorPrefix string
	globalErrorPrefix  string
	logger             *slog.Logger
	maxBody            int64
	csrf               bool

	// mu schützt cache, flights und closed sowie die Referenzzählung der
	// cacheEntry-Objekte. Lesen und Übersetzen erfolgt außerhalb von mu.
	mu      sync.Mutex
	cache   map[string]*cacheEntry
	flights map[string]*compileFlight
	closed  bool
	sem     chan struct{}
	policy  *sitePolicy

	compile         func(name, src string, resolve includeResolver) (*page, error)
	preloadPatterns []string
	preloadDone     chan struct{}
}

// sitePolicy bündelt die VBXW-Richtlinien für den Ausführungskontext: den
// SSRF-Schutz und die Begrenzung ausgehender HTTP-Antworten.
type sitePolicy struct {
	*ssrf.Policy
	limits *netlimit.Policy
}

func (p *sitePolicy) MaxResponseSize() int64 { return p.limits.MaxResponseSize() }
func (p *sitePolicy) MaxDownloadSize() int64 { return p.limits.MaxDownloadSize() }

// New prüft das Verzeichnis und erzeugt den Dateidienst.
func New(dir string, opts Options) (*Site, error) {
	root, err := files.Open(dir)
	if err != nil {
		return nil, err
	}
	if opts.MaxBodyBytes <= 0 {
		opts.MaxBodyBytes = DefaultMaxBodyBytes
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.SessionTTL > 0 {
		web.SetSessionTimeout(opts.SessionTTL)
	}
	if opts.MaxConcurrent <= 0 {
		opts.MaxConcurrent = DefaultMaxConcurrent
	}
	ssrfCfg := ssrf.DefaultConfig()
	if opts.SSRF != nil {
		ssrfCfg = *opts.SSRF
	}
	ssrfPolicy, err := ssrf.NewPolicy(ssrfCfg, opts.Logger)
	if err != nil {
		return nil, fmt.Errorf("security.ssrf: %w", err)
	}
	ssrfPolicy.LogStartup()

	netLimitCfg := netlimit.DefaultConfig()
	if opts.NetLimit != nil {
		netLimitCfg = *opts.NetLimit
	}
	limits, err := netlimit.NewPolicy(netLimitCfg)
	if err != nil {
		return nil, fmt.Errorf("security.net: %w", err)
	}
	compile := opts.compilePage
	if compile == nil {
		compile = compilePageWithResolver
	}
	errorsDir := resolveErrorsDir(root.Dir(), opts.ErrorsDir)
	globalErrorsDir := resolveGlobalErrorsDir(opts.GlobalErrorsDir)
	site := &Site{
		root:               root,
		errorRoot:          openWebsiteErrorPages(errorsDir, "Fehlerverzeichnis", opts.Logger),
		globalErrorRoot:    prepareGlobalErrorPages(globalErrorsDir, "Globales Fehlerverzeichnis", opts.Logger),
		errorsDir:          errorsDir,
		globalErrorsDir:    globalErrorsDir,
		websiteErrorPrefix: websiteErrorPrefix(root.Dir(), errorsDir),
		globalErrorPrefix:  websiteErrorPrefix(root.Dir(), globalErrorsDir),
		logger:             opts.Logger,
		maxBody:            opts.MaxBodyBytes,
		csrf:               opts.RequireCSRF,
		cache:              make(map[string]*cacheEntry),
		flights:            make(map[string]*compileFlight),
		sem:                make(chan struct{}, opts.MaxConcurrent),
		policy:             &sitePolicy{Policy: ssrfPolicy, limits: limits},
		compile:            compile,
		preloadPatterns:    append([]string(nil), opts.Preload...),
		preloadDone:        make(chan struct{}),
	}
	if len(site.preloadPatterns) == 0 {
		close(site.preloadDone)
	} else {
		go func() {
			defer close(site.preloadDone)
			if err := site.preload(); err != nil && !errors.Is(err, errCacheClosed) {
				site.logger.Error("Übersetzungscache vorladen fehlgeschlagen", "err", err)
			}
		}()
	}
	return site, nil
}

// Root liefert das freigegebene Verzeichnis.
func (s *Site) Root() string { return s.root.Dir() }

// ErrorsDir liefert das aufgelöste websitebezogene Fehlerseitenverzeichnis.
func (s *Site) ErrorsDir() string {
	if s == nil {
		return ""
	}
	return s.errorsDir
}

// GlobalErrorsDir liefert das aufgelöste globale Fehlerseitenverzeichnis.
func (s *Site) GlobalErrorsDir() string {
	if s == nil {
		return ""
	}
	return s.globalErrorsDir
}

// ServeHTTP liefert statische Dateien aus und delegiert dynamische Seiten an
// Handle. Die Methode bleibt als net/http-Kompatibilitätsschnittstelle
// erhalten.
func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	file, ok := s.root.Resolve(r.URL.Path)
	if !ok || s.isWebsiteErrorPath(r.URL.Path, file) {
		writeResponse(w, r, s.errorResponse(http.StatusNotFound))
		return
	}
	if isPage(file) {
		req, err := requestFromHTTP(r, s.maxBody)
		if err != nil {
			if errors.Is(err, errBodyTooLarge) {
				writeResponse(w, r, s.errorResponse(http.StatusRequestEntityTooLarge))
			} else {
				writeResponse(w, r, s.errorResponse(http.StatusBadRequest))
			}
			return
		}
		resp, _ := s.Handle(req)
		writeResponse(w, r, resp)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		resp := s.errorResponse(http.StatusMethodNotAllowed)
		resp.SetHeader("Allow", "GET, HEAD")
		writeResponse(w, r, resp)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		writeResponse(w, r, s.errorResponse(http.StatusNotFound))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeResponse(w, r, s.errorResponse(http.StatusNotFound))
		return
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

// isPage meldet, ob eine Datei als HTML-Seite verarbeitet wird.
func isPage(file string) bool {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".html", ".htm":
		return true
	}
	return false
}

// Handle führt eine dynamische HTML-/HTM-Anfrage unabhängig vom
// Transportprotokoll aus. Erwartete Request-, Seiten- und Laufzeitfehler
// werden als sichere Response zurückgegeben. Ein nicht-nil Fehler bezeichnet
// einen ungültig initialisierten Site-Empfänger; die sichere Response kann
// trotzdem direkt verwendet werden.
func (s *Site) Handle(req *web.Request) (*web.Response, error) {
	if s == nil || s.root == nil {
		return statusOnlyErrorResponse(http.StatusInternalServerError), errors.New("vbxhtml: Site nicht initialisiert")
	}
	if req == nil {
		return s.errorResponse(http.StatusBadRequest), nil
	}
	if int64(len(req.Body)) > s.maxBody {
		return s.errorResponse(http.StatusRequestEntityTooLarge), nil
	}
	if req.Query == nil || req.RawQuery != "" {
		if err := req.ParseQuery(); err != nil {
			return s.errorResponse(http.StatusBadRequest), nil
		}
	}
	if err := req.ParseForm(); err != nil {
		return s.errorResponse(http.StatusBadRequest), nil
	}
	if err := req.ParseMultipart(s.maxBody); err != nil {
		return s.errorResponse(http.StatusBadRequest), nil
	}
	file, ok := s.root.Resolve(req.Path)
	if !ok || !isPage(file) || s.isWebsiteErrorPath(req.Path, file) {
		return s.errorResponse(http.StatusNotFound), nil
	}
	return s.handlePage(req, file)
}

// handlePage übersetzt die Seite bei Bedarf und führt sie für die Anfrage aus.
func (s *Site) handlePage(req *web.Request, file string) (*web.Response, error) {
	resp := web.NewResponse()
	ctx := web.NewContext(req, resp)
	ctx.Secure = req.Secure
	ctx.SetNetworkPolicy(s.policy)

	// Der CSRF-Token wird vor dem Laden und Ausführen der Seite geprüft.
	// Eine abgelehnte Anfrage darf weder Seiten-Code ausführen noch
	// Session-Daten verändern.
	if s.csrf && !ctx.CSRFCheck() {
		return s.errorResponse(http.StatusForbidden), nil
	}

	entry, err := s.load(file)
	if entry != nil {
		defer s.release(entry)
	}
	if err != nil {
		s.logger.Error("Seite fehlerhaft", "page", s.relative(file), "err", err)
		return s.errorResponse(http.StatusInternalServerError), nil
	}
	current := entry.page
	if fragment := requestedFragment(req); fragment != "" {
		selected, ok := current.fragments[fragment]
		if !ok {
			return s.errorResponse(http.StatusNotFound), nil
		}
		current = selected
	}

	machine := vm.New()
	machine.SetJIT(current.prog)
	secrets := beginRequestSecrets(ctx)
	defer endRequestSecrets(ctx)
	machine.Out = secureOutputWriter{
		target: stdlib.OutputWriter(os.Stdout),
		store:  secrets,
		logger: s.logger,
		page:   s.relative(file),
	}
	machine.SetExecContext(ctx)
	s.sem <- struct{}{}
	err = func() error {
		defer func() { <-s.sem }()
		return machine.Run(current.chunk)
	}()
	if err != nil {
		s.reportRuntimeError(req, file, current, err, secrets)
		status := ssrf.StatusCodeFromMessage(err.Error())
		if status == 0 {
			status = http.StatusInternalServerError
		}
		return s.errorResponse(status), nil
	}
	if channel := secrets.responseLeak(resp); channel != "" {
		// Die Antwort ist vollständig gepuffert und wurde noch nicht
		// übertragen. Sie wird deshalb komplett verworfen.
		s.logger.Error("Sicherheitsverstoß: vertraulicher Wert in der Antwort blockiert",
			"method", req.Method,
			"path", req.Path,
			"page", s.relative(file),
			"channel", channel)
		return s.errorResponse(http.StatusInternalServerError), nil
	}
	return resp, nil
}

// includeResolver löst vbx:include-Angaben relativ zur einbindenden Datei auf.
// Nur HTML-/HTM-Dateien innerhalb des Dokumentenverzeichnisses sind zulässig.
// Jede gelesene Datei wird für die Cache-Prüfung festgehalten.
func (s *Site) includeResolver(deps map[string]depStamp) includeResolver {
	return func(fromFile, target string) (includeFile, error) {
		target = strings.TrimSpace(target)
		if target == "" {
			return includeFile{}, errors.New("vbx:include ohne Dateinamen")
		}
		portable := strings.ReplaceAll(target, `\`, "/")
		if filepath.IsAbs(target) || strings.HasPrefix(portable, "/") || filepath.VolumeName(target) != "" {
			return includeFile{}, fmt.Errorf("vbx:include %q: absolute Pfade sind nicht erlaubt", target)
		}
		clean := path.Clean(portable)
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
			return includeFile{}, fmt.Errorf("vbx:include %q liegt außerhalb des Dokumentenverzeichnisses", target)
		}
		for _, segment := range strings.Split(clean, "/") {
			if strings.HasPrefix(segment, ".") {
				return includeFile{}, fmt.Errorf("vbx:include %q: versteckte Dateien sind nicht erlaubt", target)
			}
		}
		if !isPage(clean) {
			return includeFile{}, fmt.Errorf("vbx:include %q: nur .html- und .htm-Dateien sind zulässig", target)
		}

		joined := filepath.Join(filepath.Dir(fromFile), filepath.FromSlash(clean))
		info, err := os.Stat(joined)
		if err != nil {
			deps[joined] = depStamp{}
			return includeFile{}, fmt.Errorf("vbx:include %q: Datei nicht gefunden", target)
		}
		if info.IsDir() {
			return includeFile{}, fmt.Errorf("vbx:include %q: ist ein Verzeichnis", target)
		}
		real, ok := s.root.Within(joined)
		if !ok {
			return includeFile{}, fmt.Errorf("vbx:include %q liegt außerhalb des Dokumentenverzeichnisses", target)
		}
		data, err := os.ReadFile(real)
		if err != nil {
			deps[real] = depStamp{}
			return includeFile{}, fmt.Errorf("vbx:include %q: %w", target, err)
		}
		stamp := stampBytes(data, info.ModTime())
		deps[joined] = stamp
		deps[real] = stamp
		return includeFile{path: real, name: s.relative(real), data: data}, nil
	}
}

// reportRuntimeError protokolliert einen Laufzeitfehler mit Seitenzeile.
func (s *Site) reportRuntimeError(r *web.Request, file string, compiled *page, err error, secrets *secretStore) {
	var scriptErr *vm.ScriptError
	if errors.As(err, &scriptErr) {
		ref := originalSource(compiled.lineMap, scriptErr.Line)
		scriptErr.Line = ref.line
		if ref.file != "" {
			scriptErr.File = ref.file
		}
	}
	message, redacted := secrets.redact(err.Error())
	s.logger.Error("Anfrage fehlgeschlagen",
		"method", r.Method,
		"path", r.Path,
		"page", s.relative(file),
		"err", message)
	if redacted {
		s.logger.Error("Sicherheitsverstoß: vertraulicher Wert im Fehlerprotokoll redigiert",
			"method", r.Method,
			"path", r.Path,
			"page", s.relative(file),
			"channel", "error-log")
	}
}

// relative liefert den Pfad einer Datei relativ zum freigegebenen Verzeichnis.
func (s *Site) relative(file string) string {
	rel, err := filepath.Rel(s.root.Dir(), file)
	if err != nil {
		return file
	}
	return filepath.ToSlash(rel)
}

// requestedFragment liefert den Namen eines angeforderten Seitenfragments.
// Der Name kann als Query-Parameter vbx-fragment oder als Header
// X-VBX-Fragment übergeben werden.
func requestedFragment(r *web.Request) string {
	if value := strings.TrimSpace(r.QueryValue("vbx-fragment")); value != "" {
		return value
	}
	return strings.TrimSpace(r.Header("X-VBX-Fragment"))
}

// requestFromHTTP ist der Transportübergang für die bestehende ServeHTTP-API.
// Das Body-Limit wird hier beim Lesen angewendet und in Handle erneut anhand
// der tatsächlichen gepufferten Länge geprüft.
func requestFromHTTP(r *http.Request, maxBody int64) (*web.Request, error) {
	body, err := readBody(r.Body, maxBody)
	if err != nil {
		return nil, err
	}
	req := web.NewRequest()
	req.Method = r.Method
	req.Path = r.URL.Path
	req.RawQuery = r.URL.RawQuery
	req.Headers = r.Header
	req.Body = body
	req.RemoteIP = clientIP(r.RemoteAddr)
	req.Proto = r.Proto
	req.Host = r.Host
	req.Secure = r.TLS != nil
	req.Cookies = web.ParseCookieHeader(r.Header.Get("Cookie"))
	return req, nil
}

// runtimeErrorMessage liefert eine knappe, sichere Meldung passend zum
// Fehlerstatus einer ausgehenden Netzwerkoperation.
func runtimeErrorMessage(status int) string {
	switch status {
	case http.StatusForbidden:
		return "Zugriff blockiert"
	case http.StatusBadGateway:
		return "Netzwerkfehler"
	case http.StatusGatewayTimeout:
		return "Zeitüberschreitung"
	default:
		return "interner Fehler"
	}
}

// writeResponse überträgt die gesammelte Antwort auf die HTTP-Verbindung.
func writeResponse(w http.ResponseWriter, r *http.Request, resp *web.Response) {
	status, headers, cookies, out := resp.Snapshot()
	if headers["Content-Type"] == "" {
		headers["Content-Type"] = web.DefaultContentType
	}
	for name, value := range headers {
		w.Header().Set(name, value)
	}
	for _, cookie := range cookies {
		w.Header().Add("Set-Cookie", cookie.String())
	}
	if r.Method == http.MethodHead {
		if w.Header().Get("Content-Length") == "" && status != http.StatusNoContent && status != http.StatusNotModified {
			w.Header().Set("Content-Length", strconv.Itoa(len(out)))
		}
	}
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	if status != http.StatusNoContent && status != http.StatusNotModified {
		_, _ = io.WriteString(w, out)
	}
}

// errBodyTooLarge meldet einen zu großen Anfragetext.
var errBodyTooLarge = errors.New("Anfragetext überschreitet die Größenbegrenzung")

// readBody liest höchstens limit Bytes und meldet Überschreitungen.
func readBody(r io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = DefaultMaxBodyBytes
	}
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
