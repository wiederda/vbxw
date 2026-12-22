package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"
)

// CSRFFieldName ist der Name des versteckten Formularfelds mit dem
// CSRF-Token. CSRFHeaderName ist der gleichwertige Anfrage-Header.
const (
	CSRFFieldName  = "_csrf"
	CSRFHeaderName = "X-CSRF-Token"
)

// csrfKey ist ein prozessweites Geheimnis. Es verlässt den Prozess nicht und
// wird bei jedem Start neu erzeugt. Tokens sind damit an diesen Prozess und
// an die jeweilige Session gebunden.
var csrfKey = func() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		// crypto/rand schlägt praktisch nur bei einem defekten System fehl.
		// Ein leeres Geheimnis würde vorhersagbare Tokens erzeugen; deshalb
		// bricht der Prozess in diesem Fall lieber ab.
		panic("web: CSRF-Geheimnis konnte nicht erzeugt werden: " + err.Error())
	}
	return key
}()

// CSRFToken liefert das CSRF-Token der laufenden Session. Bei Bedarf wird
// eine Session samt Cookie angelegt.
func (c *Context) CSRFToken() string {
	if c == nil {
		return ""
	}
	id, err := c.EnsureSession()
	if err != nil {
		return ""
	}
	return csrfTokenFor(id)
}

// CSRFField liefert ein verstecktes Formularfeld mit dem CSRF-Token.
func (c *Context) CSRFField() string {
	token := c.CSRFToken()
	if token == "" {
		return ""
	}
	return `<input type="hidden" name="` + CSRFFieldName + `" value="` + token + `">`
}

// CSRFRequestToken liest den Token aus dem Formular-Body oder dem
// CSRF-Header. Query-Parameter werden bewusst nicht ausgewertet: Ein Token in
// der URL könnte über Verweise, Protokolle oder Logs weitergegeben werden.
func (r *Request) CSRFRequestToken() string {
	if r == nil {
		return ""
	}
	if token := strings.TrimSpace(r.FormValue(CSRFFieldName)); token != "" {
		return token
	}
	return strings.TrimSpace(r.Header(CSRFHeaderName))
}

// CSRFValid prüft den CSRF-Token der Anfrage gegen die laufende Session.
// Ohne gültige Session ist die Prüfung immer falsch.
func (c *Context) CSRFValid() bool {
	if c == nil {
		return false
	}
	id := c.SessionID()
	if id == "" {
		return false
	}
	token := c.Request.CSRFRequestToken()
	if token == "" {
		return false
	}
	expected := csrfTokenFor(id)
	return subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1
}

// SafeMethod meldet Methoden, die keinen CSRF-Token benötigen, weil sie keine
// serverseitigen Änderungen auslösen sollen.
func SafeMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "GET", "HEAD", "OPTIONS", "TRACE":
		return true
	}
	return false
}

// CSRFCheck prüft den Token nur bei verändernden Methoden. Für GET, HEAD,
// OPTIONS und TRACE gilt die Prüfung als bestanden.
func (c *Context) CSRFCheck() bool {
	if c == nil {
		return false
	}
	if SafeMethod(c.Request.Method) {
		return true
	}
	return c.CSRFValid()
}

// csrfTokenFor leitet das Token aus Session-ID und Prozessgeheimnis ab.
func csrfTokenFor(id string) string {
	mac := hmac.New(sha256.New, csrfKey)
	mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
}
