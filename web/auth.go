package web

import "errors"

// authSessionKey ist der Session-Schlüssel, der den angemeldeten Benutzer
// trägt. Berechtigungen bleiben Aufgabe der Seite; die Helfer decken nur die
// Anmeldung und die sichere Session-ID ab.
const authSessionKey = "_auth_user"

// errSessionExpired meldet eine Session, die zwischen zwei Aufrufen abgelaufen
// ist.
var errSessionExpired = errors.New("Session ist abgelaufen")

// Login meldet einen Benutzer an. Beim ersten Anmelden wird die Session-ID
// erneuert, damit eine vor der Anmeldung bekannte ID nicht weiterverwendet
// werden kann (Session-Fixation).
func (c *Context) Login(user string) error {
	if c == nil {
		return nil
	}
	if _, err := c.EnsureSession(); err != nil {
		return err
	}
	if _, err := c.RegenerateSession(); err != nil {
		return err
	}
	if !Sessions().SetValue(c.SessionID(), authSessionKey, user) {
		return errSessionExpired
	}
	return nil
}

// Logout verwirft die Session und löscht das Cookie im Browser.
func (c *Context) Logout() {
	if c == nil {
		return
	}
	if id := c.SessionID(); id != "" {
		Sessions().Destroy(id)
	}
	c.sessionID = ""
	c.Request.SetCookie(SessionCookieName, "")
	c.Response.AddCookie(ExpiredCookie(SessionCookieName, "/"))
}

// User liefert den angemeldeten Benutzer oder einen leeren String.
func (c *Context) User() string {
	if c == nil {
		return ""
	}
	id := c.SessionID()
	if id == "" {
		return ""
	}
	value, _ := Sessions().Value(id, authSessionKey)
	return value
}

// IsLoggedIn meldet, ob eine Anmeldung über Login vorliegt.
func (c *Context) IsLoggedIn() bool {
	return c.User() != ""
}

// RegenerateSession vergibt eine neue Session-ID und behält die Werte. Das
// Hostprogramm schreibt das neue Cookie in die Antwort.
func (c *Context) RegenerateSession() (string, error) {
	if c == nil {
		return "", nil
	}
	id := c.SessionID()
	if id == "" {
		return c.EnsureSession()
	}
	newID, ok := Sessions().Regenerate(id)
	if !ok {
		return c.EnsureSession()
	}
	c.sessionID = newID
	c.Request.SetCookie(SessionCookieName, newID)
	c.Response.AddCookie(Cookie{
		Name:     SessionCookieName,
		Value:    newID,
		Path:     "/",
		HttpOnly: true,
		Secure:   c.Secure,
		SameSite: SameSiteLax,
	})
	return newID, nil
}
