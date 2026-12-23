package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vbx-core/compiler"
	"vbx-core/parser"
	"vbx-core/vm"
)

// testApp kompiliert VBX-Quelltext und liefert eine lauffähige app.
func testApp(t *testing.T, src string) *app {
	t.Helper()
	var modules []string
	stmts, err := parser.ParseSource(src, parser.Options{
		File: "webtest.vb",
		ExtractUse: func(lines []string) ([]string, []string) {
			var mods []string
			for i, line := range lines {
				trim := strings.TrimSpace(line)
				if !strings.HasPrefix(strings.ToLower(trim), "#use") {
					continue
				}
				for _, m := range strings.Split(trim[len("#use"):], ",") {
					m = strings.Trim(strings.TrimSpace(m), `"'`)
					if m != "" {
						mods = append(mods, m)
					}
				}
				lines[i] = ""
			}
			return lines, mods
		},
		OnModules: func(m []string) { modules = append(modules, m...) },
	})
	if err != nil {
		t.Fatalf("Parser: %v", err)
	}
	chunk, err := compiler.Compile("webtest.vb", stmts)
	if err != nil {
		t.Fatalf("Compiler: %v", err)
	}
	chunk.Modules = modules

	machine := vm.New()
	if err := machine.Run(chunk); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !machine.HasProc("OnRequest") {
		t.Fatal("OnRequest fehlt")
	}
	return &app{vm: machine, handler: "OnRequest", maxBody: 1 << 20, sem: make(chan struct{}, defaultMaxConcurrent), logger: log.New(io.Discard, "", 0)}
}

// serve startet einen Testserver für die app.
func serve(t *testing.T, a *app) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(a)
	t.Cleanup(srv.Close)
	return srv
}

// get führt eine GET-Anfrage aus und liefert Status und Body.
func get(t *testing.T, client *http.Client, url string) (int, string) {
	t.Helper()
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("Body: %v", err)
	}
	return resp.StatusCode, string(body)
}

func TestWebEchoQueryAndPath(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    web.Write("pfad=" & web.Path() & ";name=" & web.Query("name", "leer") & ";methode=" & web.Method())
End Sub
`)
	srv := serve(t, a)
	status, body := get(t, srv.Client(), srv.URL+"/gruss?name=Welt")
	if status != 200 {
		t.Fatalf("Status = %d", status)
	}
	if body != "pfad=/gruss;name=Welt;methode=GET" {
		t.Errorf("Body = %q", body)
	}
}

func TestWebDefaultsAndHtml(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    web.Write("<p>" & web.Html(web.Query("name", "<b>")) & "</p>")
End Sub
`)
	srv := serve(t, a)
	status, body := get(t, srv.Client(), srv.URL+"/")
	if status != 200 {
		t.Fatalf("Status = %d", status)
	}
	if body != "<p>&lt;b&gt;</p>" {
		t.Errorf("Body = %q", body)
	}
	resp, err := srv.Client().Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestWebPostFormAndStatus(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    web.SetStatus(201)
    web.SetHeader("X-Antwort", "ja")
    web.Write("feld=" & web.Form("feld", "keins"))
End Sub
`)
	srv := serve(t, a)
	resp, err := srv.Client().PostForm(srv.URL+"/form", map[string][]string{"feld": {"wert"}})
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 201 {
		t.Errorf("Status = %d, erwartet 201", resp.StatusCode)
	}
	if resp.Header.Get("X-Antwort") != "ja" {
		t.Errorf("Header X-Antwort = %q", resp.Header.Get("X-Antwort"))
	}
	if string(body) != "feld=wert" {
		t.Errorf("Body = %q", body)
	}
}

func TestWebReturnValue(t *testing.T) {
	a := testApp(t, `
#use web
Function OnRequest()
    Return "aus Funktion"
End Function
`)
	srv := serve(t, a)
	status, body := get(t, srv.Client(), srv.URL+"/")
	if status != 200 || body != "aus Funktion" {
		t.Errorf("Status = %d, Body = %q", status, body)
	}
}

func TestWebReturnMap(t *testing.T) {
	a := testApp(t, `
#use web,map,json
Function OnRequest()
    Dim result = map.Create()
    map.Set(result, "status", 418)
    map.Set(result, "contentType", "application/json")
    map.Set(result, "body", json.ToJSON(map.Create()))
    Return result
End Function
`)
	srv := serve(t, a)
	resp, err := srv.Client().Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 418 {
		t.Errorf("Status = %d, erwartet 418", resp.StatusCode)
	}
	if resp.Header.Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type = %q", resp.Header.Get("Content-Type"))
	}
	if strings.TrimSpace(string(body)) != "{}" {
		t.Errorf("Body = %q", body)
	}
}

func TestWebSessionAcrossRequests(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    If web.Query("action") = "set" Then
        web.SessionSet("name", web.Query("name"))
        web.Write("gesetzt")
    Else
        web.Write("name=" & web.SessionGet("name", "leer"))
    End If
End Sub
`)
	srv := serve(t, a)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}

	if _, body := get(t, client, srv.URL+"/?action=set&name=Welt"); body != "gesetzt" {
		t.Fatalf("Setzen: %q", body)
	}
	if _, body := get(t, client, srv.URL+"/"); body != "name=Welt" {
		t.Errorf("Lesen = %q", body)
	}
	if _, body := get(t, client, srv.URL+"/?action=set&name=Neu"); body != "gesetzt" {
		t.Fatalf("Ändern: %q", body)
	}
	if _, body := get(t, client, srv.URL+"/"); body != "name=Neu" {
		t.Errorf("Lesen nach Änderung = %q", body)
	}
}

func TestWebSessionDestroy(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    If web.Query("action") = "destroy" Then
        web.SessionDestroy()
        web.Write("zerstört")
    Else
        web.SessionSet("k", "v")
        web.Write("id=" & web.SessionID())
    End If
End Sub
`)
	srv := serve(t, a)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	if _, body := get(t, client, srv.URL+"/"); !strings.HasPrefix(body, "id=") || body == "id=" {
		t.Fatalf("Session nicht gestartet: %q", body)
	}
	if _, body := get(t, client, srv.URL+"/?action=destroy"); body != "zerstört" {
		t.Fatalf("Destroy = %q", body)
	}
	if _, body := get(t, client, srv.URL+"/"); body == "id=" {
		t.Error("Cookie nach Destroy nicht entfernt")
	}
}

func TestWebHeadHasNoBody(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    web.Write("inhalt")
End Sub
`)
	srv := serve(t, a)
	req, _ := http.NewRequest(http.MethodHead, srv.URL+"/", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Errorf("Status = %d", resp.StatusCode)
	}
	if len(body) != 0 {
		t.Errorf("HEAD lieferte einen Body: %q", body)
	}
}

func TestWebHandlerErrorGives500(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    Dim x = 1 / 0
    web.Write("nie")
End Sub
`)
	srv := serve(t, a)
	status, body := get(t, srv.Client(), srv.URL+"/")
	if status != 500 {
		t.Errorf("Status = %d, erwartet 500", status)
	}
	if strings.Contains(body, "nie") {
		t.Errorf("Body = %q", body)
	}
}

func TestWebBodyLimit(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    web.Write(web.Body())
End Sub
`)
	a.maxBody = 8
	srv := serve(t, a)
	resp, err := srv.Client().Post(srv.URL+"/", "text/plain", strings.NewReader(strings.Repeat("x", 100)))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("Status = %d, erwartet 413", resp.StatusCode)
	}
}

func TestWebStaticFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stil.css"), []byte("body{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".geheim"), []byte("nein"), 0o644); err != nil {
		t.Fatal(err)
	}

	a := testApp(t, `
#use web
Sub OnRequest()
    web.SetContentType("text/plain")
    web.Write("dynamisch")
End Sub
`)
	a.static = dir
	srv := serve(t, a)

	status, body := get(t, srv.Client(), srv.URL+"/stil.css")
	if status != 200 || body != "body{}" {
		t.Errorf("statische Datei: Status = %d, Body = %q", status, body)
	}
	if _, body := get(t, srv.Client(), srv.URL+"/fehlt.css"); body != "dynamisch" {
		t.Errorf("Fallback auf Handler = %q", body)
	}
	if _, body := get(t, srv.Client(), srv.URL+"/.geheim"); body != "dynamisch" {
		t.Errorf("Dotfile wurde ausgeliefert oder Fallback fehlt: %q", body)
	}
	if _, body := get(t, srv.Client(), srv.URL+"/../stil.css"); body == "body{}" {
		t.Error("Pfadausbruch möglich")
	}
}

func TestWebParallelRequests(t *testing.T) {
	a := testApp(t, `
#use web
Sub OnRequest()
    web.Write("antwort:" & web.Query("n"))
End Sub
`)
	srv := serve(t, a)

	const n = 25
	var wg sync.WaitGroup
	wg.Add(n)
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			want := fmt.Sprintf("antwort:%d", i)
			status, body := get(t, srv.Client(), fmt.Sprintf("%s/?n=%d", srv.URL, i))
			if status != 200 || body != want {
				errs <- fmt.Sprintf("n=%d: Status %d, Body %q, erwartet %q", i, status, body, want)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for msg := range errs {
		t.Error(msg)
	}
}

// TestWebSlowNetDoesNotBlockOtherRequests prüft, dass ein langsamer
// net-Aufruf in einer Anfrage andere Anfragen des vbxweb-Servers nicht
// blockiert.
func TestWebSlowNetDoesNotBlockOtherRequests(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseSlow := func() { once.Do(func() { close(release) }) }
	defer releaseSlow()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/langsam" {
			close(started)
			<-release
			_, _ = io.WriteString(w, "langsam")
			return
		}
		_, _ = io.WriteString(w, "schnell")
	}))
	defer upstream.Close()

	a := testApp(t, `
#use web
#use net
Sub OnRequest()
    Dim antwort = net.Get("`+upstream.URL+`/" & web.Query("tag"))
    web.Write(web.Query("tag") & ":" & antwort)
End Sub
`)
	srv := serve(t, a)

	var (
		slowStatus int
		slowBody   string
		slowErr    error
	)
	slowDone := make(chan struct{})
	go func() {
		defer close(slowDone)
		slowStatus, slowBody, slowErr = fetch(srv, "/?tag=langsam")
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		releaseSlow()
		t.Fatal("langsamer net-Aufruf wurde nicht gestartet")
	}

	fastDone := make(chan struct {
		status int
		body   string
		err    error
	}, 1)
	go func() {
		status, body, err := fetch(srv, "/?tag=schnell")
		fastDone <- struct {
			status int
			body   string
			err    error
		}{status, body, err}
	}()
	select {
	case got := <-fastDone:
		if got.err != nil {
			releaseSlow()
			t.Fatalf("schnelle Anfrage: %v", got.err)
		}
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
	case <-slowDone:
		if slowErr != nil {
			t.Fatalf("langsame Anfrage: %v", slowErr)
		}
		if slowStatus != http.StatusOK || slowBody != "langsam:langsam" {
			t.Fatalf("langsame Anfrage = %d %q, erwartet 200 %q", slowStatus, slowBody, "langsam:langsam")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("langsame Anfrage wurde nicht beendet")
	}
}

func fetch(srv *httptest.Server, path string) (int, string, error) {
	resp, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", err
	}
	return resp.StatusCode, string(data), nil
}

func TestLoadCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kaputt.vbb")
	if err := os.WriteFile(path, []byte("kein vbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := load(path); err == nil {
		t.Fatal("beschädigte Datei wurde akzeptiert")
	}
}

func TestClientIP(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:5000": "127.0.0.1",
		"[::1]:5000":     "::1",
		"ohne-port":      "ohne-port",
		"":               "",
	}
	for in, want := range cases {
		if got := clientIP(in); got != want {
			t.Errorf("clientIP(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestReadBodyLimit(t *testing.T) {
	if _, err := readBody(strings.NewReader("123456789"), 8); err != errBodyTooLarge {
		t.Errorf("erwartet errBodyTooLarge, erhalten %v", err)
	}
	data, err := readBody(strings.NewReader("12345678"), 8)
	if err != nil || string(data) != "12345678" {
		t.Errorf("Grenzfall: %q, %v", data, err)
	}
}
