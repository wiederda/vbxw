package web

import (
	"strings"
	"testing"

	"vbx-core/stdlib"
	valpkg "vbx-core/value"
	webpkg "vbxw/web"
)

// testWebContext ist der Ausführungskontext der gerade laufenden Testhilfe.
var testWebContext *webpkg.Context

// withContext führt fn mit ctx als Testkontext aus. Die Tests laufen
// nacheinander und innerhalb von fn synchron.
func withContext(ctx *webpkg.Context, fn func() error) error {
	previous := testWebContext
	testWebContext = ctx
	defer func() { testWebContext = previous }()
	return fn()
}

// callWeb ruft ein registriertes web.*-Builtin mit dem Testkontext auf.
func callWeb(t *testing.T, name string, args ...valpkg.Value) valpkg.Value {
	t.Helper()
	info, ok := stdlib.Lookup("web." + name)
	if !ok {
		t.Fatalf("web.%s ist nicht registriert", name)
	}
	return stdlib.Invoke(info, testWebContext, args)
}

func TestWebModuleRegistration(t *testing.T) {
	info, ok := stdlib.Lookup("web.Query")
	if !ok {
		t.Fatal("web.Query fehlt")
	}
	if info.Module != "web" {
		t.Errorf("Modul = %q, erwartet web", info.Module)
	}
	if stdlib.Enabled(info, map[string]bool{}) {
		t.Error("web.Query ist ohne #use web sichtbar")
	}
	if !stdlib.Enabled(info, map[string]bool{"web": true}) {
		t.Error("web.Query ist mit #use web nicht sichtbar")
	}
}

func TestWebWithoutContext(t *testing.T) {
	for _, name := range []string{
		"Method", "Path", "Query", "Header", "Body", "RemoteIP", "SessionID",
		"Event", "IsEvent", "IsAjax",
		"CSRFToken", "CSRFField", "CSRFValid",
		"Login", "Logout", "User", "IsLoggedIn", "SessionRegenerate",
		"Upload", "UploadSave",
		"FormValues", "FormAllValues", "FormBool",
		"TextBox", "TextArea", "Hidden", "Input", "CheckBox", "RadioButton",
		"Button", "Label", "ListBox", "ComboBox", "Validate", "ValidateAll",
	} {
		if name == "Button" {
			// Button erzeugt nur HTML und braucht keinen Webserver-Kontext.
			continue
		}
		v := callWeb(t, name, valpkg.StrVal("x"))
		if v.Kind != valpkg.KindError {
			t.Errorf("web.%s ohne Context = %v, erwartet Fehlerwert", name, v.Kind)
		}
	}
}

func TestWebRequestFunctions(t *testing.T) {
	req := webpkg.NewRequest()
	req.Method = "POST"
	req.Path = "/form"
	req.RawQuery = "name=W%C3%B6rld&leer="
	req.Headers = map[string][]string{"User-Agent": {"test"}}
	req.Body = []byte("feld=wert")
	req.Cookies = map[string]string{"sid": "abc"}
	req.RemoteIP = "127.0.0.1"
	req.Headers["Content-Type"] = []string{"application/x-www-form-urlencoded"}
	if err := req.ParseQuery(); err != nil {
		t.Fatal(err)
	}
	if err := req.ParseForm(); err != nil {
		t.Fatal(err)
	}
	ctx := webpkg.NewContext(req, webpkg.NewResponse())

	err := withContext(ctx, func() error {
		if got := callWeb(t, "Method"); got.Str != "POST" {
			t.Errorf("Method = %q", got.Str)
		}
		if got := callWeb(t, "Path"); got.Str != "/form" {
			t.Errorf("Path = %q", got.Str)
		}
		if got := callWeb(t, "Query", valpkg.StrVal("name")); got.Str != "Wörld" {
			t.Errorf("Query = %q", got.Str)
		}
		if got := callWeb(t, "Query", valpkg.StrVal("fehlt"), valpkg.StrVal("standard")); got.Str != "standard" {
			t.Errorf("Query-Standard = %q", got.Str)
		}
		if got := callWeb(t, "Header", valpkg.StrVal("user-agent")); got.Str != "test" {
			t.Errorf("Header = %q (Schreibweise nicht normalisiert?)", got.Str)
		}
		if got := callWeb(t, "Body"); got.Str != "feld=wert" {
			t.Errorf("Body = %q", got.Str)
		}
		if got := callWeb(t, "Form", valpkg.StrVal("feld")); got.Str != "wert" {
			t.Errorf("Form = %q", got.Str)
		}
		if got := callWeb(t, "Cookie", valpkg.StrVal("sid")); got.Str != "abc" {
			t.Errorf("Cookie = %q", got.Str)
		}
		if got := callWeb(t, "RemoteIP"); got.Str != "127.0.0.1" {
			t.Errorf("RemoteIP = %q", got.Str)
		}
		if got := callWeb(t, "QueryAll"); got.Kind != valpkg.KindMap || got.Map["name"].Str != "Wörld" {
			t.Errorf("QueryAll = %+v", got)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

func TestWebResponseFunctions(t *testing.T) {
	resp := webpkg.NewResponse()
	ctx := webpkg.NewContext(webpkg.NewRequest(), resp)

	if err := withContext(ctx, func() error {
		if v := callWeb(t, "SetStatus", valpkg.NumVal(404)); !valpkg.ToBool(v) {
			t.Fatalf("SetStatus: %v", v)
		}
		if v := callWeb(t, "SetStatus", valpkg.NumVal(999)); v.Kind != valpkg.KindError {
			t.Errorf("ungültiger Status = %v, erwartet Fehlerwert", v.Kind)
		}
		callWeb(t, "SetHeader", valpkg.StrVal("X-Test"), valpkg.StrVal("1"))
		callWeb(t, "SetContentType", valpkg.StrVal("application/json"))
		if got := callWeb(t, "Write", valpkg.StrVal("Hallo")); got.Num != 5 {
			t.Errorf("Write = %v", got.Num)
		}
		if v := callWeb(t, "Redirect", valpkg.StrVal("/neu"), valpkg.NumVal(303)); !valpkg.ToBool(v) {
			t.Error("Redirect abgelehnt")
		}
		if v := callWeb(t, "SetCookie", valpkg.StrVal("sid"), valpkg.StrVal("abc"), valpkg.Value{
			Kind: valpkg.KindMap,
			Map: map[string]valpkg.Value{
				"path":     valpkg.StrVal("/"),
				"httpOnly": valpkg.BoolVal(true),
				"sameSite": valpkg.StrVal("lax"),
			},
		}); !valpkg.ToBool(v) {
			t.Error("SetCookie abgelehnt")
		}
		if v := callWeb(t, "DeleteCookie", valpkg.StrVal("alt")); !valpkg.ToBool(v) {
			t.Error("DeleteCookie abgelehnt")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if resp.Status() != 303 {
		t.Errorf("Status = %d, erwartet 303 (Redirect gewinnt)", resp.Status())
	}
	if resp.Header("X-Test") != "1" {
		t.Error("Header fehlt")
	}
	if resp.ContentType() != "application/json" {
		t.Errorf("ContentType = %q", resp.ContentType())
	}
	if resp.Body() != "Hallo" {
		t.Errorf("Body = %q", resp.Body())
	}
	cookies := resp.Cookies()
	if len(cookies) != 2 {
		t.Fatalf("%d Cookies, erwartet 2", len(cookies))
	}
	if cookies[0].HttpOnly != true || cookies[0].SameSite != "lax" {
		t.Errorf("Cookie-Optionen: %+v", cookies[0])
	}
	if cookies[1].MaxAge != -1 {
		t.Errorf("Löschcookie MaxAge = %d", cookies[1].MaxAge)
	}
}

func TestWebHtmlEscapes(t *testing.T) {
	got := callWeb(t, "Html", valpkg.StrVal(`<b>fett</b>`))
	if got.Str != "&lt;b&gt;fett&lt;/b&gt;" {
		t.Errorf("Html = %q", got.Str)
	}
	if got := callWeb(t, "Html", valpkg.StrVal("ä")); got.Str != "&auml;" {
		t.Errorf("Umlaut = %q", got.Str)
	}
}

func TestWebRenderEscapes(t *testing.T) {
	data := valpkg.Value{Kind: valpkg.KindMap, Map: map[string]valpkg.Value{
		"Name": valpkg.StrVal(`<script>alert(1)</script>`),
	}}
	got := callWeb(t, "Render", valpkg.StrVal("<p>{{.Name}}</p>"), data)
	if got.Kind == valpkg.KindError {
		t.Fatalf("Render: %s", got.Str)
	}
	if strings.Contains(got.Str, "<script>") {
		t.Errorf("Render nicht escaped: %s", got.Str)
	}
}

func TestWebSessions(t *testing.T) {
	resp := webpkg.NewResponse()
	ctx := webpkg.NewContext(webpkg.NewRequest(), resp)
	var id string

	if err := withContext(ctx, func() error {
		if v := callWeb(t, "SessionID"); v.Str != "" {
			t.Errorf("unerwartete Session-ID %q", v.Str)
		}
		got := callWeb(t, "SessionStart")
		if got.Kind == valpkg.KindError {
			t.Fatalf("SessionStart: %s", got.Str)
		}
		id = got.Str
		if v := callWeb(t, "SessionSet", valpkg.StrVal("name"), valpkg.StrVal("Welt")); !valpkg.ToBool(v) {
			t.Fatal("SessionSet fehlgeschlagen")
		}
		if v := callWeb(t, "SessionGet", valpkg.StrVal("name")); v.Str != "Welt" {
			t.Errorf("SessionGet = %q", v.Str)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	defer webpkg.Sessions().Destroy(id)

	// Folgerequest mit Cookie.
	req2 := webpkg.NewRequest()
	req2.SetCookie(webpkg.SessionCookieName, id)
	ctx2 := webpkg.NewContext(req2, webpkg.NewResponse())
	if err := withContext(ctx2, func() error {
		if v := callWeb(t, "SessionID"); v.Str != id {
			t.Errorf("SessionID = %q, erwartet %q", v.Str, id)
		}
		if v := callWeb(t, "SessionGet", valpkg.StrVal("name")); v.Str != "Welt" {
			t.Errorf("SessionGet = %q", v.Str)
		}
		if v := callWeb(t, "SessionDelete", valpkg.StrVal("name")); !valpkg.ToBool(v) {
			t.Error("SessionDelete fehlgeschlagen")
		}
		if v := callWeb(t, "SessionGet", valpkg.StrVal("name"), valpkg.StrVal("leer")); v.Str != "leer" {
			t.Errorf("SessionGet nach Delete = %q", v.Str)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
