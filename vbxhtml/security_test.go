package vbxhtml

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func newSiteWithOptions(t *testing.T, opts Options, files map[string]string) *Site {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("Verzeichnis für %s: %v", name, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("Datei %s: %v", name, err)
		}
	}
	site, err := New(dir, opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return site
}

func TestRequireCSRF(t *testing.T) {
	site := newSiteWithOptions(t, Options{RequireCSRF: true}, map[string]string{
		"index.html": `<form method="post"><vbx>web.Write(web.CSRFField())</vbx><button>Senden</button></form>`,
	})

	get := request(t, site, http.MethodGet, "/", nil)
	if get.Code != http.StatusOK {
		t.Fatalf("GET-Status = %d", get.Code)
	}
	match := regexp.MustCompile(`name="_csrf" value="([0-9a-f]+)"`).FindStringSubmatch(get.Body.String())
	if match == nil {
		t.Fatalf("kein CSRF-Feld in %q", get.Body.String())
	}
	token := match[1]

	cookies := get.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("GET hat kein Session-Cookie gesetzt")
	}

	form := url.Values{"_csrf": {token}}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("POST mit Token = %d, erwartet 200; Body: %s", rec.Code, rec.Body.String())
	}

	without := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("a=1"))
	without.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		without.AddCookie(c)
	}
	rec = httptest.NewRecorder()
	site.ServeHTTP(rec, without)
	if rec.Code != http.StatusForbidden {
		t.Errorf("POST ohne Token = %d, erwartet 403", rec.Code)
	}

	if rec := request(t, site, http.MethodGet, "/", nil); rec.Code != http.StatusOK {
		t.Errorf("GET ohne Token = %d", rec.Code)
	}
}

// csrfGet lädt eine Seite und liefert Token, Session-Cookies und den
// Antworttext. Die Seite muss ein Feld aus web.CSRFField() enthalten.
func csrfGet(t *testing.T, site *Site, target string, cookies ...*http.Cookie) (string, []*http.Cookie, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d; Body: %s", target, rec.Code, rec.Body.String())
	}
	match := regexp.MustCompile(`name="_csrf" value="([0-9a-f]+)"`).FindStringSubmatch(rec.Body.String())
	if match == nil {
		t.Fatalf("kein CSRF-Feld in %q", rec.Body.String())
	}
	return match[1], rec.Result().Cookies(), rec.Body.String()
}

func csrfPost(t *testing.T, site *Site, target string, values url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	return rec
}

func TestRequireCSRFRejectsUnsafeMethodsWithoutToken(t *testing.T) {
	site := newSiteWithOptions(t, Options{RequireCSRF: true}, map[string]string{
		"index.html": `<vbx>web.Write("ok")</vbx>`,
	})

	for _, method := range []string{http.MethodGet, http.MethodHead, http.MethodOptions} {
		req := httptest.NewRequest(method, "/", nil)
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s ohne Token = %d, erwartet 200", method, rec.Code)
		}
	}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		req := httptest.NewRequest(method, "/", strings.NewReader("a=1"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s ohne Token = %d, erwartet 403", method, rec.Code)
		}
	}
}

func TestRequireCSRFBindsTokenToSession(t *testing.T) {
	site := newSiteWithOptions(t, Options{RequireCSRF: true}, map[string]string{
		"index.html": `<form method="post"><vbx>web.Write(web.CSRFField())</vbx><button>Senden</button></form>`,
	})

	tokenA, cookiesA, _ := csrfGet(t, site, "/")
	tokenB, cookiesB, _ := csrfGet(t, site, "/")
	if tokenA == tokenB {
		t.Fatal("verschiedene Sessions besitzen dasselbe CSRF-Token")
	}

	cases := []struct {
		name    string
		target  string
		values  url.Values
		cookies []*http.Cookie
		want    int
	}{
		{name: "gültiger Token", target: "/", values: url.Values{"_csrf": {tokenA}}, cookies: cookiesA, want: http.StatusOK},
		{name: "zweiter POST mit demselben Token", target: "/", values: url.Values{"_csrf": {tokenA}}, cookies: cookiesA, want: http.StatusOK},
		{name: "Token einer anderen Session", target: "/", values: url.Values{"_csrf": {tokenA}}, cookies: cookiesB, want: http.StatusForbidden},
		{name: "ungültiger Token", target: "/", values: url.Values{"_csrf": {"ungueltig"}}, cookies: cookiesB, want: http.StatusForbidden},
		{name: "Token nur im Query-String", target: "/?_csrf=" + url.QueryEscape(tokenB), values: url.Values{}, cookies: cookiesB, want: http.StatusForbidden},
		{name: "gültiger Token ohne Session-Cookie", target: "/", values: url.Values{"_csrf": {tokenB}}, cookies: nil, want: http.StatusForbidden},
		{name: "gültiger Token der eigenen Session", target: "/", values: url.Values{"_csrf": {tokenB}}, cookies: cookiesB, want: http.StatusOK},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := csrfPost(t, site, tc.target, tc.values, tc.cookies)
			if rec.Code != tc.want {
				t.Errorf("Status = %d, erwartet %d; Body: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestRequireCSRFDoesNotRunPageOnRejection(t *testing.T) {
	site := newSiteWithOptions(t, Options{RequireCSRF: true}, map[string]string{
		"index.html": `<vbx>web.Write(web.CSRFField())</vbx>
<vbx>
#use math
Dim n = math.Val(web.SessionGet("zaehler", "0")) + 1
web.SessionSet("zaehler", n)
web.Write("zaehler=" & n)
</vbx>`,
	})

	_, cookies, body := csrfGet(t, site, "/")
	if !strings.Contains(body, "zaehler=1") {
		t.Fatalf("erster GET = %q", body)
	}

	rec := csrfPost(t, site, "/", url.Values{}, cookies)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST ohne Token = %d, erwartet 403", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "zaehler=") {
		t.Errorf("abgelehnter POST hat die Seite ausgeführt: %q", rec.Body.String())
	}

	_, _, body = csrfGet(t, site, "/", cookies...)
	if !strings.Contains(body, "zaehler=2") {
		t.Errorf("abgelehnter POST hat Session-Daten verändert: %q", body)
	}
}

func TestRequireCSRFDisabledKeepsPreviousBehavior(t *testing.T) {
	site := newSiteWithOptions(t, Options{}, map[string]string{
		"index.html": `<vbx>web.Write("ok")</vbx>`,
	})

	rec := csrfPost(t, site, "/", url.Values{}, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "ok") {
		t.Errorf("POST ohne Token bei deaktiviertem CSRF = %d, Body: %s", rec.Code, rec.Body.String())
	}
}

func TestCSRFFieldIsSharedWithinSession(t *testing.T) {
	site := newSiteWithOptions(t, Options{RequireCSRF: true}, map[string]string{
		"index.html": `<form method="post"><vbx>web.Write(web.CSRFField())</vbx></form>
<form method="post"><vbx>web.Write(web.CSRFField())</vbx></form>`,
	})

	rec := request(t, site, http.MethodGet, "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d", rec.Code)
	}
	matches := regexp.MustCompile(`name="_csrf" value="([0-9a-f]+)"`).FindAllStringSubmatch(rec.Body.String(), -1)
	if len(matches) != 2 {
		t.Fatalf("CSRF-Felder = %d, erwartet 2; Body: %s", len(matches), rec.Body.String())
	}
	if matches[0][1] != matches[1][1] {
		t.Error("Formulare derselben Session besitzen verschiedene CSRF-Tokens")
	}

	cookies := rec.Result().Cookies()
	for i := 0; i < 2; i++ {
		post := csrfPost(t, site, "/", url.Values{"_csrf": {matches[0][1]}}, cookies)
		if post.Code != http.StatusOK {
			t.Errorf("POST %d = %d; Body: %s", i+1, post.Code, post.Body.String())
		}
	}
}

func TestUploadPage(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
#use map
Dim datei = web.Upload("datei")
If IsNothing(datei) Then
    web.Write("keine Datei")
Else
    web.Write(web.Html(map.Get(datei, "filename")) & ":" & map.Get(datei, "size"))
End If
</vbx>`,
	})

	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("datei", "notiz.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, "Hallo"); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Status = %d; Body: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); !strings.Contains(got, "notiz.txt:5") {
		t.Errorf("Upload-Ausgabe = %q", got)
	}

	if rec := request(t, site, http.MethodGet, "/", nil); !strings.Contains(rec.Body.String(), "keine Datei") {
		t.Errorf("GET ohne Upload = %q", rec.Body.String())
	}
}
