package vbxhtml

import (
	"bytes"
	"encoding/json"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	texttemplate "text/template"

	"vbxw/web"
)

func compileSecurePage(t *testing.T, source string) error {
	t.Helper()
	_, err := compilePage("secure-test.html", "<vbx>\n"+source+"\n</vbx>")
	return err
}

// executeRequest führt eine vorbereitete Anfrage gegen die Seite aus.
func executeRequest(t *testing.T, site *Site, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	return rec
}

func TestPreprocessSecureDeclarationForms(t *testing.T) {
	source := "Secure Dim a, b = \"x\"\n"
	rewritten, roots, err := preprocessSecure(source)
	if err != nil {
		t.Fatalf("preprocessSecure: %v", err)
	}
	if len(rewritten) != len(source) {
		t.Fatalf("Länge verändert: %d -> %d", len(source), len(rewritten))
	}
	if strings.Contains(strings.ToLower(rewritten), "secure") {
		t.Errorf("Secure wurde nicht entfernt: %q", rewritten)
	}
	if len(roots) != 2 || roots[0] != "a" || roots[1] != "b" {
		t.Errorf("roots = %#v", roots)
	}
	if strings.Count(rewritten, "\n") != strings.Count(source, "\n") {
		t.Errorf("Zeilenzahl verändert: %q", rewritten)
	}
}

func TestPreprocessSecureIgnoresStringsAndComments(t *testing.T) {
	for _, source := range []string{
		`web.Write("Secure Dim x = 1")` + "\n",
		"' Secure Dim x = 1\n",
		"/' Secure Dim x = 1 '/\n",
		`web.Write("a") ' Secure Dim x = 1` + "\n",
	} {
		rewritten, roots, err := preprocessSecure(source)
		if err != nil {
			t.Fatalf("preprocessSecure(%q): %v", source, err)
		}
		if len(roots) != 0 {
			t.Errorf("%q: unerwartete roots %#v", source, roots)
		}
		if rewritten != source {
			t.Errorf("%q: Quelle verändert: %q", source, rewritten)
		}
	}
}

func TestSecureStaticViolationLineMapping(t *testing.T) {
	page := "<p>Zeile 1</p>\n<vbx>\nSecure Dim p = \"geheimnis-123\"\nweb.Write(p)\n</vbx>"
	if _, err := compilePage("seite.html", page); err == nil {
		t.Fatal("Ausgabe wurde akzeptiert")
	} else {
		if !strings.Contains(err.Error(), "Zeile 4") {
			t.Errorf("Fehlermeldung ohne korrekte Zeile: %v", err)
		}
		if strings.Contains(err.Error(), "geheimnis-123") {
			t.Errorf("Fehlermeldung enthält den Wert: %v", err)
		}
	}
}

func TestSecureDimDeclarationForms(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
Secure Dim a
Secure Dim b = "geheim-b"
Secure Dim c, d
sEcUrE dIm e = "geheim-e"
c = "geheim-c"
d = "geheim-d"
web.Write("ok")
</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d; Body: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "ok" {
		t.Errorf("Body = %q, erwartet %q", got, "ok")
	}
}

func TestSecureDimRejectsUnsupportedForms(t *testing.T) {
	cases := []string{
		"Secure Dim arr(5)",
		"Secure Dim arr()",
		"Secure Const x = 1",
		"Secure Public x = 1",
		"Secure = 5",
		"Secure Dim",
		"Secure Dim 5",
	}
	for _, source := range cases {
		if err := compileSecurePage(t, source); err == nil {
			t.Errorf("%q wurde akzeptiert", source)
		} else if !strings.Contains(err.Error(), "Secure") {
			t.Errorf("%q: Fehlermeldung ohne Secure-Hinweis: %v", source, err)
		}
	}
}

func TestSecureStaticOutputSinksAreRejected(t *testing.T) {
	cases := []string{
		`Secure Dim p = "geheimnis-123"
web.Write(p)`,
		`Secure Dim p = "geheimnis-123"
Dim x = Left(p, 3)
web.Write(x)`,
		`Secure Dim p = "geheimnis-123"
Dim x = "p=" & p
web.Write(x)`,
		`Secure Dim p = "geheimnis-123"
Dim x = UCase(Replace(p, "a", "b"))
web.Write(x)`,
		`Secure Dim p = "geheimnis-123"
web.Html(p)`,
		`Secure Dim p = "geheimnis-123"
web.SetHeader("X-Test", p)`,
		`Secure Dim p = "geheimnis-123"
web.SetCookie("c", p)`,
		`Secure Dim p = "geheimnis-123"
web.Redirect(p)`,
		`Secure Dim p = "geheimnis-123"
Print p`,
		`Secure Dim p = "geheimnis-123"
debug.AssertEquals("a", p)`,
		`Secure Dim p = "geheimnis-123"
web.TextBox("p", p)`,
		`Secure Dim p = "geheimnis-123"
web.Render("{{.}}", p)`,
		`Secure Dim p = "geheimnis-123"
web.RenderFile("x.html", p)`,
		`Secure Dim p = "geheimnis-123"
web.Label("p", p)`,
		`Secure Dim p = "geheimnis-123"
Dim v(2)
v(0) = p
web.Write(v(0))`,
		`Secure Dim p = "geheimnis-123"
Function Zeige(w)
    web.Write(w)
End Function
Zeige(p)`,
		`Secure Dim p = "geheimnis-123"
Function Hole()
    Return p
End Function
Dim x = Hole()
web.Write(x)`,
		`Secure Dim p = "geheimnis-123"
p += "x"
web.Write(p)`,
		`#use map
Secure Dim p = "geheimnis-123"
Dim m = map.New()
map.Set(m, "k", p)
web.Write(map.Get(m, "k"))`,
	}
	for _, source := range cases {
		err := compileSecurePage(t, source)
		if err == nil {
			t.Errorf("Ausgabe wurde akzeptiert:\n%s", source)
			continue
		}
		if !strings.Contains(err.Error(), "vertraulich") {
			t.Errorf("Fehlermeldung beschreibt den Verstoß nicht: %v", err)
		}
		if strings.Contains(err.Error(), "geheimnis-123") {
			t.Errorf("Fehlermeldung enthält den Wert: %v", err)
		}
	}
}

func TestSecureStaticAllowedUses(t *testing.T) {
	cases := []string{
		`Secure Dim p = "geheimnis-123"
If Len(p) > 0 Then
    web.Write("ok")
End If`,
		`Secure Dim p = "geheimnis-123"
Dim ok = p <> ""
web.Write(ok)`,
		`Secure Dim p = "geheimnis-123"
web.Write(password.Hash(p))`,
		`Secure Dim p = "geheimnis-123"
web.Write(web.TextBox("p"))`,
		`Secure Dim p = "geheimnis-123"
web.Write(web.CSRFField())`,
	}
	for _, source := range cases {
		if err := compileSecurePage(t, source); err != nil {
			t.Errorf("zulässige Verwendung abgelehnt:\n%s\nFehler: %v", source, err)
		}
	}
}

func TestSecureRuntimeBlocksFormValidationEcho(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<form method="post"><vbx>
Secure Dim p = web.Form("p")
web.Write("harmlos")
web.Write(web.TextBox("p"))
</vbx></form>`,
	})

	form := url.Values{"p": {"supersecret123"}}
	req, err := http.NewRequest(http.MethodPost, "/index.html", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := executeRequest(t, site, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("Status = %d, erwartet 500; Body: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "supersecret123") {
		t.Errorf("Antwort enthält das Geheimnis: %q", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "harmlos") {
		t.Errorf("Antwort wurde nicht vollständig verworfen: %q", rec.Body.String())
	}
}

func TestSecureRuntimeBlocksHeadersCookiesAndRedirects(t *testing.T) {
	cases := []struct {
		name string
		code string
		read func(*http.Response) string
	}{
		{
			name: "Header",
			code: `web.SetHeader("X-Test", web.TextBox("p"))
web.Write("ok")`,
			read: func(resp *http.Response) string { return resp.Header.Get("X-Test") },
		},
		{
			name: "Cookie",
			code: `web.SetCookie("c", web.TextBox("p"))
web.Write("ok")`,
			read: func(resp *http.Response) string {
				for _, cookie := range resp.Cookies() {
					if cookie.Name == "c" {
						return cookie.Value
					}
				}
				return ""
			},
		},
		{
			name: "Redirect",
			code: `web.Redirect("/x?p=" & web.TextBox("p"))
web.Write("ok")`,
			read: func(resp *http.Response) string { return resp.Header.Get("Location") },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			site := newSite(t, map[string]string{
				"index.html": "<vbx>\nSecure Dim p = web.Form(\"p\")\n" + tc.code + "\n</vbx>",
			})
			form := url.Values{"p": {"supersecret123"}}
			req, err := http.NewRequest(http.MethodPost, "/index.html", strings.NewReader(form.Encode()))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			rec := executeRequest(t, site, req)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("Status = %d, erwartet 500; Body: %s", rec.Code, rec.Body.String())
			}
			if strings.Contains(tc.read(rec.Result()), "supersecret123") {
				t.Errorf("Antwort enthält das Geheimnis im Kanal %s", tc.name)
			}
			if strings.Contains(rec.Body.String(), "supersecret123") {
				t.Errorf("Antworttext enthält das Geheimnis: %q", rec.Body.String())
			}
		})
	}
}

func TestSecureRuntimeBlocksEncodedForms(t *testing.T) {
	cases := []struct {
		name   string
		code   string
		target string
	}{
		{
			name:   "HTML",
			code:   `web.Write(web.TextBox("name", web.Query("p")))`,
			target: "/?p=" + url.QueryEscape("<b>secret</b>"),
		},
		{
			name:   "URL",
			code:   `web.Write(URLEncode(web.Query("p")))`,
			target: "/?p=" + url.QueryEscape("a b&c"),
		},
		{
			name:   "JSON",
			code:   `#use json` + "\n" + `web.Write(json.ToJSON(web.Query("p")))`,
			target: "/?p=" + url.QueryEscape(`a"b`),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			site := newSite(t, map[string]string{
				"index.html": "<vbx>\nSecure Dim p = web.Query(\"p\")\n" + tc.code + "\n</vbx>",
			})
			rec := request(t, site, http.MethodGet, tc.target, nil)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("Status = %d, erwartet 500; Body: %s", rec.Code, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "secret") || strings.Contains(rec.Body.String(), "a b") {
				t.Errorf("Antwort enthält den Wert: %q", rec.Body.String())
			}
		})
	}
}

func TestSecureRuntimeRequestIsolation(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
Secure Dim p = web.Query("p")
web.Write(web.Query("q"))
</vbx>`,
	})

	rec := request(t, site, http.MethodGet, "/?p=secret-eins&q=secret-eins", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("gleicher Wert in p und q: Status = %d, erwartet 500", rec.Code)
	}

	rec = request(t, site, http.MethodGet, "/?p=secret-zwei&q=secret-eins", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Geheimnis der Voranfrage wirkt nach: Status = %d; Body: %s", rec.Code, rec.Body.String())
	}

	rec = request(t, site, http.MethodGet, "/?p=secret-zwei&q=secret-zwei", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("eigenes Geheimnis in q: Status = %d, erwartet 500", rec.Code)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			own := "parallel-own-" + string(rune('a'+i))
			other := "parallel-other-" + string(rune('a'+(i+1)%8))
			target := "/?p=" + url.QueryEscape(own) + "&q=" + url.QueryEscape(other)
			rec := request(t, site, http.MethodGet, target, nil)
			if rec.Code != http.StatusOK {
				t.Errorf("Anfrage %d: fremdes Geheimnis wurde übernommen: %d %q", i, rec.Code, rec.Body.String())
			}
		}(i)
	}
	wg.Wait()
}

func TestSecureRuntimeAllowsAllowedTransformations(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
#use password
Secure Dim p = web.Form("p")
web.Write(password.Hash(p))
</vbx>`,
	})
	form := url.Values{"p": {"supersecret123"}}
	req, err := http.NewRequest(http.MethodPost, "/index.html", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := executeRequest(t, site, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d; Body: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "supersecret123") {
		t.Errorf("Antwort enthält das Passwort: %q", body)
	}
	if !strings.HasPrefix(body, "$argon2id$") {
		t.Errorf("Antwort enthält keinen Argon2id-Hash: %q", body)
	}
}

func TestSecureRuntimeBlocksPrintOutput(t *testing.T) {
	oldStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	defer func() { os.Stdout = oldStdout }()

	site := newSite(t, map[string]string{
		"index.html": `<vbx>
Secure Dim p = web.Form("p")
Print web.TextBox("p")
web.Write("ok")
</vbx>`,
	})
	form := url.Values{"p": {"supersecret123"}}
	req, err := http.NewRequest(http.MethodPost, "/index.html", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := executeRequest(t, site, req)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	os.Stdout = oldStdout
	printed, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d; Body: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(string(printed), "supersecret123") {
		t.Errorf("Print hat das Geheimnis ausgegeben: %q", string(printed))
	}
	if strings.Contains(rec.Body.String(), "supersecret123") {
		t.Errorf("Antwort enthält das Geheimnis: %q", rec.Body.String())
	}
}

func TestSecureRuntimeRedactsErrorLog(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	site := newSiteWithOptions(t, Options{Logger: logger}, map[string]string{
		"index.html": `<vbx>
#use debug
Secure Dim p = web.Form("p")
Dim echoed = web.TextBox("p")
debug.AssertEquals("erwartet", echoed)
web.Write("ok")
</vbx>`,
	})
	form := url.Values{"p": {"supersecret123"}}
	req, err := http.NewRequest(http.MethodPost, "/index.html", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := executeRequest(t, site, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("Status = %d, erwartet 500; Body: %s", rec.Code, rec.Body.String())
	}
	logged := logBuf.String()
	if strings.Contains(logged, "supersecret123") {
		t.Errorf("Fehlerprotokoll enthält das Geheimnis: %q", logged)
	}
	if !strings.Contains(logged, "[vertraulich]") {
		t.Errorf("Fehlerprotokoll wurde nicht redigiert: %q", logged)
	}
	if strings.Contains(rec.Body.String(), "supersecret123") {
		t.Errorf("Antwort enthält das Geheimnis: %q", rec.Body.String())
	}
}

func TestSecretStoreEncodedFormsAndRedaction(t *testing.T) {
	var store secretStore
	secret := `<b>a b&c"d</b>`
	store.add(secret)

	jsonRaw, err := json.Marshal(secret)
	if err != nil {
		t.Fatal(err)
	}
	forms := []string{
		secret,
		html.EscapeString(secret),
		url.QueryEscape(secret),
		url.PathEscape(secret),
		string(jsonRaw),
		strings.Trim(string(jsonRaw), `"`),
		texttemplate.JSEscapeString(secret),
	}
	for _, form := range forms {
		if !store.contains("vor" + form + "nach") {
			t.Errorf("Form %q wurde nicht erkannt", form)
		}
	}

	redacted, found := store.redact("Fehler mit " + secret + " im Text")
	if !found {
		t.Fatal("redact hat den Wert nicht erkannt")
	}
	if strings.Contains(redacted, secret) {
		t.Errorf("redact hat den Wert nicht entfernt: %q", redacted)
	}
}

func TestSecretStoreShortValues(t *testing.T) {
	var store secretStore
	store.add("abc")
	if !store.contains("abc") {
		t.Fatal("kurzer Wert wurde nicht erkannt")
	}
	if !store.contains("abc\n") {
		t.Fatal("kurzer Wert mit Zeilenumbruch wurde nicht erkannt")
	}
	if !store.contains("  abc  ") {
		t.Fatal("kurzer Wert mit Leerraum wurde nicht erkannt")
	}
	if store.contains("xabcx") {
		t.Fatal("kurzer Wert wurde als Teilstring erkannt")
	}
}

func TestSecretStoreResponseLeak(t *testing.T) {
	var store secretStore
	store.add("supersecret123")

	resp := web.NewResponse()
	resp.WriteString("harmlos")
	if channel := store.responseLeak(resp); channel != "" {
		t.Fatalf("un erwarteter Treffer: %s", channel)
	}

	resp.WriteString(" supersecret123 ")
	if channel := store.responseLeak(resp); channel != "body" {
		t.Fatalf("Body-Treffer = %q", channel)
	}

	resp = web.NewResponse()
	resp.SetHeader("X-Test", "supersecret123")
	if channel := store.responseLeak(resp); channel != "header:X-Test" {
		t.Fatalf("Header-Treffer = %q", channel)
	}

	resp = web.NewResponse()
	resp.AddCookie(web.Cookie{Name: "c", Value: "supersecret123"})
	if channel := store.responseLeak(resp); channel != "cookie:c" {
		t.Fatalf("Cookie-Treffer = %q", channel)
	}
}

func TestSecureOutputWriterBlocksValues(t *testing.T) {
	var store secretStore
	store.add("supersecret123")
	store.add("abc")

	var target bytes.Buffer
	writer := secureOutputWriter{
		target: &target,
		store:  &store,
		logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)),
	}

	if _, err := writer.Write([]byte("harmlos")); err != nil {
		t.Fatal(err)
	}
	if got := target.String(); got != "harmlos" {
		t.Fatalf("harmlose Ausgabe = %q", got)
	}

	if _, err := writer.Write([]byte("x supersecret123 y")); err != nil {
		t.Fatal(err)
	}
	if got := target.String(); got != "harmlos" {
		t.Fatalf("Geheimnis wurde geschrieben: %q", got)
	}

	if _, err := writer.Write([]byte("\x1b[31mabc\x1b[0m")); err != nil {
		t.Fatal(err)
	}
	if got := target.String(); got != "harmlos" {
		t.Fatalf("kurzes Geheimnis wurde geschrieben: %q", got)
	}

	if _, err := writer.Write([]byte("\x1b[31mabc\x1b[0m\n")); err != nil {
		t.Fatal(err)
	}
	if got := target.String(); got != "harmlos" {
		t.Fatalf("kurzes Geheimnis mit Zeilenumbruch wurde geschrieben: %q", got)
	}
}
