package vbxw

import (
	"fmt"
	"net/http"
	"os"

	"vbxw/internal/files"
)

// StaticFiles liefert eine Middleware, die vorhandene Dateien aus dir
// ausliefert und alle übrigen Anfragen an den nächsten Handler weiterreicht.
//
// Ausgeliefert werden nur GET und HEAD. Dotfiles, Verzeichnislisten und
// Pfadausbrüche sind ausgeschlossen; Verzeichnisse werden über eine
// vorhandene index.html bedient. Symbolische Verknüpfungen dürfen das
// freigegebene Verzeichnis nicht verlassen.
func StaticFiles(dir string) (Middleware, error) {
	root, err := files.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("statisches Verzeichnis %q: %w", dir, err)
	}
	statics := &staticFiles{root: root}
	return statics.middleware, nil
}

type staticFiles struct {
	root *files.Root
}

func (s *staticFiles) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		file, ok := s.root.Resolve(r.URL.Path)
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		f, err := os.Open(file)
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || info.IsDir() {
			next.ServeHTTP(w, r)
			return
		}
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	})
}
