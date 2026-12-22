package vbxhtml

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFragmentRequest(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<h1>Start</h1>
<!-- vbx:fragment liste -->
<ul>
<vbx>
For i = 1 To 3
    web.Write("<li>" & i & "</li>")
Next
</vbx>
</ul>
<!-- /vbx:fragment -->
<p>Ende</p>`,
	})

	full := request(t, site, http.MethodGet, "/", nil)
	if full.Code != http.StatusOK {
		t.Fatalf("voller Status = %d", full.Code)
	}
	body := full.Body.String()
	if !strings.Contains(body, "<h1>Start</h1>") || !strings.Contains(body, "<p>Ende</p>") {
		t.Errorf("volle Seite unvollständig: %q", body)
	}
	if strings.Contains(body, "vbx:fragment") {
		t.Errorf("Fragment-Markierung in der Ausgabe: %q", body)
	}

	fragment := request(t, site, http.MethodGet, "/?vbx-fragment=liste", nil)
	if fragment.Code != http.StatusOK {
		t.Fatalf("Fragment-Status = %d; Body: %s", fragment.Code, fragment.Body.String())
	}
	part := fragment.Body.String()
	if !strings.Contains(part, "<li>1</li>") || !strings.Contains(part, "<li>3</li>") {
		t.Errorf("Fragment unvollständig: %q", part)
	}
	if strings.Contains(part, "<h1>") || strings.Contains(part, "<p>Ende</p>") {
		t.Errorf("Fragment enthält HTML außerhalb: %q", part)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-VBX-Fragment", "liste")
	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<li>2</li>") {
		t.Errorf("Fragment per Header: Status %d, Body %q", rec.Code, rec.Body.String())
	}

	if rec := request(t, site, http.MethodGet, "/?vbx-fragment=fehlt", nil); rec.Code != http.StatusNotFound {
		t.Errorf("unbekanntes Fragment = %d, erwartet 404", rec.Code)
	}
}

func TestFragmentUsesRequestDataAndEvent(t *testing.T) {
	site := newSite(t, map[string]string{
		"index.html": `<h1>Seite</h1>
<!-- vbx:fragment antwort -->
<vbx>
If web.IsEvent("submit") Then
    web.Write("<p>gesendet an " & web.Html(web.Query("name", "?")) & "</p>")
Else
    web.Write("<p>bereit</p>")
End If
</vbx>
<!-- /vbx:fragment -->`,
	})

	rec := request(t, site, http.MethodGet, "/?vbx-fragment=antwort", nil)
	if got := rec.Body.String(); !strings.Contains(got, "bereit") {
		t.Errorf("Fragment ohne Ereignis = %q", got)
	}

	req := httptest.NewRequest(http.MethodPost, "/?vbx-fragment=antwort&name=World", strings.NewReader("event=submit"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	rec = httptest.NewRecorder()
	site.ServeHTTP(rec, req)
	got := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(got, "gesendet an World") {
		t.Errorf("Fragment mit Ereignis: Status %d, Body %q", rec.Code, got)
	}
	if strings.Contains(got, "<h1>") {
		t.Errorf("Fragment enthält die ganze Seite: %q", got)
	}
}

func TestFragmentMarkersAreValidated(t *testing.T) {
	cases := map[string]string{
		"unclosed": "<p>x</p>\n<!-- vbx:fragment a -->\n<p>y</p>",
		"nested":   "<!-- vbx:fragment a -->\n<!-- vbx:fragment b -->\n<!-- /vbx:fragment -->\n<!-- /vbx:fragment -->",
		"doppelt":  "<!-- vbx:fragment a -->\n<!-- /vbx:fragment -->\n<!-- vbx:fragment a -->\n<!-- /vbx:fragment -->",
		"close":    "<p>x</p>\n<!-- /vbx:fragment -->",
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			site := newSite(t, map[string]string{"index.html": src})
			if rec := request(t, site, http.MethodGet, "/", nil); rec.Code != http.StatusInternalServerError {
				t.Errorf("Status = %d, erwartet 500", rec.Code)
			}
		})
	}
}
