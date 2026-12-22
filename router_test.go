package vbxw

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouterParamsAndCatchAll(t *testing.T) {
	router := NewRouter()
	router.Get("/benutzer/:id", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "id="+Param(r, "id"))
	}))
	router.Get("/dateien/*pfad", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "pfad="+Param(r, "pfad"))
	}))
	router.Get("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "wurzel")
	}))

	cases := map[string]string{
		"/benutzer/42":       "id=42",
		"/dateien/a/b/c.txt": "pfad=a/b/c.txt",
		"/":                  "wurzel",
	}
	for target, want := range cases {
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
		if recorder.Code != http.StatusOK {
			t.Errorf("%s: Status = %d", target, recorder.Code)
		}
		if got := recorder.Body.String(); got != want {
			t.Errorf("%s: Body = %q, erwartet %q", target, got, want)
		}
	}
}

func TestRouterMethodNotAllowed(t *testing.T) {
	router := NewRouter()
	router.Get("/nur-get", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/nur-get", nil))

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("Status = %d, erwartet 405", recorder.Code)
	}
	allow := recorder.Header().Get("Allow")
	if !strings.Contains(allow, http.MethodGet) || !strings.Contains(allow, http.MethodHead) {
		t.Errorf("Allow = %q, erwartet GET und HEAD", allow)
	}
}

func TestRouterHeadFallsBackToGet(t *testing.T) {
	called := false
	router := NewRouter()
	router.Get("/seite", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodHead, "/seite", nil))

	if !called {
		t.Error("GET-Handler wurde für HEAD nicht aufgerufen")
	}
	if recorder.Code != http.StatusOK {
		t.Errorf("Status = %d", recorder.Code)
	}
}

func TestRouterOptionsOnKnownPath(t *testing.T) {
	router := NewRouter()
	router.Get("/seite", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodOptions, "/seite", nil))

	if recorder.Code != http.StatusNoContent {
		t.Errorf("Status = %d, erwartet 204", recorder.Code)
	}
	if allow := recorder.Header().Get("Allow"); allow == "" {
		t.Error("Allow-Header fehlt")
	}
}

func TestRouterNotFound(t *testing.T) {
	router := NewRouter()
	router.NotFound(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "eigene 404")
	}))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/fehlt", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("Status = %d", recorder.Code)
	}
	if recorder.Body.String() != "eigene 404" {
		t.Errorf("Body = %q", recorder.Body.String())
	}
}

func TestRouterEncodedSlashStaysInSegment(t *testing.T) {
	router := NewRouter()
	router.Get("/wert/:name", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, Param(r, "name"))
	}))

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/wert/a%2Fb", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("Status = %d", recorder.Code)
	}
	if got := recorder.Body.String(); got != "a/b" {
		t.Errorf("Param = %q, erwartet %q", got, "a/b")
	}
}

func TestRouterInvalidPatternPanics(t *testing.T) {
	cases := []string{"ohne-schraegstrich", "/a//b", "/a/:id/*rest/x"}
	for _, pattern := range cases {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Muster %q wurde ohne Panik akzeptiert", pattern)
				}
			}()
			NewRouter().Get(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		}()
	}
}
