package web

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseCookieHeader(t *testing.T) {
	got := ParseCookieHeader(`a=1; b=2; kaputt; c="mit Leerzeichen"; a=3`)
	if got["a"] != "1" {
		t.Errorf("a = %q, erwartet 1", got["a"])
	}
	if got["b"] != "2" {
		t.Errorf("b = %q, erwartet 2", got["b"])
	}
	if got["c"] != "mit Leerzeichen" {
		t.Errorf("c = %q", got["c"])
	}
	if _, ok := got["kaputt"]; ok {
		t.Error("Paar ohne '=' wurde übernommen")
	}
}

func TestCookieString(t *testing.T) {
	c := Cookie{
		Name: "sid", Value: "abc", Path: "/", Domain: "example.org",
		MaxAge: 60, HttpOnly: true, Secure: true, SameSite: SameSiteStrict,
	}
	want := "sid=abc; Path=/; Domain=example.org; Max-Age=60; HttpOnly; Secure; SameSite=Strict"
	if got := c.String(); got != want {
		t.Errorf("Cookie = %q, erwartet %q", got, want)
	}

	expired := ExpiredCookie("sid", "/")
	got := expired.String()
	if !strings.Contains(got, "Max-Age=0") || !strings.Contains(got, "1970") {
		t.Errorf("abgelaufener Cookie = %q", got)
	}
}

func TestCookieValid(t *testing.T) {
	cases := []struct {
		c    Cookie
		want bool
	}{
		{Cookie{Name: "ok", Value: "v"}, true},
		{Cookie{Name: "", Value: "v"}, false},
		{Cookie{Name: "a b", Value: "v"}, false},
		{Cookie{Name: "ok", Value: "a;b"}, false},
		{Cookie{Name: "ok", Value: "a\nb"}, false},
	}
	for _, tc := range cases {
		if got := tc.c.Valid(); got != tc.want {
			t.Errorf("Valid(%q/%q) = %v, erwartet %v", tc.c.Name, tc.c.Value, got, tc.want)
		}
	}
}

func TestResponseStatusAndHeaders(t *testing.T) {
	r := NewResponse()
	if r.Status() != 200 {
		t.Fatalf("Standardstatus = %d", r.Status())
	}
	if r.SetStatus(42) {
		t.Error("ungültiger Status wurde akzeptiert")
	}
	if !r.SetStatus(404) || r.Status() != 404 {
		t.Errorf("Status = %d", r.Status())
	}
	if r.SetHeader("", "x") {
		t.Error("leerer Headername wurde akzeptiert")
	}
	r.SetHeader("X-Test", "1")
	if r.Header("X-Test") != "1" {
		t.Error("Header nicht gesetzt")
	}
	r.SetContentType("text/plain")
	if r.ContentType() != "text/plain" {
		t.Errorf("ContentType = %q", r.ContentType())
	}
	r.WriteString("Hallo")
	if r.Body() != "Hallo" || r.BodyLen() != 5 {
		t.Errorf("Body = %q (%d)", r.Body(), r.BodyLen())
	}
	r.SetBody("neu")
	if r.Body() != "neu" {
		t.Errorf("Body nach SetBody = %q", r.Body())
	}
}

func TestResponseRedirect(t *testing.T) {
	r := NewResponse()
	if r.Redirect("", 302) {
		t.Error("leeres Ziel wurde akzeptiert")
	}
	if !r.Redirect("/ziel", 999) {
		t.Fatal("Redirect abgelehnt")
	}
	if r.Status() != 302 {
		t.Errorf("Status = %d, erwartet 302", r.Status())
	}
	if r.Header("Location") != "/ziel" {
		t.Errorf("Location = %q", r.Header("Location"))
	}
	r2 := NewResponse()
	r2.Redirect("/weg", 301)
	if r2.Status() != 301 {
		t.Errorf("Status = %d, erwartet 301", r2.Status())
	}
}

func TestResponseSnapshotIsCopy(t *testing.T) {
	r := NewResponse()
	r.SetHeader("A", "1")
	_, headers, _, _ := r.Snapshot()
	headers["A"] = "verändert"
	if r.Header("A") != "1" {
		t.Error("Snapshot teilt die Header-Map mit der Antwort")
	}
}

func TestRenderEscapes(t *testing.T) {
	out, err := Render("<p>{{.Name}}</p>", map[string]any{"Name": `<script>alert(1)</script>`})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if strings.Contains(out, "<script>") {
		t.Errorf("Ausgabe nicht escaped: %s", out)
	}
	if !strings.Contains(out, "&lt;script&gt;") {
		t.Errorf("unerwartete Ausgabe: %s", out)
	}
}

func TestRenderInvalidTemplate(t *testing.T) {
	if _, err := Render("{{", nil); err == nil {
		t.Fatal("fehlerhaftes Template wurde akzeptiert")
	}
}

func TestContextSession(t *testing.T) {
	SetSessionTimeout(time.Minute)
	defer SetSessionTimeout(DefaultSessionTTL)

	req := NewRequest()
	resp := NewResponse()
	ctx := NewContext(req, resp)

	if id := ctx.SessionID(); id != "" {
		t.Errorf("unerwartete Session-ID %q", id)
	}
	id, err := ctx.EnsureSession()
	if err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}
	if id == "" {
		t.Fatal("leere Session-ID")
	}
	if got := ctx.SessionID(); got != id {
		t.Errorf("SessionID = %q, erwartet %q", got, id)
	}
	if len(resp.Cookies()) != 1 || resp.Cookies()[0].Name != SessionCookieName {
		t.Errorf("Session-Cookie fehlt: %+v", resp.Cookies())
	}
	if ctx.Request.Cookie(SessionCookieName) != id {
		t.Error("Session-Cookie nicht in der Anfrage vermerkt")
	}

	// Zweite Anfrage mit Cookie übernimmt dieselbe Session.
	req2 := NewRequest()
	req2.SetCookie(SessionCookieName, id)
	ctx2 := NewContext(req2, NewResponse())
	if got := ctx2.SessionID(); got != id {
		t.Errorf("Session-ID der Folgerequest = %q, erwartet %q", got, id)
	}
	defer Sessions().Destroy(id)
}

func TestSessionStoreExpiry(t *testing.T) {
	store := NewSessionStore(time.Minute)
	now := time.Now()
	store.now = func() time.Time { return now }

	id, err := store.Create()
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !store.SetValue(id, "k", "v") {
		t.Fatal("SetValue fehlgeschlagen")
	}
	if v, ok := store.Value(id, "k"); !ok || v != "v" {
		t.Errorf("Value = %q, ok=%v", v, ok)
	}

	now = now.Add(2 * time.Minute)
	if _, ok := store.Value(id, "k"); ok {
		t.Error("abgelaufene Session lieferte noch Werte")
	}
	if store.Exists(id) {
		t.Error("abgelaufene Session existiert noch")
	}
}

func TestSessionStoreClearAndDestroy(t *testing.T) {
	store := NewSessionStore(time.Minute)
	id, _ := store.Create()
	store.SetValue(id, "a", "1")
	store.SetValue(id, "b", "2")
	if !store.Clear(id) {
		t.Fatal("Clear fehlgeschlagen")
	}
	if _, ok := store.Value(id, "a"); ok {
		t.Error("Wert nach Clear noch vorhanden")
	}
	if !store.Destroy(id) {
		t.Fatal("Destroy fehlgeschlagen")
	}
	if store.Exists(id) {
		t.Error("Session nach Destroy noch vorhanden")
	}
	if store.Destroy(id) {
		t.Error("zweites Destroy meldete Erfolg")
	}
}

func TestSessionStoreLimit(t *testing.T) {
	store := NewSessionStore(time.Minute)
	store.SetMax(2)
	first, _ := store.Create()
	store.SetValue(first, "k", "v")
	time.Sleep(2 * time.Millisecond)
	store.Create()
	time.Sleep(2 * time.Millisecond)
	store.Create()
	if got := store.Count(); got > 2 {
		t.Errorf("Count = %d, erwartet höchstens 2", got)
	}
}

func TestRequestEventAndAjax(t *testing.T) {
	req := NewRequest()
	req.RawQuery = "event=submit&ajax=1"
	if err := req.ParseQuery(); err != nil {
		t.Fatal(err)
	}
	if got := req.Event(); got != "submit" {
		t.Errorf("Event = %q, erwartet submit", got)
	}
	if !req.IsAjax() {
		t.Error("ajax=1 wurde nicht erkannt")
	}

	req2 := NewRequest()
	req2.Headers["X-VBX-Event"] = []string{"change"}
	req2.Headers["X-Requested-With"] = []string{"XMLHttpRequest"}
	if got := req2.Event(); got != "change" {
		t.Errorf("Event aus Header = %q", got)
	}
	if !req2.IsAjax() {
		t.Error("X-Requested-With wurde nicht erkannt")
	}

	req3 := NewRequest()
	req3.Headers["X-VBX-Ajax"] = []string{"true"}
	if !req3.IsAjax() {
		t.Error("X-VBX-Ajax wurde nicht erkannt")
	}
	if req3.Event() != "" {
		t.Errorf("unerwartetes Ereignis %q", req3.Event())
	}
}

func TestServeSetsAndRestoresContext(t *testing.T) {
	if Current() != nil {
		t.Fatal("Current() ist außerhalb von Serve nicht nil")
	}
	ctx := NewContext(NewRequest(), NewResponse())
	ctx.Request.Path = "/x"
	err := Serve(ctx, func() error {
		if Current() != ctx {
			t.Error("Current() liefert nicht den gesetzten Context")
		}
		if Current().Request.Path != "/x" {
			t.Error("Request nicht erreichbar")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if Current() != nil {
		t.Error("Context wurde nicht zurückgesetzt")
	}
}

func TestServeSerializes(t *testing.T) {
	const n = 40
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		inside  int
		maxSeen int
	)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			ctx := NewContext(NewRequest(), NewResponse())
			ctx.Request.Path = "/" + string(rune('a'+i%26))
			_ = Serve(ctx, func() error {
				mu.Lock()
				inside++
				if inside > maxSeen {
					maxSeen = inside
				}
				mu.Unlock()
				if Current() != ctx {
					t.Error("fremder Context während der Verarbeitung")
				}
				time.Sleep(time.Millisecond)
				mu.Lock()
				inside--
				mu.Unlock()
				return nil
			})
		}(i)
	}
	wg.Wait()
	if maxSeen != 1 {
		t.Errorf("%d gleichzeitige Verarbeitungen, erwartet 1", maxSeen)
	}
}
