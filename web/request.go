package web

import (
	"net/textproto"
	"net/url"
	"strings"
)

// Request enthält die eingehende HTTP-Anfrage in einer von der
// Serverimplementierung unabhängigen Form. Ein Hostprogramm füllt die Felder;
// Helper wie QueryValue, Header oder FormValue werten sie aus.
type Request struct {
	Method   string               // HTTP-Methode, z. B. "GET"
	Path     string               // dekodierter Pfad
	RawQuery string               // Query-String ohne "?"
	Query    url.Values           // ausgewerteter Query-String
	Headers  map[string][]string  // Header, Schlüssel normalisiert
	Body     []byte               // Anfragetext (bereits begrenzt)
	Form     url.Values           // Formularwerte aus dem Body
	Files    map[string][]*Upload // hochgeladene Dateien je Feldname
	Cookies  map[string]string    // Cookies der Anfrage
	RemoteIP string               // Adresse des Aufrufers ohne Port
	Proto    string               // z. B. "HTTP/1.1"
	Host     string               // Host-Header
	TLS      string               // Zertifikat und Schlüssel für HTTPS (leer = HTTP)
	Secure   bool                 // verschlüsselte Verbindung (TLS)
}

// NewRequest erzeugt eine leere Anfrage mit initialisierten Feldern.
func NewRequest() *Request {
	return &Request{
		Query:   url.Values{},
		Headers: map[string][]string{},
		Form:    url.Values{},
		Files:   map[string][]*Upload{},
		Cookies: map[string]string{},
		TLS:     "",
	}
}

// QueryValue liefert den ersten Wert eines Query-Parameters.
func (r *Request) QueryValue(name string) string {
	if r == nil {
		return ""
	}
	return firstValue(r.Query, name)
}

// Header liefert den ersten Wert eines Anfrage-Headers. Der Name wird
// unabhängig von der Schreibweise gefunden.
func (r *Request) Header(name string) string {
	if r == nil {
		return ""
	}
	if vals, ok := r.Headers[name]; ok && len(vals) > 0 {
		return vals[0]
	}
	// Von net/http gesetzte Header sind kanonisch geschrieben; dieser
	// direkte Zugriff vermeidet die Suche über alle Header.
	if canonical := textproto.CanonicalMIMEHeaderKey(name); canonical != name {
		if vals, ok := r.Headers[canonical]; ok && len(vals) > 0 {
			return vals[0]
		}
	}
	lower := strings.ToLower(name)
	for k, vals := range r.Headers {
		if strings.ToLower(k) == lower && len(vals) > 0 {
			return vals[0]
		}
	}
	return ""
}

// HeaderValues liefert alle Werte eines Anfrage-Headers.
func (r *Request) HeaderValues(name string) []string {
	if r == nil {
		return nil
	}
	if vals, ok := r.Headers[name]; ok {
		return vals
	}
	if canonical := textproto.CanonicalMIMEHeaderKey(name); canonical != name {
		if vals, ok := r.Headers[canonical]; ok {
			return vals
		}
	}
	lower := strings.ToLower(name)
	for k, vals := range r.Headers {
		if strings.ToLower(k) == lower {
			return vals
		}
	}
	return nil
}

// FormValue liefert den ersten Wert eines Formularfelds.
func (r *Request) FormValue(name string) string {
	if r == nil {
		return ""
	}
	return firstValue(r.Form, name)
}

// FormValues liefert alle Werte eines Formularfelds. Das ist für
// Mehrfachauswahlen und Gruppen von Checkboxen erforderlich.
func (r *Request) FormValues(name string) []string {
	if r == nil || r.Form == nil {
		return nil
	}
	values := r.Form[name]
	if len(values) == 0 {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

// FieldValues liefert alle Werte eines Formularfelds. Bei GET-Formularen
// stehen die Werte im Query-String; deshalb wird zuerst der Anfragetext und
// danach der Query-String ausgewertet.
func (r *Request) FieldValues(name string) []string {
	if r == nil {
		return nil
	}
	if values := r.FormValues(name); len(values) > 0 {
		return values
	}
	if r.Query == nil {
		return nil
	}
	values := r.Query[name]
	if len(values) == 0 {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

// FieldValue liefert den ersten Formularwert. Siehe FieldValues.
func (r *Request) FieldValue(name string) string {
	if values := r.FieldValues(name); len(values) > 0 {
		return values[0]
	}
	return ""
}

// AllFieldValues führt Query- und Formularwerte zusammen. Werte aus dem
// Anfragetext haben Vorrang vor gleichnamigen Query-Parametern.
func (r *Request) AllFieldValues() url.Values {
	if r == nil {
		return url.Values{}
	}
	out := make(url.Values, len(r.Query)+len(r.Form))
	for key, values := range r.Query {
		out[key] = append([]string(nil), values...)
	}
	for key, values := range r.Form {
		out[key] = append([]string(nil), values...)
	}
	return out
}

// Event liefert das angeforderte Ereignis. Es kann als Header X-VBX-Event
// oder als Formular-/Query-Feld event übergeben werden.
func (r *Request) Event() string {
	if r == nil {
		return ""
	}
	if value := strings.TrimSpace(r.Header("X-VBX-Event")); value != "" {
		return value
	}
	return strings.TrimSpace(r.FieldValue("event"))
}

// IsAjax meldet eine Hintergrundanfrage. Erkannt werden X-Requested-With:
// XMLHttpRequest, X-VBX-Ajax: 1/true und das Query-Feld ajax=1/true.
func (r *Request) IsAjax() bool {
	if r == nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(r.Header("X-Requested-With")), "XMLHttpRequest") {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(r.Header("X-VBX-Ajax"))) {
	case "1", "true", "yes", "on":
		return true
	}
	if values := r.Query["ajax"]; len(values) > 0 {
		switch strings.ToLower(strings.TrimSpace(values[0])) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	return false
}

// Cookie liefert den Wert eines Anfrage-Cookies.
func (r *Request) Cookie(name string) string {
	if r == nil {
		return ""
	}
	return r.Cookies[name]
}

// SetCookie merkt einen Cookie-Wert für die laufende Anfrage. Das wird für
// die Session verwendet, damit weitere Aufrufe innerhalb derselben Anfrage
// dieselbe Session sehen.
func (r *Request) SetCookie(name, value string) {
	if r == nil {
		return
	}
	if r.Cookies == nil {
		r.Cookies = map[string]string{}
	}
	r.Cookies[name] = value
}

// URL liefert Pfad und Query-String der Anfrage.
func (r *Request) URL() string {
	if r == nil {
		return ""
	}
	if r.RawQuery == "" {
		return r.Path
	}
	return r.Path + "?" + r.RawQuery
}

// IsSecure meldet eine verschlüsselte Verbindung. Das Flag setzt das
// Hostprogramm; es leitet sich standardmäßig aus TLS ab.
func (r *Request) IsSecure() bool {
	return r != nil && r.Secure
}

// ParseQuery wertet den Query-String aus und speichert das Ergebnis in Query.
func (r *Request) ParseQuery() error {
	if r == nil {
		return nil
	}
	values, err := url.ParseQuery(r.RawQuery)
	if err != nil {
		return err
	}
	r.Query = values
	return nil
}

// ParseForm wertet einen Body vom Typ application/x-www-form-urlencoded aus.
// Andere Inhaltstypen bleiben unberücksichtigt.
func (r *Request) ParseForm() error {
	if r == nil {
		return nil
	}
	ct := r.Header("Content-Type")
	if !strings.HasPrefix(strings.ToLower(ct), "application/x-www-form-urlencoded") {
		return nil
	}
	values, err := url.ParseQuery(string(r.Body))
	if err != nil {
		return err
	}
	r.Form = values
	return nil
}

func firstValue(values url.Values, name string) string {
	if values == nil {
		return ""
	}
	if vals, ok := values[name]; ok && len(vals) > 0 {
		return vals[0]
	}
	return ""
}
