package web

import (
	"bytes"
	"strings"
)

// DefaultContentType wird verwendet, wenn der Handler keinen eigenen
// Content-Type setzt.
const DefaultContentType = "text/html; charset=utf-8"

// Response sammelt Status, Header, Cookies und den Antwortinhalt. Das
// Hostprogramm schreibt den fertigen Zustand in die HTTP-Verbindung.
type Response struct {
	status  int
	headers map[string]string
	cookies []Cookie
	body    bytes.Buffer
}

// NewResponse erzeugt eine Antwort mit Status 200.
func NewResponse() *Response {
	return &Response{status: 200, headers: map[string]string{}}
}

// SetStatus setzt den HTTP-Statuscode und meldet, ob er gültig war.
func (r *Response) SetStatus(code int) bool {
	if code < 100 || code > 599 {
		return false
	}
	r.status = code
	return true
}

// Status liefert den aktuellen Statuscode.
func (r *Response) Status() int {
	if r == nil {
		return 0
	}
	return r.status
}

// SetHeader setzt einen Antwort-Header. Ein leerer Name wird ignoriert.
func (r *Response) SetHeader(name, value string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	if r.headers == nil {
		r.headers = map[string]string{}
	}
	r.headers[name] = value
	return true
}

// Header liefert einen zuvor gesetzten Antwort-Header.
func (r *Response) Header(name string) string {
	if r == nil {
		return ""
	}
	return r.headers[name]
}

// HeaderMap liefert eine Kopie aller Antwort-Header.
func (r *Response) HeaderMap() map[string]string {
	if r == nil {
		return map[string]string{}
	}
	out := make(map[string]string, len(r.headers))
	for k, v := range r.headers {
		out[k] = v
	}
	return out
}

// SetContentType setzt den Content-Type-Header.
func (r *Response) SetContentType(value string) bool {
	return r.SetHeader("Content-Type", value)
}

// WriteString hängt Text an den Antwortinhalt an und liefert die Anzahl der
// geschriebenen Bytes.
func (r *Response) WriteString(s string) int {
	if r == nil {
		return 0
	}
	n, _ := r.body.WriteString(s)
	return n
}

// WriteBytes hängt Rohdaten an den Antwortinhalt an.
func (r *Response) WriteBytes(b []byte) int {
	if r == nil {
		return 0
	}
	n, _ := r.body.Write(b)
	return n
}

// Body liefert den bisher geschriebenen Antwortinhalt.
func (r *Response) Body() string {
	if r == nil {
		return ""
	}
	return r.body.String()
}

// BodyLen liefert die Länge des Antwortinhalts in Bytes.
func (r *Response) BodyLen() int {
	if r == nil {
		return 0
	}
	return r.body.Len()
}

// Reset verwirft Inhalt, Header und Cookies und setzt Status 200.
func (r *Response) Reset() {
	if r == nil {
		return
	}
	r.status = 200
	r.headers = map[string]string{}
	r.cookies = nil
	r.body.Reset()
}

// SetBody ersetzt den Antwortinhalt vollständig.
func (r *Response) SetBody(s string) {
	if r == nil {
		return
	}
	r.body.Reset()
	r.body.WriteString(s)
}

// SetBodyBytes ersetzt den Antwortinhalt durch Rohdaten.
func (r *Response) SetBodyBytes(b []byte) {
	if r == nil {
		return
	}
	r.body.Reset()
	r.body.Write(b)
}

// AddCookie hängt einen Antwort-Cookie an.
func (r *Response) AddCookie(c Cookie) bool {
	if !c.Valid() {
		return false
	}
	r.cookies = append(r.cookies, c)
	return true
}

// Cookies liefert alle gesetzten Antwort-Cookies.
func (r *Response) Cookies() []Cookie {
	if r == nil {
		return nil
	}
	out := make([]Cookie, len(r.cookies))
	copy(out, r.cookies)
	return out
}

// Redirect setzt Statuscode und Location-Header. Zulässig sind 301, 302, 303,
// 307 und 308; andere Werte werden auf 302 abgebildet.
func (r *Response) Redirect(target string, code int) bool {
	switch code {
	case 301, 302, 303, 307, 308:
	default:
		code = 302
	}
	if target == "" {
		return false
	}
	r.SetStatus(code)
	r.SetHeader("Location", target)
	return true
}

// ContentType liefert den gesetzten Content-Type oder den Standardwert.
func (r *Response) ContentType() string {
	if ct := r.Header("Content-Type"); ct != "" {
		return ct
	}
	return DefaultContentType
}

// Snapshot liefert den vollständigen Antwortzustand als Kopie.
func (r *Response) Snapshot() (int, map[string]string, []Cookie, string) {
	if r == nil {
		return 500, map[string]string{}, nil, ""
	}
	return r.status, r.HeaderMap(), r.Cookies(), r.body.String()
}
