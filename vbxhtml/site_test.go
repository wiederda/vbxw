package vbxhtml

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// newSite erzeugt eine Seite über einem temporären Verzeichnis mit den
// angegebenen Dateien.
func newSite(t *testing.T, files map[string]string) *Site {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatalf("Verzeichnis für %s: %v", name, err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatalf("Datei %s: %v", name, err)
		}
	}
	site, err := New(dir, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return site
}

func request(t *testing.T, site *Site, method, target string, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	return rec
}

func TestPageRendersEmbeddedCode(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<!DOCTYPE html>
<html>
<body>
<p>Vorher</p>
<vbx>
    Dim name = web.Query("name", "Welt")
    web.Write("<p>Hallo " & web.Html(name) & "</p>")
</vbx>
<p>Nachher</p>
</body>
</html>
`,
	})
	rec := request(t, site, http.MethodGet, "/?name=%3Cb%3EBob%3C%2Fb%3E", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d, erwartet 200; Body: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"<p>Vorher</p>", "<p>Hallo &lt;b&gt;Bob&lt;/b&gt;</p>", "<p>Nachher</p>"} {
		if !strings.Contains(body, want) {
			t.Errorf("Body enthält %q nicht:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<vbx>") {
		t.Errorf("Codeblock steht noch im Body:\n%s", body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestVariablesAreSharedBetweenBlocks(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>Dim summe = 2 + 3</vbx>-<vbx>web.Write("Summe: " & summe)</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d; Body: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "-Summe: 5" {
		t.Errorf("Body = %q, erwartet %q", got, "-Summe: 5")
	}
}

func TestPageVariablesAreFreshPerRequest(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
Dim zaehler = 0
zaehler = zaehler + 1
web.Write(zaehler)
</vbx>`,
	})
	for i := 0; i < 3; i++ {
		rec := request(t, site, http.MethodGet, "/", nil)
		if got := rec.Body.String(); got != "1" {
			t.Fatalf("Anfrage %d: Body = %q, erwartet %q", i+1, got, "1")
		}
	}
}

func TestNewlinesArePreserved(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": "<pre>eins\nzwei\r\ndrei</pre>",
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if got, want := rec.Body.String(), "<pre>eins\nzwei\r\ndrei</pre>"; got != want {
		t.Errorf("Body = %q, erwartet %q", got, want)
	}
}

func TestRequestDataAndResponse(t *testing.T) {
	site := newSite(t, map[string]string{
		"form.html": `<vbx>
web.SetStatus(201)
web.SetHeader("X-Pfad", web.Path())
web.Write(web.Method() & " " & web.Form("feld") & " " & web.Cookie("c"))
</vbx>`,
	})
	form := url.Values{"feld": {"Wert"}}
	req := httptest.NewRequest(http.MethodPost, "/form.html", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "c", Value: "kuchen"})
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Status = %d, erwartet 201; Body: %s", rec.Code, rec.Body.String())
	}
	if got, want := rec.Body.String(), "POST Wert kuchen"; got != want {
		t.Errorf("Body = %q, erwartet %q", got, want)
	}
	if got := rec.Header().Get("X-Pfad"); got != "/form.html" {
		t.Errorf("X-Pfad = %q", got)
	}
}

func TestFormComponentsInPage(t *testing.T) {
	site := newSite(t, map[string]string{
		"form.html": `<form method="post">
<vbx>
Dim fehler = web.Validate("name", "required,minlen=3", "Name")
If fehler <> "" Then
    web.Write("<p class=""fehler"">" & web.Html(fehler) & "</p>")
End If
web.Write(web.Label("name", "Name"))
web.Write(web.TextBox("name"))
web.Write(web.Button("Senden"))
</vbx>
</form>`,
	})

	rec := request(t, site, http.MethodGet, "/form.html?name=Welt", nil)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("GET-Status = %d; Body: %s", rec.Code, body)
	}
	if !strings.Contains(body, `value="Welt"`) || strings.Contains(body, `class="fehler"`) {
		t.Errorf("GET-Ausgabe = %q", body)
	}

	form := url.Values{"name": {"ab"}}
	req := httptest.NewRequest(http.MethodPost, "/form.html", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	body = rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("POST-Status = %d; Body: %s", rec.Code, body)
	}
	if !strings.Contains(body, "Name muss mindestens 3 Zeichen lang sein.") ||
		!strings.Contains(body, `value="ab"`) {
		t.Errorf("POST-Ausgabe = %q", body)
	}
}

func TestCookieIsSet(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>web.SetCookie("geschmack", "kuchen")</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "geschmack" || cookies[0].Value != "kuchen" {
		t.Fatalf("Cookies = %#v", cookies)
	}
}

func TestHTTPSRequestMarksSessionCookieSecure(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>web.SessionSet("test", "wert")</vbx>`,
	})
	req := httptest.NewRequest(http.MethodGet, "https://example.test/", nil)
	if req.TLS == nil {
		t.Fatal("HTTPS-Testanfrage besitzt keine TLS-Kennzeichnung")
	}
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d, Body: %s", rec.Code, rec.Body.String())
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "VBXSID" {
			if !cookie.Secure {
				t.Error("Session-Cookie einer HTTPS-Anfrage ist nicht Secure")
			}
			return
		}
	}
	t.Fatal("Session-Cookie fehlt")
}

func TestRedirectFromPage(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>web.Redirect("/ziel", 303)</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("Status = %d, erwartet 303", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "/ziel" {
		t.Errorf("Location = %q", got)
	}
}

func TestCompileErrorReturns500(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
If Then
</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("Status = %d, erwartet 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "If Then") {
		t.Errorf("Fehlerantwort enthält interne Details: %q", rec.Body.String())
	}
}

func TestRuntimeErrorReturns500(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>Dim x = 1 / 0</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("Status = %d, erwartet 500; Body: %s", rec.Code, rec.Body.String())
	}
}

func TestUnclosedBlockReturns500(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>web.Write("x")`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("Status = %d, erwartet 500", rec.Code)
	}
}

func TestNestedBlockIsRejected(t *testing.T) {
	if _, err := splitPage(`<vbx><vbx>x</vbx></vbx>`); err == nil {
		t.Fatal("verschachteltes <vbx> wurde akzeptiert")
	}
}

func TestStrayClosingTagIsRejected(t *testing.T) {
	if _, err := splitPage(`</vbx>`); err == nil {
		t.Fatal("</vbx> ohne <vbx> wurde akzeptiert")
	}
}

func TestAPIModuleIsRejected(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
#use api
web.Write("x")
</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("Status = %d, erwartet 500", rec.Code)
	}
}

func TestUseDirectiveEnablesModule(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
#use math
web.Write(math.Round(2.6))
</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d; Body: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "3" {
		t.Errorf("Body = %q, erwartet %q", got, "3")
	}
}

func TestStaticFilesAreServedUnprocessed(t *testing.T) {
	site := newSite(t, map[string]string{
		"style.css": "body { color: red; }",
		"daten.txt": `<vbx>web.Write("darf nicht laufen")</vbx>`,
		"script.js": "console.log(1);",
	})
	css := request(t, site, http.MethodGet, "/style.css", nil)
	if css.Code != http.StatusOK || css.Body.String() != "body { color: red; }" {
		t.Errorf("CSS: Status %d, Body %q", css.Code, css.Body.String())
	}
	if ct := css.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
		t.Errorf("CSS Content-Type = %q", ct)
	}
	txt := request(t, site, http.MethodGet, "/daten.txt", nil)
	if got, want := txt.Body.String(), `<vbx>web.Write("darf nicht laufen")</vbx>`; got != want {
		t.Errorf("TXT wurde verarbeitet: %q", got)
	}
}

func TestMissingDotfileAndEscapeAreNotFound(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html":      "start",
		".geheim":         "geheim",
		"unter/tief.html": "tief",
	})
	for _, target := range []string{"/fehlt.html", "/.geheim", "/unter/../../geheim"} {
		if rec := request(t, site, http.MethodGet, target, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: Status = %d, erwartet 404", target, rec.Code)
		}
	}
}

func TestSymlinkEscapeIsNotFound(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "aussen.html")
	if err := os.WriteFile(outside, []byte(`<vbx>web.Write("geheim")</vbx>`), 0o644); err != nil {
		t.Fatal(err)
	}
	site := newSite(t, map[string]string{"index.html": "start"})
	link := filepath.Join(site.Root(), "verknuepfung.html")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("Symbolische Verknüpfungen nicht verfügbar: %v", err)
	}
	rec := request(t, site, http.MethodGet, "/verknuepfung.html", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("Status = %d, erwartet 404; Body: %q", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "geheim") {
		t.Errorf("Symlink-Ausbruch wurde ausgeliefert")
	}
}

func TestDirectoryUsesIndexPage(t *testing.T) {
	site := newSite(t, map[string]string{
		"unter/index.html": `<vbx>web.Write("unter")</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/unter/", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "unter" {
		t.Fatalf("Status = %d, Body = %q", rec.Code, rec.Body.String())
	}
}

func TestIncludePartialSharesVariables(t *testing.T) {
	site := newSite(t, map[string]string{
		"partials/header.html": `<header>
<vbx>Dim titel = "Start"</vbx>
<h1><vbx>web.Write(web.Html(titel))</vbx></h1>
</header>`,
		"index.html": `<!-- vbx:include partials/header.html -->
<main><vbx>web.Write(titel & "!")</vbx></main>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d; Body: %s", rec.Code, rec.Body.String())
	}
	want := "<header>\n\n<h1>Start</h1>\n</header>\n<main>Start!</main>"
	if got := rec.Body.String(); got != want {
		t.Errorf("Body = %q, erwartet %q", got, want)
	}
}

func TestIncludeComponentSub(t *testing.T) {
	site := newSite(t, map[string]string{
		"partials/karte.html": `<vbx>
Sub Karte(titel, text)
    web.Write("<div class=""karte""><h2>" & web.Html(titel) & "</h2><p>" & web.Html(text) & "</p></div>")
End Sub
</vbx>`,
		"index.html": `<!-- vbx:include partials/karte.html -->
<vbx>Karte("Hallo", "<b>Welt</b>")</vbx>`,
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d; Body: %s", rec.Code, rec.Body.String())
	}
	want := "\n" + `<div class="karte"><h2>Hallo</h2><p>&lt;b&gt;Welt&lt;/b&gt;</p></div>`
	if got := rec.Body.String(); got != want {
		t.Errorf("Body = %q, erwartet %q", got, want)
	}
}

func TestNestedIncludes(t *testing.T) {
	site := newSite(t, map[string]string{
		"partials/aussen.html": "A\n<!-- vbx:include innen.html -->\nE",
		"partials/innen.html":  `<vbx>web.Write("I")</vbx>`,
		"index.html":           "<!-- vbx:include partials/aussen.html -->\nZ",
	})
	rec := request(t, site, http.MethodGet, "/", nil)
	if got, want := rec.Body.String(), "A\nI\nE\nZ"; got != want {
		t.Errorf("Body = %q, erwartet %q", got, want)
	}
}

func TestIncludeChangeIsPickedUp(t *testing.T) {
	site := newSite(t, map[string]string{
		"partials/teil.html": "alt",
		"index.html":         "<!-- vbx:include partials/teil.html -->",
	})
	if got := request(t, site, http.MethodGet, "/", nil).Body.String(); got != "alt" {
		t.Fatalf("erste Antwort = %q", got)
	}
	file := filepath.Join(site.Root(), "partials", "teil.html")
	if err := os.WriteFile(file, []byte("neu!"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(file, future, future); err != nil {
		t.Fatal(err)
	}
	if got := request(t, site, http.MethodGet, "/", nil).Body.String(); got != "neu!" {
		t.Errorf("Antwort nach Änderung = %q, erwartet %q", got, "neu!")
	}
}

func TestMissingIncludeIsPickedUp(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": "<!-- vbx:include partials/teil.html -->",
	})
	if rec := request(t, site, http.MethodGet, "/", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("Status ohne Partial = %d, erwartet 500", rec.Code)
	}
	if err := os.MkdirAll(filepath.Join(site.Root(), "partials"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site.Root(), "partials", "teil.html"), []byte("da"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "da" {
		t.Fatalf("Status = %d, Body = %q, erwartet 200 %q", rec.Code, rec.Body.String(), "da")
	}
}

func TestIncludeEscapeAndDotfileAreRejected(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html":          "<!-- vbx:include ../aussen.html -->",
		"versteckt.html":      "<!-- vbx:include .geheim.html -->",
		".geheim.html":        "geheim",
		"falsche-endung.html": "<!-- vbx:include daten.txt -->",
		"partials/daten.txt":  "text",
	})
	for _, target := range []string{"/", "/versteckt.html", "/falsche-endung.html"} {
		if rec := request(t, site, http.MethodGet, target, nil); rec.Code != http.StatusInternalServerError {
			t.Errorf("%s: Status = %d, erwartet 500", target, rec.Code)
		}
	}
}

func TestPostOnStaticFileIsRejected(t *testing.T) {
	site := newSite(t, map[string]string{"style.css": "x"})
	rec := request(t, site, http.MethodPost, "/style.css", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("Status = %d, erwartet 405", rec.Code)
	}
	if got := rec.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("Allow = %q", got)
	}
}

func TestHeadHasContentLengthWithoutBody(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>web.Write("Hallo")</vbx>`,
	})
	get := request(t, site, http.MethodGet, "/", nil)
	head := request(t, site, http.MethodHead, "/", nil)
	if head.Code != http.StatusOK {
		t.Fatalf("HEAD-Status = %d", head.Code)
	}
	if head.Body.Len() != 0 {
		t.Errorf("HEAD lieferte einen Body: %q", head.Body.String())
	}
	if got, want := head.Header().Get("Content-Length"), strconv.Itoa(len(get.Body.String())); got != want {
		t.Errorf("Content-Length = %q, erwartet %q", got, want)
	}
}

func TestEmptyPage(t *testing.T) {
	site := newSite(t, map[string]string{"leer.html": ""})
	rec := request(t, site, http.MethodGet, "/leer.html", nil)
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("Status = %d, Body = %q", rec.Code, rec.Body.String())
	}
}

func TestChangedPageIsRecompiled(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>web.Write("alt")</vbx>`,
	})
	if got := request(t, site, http.MethodGet, "/", nil).Body.String(); got != "alt" {
		t.Fatalf("erste Antwort = %q", got)
	}
	file := filepath.Join(site.Root(), "index.html")
	if err := os.WriteFile(file, []byte(`<vbx>web.Write("neu")</vbx>`), 0o644); err != nil {
		t.Fatal(err)
	}
	// mtime kann bei grober Dateisystemauflösung gleich bleiben.
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(file, future, future); err != nil {
		t.Fatal(err)
	}
	if got := request(t, site, http.MethodGet, "/", nil).Body.String(); got != "neu" {
		t.Errorf("Antwort nach Änderung = %q, erwartet %q", got, "neu")
	}
}

func TestConcurrentRequests(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>web.Write("Q=" & web.Query("q"))</vbx>`,
	})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			want := "Q=" + strconv.Itoa(i)
			for j := 0; j < 5; j++ {
				rec := request(t, site, http.MethodGet, "/?q="+strconv.Itoa(i), nil)
				if rec.Code != http.StatusOK || rec.Body.String() != want {
					t.Errorf("Antwort = %d %q, erwartet 200 %q", rec.Code, rec.Body.String(), want)
					return
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestBodyLimit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(`ok`), 0o644); err != nil {
		t.Fatal(err)
	}
	site, err := New(dir, Options{MaxBodyBytes: 4})
	if err != nil {
		t.Fatal(err)
	}
	rec := request(t, site, http.MethodPost, "/", strings.NewReader("zu groß"))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("Status = %d, erwartet 413", rec.Code)
	}
}

type failingBodyReader struct{}

func (failingBodyReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestUnreadableHTTPBodyReturnsBadRequest(t *testing.T) {
	site := newSite(t, map[string]string{"index.html": "ok"})
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Body = io.NopCloser(failingBodyReader{})
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("Status = %d, erwartet 400", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "UnexpectedEOF") {
		t.Errorf("Fehlerdetails wurden ausgegeben: %q", rec.Body.String())
	}
}
