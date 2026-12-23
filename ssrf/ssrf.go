// Package ssrf implementiert die SSRF-Richtlinie ausschließlich für VBXW.
//
// Die Richtlinie wird über den Ausführungskontext an die gemeinsamen
// net-Funktionen von VBX-Core gereicht. Ohne einen solchen Kontext bleibt das
// Verhalten von VBX-Core unverändert; VBXC, VBXR und VBXD sind nicht betroffen.
package ssrf

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// dnsTimeout begrenzt einzelne DNS-Auflösungen, wenn der Aufrufer keine
	// kürzere Frist vorgibt.
	dnsTimeout = 5 * time.Second

	// startProbeTimeout ist der kurze Timeout der Erreichbarkeitsprüfung für
	// Allowlist-Einträge beim Start.
	startProbeTimeout = 500 * time.Millisecond
)

// Config entspricht dem Feld security.ssrf der config.json.
type Config struct {
	Enabled bool     `json:"enabled"`
	Allow   []string `json:"allow"`
}

// DefaultConfig liefert die sichere Standardeinstellung: aktiviert mit leerer
// Allowlist.
func DefaultConfig() Config {
	return Config{Enabled: true}
}

// AllowEntry ist ein exakt freigegebenes IP:Port-Paar.
type AllowEntry struct {
	Addr netip.Addr
	Port int
}

// String liefert die kanonische Schreibweise (IPv4: IP:Port, IPv6:
// [IP]:Port).
func (e AllowEntry) String() string {
	if !e.Addr.IsValid() {
		return ""
	}
	addr := e.Addr
	if addr.Is4In6() {
		addr = addr.Unmap()
	}
	return net.JoinHostPort(addr.String(), strconv.Itoa(e.Port))
}

// ParseAllowEntry prüft einen Allowlist-Eintrag streng. Zulässig sind nur
// exakte IPv4-Adressen als IP:PORT und IPv6-Adressen als [IP]:PORT. Hostnamen,
// Wildcards, Netzbereiche und Zonen-IDs werden abgelehnt.
func ParseAllowEntry(raw string) (AllowEntry, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return AllowEntry{}, errors.New("Eintrag ist leer")
	}
	if text != raw {
		return AllowEntry{}, errors.New("Leerraum am Rand ist nicht zulässig")
	}
	if strings.ContainsAny(text, "*") {
		return AllowEntry{}, errors.New("Wildcards sind nicht zulässig")
	}
	if strings.Contains(text, "/") {
		return AllowEntry{}, errors.New("Netzbereiche sind nicht zulässig")
	}

	bracketed := strings.HasPrefix(text, "[")
	if bracketed {
		if !strings.HasSuffix(text, "]") && !strings.Contains(text, "]:") {
			return AllowEntry{}, errors.New("IPv6-Eintrag erwartet [IP]:PORT")
		}
	} else {
		if strings.ContainsAny(text, "[]") {
			return AllowEntry{}, errors.New("eckige Klammern sind nur bei IPv6 zulässig")
		}
		if strings.Count(text, ":") != 1 {
			return AllowEntry{}, errors.New("IPv6-Adressen müssen als [IP]:PORT angegeben werden")
		}
	}

	host, portText, err := net.SplitHostPort(text)
	if err != nil {
		return AllowEntry{}, fmt.Errorf("Format IP:PORT erwartet: %w", err)
	}
	if host == "" {
		return AllowEntry{}, errors.New("IP-Adresse fehlt")
	}
	if strings.Contains(host, "%") {
		return AllowEntry{}, errors.New("Zonen-IDs sind nicht zulässig")
	}
	if portText == "" || !allDigits(portText) {
		return AllowEntry{}, errors.New("Port muss eine Zahl zwischen 1 und 65535 sein")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return AllowEntry{}, errors.New("Port muss zwischen 1 und 65535 liegen")
	}

	addr, err := netip.ParseAddr(host)
	if err != nil {
		return AllowEntry{}, errors.New("Eintrag muss eine gültige IP-Adresse enthalten (Hostnamen sind nicht zulässig)")
	}
	if addr.Zone() != "" {
		return AllowEntry{}, errors.New("Zonen-IDs sind nicht zulässig")
	}
	if bracketed && addr.Is4() {
		return AllowEntry{}, errors.New("IPv4-Adressen werden ohne eckige Klammern angegeben")
	}
	addr = addr.Unmap()
	if !addr.IsValid() {
		return AllowEntry{}, errors.New("ungültige IP-Adresse")
	}
	return AllowEntry{Addr: addr, Port: port}, nil
}

func allDigits(text string) bool {
	if text == "" {
		return false
	}
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

// ParseAllowlist validiert alle Einträge einzeln.
func ParseAllowlist(entries []string) ([]AllowEntry, error) {
	out := make([]AllowEntry, 0, len(entries))
	for i, raw := range entries {
		entry, err := ParseAllowEntry(raw)
		if err != nil {
			return nil, fmt.Errorf("Eintrag %d %q: %w", i+1, raw, err)
		}
		out = append(out, entry)
	}
	return out, nil
}

// Geschützte Adressbereiche. Die Listen enthalten nicht öffentlich routbare,
// reservierte, lokale und bekannte Metadaten-Bereiche.
var protectedIPv4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),        // nicht spezifiziert / dieses Netz
	netip.MustParsePrefix("10.0.0.0/8"),       // RFC 1918
	netip.MustParsePrefix("100.64.0.0/10"),    // Shared Address Space (u. a. Alibaba-Metadaten)
	netip.MustParsePrefix("127.0.0.0/8"),      // Loopback
	netip.MustParsePrefix("168.63.129.16/32"), // Azure WireServer/Metadaten
	netip.MustParsePrefix("169.254.0.0/16"),   // Link-Local inkl. Cloud-Metadaten
	netip.MustParsePrefix("172.16.0.0/12"),    // RFC 1918
	netip.MustParsePrefix("192.0.0.0/24"),     // IETF-Protokollzuweisungen (u. a. Oracle-Metadaten)
	netip.MustParsePrefix("192.0.2.0/24"),     // TEST-NET-1
	netip.MustParsePrefix("192.88.99.0/24"),   // 6to4-Relay (veraltet)
	netip.MustParsePrefix("192.168.0.0/16"),   // RFC 1918
	netip.MustParsePrefix("198.18.0.0/15"),    // Benchmarking
	netip.MustParsePrefix("198.51.100.0/24"),  // TEST-NET-2
	netip.MustParsePrefix("203.0.113.0/24"),   // TEST-NET-3
	netip.MustParsePrefix("224.0.0.0/4"),      // Multicast
	netip.MustParsePrefix("240.0.0.0/4"),      // reserviert inkl. Broadcast
}

var protectedIPv6 = []netip.Prefix{
	netip.MustParsePrefix("::/96"),          // nicht spezifiziert, Loopback, IPv4-compatible (veraltet)
	netip.MustParsePrefix("64:ff9b::/96"),   // NAT64 well-known
	netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64 local-use
	netip.MustParsePrefix("100::/64"),       // Discard-Only
	netip.MustParsePrefix("2001::/23"),      // IETF-Protokollzuweisungen (u. a. Teredo, ORCHID)
	netip.MustParsePrefix("2001:db8::/32"),  // Dokumentation
	netip.MustParsePrefix("2002::/16"),      // 6to4
	netip.MustParsePrefix("3fff::/20"),      // Dokumentation (RFC 9637)
	netip.MustParsePrefix("5f00::/16"),      // Segment-Routing (reserviert)
	netip.MustParsePrefix("fc00::/7"),       // Unique Local Addresses (ULA)
	netip.MustParsePrefix("fe80::/10"),      // Link-Local
	netip.MustParsePrefix("fec0::/10"),      // Site-Local (veraltet)
	netip.MustParsePrefix("ff00::/8"),       // Multicast
}

// IsProtectedIP meldet, ob eine Adresse in einem geschützten Bereich liegt.
// IPv4-mapped IPv6-Adressen werden dabei wie IPv4 behandelt.
func IsProtectedIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	return isProtectedAddr(addr)
}

func isProtectedAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	if addr.Is4In6() {
		addr = addr.Unmap()
	}
	if addr.Is4() {
		for _, prefix := range protectedIPv4 {
			if prefix.Contains(addr) {
				return true
			}
		}
		return false
	}
	for _, prefix := range protectedIPv6 {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// Policy ist die unveränderliche SSRF-Richtlinie einer VBXW-Instanz.
type Policy struct {
	enabled   bool
	logger    *slog.Logger
	allow     map[AllowEntry]struct{}
	entries   []AllowEntry
	lookupIP  func(context.Context, string) ([]net.IP, error)
	transport *http.Transport

	probeTimeout time.Duration
}

// NewPolicy validiert die Allowlist und erzeugt die Richtlinie. Die
// Startprüfung der Erreichbarkeit erfolgt separat über LogStartup.
func NewPolicy(cfg Config, logger *slog.Logger) (*Policy, error) {
	entries, err := ParseAllowlist(cfg.Allow)
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	p := &Policy{
		enabled:      cfg.Enabled,
		logger:       logger,
		allow:        make(map[AllowEntry]struct{}, len(entries)),
		entries:      entries,
		probeTimeout: startProbeTimeout,
	}
	for _, entry := range entries {
		p.allow[entry] = struct{}{}
	}
	p.lookupIP = func(ctx context.Context, host string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", host)
	}

	var base *http.Transport
	if defaultTransport, ok := http.DefaultTransport.(*http.Transport); ok {
		base = defaultTransport.Clone()
	} else {
		base = &http.Transport{}
	}
	// Kein Umgebungs-Proxy: Der Verbindungsaufbau muss das geprüfte Ziel
	// direkt ansprechen, sonst könnte ein Proxy die SSRF-Prüfung umgehen.
	base.Proxy = nil
	base.DialContext = p.DialContext
	p.transport = base
	return p, nil
}

// Enabled meldet, ob die Richtlinie aktiv ist.
func (p *Policy) Enabled() bool {
	return p != nil && p.enabled
}

// LogStartup protokolliert Aktivierung und prüft jeden Allowlist-Eintrag
// einzeln per kurzem TCP-Verbindungsversuch. Nicht erreichbare Ziele werden
// nur protokolliert und verhindern den Start nicht.
func (p *Policy) LogStartup() {
	if p == nil {
		return
	}
	if !p.enabled {
		p.logger.Info("SSRF Protection: disabled")
		return
	}
	p.logger.Info("SSRF Protection: enabled")
	if len(p.entries) == 0 {
		p.logger.Info("SSRF Allowlist: leer")
		return
	}

	errs := make([]error, len(p.entries))
	timeout := p.probeTimeout
	if timeout <= 0 {
		timeout = startProbeTimeout
	}
	var wg sync.WaitGroup
	for i, entry := range p.entries {
		wg.Add(1)
		go func(i int, entry AllowEntry) {
			defer wg.Done()
			conn, err := net.DialTimeout("tcp", entry.String(), timeout)
			if err == nil {
				_ = conn.Close()
				return
			}
			errs[i] = err
		}(i, entry)
	}
	wg.Wait()

	for i, entry := range p.entries {
		target := entry.String()
		if errs[i] == nil {
			p.logger.Info(fmt.Sprintf("SSRF Allowlist: %s AVAILABLE", target),
				"target", target, "status", "AVAILABLE")
			continue
		}
		p.logger.Warn(fmt.Sprintf("SSRF Allowlist: %s UNAVAILABLE", target),
			"target", target, "status", "UNAVAILABLE", "err", safeErrorText(errs[i]))
	}
}

// HTTPClient liefert einen Client mit gepinntem Verbindungsaufbau und
// vollständiger Redirect-Prüfung.
func (p *Policy) HTTPClient(timeout time.Duration) *http.Client {
	if p == nil || !p.enabled {
		return &http.Client{Timeout: timeout}
	}
	return &http.Client{
		Timeout:       timeout,
		Transport:     policyTransport{policy: p},
		CheckRedirect: p.checkRedirect,
	}
}

// ValidateResolvedIPs prüft alle von DNS-Funktionen aufgelösten Adressen.
// Für eine reine Auflösung ist kein Zielport bekannt; geschützte Adressen
// können daher nicht über IP:Port freigegeben werden und werden abgelehnt.
func (p *Policy) ValidateResolvedIPs(ips []net.IP) error {
	if p == nil || !p.enabled {
		return nil
	}
	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if isProtectedAddr(addr) {
			p.logger.Warn("SSRF Schutz: Zugriff abgelehnt",
				"reason", "geschützte DNS-Adresse", "ip", addr.String())
			return blockedError(fmt.Sprintf("%s: geschützte Adresse nicht freigegeben", addr.String()))
		}
	}
	return nil
}

// Retryable begrenzt die Wiederholungslogik der net-Funktionen: Eine
// bewusste SSRF-Ablehnung wird nicht erneut versucht.
func (p *Policy) Retryable(err error) bool {
	var pe *policyError
	if errors.As(err, &pe) && pe.status == http.StatusForbidden {
		return false
	}
	return true
}

// ClassifyError ordnet Fehler der gemeinsamen net-Funktionen ein, die nicht
// bereits durch den gepinnten Dialer oder HTTP-Transport markiert wurden
// (z. B. Zeitüberschreitungen der DNS-Auflösung).
func (p *Policy) ClassifyError(err error) error {
	if err == nil || p == nil || !p.enabled {
		return err
	}
	if StatusCodeFromMessage(err.Error()) != 0 {
		return err
	}
	detail := safeErrorText(err)
	if isTimeoutError(err) {
		p.logger.Warn("SSRF Schutz: Zeitüberschreitung", "err", detail)
		return timeoutError(detail)
	}
	p.logger.Warn("SSRF Schutz: Netzwerkfehler", "err", detail)
	return networkError(detail)
}

type policyTransport struct {
	policy *Policy
}

func (t policyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	p := t.policy
	if p == nil || !p.enabled {
		return http.DefaultTransport.RoundTrip(req)
	}
	if req == nil || req.URL == nil {
		return nil, p.blocked("ungültige Zieladresse", "", 0, "")
	}
	scheme := strings.ToLower(req.URL.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, p.blocked("ungültiges Ziel", req.URL.Hostname(), 0, "nur http und https sind zulässig")
	}
	host := req.URL.Hostname()
	if host == "" {
		return nil, p.blocked("ungültige Zieladresse", "", 0, "")
	}
	port, err := p.effectivePort(scheme, req.URL.Port(), host)
	if err != nil {
		return nil, err
	}

	resp, err := p.transport.RoundTrip(req)
	if err != nil {
		var pe *policyError
		if errors.As(err, &pe) {
			return nil, pe
		}
		if isTimeoutError(err) || requestContextTimedOut(req) {
			return nil, p.timeoutFailure(host, port, safeErrorText(err))
		}
		return nil, p.classifyTransportError(err, host, port)
	}
	return resp, nil
}

// requestContextTimedOut erkennt einen Client.Timeout, auch wenn der
// Transport selbst nur "request canceled" meldet.
func requestContextTimedOut(req *http.Request) bool {
	if req == nil {
		return false
	}
	ctx := req.Context()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true
	}
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		return true
	}
	return false
}

func (p *Policy) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		p.logger.Warn("SSRF Schutz: Verbindungsfehler", "reason", "zu viele Weiterleitungen")
		return networkError("zu viele Weiterleitungen")
	}
	if req == nil || req.URL == nil {
		return p.blocked("ungültiges Redirect-Ziel", "", 0, "")
	}
	scheme := strings.ToLower(req.URL.Scheme)
	if scheme != "http" && scheme != "https" {
		return p.blocked("ungültiges Redirect-Ziel", req.URL.Hostname(), 0, "nur http und https sind zulässig")
	}
	host := req.URL.Hostname()
	if host == "" {
		return p.blocked("ungültiges Redirect-Ziel", "", 0, "")
	}
	port, err := p.effectivePort(scheme, req.URL.Port(), host)
	if err != nil {
		return err
	}
	// Jedes Redirect-Ziel wird erneut aufgelöst und gegen die Allowlist
	// geprüft. Der anschließende DialContext löst nochmals auf und pinnt die
	// dann geprüfte IP-Adresse.
	_, err = p.validateHostPort(req.Context(), host, port)
	return err
}

func (p *Policy) effectivePort(scheme, portText, host string) (int, error) {
	if portText != "" {
		port, err := parsePortText(portText)
		if err != nil {
			return 0, p.blocked("ungültiger Port", host, 0, portText)
		}
		return port, nil
	}
	if scheme == "https" {
		return 443, nil
	}
	return 80, nil
}

func parsePortText(text string) (int, error) {
	if !allDigits(text) {
		return 0, errors.New("Port muss eine Zahl zwischen 1 und 65535 sein")
	}
	port, err := strconv.Atoi(text)
	if err != nil || port < 1 || port > 65535 {
		return 0, errors.New("Port muss zwischen 1 und 65535 liegen")
	}
	return port, nil
}

// DialContext löst das Ziel auf, prüft sämtliche Adressen und verbindet
// ausschließlich zu einer zuvor geprüften IP-Adresse. Ein erneutes,
// ungeprüftes DNS-Lookup beim Verbindungsaufbau findet nicht statt.
func (p *Policy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if p == nil || !p.enabled {
		var d net.Dialer
		return d.DialContext(ctx, network, address)
	}
	network = strings.ToLower(strings.TrimSpace(network))
	switch network {
	case "tcp", "tcp4", "tcp6", "udp", "udp4", "udp6":
	default:
		return nil, p.blocked("nicht unterstütztes Netzwerk", "", 0, network)
	}

	host, portText, err := net.SplitHostPort(address)
	if err != nil || host == "" || portText == "" {
		return nil, p.blocked("ungültige Zieladresse", "", 0, "")
	}
	port, err := parsePortText(portText)
	if err != nil {
		return nil, p.blocked(err.Error(), host, 0, "")
	}

	addrs, err := p.validateHostPort(ctx, host, port)
	if err != nil {
		return nil, err
	}

	var candidates []netip.Addr
	for _, addr := range addrs {
		switch network {
		case "tcp4", "udp4":
			if !addr.Is4() {
				continue
			}
		case "tcp6", "udp6":
			if !addr.Is6() {
				continue
			}
		}
		candidates = append(candidates, addr)
	}
	if len(candidates) == 0 {
		return nil, p.networkFailure(host, port, "keine passende Adresse für das Netzwerk")
	}

	var lastErr error
	for _, addr := range candidates {
		d := net.Dialer{}
		conn, dialErr := d.DialContext(ctx, network, net.JoinHostPort(addr.String(), strconv.Itoa(port)))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
		if ctx.Err() != nil {
			break
		}
	}
	if lastErr == nil {
		lastErr = errors.New("Verbindung fehlgeschlagen")
	}
	detail := safeErrorText(lastErr)
	if isTimeoutError(lastErr) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		p.logger.Warn("SSRF Schutz: Zeitüberschreitung beim Verbindungsaufbau",
			"host", host, "port", port, "err", detail)
		return nil, timeoutError(fmt.Sprintf("%s: %s", formatTarget(host, port), detail))
	}
	return nil, p.networkFailure(host, port, detail)
}

func (p *Policy) networkFailure(host string, port int, detail string) error {
	p.logger.Warn("SSRF Schutz: Verbindungsfehler",
		"host", host, "port", port, "err", detail)
	return networkError(fmt.Sprintf("%s: %s", formatTarget(host, port), detail))
}

func (p *Policy) validateHostPort(ctx context.Context, host string, port int) ([]netip.Addr, error) {
	if host == "" {
		return nil, p.blocked("ungültiger Host", "", port, "")
	}
	if strings.Contains(host, "%") {
		return nil, p.blocked("Zonen-IDs sind nicht zulässig", host, port, "")
	}
	if strings.ContainsAny(host, " \t\r\n/\\@?#") {
		return nil, p.blocked("ungültiger Host", host, port, "")
	}

	if addr, err := netip.ParseAddr(host); err == nil {
		addr = addr.Unmap()
		if err := p.checkAllowed(addr, port, ""); err != nil {
			return nil, err
		}
		return []netip.Addr{addr}, nil
	}
	if strings.Contains(host, ":") {
		return nil, p.blocked("ungültige IPv6-Adresse", host, port, "")
	}

	lookupCtx := ctx
	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok {
		lookupCtx, cancel = context.WithTimeout(ctx, dnsTimeout)
		defer cancel()
	}
	ips, err := p.lookupIP(lookupCtx, host)
	if err != nil {
		detail := safeErrorText(err)
		if isTimeoutError(err) || errors.Is(lookupCtx.Err(), context.DeadlineExceeded) {
			p.logger.Warn("SSRF Schutz: Zeitüberschreitung bei DNS-Auflösung",
				"host", host, "port", port, "err", detail)
			return nil, timeoutError(fmt.Sprintf("%s: %s", formatTarget(host, port), detail))
		}
		p.logger.Warn("SSRF Schutz: DNS-Auflösung fehlgeschlagen",
			"host", host, "port", port, "err", detail)
		return nil, networkError(fmt.Sprintf("%s: %s", formatTarget(host, port), detail))
	}
	if len(ips) == 0 {
		return nil, p.networkFailure(host, port, "DNS-Auflösung ohne Ergebnis")
	}

	addrs := make([]netip.Addr, 0, len(ips))
	seen := make(map[netip.Addr]struct{}, len(ips))
	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip)
		if !ok {
			continue
		}
		addr = addr.Unmap()
		if !addr.IsValid() {
			continue
		}
		if err := p.checkAllowed(addr, port, host); err != nil {
			return nil, err
		}
		if _, exists := seen[addr]; exists {
			continue
		}
		seen[addr] = struct{}{}
		addrs = append(addrs, addr)
	}
	if len(addrs) == 0 {
		return nil, p.networkFailure(host, port, "DNS-Auflösung ohne gültige Adresse")
	}
	return addrs, nil
}

func (p *Policy) checkAllowed(addr netip.Addr, port int, host string) error {
	if !isProtectedAddr(addr) {
		return nil
	}
	entry := AllowEntry{Addr: addr, Port: port}
	if _, ok := p.allow[entry]; ok {
		return nil
	}
	p.logger.Warn("SSRF Schutz: Zugriff abgelehnt",
		"reason", "geschütztes Ziel nicht freigegeben",
		"host", host, "ip", addr.String(), "port", port)
	if host != "" && host != addr.String() {
		return blockedError(fmt.Sprintf("%s (%s): geschütztes Ziel nicht freigegeben",
			net.JoinHostPort(addr.String(), strconv.Itoa(port)), host))
	}
	return blockedError(fmt.Sprintf("%s: geschütztes Ziel nicht freigegeben",
		net.JoinHostPort(addr.String(), strconv.Itoa(port))))
}

func (p *Policy) classifyTransportError(err error, host string, port int) error {
	if err == nil {
		return nil
	}
	var pe *policyError
	if errors.As(err, &pe) {
		return pe
	}
	detail := safeErrorText(err)
	if isTimeoutError(err) {
		return p.timeoutFailure(host, port, detail)
	}
	return p.networkFailure(host, port, detail)
}

func (p *Policy) timeoutFailure(host string, port int, detail string) error {
	p.logger.Warn("SSRF Schutz: Zeitüberschreitung",
		"host", host, "port", port, "err", detail)
	return timeoutError(fmt.Sprintf("%s: %s", formatTarget(host, port), detail))
}

func (p *Policy) blocked(reason string, host string, port int, detail string) error {
	p.logger.Warn("SSRF Schutz: Zugriff abgelehnt",
		"reason", reason, "host", host, "port", port)
	target := ""
	if host != "" && port > 0 {
		target = formatTarget(host, port)
	} else if host != "" {
		target = host
	}
	if detail == "" {
		detail = reason
	}
	if target != "" {
		return blockedError(fmt.Sprintf("%s: %s", target, detail))
	}
	return blockedError(detail)
}

func formatTarget(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// safeErrorText entfernt aus url.Error Zugangsdaten, Pfad und Query, damit
// Fehlermeldungen und Protokolle keine vertraulichen Request-Daten enthalten.
func safeErrorText(err error) string {
	if err == nil {
		return ""
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		target := "<URL>"
		if parsed, parseErr := url.Parse(urlErr.URL); parseErr == nil && parsed.Scheme != "" && parsed.Host != "" {
			target = parsed.Scheme + "://" + parsed.Host
		}
		inner := safeErrorText(urlErr.Err)
		if inner == "" {
			return urlErr.Op + " " + target
		}
		return urlErr.Op + " " + target + ": " + inner
	}
	return err.Error()
}

func isTimeoutError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

type policyError struct {
	status int
	detail string
}

func (e *policyError) Error() string {
	label := "Netzwerkfehler"
	switch e.status {
	case http.StatusForbidden:
		label = "Zugriff blockiert"
	case http.StatusGatewayTimeout:
		label = "Zeitüberschreitung"
	}
	if e.detail == "" {
		return fmt.Sprintf("SSRF-Schutz [%d]: %s", e.status, label)
	}
	return fmt.Sprintf("SSRF-Schutz [%d]: %s (%s)", e.status, label, e.detail)
}

func blockedError(detail string) error {
	return &policyError{status: http.StatusForbidden, detail: detail}
}

func networkError(detail string) error {
	return &policyError{status: http.StatusBadGateway, detail: detail}
}

func timeoutError(detail string) error {
	return &policyError{status: http.StatusGatewayTimeout, detail: detail}
}

// StatusCodeFromMessage erkennt die von der SSRF-Richtlinie erzeugten
// Fehlerklassen auch dann noch, wenn die Meldung von net-Funktionen
// umschlossen oder als Text weitergereicht wurde.
func StatusCodeFromMessage(text string) int {
	for _, candidate := range []struct {
		marker string
		status int
	}{
		{"SSRF-Schutz [403]", http.StatusForbidden},
		{"SSRF-Schutz [502]", http.StatusBadGateway},
		{"SSRF-Schutz [504]", http.StatusGatewayTimeout},
	} {
		if strings.Contains(text, candidate.marker) {
			return candidate.status
		}
	}
	return 0
}
