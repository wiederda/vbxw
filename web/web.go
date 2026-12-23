// Package web ist die webserver-neutrale Grundlage des VBX-Moduls "web".
//
// Das Paket stellt Anfrage- und Antwortdaten, Cookies, Sessions sowie die
// sichere HTML-Ausgabe bereit. Es kennt weder net/http noch VBXD: Ein
// Hostprogramm (cmd/vbxw) übersetzt eingehende HTTP-Verbindungen in die
// neutralen Typen dieses Pakets und schreibt das Ergebnis zurück. Dadurch
// bleibt die Standardbibliothek von einer konkreten Serverimplementierung
// unabhängig.
//
// Die VBX-Funktionen des Moduls `web` registriert vbxw/namespaces/web; sie
// erhalten den Context explizit über den Ausführungskontext der VM.
package web

import (
	"bytes"
	"html/template"
	"os"
	"time"
)

// Context bündelt die Daten genau einer Anfrage. Das Hostprogramm erzeugt
// für jede Anfrage einen eigenen Context und bindet ihn über
// VM.SetExecContext an die ausführende VM.
type Context struct {
	Request  *Request
	Response *Response

	// Secure zeigt an, dass die Verbindung verschlüsselt ist. Neue
	// Session-Cookies erhalten dann das Secure-Flag.
	Secure bool

	sessionID     string
	networkPolicy any
}

// NewContext erzeugt einen Context aus Anfrage und Antwort.
func NewContext(req *Request, resp *Response) *Context {
	if req == nil {
		req = NewRequest()
	}
	if resp == nil {
		resp = NewResponse()
	}
	return &Context{Request: req, Response: resp}
}

// SetNetworkPolicy bindet eine optionale Netzwerkrichtlinie (z. B. den
// SSRF-Schutz von VBXW) an den Ausführungskontext dieser Anfrage.
func (c *Context) SetNetworkPolicy(policy any) {
	if c == nil {
		return
	}
	c.networkPolicy = policy
}

// NetworkPolicy liefert die an diesen Ausführungskontext gebundene
// Netzwerkrichtlinie oder nil.
func (c *Context) NetworkPolicy() any {
	if c == nil {
		return nil
	}
	return c.networkPolicy
}

// SessionID liefert die Session-ID aus dem Anfrage-Cookie, sofern die Session
// noch gültig ist. Ohne Session wird eine leere Zeichenkette zurückgegeben.
func (c *Context) SessionID() string {
	if c == nil {
		return ""
	}
	if c.sessionID != "" {
		return c.sessionID
	}
	id := c.Request.Cookie(SessionCookieName)
	if id == "" {
		return ""
	}
	if !Sessions().Exists(id) {
		return ""
	}
	c.sessionID = id
	return id
}

// EnsureSession liefert die Session-ID und legt bei Bedarf eine neue Session
// samt Cookie an.
func (c *Context) EnsureSession() (string, error) {
	if id := c.SessionID(); id != "" {
		return id, nil
	}
	s, err := Sessions().Create()
	if err != nil {
		return "", err
	}
	c.sessionID = s
	c.Request.SetCookie(SessionCookieName, s)
	c.Response.AddCookie(Cookie{
		Name:     SessionCookieName,
		Value:    s,
		Path:     "/",
		HttpOnly: true,
		Secure:   c.Secure,
		SameSite: SameSiteLax,
	})
	return s, nil
}

// SessionTimeout liefert die aktuelle Lebensdauer neuer Sessions.
func SessionTimeout() time.Duration { return Sessions().TTL() }

// SetSessionTimeout setzt die Lebensdauer für Sessions, die ab jetzt
// entstehen. Bestehende Sessions behalten ihre Frist bis zum nächsten Zugriff.
func SetSessionTimeout(d time.Duration) { Sessions().SetTTL(d) }

// SetMaxSessions begrenzt die Zahl gleichzeitig gehaltener Sessions.
func SetMaxSessions(n int) { Sessions().SetMax(n) }

// Render erzeugt HTML aus einem Template. Dynamische Werte werden von
// html/template kontextabhängig escaped, sodass Nutzereingaben keinen Code
// einschleusen können.
func Render(text string, data any) (string, error) {
	tmpl, err := template.New("vbx").Parse(text)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// RenderFile liest ein HTML-Template aus einer Datei und rendert es mit data.
func RenderFile(path string, data any) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return Render(string(raw), data)
}
