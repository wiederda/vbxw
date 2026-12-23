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
}

// Site liefert die Dateien eines Verzeichnisses aus und verarbeitet
// HTML-/HTM-Seiten mit eingebettetem VBX-Code.
//
// Seiten werden beim ersten Zugriff übersetzt und bei Änderung der Datei
// erneut übersetzt. Jede Anfrage erhält eine eigene VM mit eigenem
// Ausführungskontext und eigenen Seitenvariablen; bis zu MaxConcurrent
// Anfragen laufen gleichzeitig, weitere warten bis zur Freigabe eines Platzes.
type Site struct {
	root    *files.Root
	logger  *slog.Logger
	maxBody int64
	csrf    bool

	mu     sync.Mutex
	cache  map[string]*cacheEntry
	sem    chan struct{}
	policy *sitePolicy
}

// sitePolicy bündelt die VBXW-Richtlinien für den Ausführungskontext: den
// SSRF-Schutz und die Begrenzung ausgehender HTTP-Antworten.
type sitePolicy struct {
	*ssrf.Policy
	limits *netlimit.Policy
}

func (p *sitePolicy) MaxResponseSize() int64 { return p.limits.MaxResponseSize() }
func (p *sitePolicy) MaxDownloadSize() int64 { return p.limits.MaxDownloadSize() }

type cacheEntry struct {
	page *page
	err  error

	// deps bildet alle gelesenen Dateien (Seite und Includes) auf ihren
	// Stand ab. Ändert sich eine davon, wird die Seite neu übersetzt.
	deps map[string]depStamp

	// refs zählt laufende Anfragen, die diese Fassung verwenden. Eine
	// ersetzte Fassung gibt ihren JIT-Speicher erst frei, wenn keine Anfrage
	// mehr darauf zugreift. Alle Felder werden über Site.mu geschützt.
	refs    int
	retired bool
}

// depStamp beschreibt den Zustand einer Abhängigkeit. exists=false merkt sich
// eine fehlende Datei, damit die Seite neu übersetzt wird, sobald sie
// auftaucht.
type depStamp struct {
	exists  bool
	modTime time.Time
	size    int64
}

func stampOf(file string) depStamp {
	info, err := os.Stat(file)
	if err != nil {
		return depStamp{}
	}
	return depStamp{exists: true, modTime: info.ModTime(), size: info.Size()}
}

func (d depStamp) equal(other depStamp) bool {
	return d.exists == other.exists && d.size == other.size && d.modTime.Equal(other.modTime)
}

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
	return &Site{
		root:    root,
		logger:  opts.Logger,
		maxBody: opts.MaxBodyBytes,
		csrf:    opts.RequireCSRF,
		cache:   make(map[string]*cacheEntry),
		sem:     make(chan struct{}, opts.MaxConcurrent),
		policy:  &sitePolicy{Policy: ssrfPolicy, limits: limits},
	}, nil
}

// Root liefert das freigegebene Verzeichnis.
func (s *Site) Root() string { return s.root.Dir() }

// ServeHTTP liefert statische Dateien aus und delegiert dynamische Seiten an
// Handle. Die Methode bleibt als net/http-Kompatibilitätsschnittstelle
// erhalten.
func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	file, ok := s.root.Resolve(r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if isPage(file) {
		req, err := requestFromHTTP(r, s.maxBody)
		if err != nil {
			if errors.Is(err, errBodyTooLarge) {
				http.Error(w, "Anfragetext zu groß", http.StatusRequestEntityTooLarge)
			} else {
				http.Error(w, "Anfragetext nicht lesbar", http.StatusBadRequest)
			}
			return
		}
		resp, _ := s.Handle(req)
		writeResponse(w, r, resp)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Methode nicht erlaubt", http.StatusMethodNotAllowed)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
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
		return errorResponse(500, "interner Fehler"), errors.New("vbxhtml: Site nicht initialisiert")
	}
	if req == nil {
		return errorResponse(400, "ungültige Anfrage"), nil
	}
	if int64(len(req.Body)) > s.maxBody {
		return errorResponse(413, "Anfragetext zu groß"), nil
	}
	if req.Query == nil || req.RawQuery != "" {
		if err := req.ParseQuery(); err != nil {
			return errorResponse(400, "ungültiger Query-String"), nil
		}
	}
	if err := req.ParseForm(); err != nil {
		return errorResponse(400, "ungültige Formulardaten"), nil
	}
	if err := req.ParseMultipart(s.maxBody); err != nil {
		return errorResponse(400, "ungültige Upload-Daten"), nil
	}
	file, ok := s.root.Resolve(req.Path)
	if !ok || !isPage(file) {
		return errorResponse(404, "404 page not found"), nil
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
		return errorResponse(403, "CSRF-Token fehlt oder ist ungültig"), nil
	}

	entry, err := s.load(file)
	if entry != nil {
		defer s.release(entry)
	}
	if err != nil {
		s.logger.Error("Seite fehlerhaft", "page", s.relative(file), "err", err)
		return errorResponse(500, "interner Fehler"), nil
	}
	current := entry.page
	if fragment := requestedFragment(req); fragment != "" {
		selected, ok := current.fragments[fragment]
		if !ok {
			return errorResponse(404, "404 page not found"), nil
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
		return errorResponse(status, runtimeErrorMessage(status)), nil
	}
	if channel := secrets.responseLeak(resp); channel != "" {
		// Die Antwort ist vollständig gepuffert und wurde noch nicht
		// übertragen. Sie wird deshalb komplett verworfen.
		s.logger.Error("Sicherheitsverstoß: vertraulicher Wert in der Antwort blockiert",
			"method", req.Method,
			"path", req.Path,
			"page", s.relative(file),
			"channel", channel)
		return errorResponse(500, "interner Fehler"), nil
	}
	return resp, nil
}

// load liefert die aktuelle Fassung einer Seite und hält sie für die Dauer
// der Anfrage fest. Hat sich die Datei geändert, wird neu übersetzt.
func (s *Site) load(file string) (*cacheEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.cache[file]; ok && entry.valid() {
		entry.refs++
		return entry, entry.err
	}

	data, readErr := os.ReadFile(file)
	deps := map[string]depStamp{file: stampOf(file)}
	var (
		compiled   *page
		compileErr error
	)
	if readErr != nil {
		compileErr = readErr
	} else {
		compiled, compileErr = compilePageWithResolver(file, string(data), s.includeResolver(deps))
	}
	entry := &cacheEntry{
		page: compiled,
		err:  compileErr,
		deps: deps,
		refs: 1,
	}
	if previous, ok := s.cache[file]; ok {
		s.retire(previous)
	}
	s.cache[file] = entry
	return entry, compileErr
}

// valid meldet, ob Seite und alle eingebundenen Dateien unverändert sind.
func (e *cacheEntry) valid() bool {
	if e == nil || len(e.deps) == 0 {
		return false
	}
	for file, stamp := range e.deps {
		if !stamp.equal(stampOf(file)) {
			return false
		}
	}
	return true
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
		deps[joined] = stampOf(joined)
		info, err := os.Stat(joined)
		if err != nil {
			return includeFile{}, fmt.Errorf("vbx:include %q: Datei nicht gefunden", target)
		}
		if info.IsDir() {
			return includeFile{}, fmt.Errorf("vbx:include %q: ist ein Verzeichnis", target)
		}
		real, ok := s.root.Within(joined)
		if !ok {
			return includeFile{}, fmt.Errorf("vbx:include %q liegt außerhalb des Dokumentenverzeichnisses", target)
		}
		deps[real] = stampOf(real)
		data, err := os.ReadFile(real)
		if err != nil {
			return includeFile{}, fmt.Errorf("vbx:include %q: %w", target, err)
		}
		return includeFile{path: real, name: s.relative(real), data: data}, nil
	}
}

// release gibt eine von load gehaltene Fassung wieder frei.
func (s *Site) release(entry *cacheEntry) {
	if entry == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry.refs--
	if entry.refs <= 0 && entry.retired {
		s.closeEntry(entry)
	}
}

// retire kennzeichnet eine ersetzte Fassung. Der JIT-Speicher wird erst
// freigegeben, wenn keine Anfrage mehr darauf zugreift.
func (s *Site) retire(entry *cacheEntry) {
	if entry == nil || entry.retired {
		return
	}
	entry.retired = true
	if entry.refs <= 0 {
		s.closeEntry(entry)
	}
}

// closeEntry gibt den ausführbaren Speicher einer Seite frei. Der Aufruf
// erfolgt unter Site.mu und nur, wenn keine Anfrage mehr zugreift.
func (s *Site) closeEntry(entry *cacheEntry) {
	closePage(entry.page)
	entry.page = nil
}

// closePage gibt die JIT-Programme einer Seite und ihrer Fragmente frei.
// Der Aufruf erfolgt unter Site.mu und nur, wenn keine Anfrage mehr zugreift.
func closePage(p *page) {
	if p == nil {
		return
	}
	for _, fragment := range p.fragments {
		closePage(fragment)
	}
	p.fragments = nil
	if p.prog != nil {
		p.prog.Close()
		p.prog = nil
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

// errorResponse erstellt eine einheitliche, detailarme Fehlerantwort.
func errorResponse(status int, message string) *web.Response {
	resp := web.NewResponse()
	resp.SetStatus(status)
	resp.SetHeader("Content-Type", "text/plain; charset=utf-8")
	resp.SetHeader("X-Content-Type-Options", "nosniff")
	resp.WriteString(message + "\n")
	return resp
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
