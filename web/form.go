package web

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FieldOptions enthält zusätzliche HTML-Attribute für ein Formularelement.
// Ein boolescher Wert true erzeugt ein Attribut ohne Wert; false lässt es weg.
// Die Attribute name, value, type, checked und selected werden von den
// Elementfunktionen selbst gesetzt und deshalb aus den Optionen ignoriert.
type FieldOptions map[string]any

// Choice ist ein Eintrag einer Auswahlliste.
type Choice struct {
	Value    string
	Label    string
	Disabled bool
}

// attr ist ein einzelnes HTML-Attribut.
type attr struct {
	name    string
	value   string
	boolean bool
}

// attrBuilder sammelt Attribute in einer festen Reihenfolge. Dadurch bleibt
// die erzeugte Ausgabe auch bei Map-Optionen stabil.
type attrBuilder struct {
	list  []attr
	index map[string]int
}

func newAttrBuilder() *attrBuilder {
	return &attrBuilder{index: map[string]int{}}
}

func (b *attrBuilder) set(name, value string, boolean bool) {
	lower := strings.ToLower(name)
	item := attr{name: lower, value: value, boolean: boolean}
	if i, ok := b.index[lower]; ok {
		b.list[i] = item
		return
	}
	b.index[lower] = len(b.list)
	b.list = append(b.list, item)
}

func (b *attrBuilder) setDefault(name, value string, boolean bool) {
	if _, ok := b.index[strings.ToLower(name)]; !ok {
		b.set(name, value, boolean)
	}
}

func (b *attrBuilder) has(name string) bool {
	_, ok := b.index[strings.ToLower(name)]
	return ok
}

// addOptions übernimmt zusätzliche Attribute. reserved enthält Namen, die
// bereits durch die Elementfunktion belegt sind. Optionen überschreiben keine
// bereits gesetzten Basisattribute.
func (b *attrBuilder) addOptions(options FieldOptions, reserved map[string]bool) error {
	names := make([]string, 0, len(options))
	for name := range options {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		lower := strings.ToLower(name)
		if reserved[lower] {
			continue
		}
		if !validAttributeName(lower) {
			return fmt.Errorf("ungültiger Attributname %q", name)
		}
		switch v := options[name].(type) {
		case nil:
			continue
		case bool:
			if v {
				b.setDefault(lower, "", true)
			}
		case string:
			b.setDefault(lower, v, false)
		case int:
			b.setDefault(lower, strconv.Itoa(v), false)
		case int64:
			b.setDefault(lower, strconv.FormatInt(v, 10), false)
		case float64:
			b.setDefault(lower, strconv.FormatFloat(v, 'f', -1, 64), false)
		default:
			b.setDefault(lower, fmt.Sprint(v), false)
		}
	}
	return nil
}

func validAttributeName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_' || r == ':' || r == '.' {
			continue
		}
		return false
	}
	// Ereignisattribute würden Daten als Code ausführen.
	return !strings.HasPrefix(name, "on")
}

func renderElement(tag string, b *attrBuilder) string {
	var sb strings.Builder
	sb.WriteByte('<')
	sb.WriteString(tag)
	for _, item := range b.list {
		sb.WriteByte(' ')
		sb.WriteString(item.name)
		if !item.boolean {
			sb.WriteString(`="`)
			sb.WriteString(html.EscapeString(item.value))
			sb.WriteByte('"')
		}
	}
	return sb.String()
}

func inputTag(b *attrBuilder) string {
	return renderElement("input", b) + ">"
}

var (
	reservedInput = map[string]bool{
		"type": true, "name": true, "value": true, "checked": true, "selected": true,
	}
	reservedSelect = map[string]bool{
		"name": true, "multiple": true, "selected": true,
	}
)

// TextBox erzeugt ein einzeiliges Eingabefeld. name muss gesetzt sein; die id
// wird, falls nicht angegeben, aus dem Namen abgeleitet.
func TextBox(name, value string, options FieldOptions) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("Name darf nicht leer sein")
	}
	b := newAttrBuilder()
	b.set("type", "text", false)
	b.set("name", name, false)
	b.set("value", value, false)
	if err := b.addOptions(options, reservedInput); err != nil {
		return "", err
	}
	b.setDefault("id", name, false)
	return inputTag(b), nil
}

// TextArea erzeugt ein mehrzeiliges Eingabefeld.
func TextArea(name, value string, options FieldOptions) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("Name darf nicht leer sein")
	}
	b := newAttrBuilder()
	b.set("name", name, false)
	if err := b.addOptions(options, reservedInput); err != nil {
		return "", err
	}
	b.setDefault("id", name, false)
	return renderElement("textarea", b) + ">" + html.EscapeString(value) + "</textarea>", nil
}

// Hidden erzeugt ein verstecktes Eingabefeld.
func Hidden(name, value string, options FieldOptions) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("Name darf nicht leer sein")
	}
	b := newAttrBuilder()
	b.set("type", "hidden", false)
	b.set("name", name, false)
	b.set("value", value, false)
	if err := b.addOptions(options, reservedInput); err != nil {
		return "", err
	}
	return inputTag(b), nil
}

// Input erzeugt ein Eingabefeld des angegebenen Typs. Unbekannte Typen werden
// auf text abgebildet; der Typ darf nur aus Buchstaben, Ziffern und Bindestrich
// bestehen.
func Input(inputType, name, value string, options FieldOptions) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("Name darf nicht leer sein")
	}
	inputType = strings.ToLower(strings.TrimSpace(inputType))
	if inputType == "" {
		inputType = "text"
	}
	for _, r := range inputType {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return "", fmt.Errorf("ungültiger Eingabetyp %q", inputType)
		}
	}
	b := newAttrBuilder()
	b.set("type", inputType, false)
	b.set("name", name, false)
	if value != "" || inputType == "hidden" {
		b.set("value", value, false)
	}
	checked := false
	if v, ok := options["checked"]; ok && optionBool(v) {
		checked = true
	}
	if checked {
		b.set("checked", "", true)
	}
	if err := b.addOptions(options, reservedInput); err != nil {
		return "", err
	}
	b.setDefault("id", name, false)
	return inputTag(b), nil
}

// CheckBox erzeugt eine Checkbox. Leere Werte werden als "on" ausgegeben, wie
// es Browser ohne value-Attribut senden.
func CheckBox(name, value string, checked bool, options FieldOptions) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("Name darf nicht leer sein")
	}
	if value == "" {
		value = "on"
	}
	b := newAttrBuilder()
	b.set("type", "checkbox", false)
	b.set("name", name, false)
	b.set("value", value, false)
	if checked {
		b.set("checked", "", true)
	}
	if err := b.addOptions(options, reservedInput); err != nil {
		return "", err
	}
	b.setDefault("id", fieldID(name, value), false)
	return inputTag(b), nil
}

// RadioButton erzeugt einen Radiobutton einer Gruppe.
func RadioButton(name, value string, checked bool, options FieldOptions) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("Name darf nicht leer sein")
	}
	if value == "" {
		value = "on"
	}
	b := newAttrBuilder()
	b.set("type", "radio", false)
	b.set("name", name, false)
	b.set("value", value, false)
	if checked {
		b.set("checked", "", true)
	}
	if err := b.addOptions(options, reservedInput); err != nil {
		return "", err
	}
	b.setDefault("id", fieldID(name, value), false)
	return inputTag(b), nil
}

// Button erzeugt einen Button. type ist standardmäßig submit und kann über die
// Optionen geändert werden.
func Button(text string, options FieldOptions) (string, error) {
	btnType := "submit"
	if v, ok := options["type"]; ok {
		if s := strings.TrimSpace(optionString(v)); s != "" {
			btnType = strings.ToLower(s)
		}
	}
	b := newAttrBuilder()
	b.set("type", btnType, false)
	if err := b.addOptions(options, map[string]bool{"type": true}); err != nil {
		return "", err
	}
	return renderElement("button", b) + ">" + html.EscapeString(text) + "</button>", nil
}

// Label erzeugt eine Beschriftung. forID verweist auf die id des Elements.
func Label(forID, text string, options FieldOptions) (string, error) {
	b := newAttrBuilder()
	if forID != "" {
		b.set("for", forID, false)
	}
	if err := b.addOptions(options, nil); err != nil {
		return "", err
	}
	return renderElement("label", b) + ">" + html.EscapeString(text) + "</label>", nil
}

// SelectBox erzeugt eine Auswahlliste. multiple steuert Mehrfachauswahl; bei
// mehreren Zeilen wird standardmäßig size=4 gesetzt. Die Sonderoption empty
// fügt einen leeren Eintrag mit dem angegebenen Text am Anfang ein.
func SelectBox(name string, choices []Choice, selected []string, multiple bool, options FieldOptions) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("Name darf nicht leer sein")
	}
	opts := make(FieldOptions, len(options))
	for k, v := range options {
		opts[k] = v
	}
	emptyLabel := ""
	hasEmpty := false
	if v, ok := opts["empty"]; ok {
		emptyLabel = optionString(v)
		hasEmpty = true
		delete(opts, "empty")
	}
	b := newAttrBuilder()
	b.set("name", name, false)
	if multiple {
		b.set("multiple", "", true)
	}
	if err := b.addOptions(opts, reservedSelect); err != nil {
		return "", err
	}
	if multiple {
		b.setDefault("size", "4", false)
	}
	b.setDefault("id", name, false)

	chosen := make(map[string]bool, len(selected))
	for _, value := range selected {
		chosen[value] = true
	}

	var sb strings.Builder
	sb.WriteString(renderElement("select", b))
	sb.WriteByte('>')
	if hasEmpty {
		sb.WriteString(renderOption("", emptyLabel, chosen[""], false))
	}
	for _, choice := range choices {
		sb.WriteString(renderOption(choice.Value, choice.Label, chosen[choice.Value], choice.Disabled))
	}
	sb.WriteString("</select>")
	return sb.String(), nil
}

func renderOption(value, label string, selected, disabled bool) string {
	var sb strings.Builder
	sb.WriteString(`<option value="`)
	sb.WriteString(html.EscapeString(value))
	sb.WriteByte('"')
	if disabled {
		sb.WriteString(" disabled")
	}
	if selected {
		sb.WriteString(" selected")
	}
	sb.WriteByte('>')
	sb.WriteString(html.EscapeString(label))
	sb.WriteString("</option>")
	return sb.String()
}

func fieldID(name, value string) string {
	id := name + "_" + value
	var sb strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			sb.WriteRune(r)
		default:
			sb.WriteByte('-')
		}
	}
	out := strings.Trim(sb.String(), "-")
	if out == "" {
		return "feld"
	}
	return out
}

func optionString(v any) string {
	switch value := v.(type) {
	case nil:
		return ""
	case string:
		return value
	case bool:
		if value {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(value)
	}
}

func optionBool(v any) bool {
	switch value := v.(type) {
	case nil:
		return false
	case bool:
		return value
	case string:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1", "yes", "on", "wahr":
			return true
		}
		return false
	case int:
		return value != 0
	case int64:
		return value != 0
	case float64:
		return value != 0
	default:
		return false
	}
}

// ValidateField prüft einen Formularwert gegen eine Regelkette. Die Regeln
// werden durch Kommas getrennt; jede Regel ist ein Name oder name=wert.
// Rückgabe ist eine leere Zeichenkette bei gültigem Wert, sonst eine
// Meldung. get liefert die Werte eines anderen Felds für die Regel same.
func ValidateField(label, rules string, values []string, get func(string) []string) (string, error) {
	if strings.TrimSpace(label) == "" {
		label = "Feld"
	}
	if strings.TrimSpace(rules) == "" {
		return "", nil
	}
	for _, raw := range strings.Split(rules, ",") {
		rule := strings.TrimSpace(raw)
		if rule == "" {
			continue
		}
		name, arg, hasArg := strings.Cut(rule, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		arg = strings.TrimSpace(arg)
		switch name {
		case "required":
			if !anyNonEmpty(values) {
				return label + " ist erforderlich.", nil
			}
		case "checked":
			if !anyTruthy(values) {
				return label + " muss ausgewählt sein.", nil
			}
		case "email", "url", "number", "integer":
			if message, failed := checkValueRule(label, name, values); failed {
				return message, nil
			}
		case "min", "max", "minlen", "maxlen", "len", "pattern", "oneof", "in", "same":
			if !hasArg || arg == "" {
				return "", fmt.Errorf("Regel %q benötigt einen Wert", name)
			}
			if message, failed, err := checkArgRule(label, name, arg, values, get); err != nil {
				return "", err
			} else if failed {
				return message, nil
			}
		default:
			return "", fmt.Errorf("unbekannte Regel %q", name)
		}
	}
	return "", nil
}

func checkValueRule(label, rule string, values []string) (string, bool) {
	for _, value := range nonEmptyValues(values) {
		switch rule {
		case "email":
			if !emailPattern.MatchString(value) {
				return label + " ist keine gültige E-Mail-Adresse.", true
			}
		case "url":
			if !isAbsoluteURL(value) {
				return label + " ist keine gültige URL.", true
			}
		case "number":
			if _, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err != nil {
				return label + " muss eine Zahl sein.", true
			}
		case "integer":
			if _, err := strconv.Atoi(strings.TrimSpace(value)); err != nil {
				return label + " muss eine ganze Zahl sein.", true
			}
		}
	}
	return "", false
}

func checkArgRule(label, rule, arg string, values []string, get func(string) []string) (string, bool, error) {
	switch rule {
	case "min", "max":
		limit, err := strconv.ParseFloat(arg, 64)
		if err != nil {
			return "", false, fmt.Errorf("Regel %q: %q ist keine Zahl", rule, arg)
		}
		for _, value := range nonEmptyValues(values) {
			number, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil {
				return label + " muss eine Zahl sein.", true, nil
			}
			if rule == "min" && number < limit {
				return label + " muss mindestens " + arg + " sein.", true, nil
			}
			if rule == "max" && number > limit {
				return label + " darf höchstens " + arg + " sein.", true, nil
			}
		}
	case "minlen", "maxlen", "len":
		limit, err := strconv.Atoi(arg)
		if err != nil || limit < 0 {
			return "", false, fmt.Errorf("Regel %q: %q ist keine gültige Länge", rule, arg)
		}
		for _, value := range nonEmptyValues(values) {
			length := utf8.RuneCountInString(value)
			switch {
			case rule == "minlen" && length < limit:
				return label + " muss mindestens " + arg + " Zeichen lang sein.", true, nil
			case rule == "maxlen" && length > limit:
				return label + " darf höchstens " + arg + " Zeichen lang sein.", true, nil
			case rule == "len" && length != limit:
				return label + " muss genau " + arg + " Zeichen lang sein.", true, nil
			}
		}
	case "pattern":
		pattern, err := regexp.Compile(arg)
		if err != nil {
			return "", false, fmt.Errorf("Regel pattern: %w", err)
		}
		for _, value := range nonEmptyValues(values) {
			if !pattern.MatchString(value) {
				return label + " hat ein ungültiges Format.", true, nil
			}
		}
	case "oneof", "in":
		allowed := splitAllowed(arg)
		for _, value := range nonEmptyValues(values) {
			if !containsString(allowed, value) {
				return label + " muss einen der folgenden Werte haben: " + strings.Join(allowed, ", ") + ".", true, nil
			}
		}
	case "same":
		if len(values) == 0 {
			return "", false, nil
		}
		other := ""
		if get != nil {
			if otherValues := get(arg); len(otherValues) > 0 {
				other = otherValues[0]
			}
		}
		if values[0] != other {
			return label + " stimmt nicht mit " + arg + " überein.", true, nil
		}
	}
	return "", false, nil
}

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

func isAbsoluteURL(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(parsed.Scheme)
	return (scheme == "http" || scheme == "https") && parsed.Host != ""
}

func anyNonEmpty(values []string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

func anyTruthy(values []string) bool {
	for _, value := range values {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1", "yes", "on", "wahr":
			return true
		}
	}
	return false
}

func nonEmptyValues(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			out = append(out, value)
		}
	}
	return out
}

func splitAllowed(arg string) []string {
	parts := strings.Split(arg, "|")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
