package vbxhtml

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vbxw/ssrf"
)

// allowTestTarget gibt genau den lokalen httptest-Upstream für die SSRF-
// Allowlist frei.
func allowTestTarget(t *testing.T, rawURL string) *ssrf.Config {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("Upstream-URL %q: %v", rawURL, err)
	}
	return &ssrf.Config{
		Enabled: true,
		Allow:   []string{net.JoinHostPort(u.Hostname(), u.Port())},
	}
}

// TestSlowNetCallDoesNotBlockOtherRequests prüft das Abnahmekriterium: Ein
// langsamer net-Aufruf in einer Anfrage darf andere Seitenanfragen nicht
// blockieren.
func TestSlowNetCallDoesNotBlockOtherRequests(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseSlow := func() { once.Do(func() { close(release) }) }
	defer releaseSlow()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(started)
			<-release
			_, _ = io.WriteString(w, "langsam")
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, Options{SSRF: allowTestTarget(t, upstream.URL)}, map[string]string{
		"slow.html": fmt.Sprintf(`<vbx>
#use net
Dim antwort = net.Get("%s/slow")
web.Write(web.Query("tag") & ":" & antwort)
</vbx>`, upstream.URL),
		"fast.html": `<vbx>web.Write("schnell:" & web.Query("tag"))</vbx>`,
	})

	type result struct {
		status int
		body   string
	}
	slowDone := make(chan result, 1)
	go func() {
		req := coreRequest(http.MethodGet, "/slow.html", "tag=langsam")
		resp, err := site.Handle(req)
		if err != nil {
			slowDone <- result{status: 0, body: err.Error()}
			return
		}
		slowDone <- result{status: resp.Status(), body: resp.Body()}
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("langsamer net-Aufruf wurde nicht gestartet")
	}

	fastDone := make(chan result, 1)
	go func() {
		req := coreRequest(http.MethodGet, "/fast.html", "tag=schnell")
		resp, err := site.Handle(req)
		if err != nil {
			fastDone <- result{status: 0, body: err.Error()}
			return
		}
		fastDone <- result{status: resp.Status(), body: resp.Body()}
	}()

	select {
	case got := <-fastDone:
		if got.status != http.StatusOK || got.body != "schnell:schnell" {
			releaseSlow()
			t.Fatalf("schnelle Anfrage = %d %q, erwartet 200 %q", got.status, got.body, "schnell:schnell")
		}
	case <-time.After(2 * time.Second):
		releaseSlow()
		t.Fatal("schnelle Anfrage wurde durch den langsamen net-Aufruf blockiert")
	}

	releaseSlow()
	select {
	case got := <-slowDone:
		if got.status != http.StatusOK || got.body != "langsam:langsam" {
			t.Fatalf("langsame Anfrage = %d %q, erwartet 200 %q", got.status, got.body, "langsam:langsam")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("langsame Anfrage wurde nicht beendet")
	}
}

// TestParallelRequestsIsolatePageState prüft, dass gleichzeitig laufende
// Anfragen eigene VM-Zustände und Seitenvariablen besitzen, auch wenn sie
// während eines langsamen Netzaufrufs überlappen.
func TestParallelRequestsIsolatePageState(t *testing.T) {
	const clients = 4
	arrived := make(chan struct{}, clients)
	release := make(chan struct{})

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		<-release
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, Options{SSRF: allowTestTarget(t, upstream.URL)}, map[string]string{
		"index.html": fmt.Sprintf(`<vbx>
#use net
Dim lokal = web.Query("tag")
lokal = lokal & "-" & web.Query("tag")
Dim antwort = net.Get("%s/")
web.Write(lokal & ":" & antwort)
</vbx>`, upstream.URL),
	})

	type result struct {
		status int
		body   string
	}
	done := make(chan result, clients)
	for i := 0; i < clients; i++ {
		i := i
		go func() {
			req := coreRequest(http.MethodGet, "/", "tag=client"+fmt.Sprint(i))
			resp, err := site.Handle(req)
			if err != nil {
				done <- result{status: 0, body: err.Error()}
				return
			}
			done <- result{status: resp.Status(), body: resp.Body()}
		}()
	}
	for i := 0; i < clients; i++ {
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatal("nicht alle Anfragen liefen gleichzeitig")
		}
	}
	close(release)
	expected := make(map[string]bool, clients)
	for i := 0; i < clients; i++ {
		expected[fmt.Sprintf("client%d-client%d:ok", i, i)] = true
	}
	for i := 0; i < clients; i++ {
		select {
		case got := <-done:
			if got.status != http.StatusOK {
				t.Fatalf("Status = %d, Body %q", got.status, got.body)
			}
			if !expected[got.body] {
				t.Errorf("unerwartete oder doppelte Antwort %q", got.body)
			}
			delete(expected, got.body)
		case <-time.After(5 * time.Second):
			t.Fatal("Anfrage wurde nicht beendet")
		}
	}
	if len(expected) != 0 {
		t.Errorf("fehlende Antworten: %v", expected)
	}
}

// TestRequestConcurrencyLimit prüft, dass höchstens MaxConcurrent Anfragen
// gleichzeitig ausgeführt werden und weitere Anfragen auf einen Platz warten.
func TestRequestConcurrencyLimit(t *testing.T) {
	for _, limit := range []int{1, 2} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			var active atomic.Int32
			var maxActive atomic.Int32
			started := make(chan struct{}, limit+1)
			release := make(chan struct{})

			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				cur := active.Add(1)
				for {
					old := maxActive.Load()
					if cur <= old || maxActive.CompareAndSwap(old, cur) {
						break
					}
				}
				started <- struct{}{}
				<-release
				active.Add(-1)
				_, _ = io.WriteString(w, "fertig")
			}))
			defer upstream.Close()

			site := newSiteWithOptions(t, Options{MaxConcurrent: limit, SSRF: allowTestTarget(t, upstream.URL)}, map[string]string{
				"index.html": fmt.Sprintf(`<vbx>
#use net
web.Write(net.Get("%s/"))
</vbx>`, upstream.URL),
			})

			done := make(chan string, limit+1)
			run := func() {
				req := coreRequest(http.MethodGet, "/", "")
				resp, err := site.Handle(req)
				if err != nil {
					done <- err.Error()
					return
				}
				done <- resp.Body()
			}

			var wg sync.WaitGroup
			for i := 0; i < limit; i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					run()
				}()
			}
			for i := 0; i < limit; i++ {
				select {
				case <-started:
				case <-time.After(5 * time.Second):
					close(release)
					t.Fatal("Anfrage wurde nicht gleichzeitig gestartet")
				}
			}

			wg.Add(1)
			go func() {
				defer wg.Done()
				run()
			}()
			select {
			case <-started:
				close(release)
				t.Fatalf("mehr als %d Anfragen wurden gleichzeitig ausgeführt", limit)
			case <-time.After(150 * time.Millisecond):
			}
			if got := active.Load(); got > int32(limit) {
				close(release)
				t.Fatalf("aktive Anfragen = %d, Limit %d", got, limit)
			}

			close(release)
			for i := 0; i < limit+1; i++ {
				select {
				case body := <-done:
					if body != "fertig" {
						t.Errorf("Antwort = %q, erwartet %q", body, "fertig")
					}
				case <-time.After(5 * time.Second):
					t.Fatal("Anfrage wurde nicht beendet")
				}
			}
			wg.Wait()
			if got := maxActive.Load(); got > int32(limit) {
				t.Errorf("maximal %d gleichzeitige Anfragen, Limit %d", got, limit)
			}
			if got := maxActive.Load(); got != int32(limit) {
				t.Errorf("maximal %d gleichzeitige Anfragen, erwartet %d", got, limit)
			}
		})
	}
}
