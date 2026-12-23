package vbxhtml

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vbxw/web"
)

// compileRecorder zählt Übersetzungen je Datei und erlaubt es, den
// Übersetzungsvorgang für Nebenläufigkeitstests gezielt anzuhalten.
type compileRecorder struct {
	mu    sync.Mutex
	calls map[string]int
	hook  func(name, src string, resolve includeResolver) (*page, error)
}

func (r *compileRecorder) compilePage(name, src string, resolve includeResolver) (*page, error) {
	r.mu.Lock()
	if r.calls == nil {
		r.calls = make(map[string]int)
	}
	r.calls[name]++
	r.mu.Unlock()
	if r.hook != nil {
		return r.hook(name, src, resolve)
	}
	return compilePageWithResolver(name, src, resolve)
}

func (r *compileRecorder) count(name string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[name]
}

func writeCacheFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatalf("Verzeichnis für %s: %v", name, err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatalf("Datei %s: %v", name, err)
		}
	}
}

func newCacheSite(t *testing.T, opts Options, files map[string]string) (*Site, string) {
	t.Helper()
	dir := t.TempDir()
	writeCacheFiles(t, dir, files)
	site, err := New(dir, opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = site.Close() })
	return site, dir
}

func cacheSize(site *Site) int {
	site.mu.Lock()
	defer site.mu.Unlock()
	return len(site.cache)
}

func cacheEntryFor(site *Site, file string) *cacheEntry {
	site.mu.Lock()
	defer site.mu.Unlock()
	return site.cache[file]
}

func cacheEntryState(site *Site, entry *cacheEntry) (retired, hasPage bool, refs int) {
	site.mu.Lock()
	defer site.mu.Unlock()
	if entry == nil {
		return false, false, 0
	}
	return entry.retired, entry.page != nil, entry.refs
}

type cacheResult struct {
	status int
	body   string
	err    error
}

func callCacheSite(site *Site, rawQuery string) cacheResult {
	resp, err := site.Handle(coreRequest(http.MethodGet, "/", rawQuery))
	if err != nil {
		return cacheResult{err: err}
	}
	return cacheResult{status: resp.Status(), body: resp.Body()}
}

func waitCacheResult(t *testing.T, ch <-chan cacheResult) cacheResult {
	t.Helper()
	select {
	case got := <-ch:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("Anfrage wurde nicht beendet")
		return cacheResult{}
	}
}

// TestCacheFirstAccessStoresProgram prüft Fall 1: Beim ersten Zugriff wird
// übersetzt und das Ergebnis in den Cache aufgenommen.
func TestCacheFirstAccessStoresProgram(t *testing.T) {
	rec := &compileRecorder{}
	site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
		"index.html": `<vbx>web.Write("hallo")</vbx>`,
	})
	file := filepath.Join(dir, "index.html")

	got := callCacheSite(site, "")
	if got.err != nil || got.status != http.StatusOK || got.body != "hallo" {
		t.Fatalf("erste Anfrage = %+v", got)
	}
	if n := rec.count(file); n != 1 {
		t.Fatalf("Übersetzungen = %d, erwartet 1", n)
	}
	if n := cacheSize(site); n != 1 {
		t.Fatalf("Cache-Einträge = %d, erwartet 1", n)
	}
	entry := cacheEntryFor(site, file)
	if entry == nil || entry.page == nil || entry.err != nil {
		t.Fatalf("Cache-Eintrag unvollständig: %+v", entry)
	}
}

// TestCacheRepeatedAccessReusesProgram prüft Fall 2: Wiederholte Zugriffe
// verwenden das vorhandene Übersetzungsergebnis.
func TestCacheRepeatedAccessReusesProgram(t *testing.T) {
	rec := &compileRecorder{}
	site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
		"index.html": `<vbx>web.Write("cached:" & web.Query("q"))</vbx>`,
	})
	file := filepath.Join(dir, "index.html")

	for i := 0; i < 3; i++ {
		query := fmt.Sprintf("q=%d", i)
		got := callCacheSite(site, query)
		if got.err != nil || got.status != http.StatusOK || got.body != fmt.Sprintf("cached:%d", i) {
			t.Fatalf("Anfrage %d = %+v", i+1, got)
		}
	}
	if n := rec.count(file); n != 1 {
		t.Fatalf("Übersetzungen = %d, erwartet 1", n)
	}
	if n := cacheSize(site); n != 1 {
		t.Fatalf("Cache-Einträge = %d, erwartet 1", n)
	}
}

// TestConcurrentUsersShareCachedProgram prüft Fall 3: Mehrere Benutzer
// greifen gleichzeitig auf dieselbe Datei zu und nutzen ein gemeinsames
// Übersetzungsergebnis, behalten aber eigene Antwortkontexte.
func TestConcurrentUsersShareCachedProgram(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once
	var releaseOnce sync.Once
	releaseCompile := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseCompile()

	rec := &compileRecorder{
		hook: func(name, src string, resolve includeResolver) (*page, error) {
			startedOnce.Do(func() { close(started) })
			<-release
			return compilePageWithResolver(name, src, resolve)
		},
	}
	site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
		"index.html": `<vbx>web.Write("user:" & web.Query("u"))</vbx>`,
	})
	file := filepath.Join(dir, "index.html")

	const clients = 8
	done := make(chan cacheResult, clients)
	var wg sync.WaitGroup
	for i := 0; i < clients; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			done <- callCacheSite(site, fmt.Sprintf("u=u%d", i))
		}()
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		releaseCompile()
		t.Fatal("Übersetzung wurde nicht gestartet")
	}
	// Alle Anfragen sollen den Cache erreichen, während die erste Übersetzung
	// noch läuft.
	time.Sleep(50 * time.Millisecond)
	if n := rec.count(file); n != 1 {
		releaseCompile()
		t.Fatalf("gleichzeitige Übersetzungen = %d, erwartet 1", n)
	}
	releaseCompile()

	gotBodies := make(map[string]bool, clients)
	for i := 0; i < clients; i++ {
		got := waitCacheResult(t, done)
		if got.err != nil || got.status != http.StatusOK {
			t.Fatalf("Antwort = %+v", got)
		}
		gotBodies[got.body] = true
	}
	wg.Wait()
	if len(gotBodies) != clients {
		t.Fatalf("Antworten nicht benutzerspezifisch getrennt: %v", gotBodies)
	}
	for i := 0; i < clients; i++ {
		want := fmt.Sprintf("user:u%d", i)
		if !gotBodies[want] {
			t.Errorf("fehlende Antwort %q", want)
		}
	}
	if n := rec.count(file); n != 1 {
		t.Fatalf("Übersetzungen = %d, erwartet 1", n)
	}
}

// TestParallelTranslationsOfDifferentFiles prüft Fall 4: Eine langsame
// Übersetzung einer Datei blockiert die Übersetzung anderer Dateien nicht.
func TestParallelTranslationsOfDifferentFiles(t *testing.T) {
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	var releaseOnce sync.Once
	releaseCompile := func() { releaseOnce.Do(func() { close(releaseSlow) }) }
	defer releaseCompile()

	rec := &compileRecorder{
		hook: func(name, src string, resolve includeResolver) (*page, error) {
			if filepath.Base(name) == "slow.html" {
				close(slowStarted)
				<-releaseSlow
			}
			return compilePageWithResolver(name, src, resolve)
		},
	}
	site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
		"slow.html":  `<vbx>web.Write("langsam")</vbx>`,
		"fast.html":  `<vbx>web.Write("schnell")</vbx>`,
		"other.html": `<vbx>web.Write("anderes")</vbx>`,
	})

	slowDone := make(chan cacheResult, 1)
	go func() {
		resp, err := site.Handle(coreRequest(http.MethodGet, "/slow.html", ""))
		if err != nil {
			slowDone <- cacheResult{err: err}
			return
		}
		slowDone <- cacheResult{status: resp.Status(), body: resp.Body()}
	}()
	select {
	case <-slowStarted:
	case <-time.After(5 * time.Second):
		releaseCompile()
		t.Fatal("langsame Übersetzung wurde nicht gestartet")
	}

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/fast.html", "schnell"},
		{"/other.html", "anderes"},
	} {
		fastDone := make(chan cacheResult, 1)
		go func(path string) {
			resp, err := site.Handle(coreRequest(http.MethodGet, path, ""))
			if err != nil {
				fastDone <- cacheResult{err: err}
				return
			}
			fastDone <- cacheResult{status: resp.Status(), body: resp.Body()}
		}(tc.path)
		select {
		case got := <-fastDone:
			if got.err != nil || got.status != http.StatusOK || got.body != tc.want {
				releaseCompile()
				t.Fatalf("%s = %+v", tc.path, got)
			}
		case <-time.After(2 * time.Second):
			releaseCompile()
			t.Fatalf("%s wurde durch langsame Übersetzung blockiert", tc.path)
		}
	}

	releaseCompile()
	gotSlow := waitCacheResult(t, slowDone)
	if gotSlow.err != nil || gotSlow.status != http.StatusOK || gotSlow.body != "langsam" {
		t.Fatalf("langsame Seite = %+v", gotSlow)
	}
	for name, want := range map[string]int{
		"slow.html":  1,
		"fast.html":  1,
		"other.html": 1,
	} {
		if n := rec.count(filepath.Join(dir, name)); n != want {
			t.Errorf("Übersetzungen %s = %d, erwartet %d", name, n, want)
		}
	}
}

// TestSimultaneousFirstAccessTranslatesOnce prüft Fall 5: Gleichzeitige
// Erstzugriffe auf dieselbe Datei lösen nur eine Übersetzung aus.
func TestSimultaneousFirstAccessTranslatesOnce(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once
	var releaseOnce sync.Once
	releaseCompile := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseCompile()

	rec := &compileRecorder{
		hook: func(name, src string, resolve includeResolver) (*page, error) {
			startedOnce.Do(func() { close(started) })
			<-release
			return compilePageWithResolver(name, src, resolve)
		},
	}
	site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
		"index.html": `<vbx>web.Write("einmal:" & web.Query("i"))</vbx>`,
	})
	file := filepath.Join(dir, "index.html")

	const clients = 10
	start := make(chan struct{})
	done := make(chan cacheResult, clients)
	for i := 0; i < clients; i++ {
		i := i
		go func() {
			<-start
			done <- callCacheSite(site, fmt.Sprintf("i=%d", i))
		}()
	}
	close(start)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		releaseCompile()
		t.Fatal("erste Übersetzung wurde nicht gestartet")
	}
	time.Sleep(50 * time.Millisecond)
	if n := rec.count(file); n != 1 {
		releaseCompile()
		t.Fatalf("gleichzeitige Übersetzungen = %d, erwartet 1", n)
	}
	releaseCompile()
	for i := 0; i < clients; i++ {
		got := waitCacheResult(t, done)
		if got.err != nil || got.status != http.StatusOK || !strings.HasPrefix(got.body, "einmal:") {
			t.Fatalf("Antwort = %+v", got)
		}
	}
	if n := rec.count(file); n != 1 {
		t.Fatalf("Übersetzungen = %d, erwartet 1", n)
	}
	if n := cacheSize(site); n != 1 {
		t.Fatalf("Cache-Einträge = %d, erwartet 1", n)
	}
}

// TestChangedFileIsRecompiledReliably prüft Fall 6: Geänderte Dateien werden
// auch bei gleicher Größe und Änderungszeit erkannt; nicht betroffene
// Cache-Einträge bleiben erhalten.
func TestChangedFileIsRecompiledReliably(t *testing.T) {
	t.Run("Hauptseite", func(t *testing.T) {
		rec := &compileRecorder{}
		site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
			"index.html": `<vbx>web.Write("alt")</vbx>`,
			"other.html": `<vbx>web.Write("bleibt")</vbx>`,
		})
		mainFile := filepath.Join(dir, "index.html")
		otherFile := filepath.Join(dir, "other.html")

		if got := request(t, site, http.MethodGet, "/", nil).Body.String(); got != "alt" {
			t.Fatalf("erste Antwort = %q", got)
		}
		if got := request(t, site, http.MethodGet, "/other.html", nil).Body.String(); got != "bleibt" {
			t.Fatalf("andere Seite = %q", got)
		}
		info, err := os.Stat(mainFile)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mainFile, []byte(`<vbx>web.Write("neu")</vbx>`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(mainFile, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		if got := request(t, site, http.MethodGet, "/", nil).Body.String(); got != "neu" {
			t.Fatalf("Antwort nach Änderung = %q, erwartet neu", got)
		}
		if n := rec.count(mainFile); n != 2 {
			t.Errorf("Übersetzungen Hauptseite = %d, erwartet 2", n)
		}
		if n := rec.count(otherFile); n != 1 {
			t.Errorf("Übersetzungen andere Seite = %d, erwartet 1", n)
		}
		if n := cacheSize(site); n != 2 {
			t.Errorf("Cache-Einträge = %d, erwartet 2", n)
		}
	})

	t.Run("Include", func(t *testing.T) {
		rec := &compileRecorder{}
		site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
			"index.html":       `<!-- vbx:include teil.html -->`,
			"teil.html":        `<vbx>web.Write("eins")</vbx>`,
			"unabhaengig.html": `<vbx>web.Write("frei")</vbx>`,
		})
		mainFile := filepath.Join(dir, "index.html")
		includeFile := filepath.Join(dir, "teil.html")
		independentFile := filepath.Join(dir, "unabhaengig.html")

		if got := request(t, site, http.MethodGet, "/", nil).Body.String(); got != "eins" {
			t.Fatalf("erste Antwort = %q", got)
		}
		if got := request(t, site, http.MethodGet, "/unabhaengig.html", nil).Body.String(); got != "frei" {
			t.Fatalf("unabhängige Seite = %q", got)
		}
		info, err := os.Stat(includeFile)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(includeFile, []byte(`<vbx>web.Write("zwei")</vbx>`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(includeFile, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		if got := request(t, site, http.MethodGet, "/", nil).Body.String(); got != "zwei" {
			t.Fatalf("Antwort nach Include-Änderung = %q, erwartet zwei", got)
		}
		if n := rec.count(mainFile); n != 2 {
			t.Errorf("Übersetzungen Seite mit Include = %d, erwartet 2", n)
		}
		if n := rec.count(independentFile); n != 1 {
			t.Errorf("Übersetzungen unabhängige Seite = %d, erwartet 1", n)
		}
	})
}

// TestRunningRequestSurvivesInvalidation prüft Fall 7: Eine laufende Anfrage
// verwendet weiterhin ihr Programm, während der Cache-Eintrag invalidiert und
// ersetzt wird. Der alte JIT-Speicher wird erst nach Abschluss freigegeben.
func TestRunningRequestSurvivesInvalidation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseUpstream := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseUpstream()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "langsam")
	}))
	defer upstream.Close()

	rec := &compileRecorder{}
	site, dir := newCacheSite(t, Options{
		SSRF:        allowTestTarget(t, upstream.URL),
		compilePage: rec.compilePage,
	}, map[string]string{
		"index.html": fmt.Sprintf(`<vbx>
#use net
Dim antwort = net.Get("%s", "", 2, 1, 10)
web.Write("alt:" & antwort)
</vbx>`, upstream.URL),
	})
	file := filepath.Join(dir, "index.html")

	runningDone := make(chan cacheResult, 1)
	go func() {
		resp, err := site.Handle(coreRequest(http.MethodGet, "/", ""))
		if err != nil {
			runningDone <- cacheResult{err: err}
			return
		}
		runningDone <- cacheResult{status: resp.Status(), body: resp.Body()}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		releaseUpstream()
		t.Fatal("laufende Anfrage hat den Netzzugriff nicht erreicht")
	}

	oldEntry := cacheEntryFor(site, file)
	if oldEntry == nil {
		releaseUpstream()
		t.Fatal("kein Cache-Eintrag für laufende Anfrage")
	}
	retired, hasPage, refs := cacheEntryState(site, oldEntry)
	if retired || !hasPage || refs == 0 {
		releaseUpstream()
		t.Fatalf("Zustand vor Invalidierung = retired:%v page:%v refs:%d", retired, hasPage, refs)
	}

	if err := os.WriteFile(file, []byte(`<vbx>web.Write("neu")</vbx>`), 0o644); err != nil {
		releaseUpstream()
		t.Fatal(err)
	}
	second := callCacheSite(site, "")
	if second.err != nil || second.status != http.StatusOK || second.body != "neu" {
		releaseUpstream()
		t.Fatalf("Anfrage nach Änderung = %+v", second)
	}
	retired, hasPage, _ = cacheEntryState(site, oldEntry)
	if !retired {
		releaseUpstream()
		t.Fatal("alter Cache-Eintrag wurde nicht als ersetzt markiert")
	}
	if !hasPage {
		releaseUpstream()
		t.Fatal("alter JIT-Speicher wurde während laufender Anfrage freigegeben")
	}

	releaseUpstream()
	first := waitCacheResult(t, runningDone)
	if first.err != nil || first.status != http.StatusOK || first.body != "alt:langsam" {
		t.Fatalf("laufende Anfrage = %+v", first)
	}
	retired, hasPage, refs = cacheEntryState(site, oldEntry)
	if !retired || hasPage || refs != 0 {
		t.Fatalf("Zustand nach Freigabe = retired:%v page:%v refs:%d", retired, hasPage, refs)
	}
	if n := rec.count(file); n != 2 {
		t.Fatalf("Übersetzungen = %d, erwartet 2", n)
	}
}

// TestIndependentSitesHaveSeparateCaches prüft Fall 8: Zwei unabhängige
// VBXW-Instanzen (Prozesskontexte) teilen keinen Cache und keine Einträge.
func TestIndependentSitesHaveSeparateCaches(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{
		"index.html": `<vbx>web.Write("gemeinsam")</vbx>`,
	})
	recA := &compileRecorder{}
	recB := &compileRecorder{}
	siteA, err := New(dir, Options{compilePage: recA.compilePage})
	if err != nil {
		t.Fatal(err)
	}
	defer siteA.Close()
	siteB, err := New(dir, Options{compilePage: recB.compilePage})
	if err != nil {
		t.Fatal(err)
	}
	defer siteB.Close()
	file := filepath.Join(dir, "index.html")

	if got := callCacheSite(siteA, ""); got.err != nil || got.body != "gemeinsam" {
		t.Fatalf("Instanz A = %+v", got)
	}
	if recA.count(file) != 1 || recB.count(file) != 0 {
		t.Fatalf("Zähler nach A: A=%d B=%d", recA.count(file), recB.count(file))
	}
	if got := callCacheSite(siteB, ""); got.err != nil || got.body != "gemeinsam" {
		t.Fatalf("Instanz B = %+v", got)
	}
	if recB.count(file) != 1 || recA.count(file) != 1 {
		t.Fatalf("Zähler nach B: A=%d B=%d", recA.count(file), recB.count(file))
	}
	entryA := cacheEntryFor(siteA, file)
	entryB := cacheEntryFor(siteB, file)
	if entryA == nil || entryB == nil || entryA == entryB {
		t.Fatalf("Cache-Einträge nicht getrennt: A=%p B=%p", entryA, entryB)
	}

	if err := siteA.Close(); err != nil {
		t.Fatal(err)
	}
	if cacheSize(siteA) != 0 {
		t.Fatalf("Cache A nach Close = %d Einträge", cacheSize(siteA))
	}
	if cacheSize(siteB) != 1 {
		t.Fatalf("Cache B wurde durch Close von A verändert")
	}
	if got := callCacheSite(siteB, ""); got.err != nil || got.body != "gemeinsam" {
		t.Fatalf("Instanz B nach Close von A = %+v", got)
	}
	if recB.count(file) != 1 {
		t.Fatalf("Instanz B hat nach Close von A neu übersetzt")
	}
}

// TestUsersAndSessionsRemainSeparate prüft Fall 9: Gemeinsam genutztes
// Programm, aber getrennte lokale Variablen und Sessions je Benutzer.
func TestUsersAndSessionsRemainSeparate(t *testing.T) {
	rec := &compileRecorder{}
	site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
		"index.html": `<vbx>
Dim lokal = web.Query("secret")
If web.SessionGet("besuche", "") = "" Then
    web.SessionSet("besuche", "1")
Else
    web.SessionSet("besuche", web.SessionGet("besuche") & "+")
End If
web.Write(web.Query("user") & ":" & lokal & ":" & web.SessionGet("besuche"))
</vbx>`,
	})
	_ = dir

	firstA, err := site.Handle(coreRequest(http.MethodGet, "/", "user=A&secret=geheimA"))
	if err != nil {
		t.Fatal(err)
	}
	if firstA.Body() != "A:geheimA:1" {
		t.Fatalf("Benutzer A erste Antwort = %q", firstA.Body())
	}
	cookiesA := firstA.Cookies()
	if len(cookiesA) == 0 || cookiesA[0].Name != web.SessionCookieName {
		t.Fatalf("Benutzer A Session-Cookie fehlt: %#v", cookiesA)
	}

	firstB, err := site.Handle(coreRequest(http.MethodGet, "/", "user=B&secret=geheimB"))
	if err != nil {
		t.Fatal(err)
	}
	if firstB.Body() != "B:geheimB:1" {
		t.Fatalf("Benutzer B erste Antwort = %q", firstB.Body())
	}
	cookiesB := firstB.Cookies()
	if len(cookiesB) == 0 || cookiesB[0].Name != web.SessionCookieName {
		t.Fatalf("Benutzer B Session-Cookie fehlt: %#v", cookiesB)
	}
	if cookiesA[0].Value == cookiesB[0].Value {
		t.Fatalf("Benutzer A und B haben dieselbe Session-ID")
	}

	secondAReq := coreRequest(http.MethodGet, "/", "user=A&secret=geheimA")
	secondAReq.Cookies[web.SessionCookieName] = cookiesA[0].Value
	secondA, err := site.Handle(secondAReq)
	if err != nil {
		t.Fatal(err)
	}
	if secondA.Body() != "A:geheimA:1+" {
		t.Fatalf("Benutzer A zweite Antwort = %q", secondA.Body())
	}
	if strings.Contains(secondA.Body(), "geheimB") {
		t.Fatalf("Benutzer B Daten in Antwort von A: %q", secondA.Body())
	}

	secondBReq := coreRequest(http.MethodGet, "/", "user=B&secret=geheimB")
	secondBReq.Cookies[web.SessionCookieName] = cookiesB[0].Value
	secondB, err := site.Handle(secondBReq)
	if err != nil {
		t.Fatal(err)
	}
	if secondB.Body() != "B:geheimB:1+" {
		t.Fatalf("Benutzer B zweite Antwort = %q", secondB.Body())
	}
	if strings.Contains(secondB.Body(), "geheimA") {
		t.Fatalf("Benutzer A Daten in Antwort von B: %q", secondB.Body())
	}
	if n := rec.count(filepath.Join(site.Root(), "index.html")); n != 1 {
		t.Fatalf("Übersetzungen = %d, erwartet 1", n)
	}
}

// TestPreloadCompilesWithoutExecuting prüft Fall 10: Preloading übersetzt
// nur; VBX-Blöcke werden nicht ausgeführt. Lazy Loading bleibt verfügbar.
func TestPreloadCompilesWithoutExecuting(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "nebenwirkung.txt")
	writeCacheFiles(t, dir, map[string]string{
		"index.html": fmt.Sprintf(`<vbx>
#use file
file.WriteAllText("%s", "ausgefuehrt")
web.Write("fertig")
</vbx>`, filepath.ToSlash(marker)),
		"lazy.html": `<vbx>web.Write("faul")</vbx>`,
	})
	rec := &compileRecorder{}
	site, err := New(dir, Options{
		Preload:     []string{"index.html"},
		compilePage: rec.compilePage,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer site.Close()
	<-site.preloadDone

	mainFile := filepath.Join(dir, "index.html")
	lazyFile := filepath.Join(dir, "lazy.html")
	if n := rec.count(mainFile); n != 1 {
		t.Fatalf("Preload-Übersetzungen = %d, erwartet 1", n)
	}
	if rec.count(lazyFile) != 0 {
		t.Fatalf("nicht konfigurierte Datei wurde vorgeladen")
	}
	if n := cacheSize(site); n != 1 {
		t.Fatalf("Cache-Einträge nach Preload = %d, erwartet 1", n)
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Preload hat VBX-Block ausgeführt (Marker-Status: %v)", err)
	}

	// Lazy Loading für eine nicht vorgeladene Datei.
	resp, err := site.Handle(coreRequest(http.MethodGet, "/lazy.html", ""))
	if err != nil || resp.Status() != http.StatusOK || resp.Body() != "faul" {
		t.Fatalf("Lazy-Loading = %d %q %v", resp.Status(), resp.Body(), err)
	}
	if rec.count(lazyFile) != 1 {
		t.Fatalf("Lazy-Übersetzungen = %d, erwartet 1", rec.count(lazyFile))
	}

	// Der vorgeladene Eintrag wird verwendet; erst die Anfrage führt Code aus.
	resp, err = site.Handle(coreRequest(http.MethodGet, "/", ""))
	if err != nil || resp.Status() != http.StatusOK || resp.Body() != "fertig" {
		t.Fatalf("vorgeladene Seite = %d %q %v", resp.Status(), resp.Body(), err)
	}
	if rec.count(mainFile) != 1 {
		t.Fatalf("vorgeladene Seite wurde erneut übersetzt")
	}
	data, err := os.ReadFile(marker)
	if err != nil || string(data) != "ausgefuehrt" {
		t.Fatalf("VBX-Block wurde bei Anfrage nicht ausgeführt: %q %v", data, err)
	}
}

// TestPreloadDoesNotBlockStart prüft, dass New beim Vorladen im Hintergrund
// nicht auf langsame Übersetzungen wartet.
func TestPreloadDoesNotBlockStart(t *testing.T) {
	dir := t.TempDir()
	writeCacheFiles(t, dir, map[string]string{
		"index.html": `<vbx>web.Write("ok")</vbx>`,
	})
	compileStarted := make(chan struct{})
	release := make(chan struct{})
	var startedOnce sync.Once
	var releaseOnce sync.Once
	releaseCompile := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseCompile()
	rec := &compileRecorder{
		hook: func(name, src string, resolve includeResolver) (*page, error) {
			startedOnce.Do(func() { close(compileStarted) })
			<-release
			return compilePageWithResolver(name, src, resolve)
		},
	}
	type newResult struct {
		site *Site
		err  error
	}
	newDone := make(chan newResult, 1)
	go func() {
		site, err := New(dir, Options{Preload: []string{"index.html"}, compilePage: rec.compilePage})
		newDone <- newResult{site: site, err: err}
	}()
	var site *Site
	select {
	case got := <-newDone:
		if got.err != nil {
			t.Fatal(got.err)
		}
		site = got.site
		defer site.Close()
	case <-time.After(2 * time.Second):
		releaseCompile()
		t.Fatal("New wurde durch Preloading blockiert")
	}
	select {
	case <-compileStarted:
	case <-time.After(5 * time.Second):
		releaseCompile()
		t.Fatal("Preload-Übersetzung wurde nicht gestartet")
	}
	releaseCompile()
	select {
	case <-site.preloadDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Preload wurde nicht beendet")
	}
	if n := cacheSize(site); n != 1 {
		t.Fatalf("Cache-Einträge = %d, erwartet 1", n)
	}
}

// TestCloseReleasesCacheEntries prüft die Lebensdauer: Close entfernt den
// Cache und gibt die JIT-Programme frei.
func TestCloseReleasesCacheEntries(t *testing.T) {
	rec := &compileRecorder{}
	site, dir := newCacheSite(t, Options{compilePage: rec.compilePage}, map[string]string{
		"index.html": `<vbx>web.Write("zu")</vbx>`,
	})
	file := filepath.Join(dir, "index.html")
	if got := callCacheSite(site, ""); got.body != "zu" {
		t.Fatalf("Antwort = %+v", got)
	}
	entry := cacheEntryFor(site, file)
	if entry == nil {
		t.Fatal("kein Cache-Eintrag")
	}
	if err := site.Close(); err != nil {
		t.Fatal(err)
	}
	if cacheSize(site) != 0 {
		t.Fatalf("Cache nach Close = %d Einträge", cacheSize(site))
	}
	retired, hasPage, refs := cacheEntryState(site, entry)
	if !retired || hasPage || refs != 0 {
		t.Fatalf("Eintrag nach Close = retired:%v page:%v refs:%d", retired, hasPage, refs)
	}
}

// TestCloseKeepsRunningRequestAlive prüft, dass Close ein noch verwendetes
// Programm nicht während einer laufenden Anfrage freigibt.
func TestCloseKeepsRunningRequestAlive(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseUpstream := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseUpstream()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "langsam")
	}))
	defer upstream.Close()

	site, dir := newCacheSite(t, Options{SSRF: allowTestTarget(t, upstream.URL)}, map[string]string{
		"index.html": fmt.Sprintf(`<vbx>
#use net
Dim antwort = net.Get("%s", "", 2, 1, 10)
web.Write(antwort)
</vbx>`, upstream.URL),
	})
	file := filepath.Join(dir, "index.html")
	done := make(chan cacheResult, 1)
	go func() {
		resp, err := site.Handle(coreRequest(http.MethodGet, "/", ""))
		if err != nil {
			done <- cacheResult{err: err}
			return
		}
		done <- cacheResult{status: resp.Status(), body: resp.Body()}
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		releaseUpstream()
		t.Fatal("Anfrage hat den Netzzugriff nicht erreicht")
	}
	entry := cacheEntryFor(site, file)
	if err := site.Close(); err != nil {
		releaseUpstream()
		t.Fatal(err)
	}
	if cacheSize(site) != 0 {
		releaseUpstream()
		t.Fatal("Cache nach Close nicht leer")
	}
	if _, hasPage, refs := cacheEntryState(site, entry); !hasPage || refs == 0 {
		releaseUpstream()
		t.Fatalf("laufendes Programm vorzeitig freigegeben: page=%v refs=%d", hasPage, refs)
	}
	releaseUpstream()
	got := waitCacheResult(t, done)
	if got.err != nil || got.status != http.StatusOK || got.body != "langsam" {
		t.Fatalf("laufende Anfrage nach Close = %+v", got)
	}
	if retired, hasPage, refs := cacheEntryState(site, entry); !retired || hasPage || refs != 0 {
		t.Fatalf("Eintrag nach Abschluss = retired:%v page:%v refs:%d", retired, hasPage, refs)
	}
}
