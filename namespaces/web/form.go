package web

import (
	"sort"
	"strings"

	"vbx-core/stdlib"
	valpkg "vbx-core/value"
	webpkg "vbxw/web"
)

// webAbsent meldet ein nicht übergebenes optionales Argument.
func webAbsent(v valpkg.Value) bool {
	switch v.Kind {
	case valpkg.KindInvalid, valpkg.KindUndefined, valpkg.KindNil, valpkg.KindNone, valpkg.KindNull:
		return true
	}
	return false
}

func webArgAt(args []valpkg.Value, i int) valpkg.Value {
	if i >= 0 && i < len(args) {
		return args[i]
	}
	return valpkg.Value{}
}

// webFieldOptions wandelt eine VBX-Map in HTML-Attribute um.
func webFieldOptions(v valpkg.Value) (webpkg.FieldOptions, string) {
	opts := webpkg.FieldOptions{}
	if webAbsent(v) {
		return opts, ""
	}
	if v.Kind != valpkg.KindMap {
		return nil, "Optionen müssen eine Map sein"
	}
	for key, value := range v.Map {
		switch value.Kind {
		case valpkg.KindInvalid, valpkg.KindUndefined, valpkg.KindNil, valpkg.KindNone, valpkg.KindNull:
			opts[key] = nil
		case valpkg.KindBool:
			opts[key] = value.Bool
		case valpkg.KindNum:
			opts[key] = value.Num
		case valpkg.KindStr:
			opts[key] = value.Str
		default:
			opts[key] = valpkg.ToString(value)
		}
	}
	return opts, ""
}

func webOptionTruthy(v any) bool {
	switch value := v.(type) {
	case bool:
		return value
	case string:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1", "yes", "on", "wahr":
			return true
		}
		return false
	case float64:
		return value != 0
	case int:
		return value != 0
	default:
		return false
	}
}

func webStringList(v valpkg.Value) []string {
	switch v.Kind {
	case valpkg.KindStr, valpkg.KindNum, valpkg.KindBool:
		return []string{valpkg.ToString(v)}
	case valpkg.KindArr:
		out := make([]string, 0, len(v.Arr))
		for _, item := range v.Arr {
			out = append(out, valpkg.ToString(item))
		}
		return out
	}
	return nil
}

func webStringArray(values []string) valpkg.Value {
	arr := make([]valpkg.Value, len(values))
	for i, value := range values {
		arr[i] = valpkg.StrVal(value)
	}
	return valpkg.Value{Kind: valpkg.KindArr, Arr: arr}
}

// webChoices wandelt ein VBX-Array oder eine VBX-Map in Auswahlmöglichkeiten
// um. Bei einer Map sind die Schlüssel die Werte und die Map-Werte die
// Beschriftungen.
func webChoices(v valpkg.Value) ([]webpkg.Choice, string) {
	switch v.Kind {
	case valpkg.KindInvalid, valpkg.KindUndefined, valpkg.KindNil, valpkg.KindNone, valpkg.KindNull:
		return nil, ""
	case valpkg.KindArr:
		out := make([]webpkg.Choice, 0, len(v.Arr))
		for _, item := range v.Arr {
			choice, msg := webChoice(item)
			if msg != "" {
				return nil, msg
			}
			out = append(out, choice)
		}
		return out, ""
	case valpkg.KindMap:
		keys := make([]string, 0, len(v.Map))
		for key := range v.Map {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		out := make([]webpkg.Choice, 0, len(keys))
		for _, key := range keys {
			out = append(out, webpkg.Choice{Value: key, Label: valpkg.ToString(v.Map[key])})
		}
		return out, ""
	case valpkg.KindStr, valpkg.KindNum, valpkg.KindBool:
		s := valpkg.ToString(v)
		return []webpkg.Choice{{Value: s, Label: s}}, ""
	default:
		return nil, "Auswahl muss ein Array oder eine Map sein"
	}
}

func webChoice(v valpkg.Value) (webpkg.Choice, string) {
	switch v.Kind {
	case valpkg.KindStr, valpkg.KindNum, valpkg.KindBool:
		s := valpkg.ToString(v)
		return webpkg.Choice{Value: s, Label: s}, ""
	case valpkg.KindMap:
		value, hasValue := v.Map["value"]
		label, hasLabel := v.Map["label"]
		if !hasValue && !hasLabel {
			return webpkg.Choice{}, "Eintrag benötigt value oder label"
		}
		choice := webpkg.Choice{Value: valpkg.ToString(value), Label: valpkg.ToString(label)}
		if choice.Value == "" {
			choice.Value = choice.Label
		}
		if choice.Label == "" {
			choice.Label = choice.Value
		}
		if disabled, ok := v.Map["disabled"]; ok {
			choice.Disabled = valpkg.ToBool(disabled)
		}
		return choice, ""
	default:
		return webpkg.Choice{}, "ungültiger Eintrag in der Auswahl"
	}
}

func webSelectedValues(ctx *webpkg.Context, name string, v valpkg.Value, present bool) []string {
	if present && !webAbsent(v) {
		return webStringList(v)
	}
	return ctx.Request.FieldValues(name)
}

func webStringMap(v valpkg.Value) (map[string]string, string) {
	if webAbsent(v) {
		return nil, ""
	}
	if v.Kind != valpkg.KindMap {
		return nil, "Map erwartet"
	}
	out := make(map[string]string, len(v.Map))
	for key, value := range v.Map {
		out[key] = valpkg.ToString(value)
	}
	return out, ""
}

func initWebFormFunctions() {
	ns := "web"

	// ---------------------------------------------------------------
	// Formularwerte
	// ---------------------------------------------------------------

	stdlib.RegisterScoped(ns+".FormValues", "web", "name", "Liefert alle Werte eines Formularfelds als Array. Bei GET-Formularen werden die Query-Parameter ausgewertet.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.FormValues: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		return webStringArray(ctx.Request.FieldValues(valpkg.ToString(args[0])))
	})

	stdlib.RegisterScoped(ns+".FormAllValues", "web", "", "Liefert alle Formular- und Query-Werte als Map mit je einem Array aller Werte.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		values := ctx.Request.AllFieldValues()
		out := make(map[string]valpkg.Value, len(values))
		for key, list := range values {
			out[key] = webStringArray(list)
		}
		return valpkg.Value{Kind: valpkg.KindMap, Map: out}
	})

	stdlib.RegisterScoped(ns+".FormBool", "web", "name", "Liefert true, wenn ein Formularfeld einen wahren Wert enthält (Checkbox).", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.FormBool: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		for _, value := range ctx.Request.FieldValues(valpkg.ToString(args[0])) {
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "true", "1", "yes", "on", "wahr":
				return valpkg.BoolVal(true)
			}
		}
		return valpkg.BoolVal(false)
	})

	// ---------------------------------------------------------------
	// Formularelemente
	// ---------------------------------------------------------------

	stdlib.RegisterScoped(ns+".TextBox", "web", "name, [value], [options]", "Erzeugt ein einzeiliges Eingabefeld. Ohne value wird der aktuelle Formularwert übernommen.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.TextBox: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[0])
		value := ctx.Request.FieldValue(name)
		if len(args) >= 2 && !webAbsent(args[1]) {
			value = valpkg.ToString(args[1])
		}
		opts, msg := webFieldOptions(webArgAt(args, 2))
		if msg != "" {
			return valpkg.ErrorVal("web.TextBox: " + msg)
		}
		out, err := webpkg.TextBox(name, value, opts)
		if err != nil {
			return valpkg.ErrorVal("web.TextBox: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".TextArea", "web", "name, [value], [options]", "Erzeugt ein mehrzeiliges Eingabefeld. Ohne value wird der aktuelle Formularwert übernommen.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.TextArea: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[0])
		value := ctx.Request.FieldValue(name)
		if len(args) >= 2 && !webAbsent(args[1]) {
			value = valpkg.ToString(args[1])
		}
		opts, msg := webFieldOptions(webArgAt(args, 2))
		if msg != "" {
			return valpkg.ErrorVal("web.TextArea: " + msg)
		}
		out, err := webpkg.TextArea(name, value, opts)
		if err != nil {
			return valpkg.ErrorVal("web.TextArea: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".Hidden", "web", "name, [value], [options]", "Erzeugt ein verstecktes Eingabefeld.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.Hidden: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[0])
		value := ctx.Request.FieldValue(name)
		if len(args) >= 2 && !webAbsent(args[1]) {
			value = valpkg.ToString(args[1])
		}
		opts, msg := webFieldOptions(webArgAt(args, 2))
		if msg != "" {
			return valpkg.ErrorVal("web.Hidden: " + msg)
		}
		out, err := webpkg.Hidden(name, value, opts)
		if err != nil {
			return valpkg.ErrorVal("web.Hidden: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".Input", "web", "type, name, [value], [options]", "Erzeugt ein Eingabefeld eines beliebigen HTML-Typs.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.Input: Typ und Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[1])
		value := ctx.Request.FieldValue(name)
		if len(args) >= 3 && !webAbsent(args[2]) {
			value = valpkg.ToString(args[2])
		}
		opts, msg := webFieldOptions(webArgAt(args, 3))
		if msg != "" {
			return valpkg.ErrorVal("web.Input: " + msg)
		}
		out, err := webpkg.Input(valpkg.ToString(args[0]), name, value, opts)
		if err != nil {
			return valpkg.ErrorVal("web.Input: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".CheckBox", "web", "name, [value], [checked], [options]", "Erzeugt eine Checkbox. Ohne checked wird der aktuelle Formularwert ausgewertet.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.CheckBox: Name benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[0])
		value := "on"
		if len(args) >= 2 && !webAbsent(args[1]) {
			if s := valpkg.ToString(args[1]); s != "" {
				value = s
			}
		}
		checked := false
		if len(args) >= 3 && !webAbsent(args[2]) {
			checked = valpkg.ToBool(args[2])
		} else {
			checked = webContains(ctx.Request.FieldValues(name), value)
		}
		opts, msg := webFieldOptions(webArgAt(args, 3))
		if msg != "" {
			return valpkg.ErrorVal("web.CheckBox: " + msg)
		}
		out, err := webpkg.CheckBox(name, value, checked, opts)
		if err != nil {
			return valpkg.ErrorVal("web.CheckBox: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".RadioButton", "web", "name, value, [checked], [options]", "Erzeugt einen Radiobutton einer Gruppe.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.RadioButton: Name und Wert benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[0])
		value := valpkg.ToString(args[1])
		checked := false
		if len(args) >= 3 && !webAbsent(args[2]) {
			checked = valpkg.ToBool(args[2])
		} else {
			checked = webContains(ctx.Request.FieldValues(name), value)
		}
		opts, msg := webFieldOptions(webArgAt(args, 3))
		if msg != "" {
			return valpkg.ErrorVal("web.RadioButton: " + msg)
		}
		out, err := webpkg.RadioButton(name, value, checked, opts)
		if err != nil {
			return valpkg.ErrorVal("web.RadioButton: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".Button", "web", "text, [options]", "Erzeugt einen Button. type ist standardmäßig submit.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		opts, msg := webFieldOptions(webArgAt(args, 1))
		if msg != "" {
			return valpkg.ErrorVal("web.Button: " + msg)
		}
		out, err := webpkg.Button(webArg(args, 0, ""), opts)
		if err != nil {
			return valpkg.ErrorVal("web.Button: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".Label", "web", "forID, text, [options]", "Erzeugt eine Beschriftung für ein Formularelement.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.Label: Ziel und Text benötigt")
		}
		opts, msg := webFieldOptions(webArgAt(args, 2))
		if msg != "" {
			return valpkg.ErrorVal("web.Label: " + msg)
		}
		out, err := webpkg.Label(valpkg.ToString(args[0]), valpkg.ToString(args[1]), opts)
		if err != nil {
			return valpkg.ErrorVal("web.Label: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".ListBox", "web", "name, choices, [selected], [options]", "Erzeugt eine Auswahlliste mit Mehrfachauswahl (Standard). Ohne selected werden aktuelle Formularwerte übernommen.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.ListBox: Name und Auswahl benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[0])
		choices, msg := webChoices(args[1])
		if msg != "" {
			return valpkg.ErrorVal("web.ListBox: " + msg)
		}
		selected := webSelectedValues(ctx, name, webArgAt(args, 2), len(args) >= 3)
		opts, msg := webFieldOptions(webArgAt(args, 3))
		if msg != "" {
			return valpkg.ErrorVal("web.ListBox: " + msg)
		}
		multiple := true
		if raw, ok := opts["multiple"]; ok {
			multiple = webOptionTruthy(raw)
			delete(opts, "multiple")
		}
		out, err := webpkg.SelectBox(name, choices, selected, multiple, opts)
		if err != nil {
			return valpkg.ErrorVal("web.ListBox: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	stdlib.RegisterScoped(ns+".ComboBox", "web", "name, choices, [selected], [options]", "Erzeugt eine Auswahlliste mit einfacher Auswahl. Ohne selected werden aktuelle Formularwerte übernommen.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.ComboBox: Name und Auswahl benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[0])
		choices, msg := webChoices(args[1])
		if msg != "" {
			return valpkg.ErrorVal("web.ComboBox: " + msg)
		}
		selected := webSelectedValues(ctx, name, webArgAt(args, 2), len(args) >= 3)
		if len(selected) > 1 {
			selected = selected[:1]
		}
		opts, msg := webFieldOptions(webArgAt(args, 3))
		if msg != "" {
			return valpkg.ErrorVal("web.ComboBox: " + msg)
		}
		delete(opts, "multiple")
		out, err := webpkg.SelectBox(name, choices, selected, false, opts)
		if err != nil {
			return valpkg.ErrorVal("web.ComboBox: " + err.Error())
		}
		return valpkg.StrVal(out)
	})

	// ---------------------------------------------------------------
	// Validierung
	// ---------------------------------------------------------------

	stdlib.RegisterScoped(ns+".Validate", "web", "name, rules, [label]", "Prüft einen Formularwert gegen Regeln und liefert eine Meldung oder einen leeren String.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 2 {
			return valpkg.ErrorVal("web.Validate: Name und Regeln benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		name := valpkg.ToString(args[0])
		label := name
		if len(args) >= 3 && !webAbsent(args[2]) {
			label = valpkg.ToString(args[2])
		}
		message, err := webpkg.ValidateField(label, valpkg.ToString(args[1]), ctx.Request.FieldValues(name), func(field string) []string {
			return ctx.Request.FieldValues(field)
		})
		if err != nil {
			return valpkg.ErrorVal("web.Validate: " + err.Error())
		}
		return valpkg.StrVal(message)
	})

	stdlib.RegisterScoped(ns+".ValidateAll", "web", "rules, [labels]", "Prüft mehrere Felder. rules und labels sind Maps; Rückgabe ist eine Map mit Meldungen der ungültigen Felder.", func(execCtx any, args []valpkg.Value) valpkg.Value {
		if len(args) < 1 {
			return valpkg.ErrorVal("web.ValidateAll: Regeln benötigt")
		}
		ctx, errVal := webContext(execCtx)
		if ctx == nil {
			return errVal
		}
		if args[0].Kind != valpkg.KindMap {
			return valpkg.ErrorVal("web.ValidateAll: Regeln müssen eine Map sein")
		}
		labels, msg := webStringMap(webArgAt(args, 1))
		if msg != "" {
			return valpkg.ErrorVal("web.ValidateAll: " + msg)
		}
		fields := make([]string, 0, len(args[0].Map))
		for field := range args[0].Map {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		errors := make(map[string]valpkg.Value)
		for _, field := range fields {
			label := field
			if labels != nil && labels[field] != "" {
				label = labels[field]
			}
			message, err := webpkg.ValidateField(label, valpkg.ToString(args[0].Map[field]), ctx.Request.FieldValues(field), func(other string) []string {
				return ctx.Request.FieldValues(other)
			})
			if err != nil {
				return valpkg.ErrorVal("web.ValidateAll: " + field + ": " + err.Error())
			}
			if message != "" {
				errors[field] = valpkg.StrVal(message)
			}
		}
		return valpkg.Value{Kind: valpkg.KindMap, Map: errors}
	})
}

func webContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func init() { initWebFormFunctions() }
