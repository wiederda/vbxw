package web

import (
	"bytes"
	"mime/multipart"
	"os"
	"path/filepath"
	"testing"

	valpkg "vbx-core/value"
	webpkg "vbxw/web"
)

func TestWebCSRFBuiltins(t *testing.T) {
	ctx, _ := formContext(t, "GET", "", "")
	if err := webpkg.Serve(ctx, func() error {
		token := callWeb(t, "CSRFToken")
		if token.Kind != valpkg.KindStr || token.Str == "" {
			t.Fatalf("CSRFToken = %+v", token)
		}
		field := callWeb(t, "CSRFField")
		if field.Kind != valpkg.KindStr || !bytes.Contains([]byte(field.Str), []byte(`name="_csrf"`)) {
			t.Errorf("CSRFField = %q", field.Str)
		}
		if v := callWeb(t, "CSRFValid"); v.Bool {
			t.Error("CSRFValid ohne Token = true")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWebLoginBuiltins(t *testing.T) {
	ctx, _ := formContext(t, "POST", "", "")
	if err := webpkg.Serve(ctx, func() error {
		if v := callWeb(t, "Login", valpkg.StrVal("anna")); v.Kind == valpkg.KindError {
			t.Fatalf("Login: %s", v.Str)
		}
		if v := callWeb(t, "IsLoggedIn"); !v.Bool {
			t.Error("IsLoggedIn = false")
		}
		if v := callWeb(t, "User"); v.Str != "anna" {
			t.Errorf("User = %q", v.Str)
		}
		before := ctx.SessionID()
		regen := callWeb(t, "SessionRegenerate")
		if regen.Kind == valpkg.KindError || regen.Str == "" || regen.Str == before {
			t.Errorf("SessionRegenerate = %+v (alt %q)", regen, before)
		}
		if v := callWeb(t, "Logout"); v.Kind == valpkg.KindError {
			t.Fatalf("Logout: %s", v.Str)
		}
		if v := callWeb(t, "IsLoggedIn"); v.Bool {
			t.Error("IsLoggedIn nach Logout = true")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWebUploadBuiltins(t *testing.T) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("datei", "notiz.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("Hallo")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	req := webpkg.NewRequest()
	req.Method = "POST"
	req.Path = "/upload"
	req.Headers["Content-Type"] = []string{w.FormDataContentType()}
	req.Body = body.Bytes()
	if err := req.ParseMultipart(1 << 20); err != nil {
		t.Fatal(err)
	}
	ctx := webpkg.NewContext(req, webpkg.NewResponse())

	dir := t.TempDir()
	if err := webpkg.Serve(ctx, func() error {
		meta := callWeb(t, "Upload", valpkg.StrVal("datei"))
		if meta.Kind != valpkg.KindMap {
			t.Fatalf("Upload = %+v", meta)
		}
		if meta.Map["filename"].Str != "notiz.txt" || meta.Map["size"].Num != 5 {
			t.Errorf("Upload-Metadaten = %+v", meta.Map)
		}
		saved := callWeb(t, "UploadSave", valpkg.StrVal("datei"), valpkg.StrVal(dir))
		if saved.Kind == valpkg.KindError {
			t.Fatalf("UploadSave: %s", saved.Str)
		}
		if saved.Str != "notiz.txt" {
			t.Errorf("UploadSave = %q", saved.Str)
		}
		data, err := os.ReadFile(filepath.Join(dir, saved.Str))
		if err != nil {
			t.Fatalf("gespeicherte Datei: %v", err)
		}
		if string(data) != "Hallo" {
			t.Errorf("Inhalt = %q", data)
		}
		if missing := callWeb(t, "Upload", valpkg.StrVal("fehlt")); missing.Kind != valpkg.KindNull {
			t.Errorf("Upload(fehlt) = %v, erwartet Null", missing.Kind)
		}
		if missing := callWeb(t, "UploadSave", valpkg.StrVal("fehlt"), valpkg.StrVal(dir)); missing.Kind != valpkg.KindError {
			t.Errorf("UploadSave(fehlt) = %v, erwartet Fehler", missing.Kind)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
