package web

import (
	"strings"
	"testing"
)

func TestTextBoxEscapesAndAttributes(t *testing.T) {
	got, err := TextBox("name", `a"<b>`, FieldOptions{"class": "feld", "required": true})
	if err != nil {
		t.Fatal(err)
	}
	want := `<input type="text" name="name" value="a&#34;&lt;b&gt;" class="feld" required id="name">`
	if got != want {
		t.Errorf("TextBox = %q, erwartet %q", got, want)
	}
}

func TestTextAreaEscapesContent(t *testing.T) {
	got, err := TextArea("text", "a<b>", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<textarea name="text" id="text">a&lt;b&gt;</textarea>`; got != want {
		t.Errorf("TextArea = %q, erwartet %q", got, want)
	}
}

func TestCheckBoxAndRadio(t *testing.T) {
	got, err := CheckBox("agb", "on", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<input type="checkbox" name="agb" value="on" checked id="agb_on">`; got != want {
		t.Errorf("CheckBox = %q, erwartet %q", got, want)
	}
	got, err = RadioButton("farbe", "rot", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<input type="radio" name="farbe" value="rot" id="farbe_rot">`; got != want {
		t.Errorf("RadioButton = %q, erwartet %q", got, want)
	}
}

func TestSelectBoxOptions(t *testing.T) {
	choices := []Choice{
		{Value: "a", Label: "A"},
		{Value: "b", Label: "B", Disabled: true},
	}
	got, err := SelectBox("wahl", choices, []string{"b"}, false, FieldOptions{"empty": "-- wählen --", "class": "feld"})
	if err != nil {
		t.Fatal(err)
	}
	want := `<select name="wahl" class="feld" id="wahl"><option value="">-- wählen --</option><option value="a">A</option><option value="b" disabled selected>B</option></select>`
	if got != want {
		t.Errorf("SelectBox = %q, erwartet %q", got, want)
	}
}

func TestListBoxMultiple(t *testing.T) {
	choices := []Choice{{Value: "r", Label: "Rot"}, {Value: "b", Label: "Blau"}}
	got, err := SelectBox("farben", choices, []string{"r"}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := `<select name="farben" multiple size="4" id="farben"><option value="r" selected>Rot</option><option value="b">Blau</option></select>`
	if got != want {
		t.Errorf("SelectBox = %q, erwartet %q", got, want)
	}
}

func TestButtonLabelAndInput(t *testing.T) {
	got, err := Button(`Sagen "Ja"`, FieldOptions{"type": "button", "class": "knopf"})
	if err != nil {
		t.Fatal(err)
	}
	if want := `<button type="button" class="knopf">Sagen &#34;Ja&#34;</button>`; got != want {
		t.Errorf("Button = %q, erwartet %q", got, want)
	}
	got, err = Label("name", "Name", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<label for="name">Name</label>`; got != want {
		t.Errorf("Label = %q, erwartet %q", got, want)
	}
	got, err = Input("email", "mail", "a@b.de", nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := `<input type="email" name="mail" value="a@b.de" id="mail">`; got != want {
		t.Errorf("Input = %q, erwartet %q", got, want)
	}
}

func TestInputRejectsBadTypeAndAttributes(t *testing.T) {
	if _, err := Input("text onfocus=x", "name", "", nil); err == nil {
		t.Error("ungültiger Typ wurde akzeptiert")
	}
	if _, err := TextBox("name", "", FieldOptions{"onclick": "alert(1)"}); err == nil {
		t.Error("Ereignisattribut wurde akzeptiert")
	}
	if _, err := TextBox("name", "", FieldOptions{"class": "x", "data-feld": "y"}); err != nil {
		t.Errorf("gültige Attribute abgelehnt: %v", err)
	}
}

func TestValidateFieldRules(t *testing.T) {
	cases := []struct {
		name   string
		rules  string
		values []string
		want   string
	}{
		{"leer", "required", nil, "Name ist erforderlich."},
		{"ok", "required", []string{"x"}, ""},
		{"minlen", "minlen=3", []string{"ab"}, "Name muss mindestens 3 Zeichen lang sein."},
		{"maxlen", "maxlen=2", []string{"abc"}, "Name darf höchstens 2 Zeichen lang sein."},
		{"len", "len=2", []string{"abc"}, "Name muss genau 2 Zeichen lang sein."},
		{"email", "email", []string{"keine"}, "Name ist keine gültige E-Mail-Adresse."},
		{"url", "url", []string{"beispiel"}, "Name ist keine gültige URL."},
		{"number", "number", []string{"abc"}, "Name muss eine Zahl sein."},
		{"integer", "integer", []string{"1.5"}, "Name muss eine ganze Zahl sein."},
		{"min", "min=5", []string{"4"}, "Name muss mindestens 5 sein."},
		{"max", "max=5", []string{"6"}, "Name darf höchstens 5 sein."},
		{"pattern", `pattern=^[a-z]+$`, []string{"ABC"}, "Name hat ein ungültiges Format."},
		{"oneof", "oneof=rot|blau", []string{"grün"}, "Name muss einen der folgenden Werte haben: rot, blau."},
		{"checked", "checked", []string{"off"}, "Name muss ausgewählt sein."},
		{"optional leer", "minlen=3", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateField("Name", tc.rules, tc.values, nil)
			if err != nil {
				t.Fatalf("ValidateField: %v", err)
			}
			if got != tc.want {
				t.Errorf("Meldung = %q, erwartet %q", got, tc.want)
			}
		})
	}
}

func TestValidateFieldSameAndMultipleValues(t *testing.T) {
	got, err := ValidateField("Passwort", "same=passwort", []string{"a"}, func(name string) []string {
		if name == "passwort" {
			return []string{"b"}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "Passwort stimmt nicht mit passwort überein."; got != want {
		t.Errorf("same = %q, erwartet %q", got, want)
	}

	got, err = ValidateField("Farbe", "oneof=rot|blau", []string{"rot", "grün"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "grün") && !strings.Contains(got, "folgenden Werte") {
		t.Errorf("Mehrfachwert wurde nicht geprüft: %q", got)
	}
}

func TestValidateFieldRejectsUnknownRule(t *testing.T) {
	if _, err := ValidateField("Name", "zauber", nil, nil); err == nil {
		t.Error("unbekannte Regel wurde akzeptiert")
	}
	if _, err := ValidateField("Name", "min", nil, nil); err == nil {
		t.Error("Regel ohne Wert wurde akzeptiert")
	}
}
