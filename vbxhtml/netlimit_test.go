package vbxhtml

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vbxw/netlimit"
)

func netLimitOptions(t *testing.T, rawURL, maxResponse, maxDownload string) Options {
	t.Helper()
	return Options{
		Logger: ssrfTestLogger(),
		SSRF:   allowTestTarget(t, rawURL),
		NetLimit: &netlimit.Config{
			MaxResponseSize: maxResponse,
			MaxDownloadSize: maxDownload,
		},
	}
}

func getSuccessPageForURL(rawURL string) string {
	return fmt.Sprintf(`<vbx>
#use net
web.Write("OK:" & Len(net.Get(%q, "", 2, 1, 5)))
</vbx>`, rawURL)
}

func getErrorPageForURL(rawURL string) string {
	return fmt.Sprintf(`<vbx>
#use net
web.Write("ERR:" & ErrorText(net.Get(%q, "", 2, 1, 5)))
</vbx>`, rawURL)
}

func TestDefaultNetLimitIsTenMegabytes(t *testing.T) {
	site := newSiteWithOptions(t, Options{}, map[string]string{
		"index.html": `<vbx>web.Write("ok")</vbx>`,
	})
	if got := site.policy.MaxResponseSize(); got != 10*1024*1024 {
		t.Errorf("MaxResponseSize = %d, want 10 MiB", got)
	}
	if got := site.policy.MaxDownloadSize(); got != 10*1024*1024 {
		t.Errorf("MaxDownloadSize = %d, want 10 MiB", got)
	}
}

func TestResponseLimitExactAndOversize(t *testing.T) {
	var bigHits, okHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			okHits.Add(1)
			_, _ = w.Write(bytes.Repeat([]byte("a"), 1024))
		case "/big":
			bigHits.Add(1)
			_, _ = w.Write(bytes.Repeat([]byte("b"), 1025))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, netLimitOptions(t, upstream.URL, "1kb", "10mb"), map[string]string{
		"ok.html":  getSuccessPageForURL(upstream.URL + "/ok"),
		"big.html": getErrorPageForURL(upstream.URL + "/big"),
	})

	resp, err := site.Handle(coreRequest(http.MethodGet, "/ok.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusOK || resp.Body() != "OK:1024" {
		t.Fatalf("exakte Grenze = %d %q", resp.Status(), resp.Body())
	}

	resp, err = site.Handle(coreRequest(http.MethodGet, "/big.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	body := resp.Body()
	if resp.Status() != http.StatusOK || !strings.HasPrefix(body, "ERR:") || !strings.Contains(body, "max_response_size") {
		t.Fatalf("Überschreitung = %d %q", resp.Status(), body)
	}
	if got := bigHits.Load(); got != 1 {
		t.Fatalf("zu große Antwort wurde %d-mal angefordert, erwartet 1 (kein Retry)", got)
	}
	if okHits.Load() != 1 {
		t.Fatalf("ok-Hits = %d", okHits.Load())
	}
}

func TestResponseLimitChunkedWithoutContentLength(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 8; i++ {
			_, _ = w.Write(bytes.Repeat([]byte("c"), 256))
			if flusher != nil {
				flusher.Flush()
			}
		}
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, netLimitOptions(t, upstream.URL, "1kb", "10mb"), map[string]string{
		"index.html": getErrorPageForURL(upstream.URL + "/chunked"),
	})
	resp, err := site.Handle(coreRequest(http.MethodGet, "/index.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if body := resp.Body(); !strings.Contains(body, "max_response_size") {
		t.Fatalf("Chunked-Antwort = %q", body)
	}
}

func TestResponseLimitCountsDecompressedGzip(t *testing.T) {
	payload := bytes.Repeat([]byte("z"), 8192)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = gz.Write(payload)
		_ = gz.Close()
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, netLimitOptions(t, upstream.URL, "1kb", "10mb"), map[string]string{
		"index.html": getErrorPageForURL(upstream.URL + "/gzip"),
	})
	resp, err := site.Handle(coreRequest(http.MethodGet, "/index.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if body := resp.Body(); !strings.Contains(body, "max_response_size") {
		t.Fatalf("gzip-Antwort = %q", body)
	}
}

func TestDownloadUsesSeparateSizeLimit(t *testing.T) {
	medium := bytes.Repeat([]byte("m"), 2048)
	huge := bytes.Repeat([]byte("h"), 5*1024)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/medium":
			_, _ = w.Write(medium)
		case "/huge":
			_, _ = w.Write(huge)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	dir := t.TempDir()
	mediumPath := filepath.ToSlash(filepath.Join(dir, "medium.bin"))
	hugePath := filepath.ToSlash(filepath.Join(dir, "huge.bin"))
	site := newSiteWithOptions(t, netLimitOptions(t, upstream.URL, "1kb", "4kb"), map[string]string{
		"medium.html": fmt.Sprintf(`<vbx>
#use net
web.Write("OK:" & Len(net.Download(%q, %q)))
</vbx>`, upstream.URL+"/medium", mediumPath),
		"huge.html": fmt.Sprintf(`<vbx>
#use net
web.Write("ERR:" & ErrorText(net.Download(%q, %q)))
</vbx>`, upstream.URL+"/huge", hugePath),
	})

	resp, err := site.Handle(coreRequest(http.MethodGet, "/medium.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusOK || !strings.HasPrefix(resp.Body(), "OK:") {
		t.Fatalf("Download 2KB (Antwortlimit 1KB, Downloadlimit 4KB) = %d %q", resp.Status(), resp.Body())
	}
	got, err := os.ReadFile(mediumPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, medium) {
		t.Fatalf("Downloaddatei hat %d Bytes, erwartet %d", len(got), len(medium))
	}

	resp, err = site.Handle(coreRequest(http.MethodGet, "/huge.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if body := resp.Body(); !strings.Contains(body, "max_download_size") {
		t.Fatalf("zu großer Download = %q", body)
	}
	if _, err := os.Stat(hugePath); !os.IsNotExist(err) {
		t.Fatalf("unvollständige Downloaddatei existiert noch: %v", err)
	}
}

func TestPostFileUploadIsNotResponseLimitButResponseIs(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/large-response" {
			_, _ = w.Write(bytes.Repeat([]byte("r"), 2048))
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	uploadPath := filepath.Join(t.TempDir(), "upload.bin")
	if err := os.WriteFile(uploadPath, bytes.Repeat([]byte("u"), 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	upload := filepath.ToSlash(uploadPath)
	successPage := fmt.Sprintf(`<vbx>
#use net
web.Write("OK:" & net.PostFile(%q, %q, "application/octet-stream"))
</vbx>`, upstream.URL+"/small-response", upload)
	errorPage := fmt.Sprintf(`<vbx>
#use net
web.Write("ERR:" & ErrorText(net.PostFile(%q, %q, "application/octet-stream")))
</vbx>`, upstream.URL+"/large-response", upload)
	site := newSiteWithOptions(t, netLimitOptions(t, upstream.URL, "1kb", "10mb"), map[string]string{
		"small.html": successPage,
		"large.html": errorPage,
	})

	resp, err := site.Handle(coreRequest(http.MethodGet, "/small.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status() != http.StatusOK || resp.Body() != "OK:ok" {
		t.Fatalf("kleine Antwort auf großen Upload = %d %q", resp.Status(), resp.Body())
	}

	resp, err = site.Handle(coreRequest(http.MethodGet, "/large.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if body := resp.Body(); !strings.Contains(body, "max_response_size") {
		t.Fatalf("zu große PostFile-Antwort = %q", body)
	}
}

func TestPostAndPostFormResponsesAreLimited(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		large := strings.HasSuffix(r.URL.Path, "/large") || r.URL.Query().Get("token") == "large"
		if large {
			_, _ = w.Write(bytes.Repeat([]byte("p"), 2048))
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, netLimitOptions(t, upstream.URL, "1kb", "10mb"), map[string]string{
		"post-small.html": `<vbx>
#use net
web.Write("OK:" & net.Post("` + upstream.URL + `/small", "data"))
</vbx>`,
		"post-large.html": fmt.Sprintf(`<vbx>
#use net
web.Write("ERR:" & ErrorText(net.Post(%q, "data", "", 2, 1, 5)))
</vbx>`, upstream.URL+"/large"),
		"form-small.html": fmt.Sprintf(`<vbx>
#use net
web.Write("OK:" & net.PostForm(%q, "small", "titel", "text"))
</vbx>`, upstream.URL),
		"form-large.html": fmt.Sprintf(`<vbx>
#use net
web.Write("ERR:" & ErrorText(net.PostForm(%q, "large", "titel", "text")))
</vbx>`, upstream.URL),
	})

	for _, name := range []string{"post-small.html", "form-small.html"} {
		resp, err := site.Handle(coreRequest(http.MethodGet, "/"+name, ""))
		if err != nil {
			t.Fatal(err)
		}
		if resp.Status() != http.StatusOK || resp.Body() != "OK:ok" {
			t.Fatalf("%s = %d %q", name, resp.Status(), resp.Body())
		}
	}
	for _, name := range []string{"post-large.html", "form-large.html"} {
		resp, err := site.Handle(coreRequest(http.MethodGet, "/"+name, ""))
		if err != nil {
			t.Fatal(err)
		}
		if body := resp.Body(); resp.Status() != http.StatusOK || !strings.Contains(body, "max_response_size") {
			t.Fatalf("%s = %d %q", name, resp.Status(), body)
		}
	}
	if got := hits.Load(); got != 4 {
		t.Fatalf("Upstream-Hits = %d, erwartet 4 (keine Wiederholung nach Größenüberschreitung)", got)
	}
}

func TestOversizeResponseClosesConnection(t *testing.T) {
	started := make(chan struct{})
	canceled := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, _ := w.(http.Flusher)
		_, _ = w.Write(bytes.Repeat([]byte("x"), 2048))
		if flusher != nil {
			flusher.Flush()
		}
		close(started)
		select {
		case <-r.Context().Done():
			close(canceled)
		case <-time.After(3 * time.Second):
		}
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, netLimitOptions(t, upstream.URL, "1kb", "10mb"), map[string]string{
		"index.html": getErrorPageForURL(upstream.URL + "/big"),
	})
	resp, err := site.Handle(coreRequest(http.MethodGet, "/index.html", ""))
	if err != nil {
		t.Fatal(err)
	}
	if body := resp.Body(); !strings.Contains(body, "max_response_size") {
		t.Fatalf("Antwort = %q", body)
	}
	select {
	case <-started:
	default:
		t.Fatal("Upstream-Handler wurde nicht ausgeführt")
	}
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("Verbindung wurde nach Größenüberschreitung nicht geschlossen")
	}
}

func TestInvalidNetLimitRejectedBySite(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(`<vbx>web.Write("ok")</vbx>`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := New(dir, Options{Logger: ssrfTestLogger(), NetLimit: &netlimit.Config{
		MaxResponseSize: "1tb",
		MaxDownloadSize: "1mb",
	}})
	if err == nil || !strings.Contains(err.Error(), "security.net") {
		t.Fatalf("New mit ungültigem NetLimit: %v", err)
	}
}

func TestOversizeResponseDoesNotBlockOtherRequests(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	releaseStream := func() { once.Do(func() { close(release) }) }
	defer releaseStream()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stream" {
			flusher, _ := w.(http.Flusher)
			_, _ = w.Write(bytes.Repeat([]byte("s"), 128))
			if flusher != nil {
				flusher.Flush()
			}
			close(started)
			<-release
			_, _ = w.Write(bytes.Repeat([]byte("s"), 2048))
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()

	site := newSiteWithOptions(t, netLimitOptions(t, upstream.URL, "1kb", "10mb"), map[string]string{
		"stream.html": getErrorPageForURL(upstream.URL + "/stream"),
		"fast.html":   `<vbx>web.Write("schnell")</vbx>`,
	})
	done := make(chan string, 1)
	go func() {
		resp, err := site.Handle(coreRequest(http.MethodGet, "/stream.html", ""))
		if err != nil {
			done <- err.Error()
			return
		}
		done <- resp.Body()
	}()

	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("Stream wurde nicht gestartet")
	}

	fastDone := make(chan struct{})
	go func() {
		resp, err := site.Handle(coreRequest(http.MethodGet, "/fast.html", ""))
		if err == nil && resp.Status() == http.StatusOK && resp.Body() == "schnell" {
			close(fastDone)
		}
	}()
	select {
	case <-fastDone:
	case <-time.After(2 * time.Second):
		t.Fatal("parallele Anfrage wurde durch zu große Antwort blockiert")
	}
	releaseStream()
	select {
	case body := <-done:
		if !strings.Contains(body, "max_response_size") {
			t.Fatalf("Stream-Antwort = %q", body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stream-Anfrage wurde nicht beendet")
	}
}
