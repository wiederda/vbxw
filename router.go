package vbxw

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// Middleware umhüllt einen Handler. Chain wendet die Middleware von außen
// nach innen an: mw[0] sieht eine Anfrage zuerst.
type Middleware func(http.Handler) http.Handler

// Chain verbindet einen Handler mit Middleware. Die erste Middleware ist die
// äußerste.
func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		if mw[i] != nil {
			h = mw[i](h)
		}
	}
	return h
}

type segmentKind int

const (
	segmentStatic segmentKind = iota
	segmentParam
	segmentCatchAll
)

type routeSegment struct {
	kind  segmentKind
	value string
}

type route struct {
	method   string // "*" bedeutet jede Methode
	pattern  string
	segments []routeSegment
	handler  http.Handler
}

// Router ordnet HTTP-Methoden und Pfaden Handler zu.
//
// Muster beginnen mit "/". Segmente mit ":" erfassen genau ein Segment
// (z. B. "/benutzer/:id"). Ein abschließendes "*" erfasst den Rest des Pfades
// (z. B. "/*pfad"). Ein Muster ohne ":*" passt exakt.
//
// Der Router ist nach dem Aufbau nebenläufig lesbar.
type Router struct {
	mu       sync.RWMutex
	routes   atomic.Pointer[routeTable]
	notFound http.Handler
}

type routeTable struct{ routes []*route }

// NewRouter erzeugt einen leeren Router.
func NewRouter() *Router {
	r := &Router{}
	r.routes.Store(&routeTable{})
	return r
}

// Handle registriert einen Handler. method "*" passt auf jede Methode.
// Ungültige Muster oder Methoden lösen eine Panik aus, weil sie
// Programmierfehler beim Aufbau sind.
func (r *Router) Handle(method, pattern string, h http.Handler) {
	if h == nil {
		panic("vbxw: Handler ist nil")
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = "*"
	}
	switch method {
	case "*", http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
		http.MethodPatch, http.MethodDelete, http.MethodOptions,
		http.MethodConnect, http.MethodTrace:
	default:
		panic("vbxw: unbekannte HTTP-Methode " + method)
	}
	segments, err := parsePattern(pattern)
	if err != nil {
		panic("vbxw: " + err.Error())
	}
	r.mu.Lock()
	current := r.routes.Load()
	updated := make([]*route, len(current.routes)+1)
	copy(updated, current.routes)
	updated[len(current.routes)] = &route{
		method:   method,
		pattern:  pattern,
		segments: segments,
		handler:  h,
	}
	r.routes.Store(&routeTable{routes: updated})
	r.mu.Unlock()
}

// Get registriert einen GET-Handler.
func (r *Router) Get(pattern string, h http.Handler) { r.Handle(http.MethodGet, pattern, h) }

// Post registriert einen POST-Handler.
func (r *Router) Post(pattern string, h http.Handler) { r.Handle(http.MethodPost, pattern, h) }

// Put registriert einen PUT-Handler.
func (r *Router) Put(pattern string, h http.Handler) { r.Handle(http.MethodPut, pattern, h) }

// Patch registriert einen PATCH-Handler.
func (r *Router) Patch(pattern string, h http.Handler) { r.Handle(http.MethodPatch, pattern, h) }

// Delete registriert einen DELETE-Handler.
func (r *Router) Delete(pattern string, h http.Handler) { r.Handle(http.MethodDelete, pattern, h) }

// Any registriert einen Handler für jede Methode.
func (r *Router) Any(pattern string, h http.Handler) { r.Handle("*", pattern, h) }

// NotFound setzt den Handler für unbekannte Pfade.
func (r *Router) NotFound(h http.Handler) {
	r.mu.Lock()
	r.notFound = h
	r.mu.Unlock()
}

// ServeHTTP sucht die passende Route. Passt der Pfad, aber keine Methode,
// antwortet der Router mit 405 und einem Allow-Header. OPTIONS auf einen
// bekannten Pfad liefert 204. HEAD fällt auf eine GET-Route zurück.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	parts, err := splitPath(req.URL.EscapedPath())
	if err != nil {
		Error(w, req, http.StatusBadRequest)
		return
	}

	r.mu.RLock()
	notFound := r.notFound
	r.mu.RUnlock()
	routes := r.routes.Load().routes

	var allowed map[string]bool
	pathMatched := false
	for _, rt := range routes {
		params, ok := rt.match(parts)
		if !ok {
			continue
		}
		pathMatched = true
		if !methodAllowed(rt.method, req.Method) {
			if allowed == nil {
				allowed = map[string]bool{}
			}
			addAllowed(allowed, rt.method)
			continue
		}
		ctx := context.WithValue(req.Context(), paramsKey{}, params)
		rt.handler.ServeHTTP(w, req.WithContext(ctx))
		return
	}

	if pathMatched {
		writeAllow(w, allowed)
		if req.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		Error(w, req, http.StatusMethodNotAllowed)
		return
	}
	if notFound != nil {
		notFound.ServeHTTP(w, req)
		return
	}
	Error(w, req, http.StatusNotFound)
}

func parsePattern(pattern string) ([]routeSegment, error) {
	if !strings.HasPrefix(pattern, "/") {
		return nil, fmt.Errorf("Muster %q muss mit / beginnen", pattern)
	}
	raw := strings.Trim(pattern, "/")
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, "/")
	segments := make([]routeSegment, 0, len(parts))
	for i, part := range parts {
		switch {
		case part == "":
			return nil, fmt.Errorf("Muster %q enthält ein leeres Segment", pattern)
		case strings.HasPrefix(part, ":"):
			name := part[1:]
			if name == "" || strings.ContainsAny(name, ":*") {
				return nil, fmt.Errorf("Muster %q enthält einen ungültigen Parameter", pattern)
			}
			segments = append(segments, routeSegment{kind: segmentParam, value: name})
		case strings.HasPrefix(part, "*"):
			name := part[1:]
			if i != len(parts)-1 {
				return nil, fmt.Errorf("Muster %q: * muss das letzte Segment sein", pattern)
			}
			segments = append(segments, routeSegment{kind: segmentCatchAll, value: name})
		case strings.ContainsAny(part, ":*"):
			return nil, fmt.Errorf("Muster %q enthält ein ungültiges Segment %q", pattern, part)
		default:
			segments = append(segments, routeSegment{kind: segmentStatic, value: part})
		}
	}
	return segments, nil
}

func splitPath(escaped string) ([]string, error) {
	trimmed := strings.Trim(escaped, "/")
	if trimmed == "" {
		return nil, nil
	}
	parts := strings.Split(trimmed, "/")
	out := make([]string, len(parts))
	for i, part := range parts {
		value, err := url.PathUnescape(part)
		if err != nil {
			return nil, err
		}
		out[i] = value
	}
	return out, nil
}

func (rt *route) match(parts []string) (map[string]string, bool) {
	// Die Map wird nur bei tatsächlich erfassten Parametern angelegt.
	var params map[string]string
	index := 0
	for _, segment := range rt.segments {
		switch segment.kind {
		case segmentStatic:
			if index >= len(parts) || parts[index] != segment.value {
				return nil, false
			}
			index++
		case segmentParam:
			if index >= len(parts) || parts[index] == "" {
				return nil, false
			}
			if params == nil {
				params = map[string]string{}
			}
			params[segment.value] = parts[index]
			index++
		case segmentCatchAll:
			rest := strings.Join(parts[index:], "/")
			if segment.value != "" {
				if params == nil {
					params = map[string]string{}
				}
				params[segment.value] = rest
			}
			index = len(parts)
		}
	}
	if index != len(parts) {
		return nil, false
	}
	return params, true
}

func methodAllowed(routeMethod, requestMethod string) bool {
	if routeMethod == "*" || routeMethod == requestMethod {
		return true
	}
	return requestMethod == http.MethodHead && routeMethod == http.MethodGet
}

func addAllowed(allowed map[string]bool, method string) {
	if method == "*" {
		for _, m := range []string{
			http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
			http.MethodPatch, http.MethodDelete, http.MethodOptions,
		} {
			allowed[m] = true
		}
		return
	}
	allowed[method] = true
	if method == http.MethodGet {
		allowed[http.MethodHead] = true
	}
}

func writeAllow(w http.ResponseWriter, allowed map[string]bool) {
	if len(allowed) == 0 {
		return
	}
	methods := make([]string, 0, len(allowed))
	for method := range allowed {
		methods = append(methods, method)
	}
	sort.Strings(methods)
	w.Header().Set("Allow", strings.Join(methods, ", "))
}

type paramsKey struct{}

// Params liefert die vom Router erfassten Pfadparameter. Die Map darf nicht
// verändert werden.
func Params(req *http.Request) map[string]string {
	if req == nil {
		return nil
	}
	params, _ := req.Context().Value(paramsKey{}).(map[string]string)
	return params
}

// Param liefert einen einzelnen Pfadparameter.
func Param(req *http.Request, name string) string {
	return Params(req)[name]
}
