package vbxhtml

import (
    "fmt"
    "io"
    "net/http"
    "net/http/httptest"
    "os"
    "path/filepath"
    "testing"
    "time"
)

func TestDebugCrash(t *testing.T) {
    started := make(chan struct{})
    release := make(chan struct{})
    upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        close(started)
        <-release
        io.WriteString(w, "langsam")
    }))
    defer upstream.Close()
    dir := t.TempDir()
    os.WriteFile(filepath.Join(dir,"index.html"), []byte(fmt.Sprintf(`<vbx>
#use net
Dim antwort = net.Get("%s/slow")
web.Write("alt:" & antwort)
</vbx>`, upstream.URL)), 0o644)
    site, err := New(dir, Options{SSRF: allowTestTarget(t, upstream.URL)})
    if err != nil { t.Fatal(err) }
    done := make(chan string, 1)
    go func() {
        resp, err := site.Handle(coreRequest(http.MethodGet, "/", ""))
        fmt.Fprintln(os.Stderr, "DEBUG goroutine resp", resp, err)
        done <- "ok"
    }()
    <-started
    time.Sleep(100 * time.Millisecond)
    close(release)
    select {
    case <-done:
        fmt.Fprintln(os.Stderr, "DEBUG done")
    case <-time.After(5*time.Second):
        t.Fatal("timeout")
    }
}
