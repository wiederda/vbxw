package web

import (
	"strconv"
	"strings"
	"time"
)

// SameSite-Werte für Cookies.
const (
	SameSiteDefault = ""
	SameSiteLax     = "lax"
	SameSiteStrict  = "strict"
	SameSiteNone    = "none"
)

// Cookie beschreibt einen HTTP-Cookie. MaxAge wird in Sekunden angegeben;
// ein negativer Wert löscht den Cookie.
type Cookie struct {
	Name     string
	Value    string
	Path     string
	Domain   string
	MaxAge   int
	HttpOnly bool
	Secure   bool
	SameSite string
}

// Valid meldet, ob Name, Wert und Attribute gesetzt werden dürfen. Werte mit
// Steuerzeichen sowie Path und Domain mit Trennzeichen werden abgelehnt, damit
// sie keinen zusätzlichen Header oder Cookie-Attribute einschleusen können.
func (c Cookie) Valid() bool {
	if !validToken(c.Name) {
		return false
	}
	return validCookieValue(c.Value) && validCookiePath(c.Path) && validCookieDomain(c.Domain)
}

func validCookieValue(value string) bool {
	for i := 0; i < len(value); i++ {
		if value[i] < 0x20 || value[i] == 0x7f || value[i] == ';' {
			return false
		}
	}
	return true
}

func validCookiePath(path string) bool {
	for i := 0; i < len(path); i++ {
		if path[i] < 0x20 || path[i] == 0x7f || path[i] == ';' {
			return false
		}
	}
	return true
}

func validCookieDomain(domain string) bool {
	for i := 0; i < len(domain); i++ {
		c := domain[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.' || c == '-':
		default:
			return false
		}
	}
	return true
}

// String erzeugt den Wert für einen Set-Cookie-Header.
func (c Cookie) String() string {
	var b strings.Builder
	b.WriteString(c.Name)
	b.WriteByte('=')
	b.WriteString(c.Value)
	if c.Path != "" {
		b.WriteString("; Path=")
		b.WriteString(c.Path)
	}
	if c.Domain != "" {
		b.WriteString("; Domain=")
		b.WriteString(c.Domain)
	}
	if c.MaxAge != 0 {
		maxAge := c.MaxAge
		if maxAge < 0 {
			maxAge = 0
			b.WriteString("; Expires=Thu, 01 Jan 1970 00:00:00 GMT")
		}
		b.WriteString("; Max-Age=")
		b.WriteString(strconv.Itoa(maxAge))
	}
	if c.HttpOnly {
		b.WriteString("; HttpOnly")
	}
	if c.Secure {
		b.WriteString("; Secure")
	}
	switch strings.ToLower(c.SameSite) {
	case SameSiteLax:
		b.WriteString("; SameSite=Lax")
	case SameSiteStrict:
		b.WriteString("; SameSite=Strict")
	case SameSiteNone:
		b.WriteString("; SameSite=None")
	}
	return b.String()
}

// ExpiredCookie erzeugt einen Cookie, der im Browser sofort gelöscht wird.
func ExpiredCookie(name, path string) Cookie {
	return Cookie{Name: name, Value: "", Path: path, MaxAge: -1}
}

// ParseCookieHeader liest einen Cookie-Header ("a=1; b=2"). Fehlerhafte
// Paare werden übersprungen; der erste Wert eines Namens gewinnt.
func ParseCookieHeader(header string) map[string]string {
	cookies := map[string]string{}
	for _, part := range strings.Split(header, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if !validToken(name) {
			continue
		}
		if _, exists := cookies[name]; exists {
			continue
		}
		cookies[name] = strings.Trim(strings.TrimSpace(value), `"`)
	}
	return cookies
}

// MaxAgeFromDuration rechnet eine Dauer in Cookie-Sekunden um.
func MaxAgeFromDuration(d time.Duration) int {
	if d <= 0 {
		return -1
	}
	return int(d / time.Second)
}

// validToken prüft einen Namen gegen die in RFC 6265 erlaubten Zeichen.
func validToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z',
			c >= 'A' && c <= 'Z',
			c >= '0' && c <= '9':
		case c == '!' || c == '#' || c == '$' || c == '%' || c == '&' ||
			c == '\'' || c == '*' || c == '+' || c == '-' || c == '.' ||
			c == '^' || c == '_' || c == '`' || c == '|' || c == '~':
		default:
			return false
		}
	}
	return true
}
