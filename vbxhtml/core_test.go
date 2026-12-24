package vbxhtml

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vbxw/web"
)

func coreRequest(method, path, rawQuery string) *web.Request {
	req := web.NewRequest()
	req.Method = method
	req.Path = path
	req.RawQuery = rawQuery
	return req
}

func TestHandleProcessesQueryAndFormWithoutHTTPServer(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>web.Write(web.Query("q") & "/" & web.Form("f"))</vbx>`,
	})
	req := coreRequest(http.MethodPost, "/", "q=query")
	req.Headers["Content-Type"] = []string{"application/x-www-form-urlencoded"}
	req.Body = []byte(url.Values{"f": {"form"}}.Encode())

	resp, err := site.Handle(req)
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusOK || resp.Body() != "query/form" {
		t.Fatalf("Response = %d %q, erwartet 200 %q", resp.Status(), resp.Body(), "query/form")
	}
}

func TestHandleMaintainsSessionAcrossRequests(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
If web.SessionGet("count", "") = "" Then
    web.SessionSet("count", "1")
Else
    web.SessionSet("count", "2")
End If
web.Write(web.SessionGet("count"))
</vbx>`,
	})
	first, err := site.Handle(coreRequest(http.MethodGet, "/", ""))
	if err != nil {
		t.Fatalf("erste Handle-Anfrage: %v", err)
	}
	cookies := first.Cookies()
	if first.Body() != "1" || len(cookies) == 0 {
		t.Fatalf("erste Antwort = %q, Cookies = %#v", first.Body(), cookies)
	}
	secondReq := coreRequest(http.MethodGet, "/", "")
	secondReq.Cookies[web.SessionCookieName] = cookies[0].Value
	second, err := site.Handle(secondReq)
	if err != nil {
		t.Fatalf("zweite Handle-Anfrage: %v", err)
	}
	if second.Body() != "2" {
		t.Fatalf("zweite Antwort = %q, erwartet Sessionfortsetzung", second.Body())
	}
}

func TestHandleChecksCSRF(t *testing.T) {
	site := newSiteWithOptions(t, Options{RequireCSRF: true}, map[string]string{
		"index.html": `<vbx>web.Write("ausgeführt")</vbx>`,
	})
	req := coreRequest(http.MethodPost, "/", "")
	req.Headers["Content-Type"] = []string{"application/x-www-form-urlencoded"}
	req.Body = []byte("feld=wert")
	resp, err := site.Handle(req)
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusForbidden || strings.Contains(resp.Body(), "ausgeführt") {
		t.Fatalf("CSRF-Antwort = %d %q", resp.Status(), resp.Body())
	}
}

func TestHandleBlocksSecureDimOutput(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<vbx>
Secure Dim geheim = web.Query("secret")
web.Write(geheim)
</vbx>`,
	})
	resp, err := site.Handle(coreRequest(http.MethodGet, "/", "secret=geheimnis-123"))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusInternalServerError || strings.Contains(resp.Body(), "geheimnis-123") {
		t.Fatalf("Secure-Dim-Antwort = %d %q", resp.Status(), resp.Body())
	}
}

func TestHandleReturnsSafeErrorsAndEnforcesBodyLimit(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	site, err := New(dir, Options{MaxBodyBytes: 4})
	if err != nil {
		t.Fatal(err)
	}
	tooLarge := coreRequest(http.MethodPost, "/", "")
	tooLarge.Body = []byte("zu groß")
	resp, err := site.Handle(tooLarge)
	if err != nil {
		t.Fatalf("Handle für zu großen Body: %v", err)
	}
	if resp.Status() != http.StatusRequestEntityTooLarge || resp.Header("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(resp.Body(), "413") {
		t.Fatalf("Bodylimit-Antwort = %d %q", resp.Status(), resp.Body())
	}

	badQuery := coreRequest(http.MethodGet, "/", "x=%zz")
	resp, err = site.Handle(badQuery)
	if err != nil {
		t.Fatalf("Handle für ungültige Query: %v", err)
	}
	if resp.Status() != http.StatusBadRequest || resp.Header("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(resp.Body(), "400") {
		t.Fatalf("Fehlerantwort = %d %q", resp.Status(), resp.Body())
	}
}

func TestHandleMissingPageReturnsNotFound(t *testing.T) {
	site := newSite(t, map[string]string{"index.html": "start"})
	resp, err := site.Handle(coreRequest(http.MethodGet, "/fehlt.html", ""))
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if resp.Status() != http.StatusNotFound {
		t.Fatalf("Status = %d, erwartet 404", resp.Status())
	}
}
