package web

import (
	"strings"
	"testing"

	valpkg "vbx-core/value"
	webpkg "vbxw/web"
)

func formContext(t *testing.T, method, rawQuery, body string) (*webpkg.Context, *webpkg.Response) {
	t.Helper()
	req := webpkg.NewRequest()
	req.Method = method
	req.Path = "/form"
	req.RawQuery = rawQuery
	req.Body = []byte(body)
	if body != "" {
		req.Headers["Content-Type"] = []string{"application/x-www-form-urlencoded"}
	}
	if err := req.ParseQuery(); err != nil {
		t.Fatalf("ParseQuery: %v", err)
	}
	if err := req.ParseForm(); err != nil {
		t.Fatalf("ParseForm: %v", err)
	}
	resp := webpkg.NewResponse()
	return webpkg.NewContext(req, resp), resp
}

func TestWebFormValuesAndBinding(t *testing.T) {
	ctx, _ := formContext(t, "POST", "", "name=W%C3%B6rld&bio=%3Cb%3E&farbe=rot&farbe=blau&agb=on")
	if err := webpkg.Serve(ctx, func() error {
		values := callWeb(t, "FormValues", valpkg.StrVal("farbe"))
		if values.Kind != valpkg.KindArr || len(values.Arr) != 2 {
			t.Fatalf("FormValues = %+v", values)
		}
		if values.Arr[0].Str != "rot" || values.Arr[1].Str != "blau" {
			t.Errorf("FormValues = %v", values.Arr)
		}
		all := callWeb(t, "FormAllValues")
		if all.Kind != valpkg.KindMap || all.Map["farbe"].Kind != valpkg.KindArr {
			t.Fatalf("FormAllValues = %+v", all)
		}
		if v := callWeb(t, "FormBool", valpkg.StrVal("agb")); !v.Bool {
			t.Error("FormBool(agb) = false")
		}
		if v := callWeb(t, "FormBool", valpkg.StrVal("fehlt")); v.Bool {
			t.Error("FormBool(fehlt) = true")
		}

		box := callWeb(t, "TextBox", valpkg.StrVal("name"))
		if box.Kind == valpkg.KindError {
			t.Fatalf("TextBox: %s", box.Str)
		}
		if !strings.Contains(box.Str, `value="Wörld"`) || !strings.Contains(box.Str, `id="name"`) {
			t.Errorf("TextBox ohne Bindung: %s", box.Str)
		}
		area := callWeb(t, "TextArea", valpkg.StrVal("bio"))
		if !strings.Contains(area.Str, "&lt;b&gt;") {
			t.Errorf("TextArea nicht escaped: %s", area.Str)
		}
		check := callWeb(t, "CheckBox", valpkg.StrVal("agb"))
		if !strings.Contains(check.Str, "checked") {
			t.Errorf("CheckBox nicht gebunden: %s", check.Str)
		}
		radio := callWeb(t, "RadioButton", valpkg.StrVal("farbe"), valpkg.StrVal("rot"))
		if !strings.Contains(radio.Str, "checked") {
			t.Errorf("RadioButton nicht gebunden: %s", radio.Str)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWebFormComponents(t *testing.T) {
	ctx, _ := formContext(t, "POST", "", "farbe=rot&farbe=blau")
	if err := webpkg.Serve(ctx, func() error {
		choices := valpkg.Value{Kind: valpkg.KindArr, Arr: []valpkg.Value{
			valpkg.StrVal("rot"),
			valpkg.Value{Kind: valpkg.KindMap, Map: map[string]valpkg.Value{
				"value": valpkg.StrVal("blau"),
				"label": valpkg.StrVal("Blau"),
			}},
		}}
		list := callWeb(t, "ListBox", valpkg.StrVal("farbe"), choices)
		if list.Kind == valpkg.KindError {
			t.Fatalf("ListBox: %s", list.Str)
		}
		if !strings.Contains(list.Str, `multiple`) || strings.Count(list.Str, "selected") != 2 {
			t.Errorf("ListBox nicht korrekt gebunden: %s", list.Str)
		}
		combo := callWeb(t, "ComboBox", valpkg.StrVal("farbe"), choices)
		if strings.Contains(combo.Str, "multiple") {
			t.Errorf("ComboBox ist mehrfach: %s", combo.Str)
		}
		if strings.Count(combo.Str, "selected") != 1 {
			t.Errorf("ComboBox wählt nicht genau einen Wert: %s", combo.Str)
		}
		button := callWeb(t, "Button", valpkg.StrVal("Senden"))
		if !strings.Contains(button.Str, `type="submit"`) {
			t.Errorf("Button = %s", button.Str)
		}
		hidden := callWeb(t, "Hidden", valpkg.StrVal("token"), valpkg.StrVal("abc"))
		if !strings.Contains(hidden.Str, `type="hidden"`) || !strings.Contains(hidden.Str, `value="abc"`) {
			t.Errorf("Hidden = %s", hidden.Str)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWebValidation(t *testing.T) {
	ctx, _ := formContext(t, "POST", "", "email=keine&name=&passwort=a&passwort2=b&farbe=rot&farbe=gruen")
	if err := webpkg.Serve(ctx, func() error {
		if v := callWeb(t, "Validate", valpkg.StrVal("email"), valpkg.StrVal("required,email"), valpkg.StrVal("E-Mail")); v.Str != "E-Mail ist keine gültige E-Mail-Adresse." {
			t.Errorf("Validate(email) = %q", v.Str)
		}
		if v := callWeb(t, "Validate", valpkg.StrVal("fehlt"), valpkg.StrVal("minlen=3")); v.Str != "" {
			t.Errorf("leeres optionales Feld = %q", v.Str)
		}
		if v := callWeb(t, "Validate", valpkg.StrVal("passwort2"), valpkg.StrVal("same=passwort"), valpkg.StrVal("Wiederholung")); v.Str == "" {
			t.Error("same-Regel hat nicht angesprochen")
		}
		if v := callWeb(t, "Validate", valpkg.StrVal("farbe"), valpkg.StrVal("oneof=rot|blau")); !strings.Contains(v.Str, "gruen") && !strings.Contains(v.Str, "folgenden Werte") {
			t.Errorf("Mehrfachwert nicht geprüft: %q", v.Str)
		}

		rules := valpkg.Value{Kind: valpkg.KindMap, Map: map[string]valpkg.Value{
			"email": valpkg.StrVal("required,email"),
			"name":  valpkg.StrVal("required,minlen=3"),
		}}
		labels := valpkg.Value{Kind: valpkg.KindMap, Map: map[string]valpkg.Value{
			"email": valpkg.StrVal("E-Mail"),
			"name":  valpkg.StrVal("Name"),
		}}
		errors := callWeb(t, "ValidateAll", rules, labels)
		if errors.Kind != valpkg.KindMap {
			t.Fatalf("ValidateAll = %+v", errors)
		}
		if errors.Map["email"].Str != "E-Mail ist keine gültige E-Mail-Adresse." {
			t.Errorf("ValidateAll email = %q", errors.Map["email"].Str)
		}
		if errors.Map["name"].Str != "Name ist erforderlich." {
			t.Errorf("ValidateAll name = %q", errors.Map["name"].Str)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWebFormGetUsesQuery(t *testing.T) {
	ctx, _ := formContext(t, "GET", "name=Welt", "")
	if err := webpkg.Serve(ctx, func() error {
		box := callWeb(t, "TextBox", valpkg.StrVal("name"))
		if !strings.Contains(box.Str, `value="Welt"`) {
			t.Errorf("GET-Formular nicht gebunden: %s", box.Str)
		}
		values := callWeb(t, "FormValues", valpkg.StrVal("name"))
		if values.Kind != valpkg.KindArr || len(values.Arr) != 1 || values.Arr[0].Str != "Welt" {
			t.Errorf("FormValues(GET) = %+v", values)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWebEventAndAjax(t *testing.T) {
	ctx, _ := formContext(t, "POST", "ajax=1", "event=submit")
	if err := webpkg.Serve(ctx, func() error {
		if v := callWeb(t, "Event"); v.Str != "submit" {
			t.Errorf("Event = %q", v.Str)
		}
		if v := callWeb(t, "IsEvent", valpkg.StrVal("SUBMIT")); !v.Bool {
			t.Error("IsEvent ist nicht unabhängig von der Schreibweise")
		}
		if v := callWeb(t, "IsEvent", valpkg.StrVal("change")); v.Bool {
			t.Error("IsEvent(change) = true")
		}
		if v := callWeb(t, "IsAjax"); !v.Bool {
			t.Error("IsAjax = false")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWebFormRejectsBadOptions(t *testing.T) {
	ctx, _ := formContext(t, "POST", "", "")
	if err := webpkg.Serve(ctx, func() error {
		if v := callWeb(t, "TextBox", valpkg.StrVal("name"), valpkg.StrVal(""), valpkg.StrVal("keine Map")); v.Kind != valpkg.KindError {
			t.Errorf("Optionsfehler = %v", v.Kind)
		}
		if v := callWeb(t, "TextBox", valpkg.StrVal(""), valpkg.StrVal("x")); v.Kind != valpkg.KindError {
			t.Errorf("leerer Name = %v", v.Kind)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
