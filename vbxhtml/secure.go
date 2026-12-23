// Secure-Kennzeichnung für VBXW-Seiten.
//
// Dieses Paket ergänzt die gemeinsame VBX-Sprache ausschließlich innerhalb der
// Seitenverarbeitung von VBXW. Parser, Compiler, VM, JIT und Werttyp bleiben
// unverändert.
//
// Die Kennzeichnung besteht aus drei Teilen:
//
//   - preprocessSecure erkennt "Secure Dim", entfernt das Wort "Secure" und
//     liefert die geschützten Variablennamen.
//   - secureAnalyzeAndTransform verfolgt den Datenfluss im AST, lehnt direkte
//     Ausgaben geschützter Werte ab und fügt Laufzeitmarkierungen ein.
//   - secretStore sammelt die Werte je Anfrage und prüft Antwort, Header,
//     Cookies und Print-Ausgaben.
package vbxhtml

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	texttemplate "text/template"

	"vbx-core/lexer"
	"vbx-core/stdlib"
	"vbx-core/token"
	"vbx-core/value"
	"vbxw/web"
)

const (
	// secureModule ist der interne Modulname der Markierungsfunktion. Er wird
	// nur für Seiten mit Secure Dim ergänzt und ist keine öffentliche API.
	secureModule = "__secure"
	// secureMarkFunction ist der vollständige Aufrufname der Markierung.
	secureMarkFunction = "__secure.Mark"

	// secureMinSubstring ist die Mindestlänge, ab der ein Geheimnis als
	// Teilstring in einer Ausgabe gesucht wird. Kürzere Werte werden nur bei
	// vollständiger Gleichheit erkannt, um Fehlalarme zu begrenzen.
	secureMinSubstring = 8

	// secureMaxSecrets begrenzt die Zahl der je Anfrage gehaltenen Werte.
	secureMaxSecrets = 512
)

// secretEntry beschreibt einen geschützten Wert samt gängiger kodierter Formen.
type secretEntry struct {
	raw   string
	forms []string
	short bool
}

// secretStore hält die Geheimnisse genau einer Anfrage.
type secretStore struct {
	mu       sync.Mutex
	seen     map[string]bool
	entries  []secretEntry
	overflow bool
}

// requestSecrets ordnet jedem Anfrage-Context seinen eigenen Speicher zu.
// Der Eintrag wird am Ende der Anfrage wieder entfernt. Damit vermischen sich
// parallele oder aufeinanderfolgende Anfragen nicht.
var requestSecrets sync.Map // map[*web.Context]*secretStore

func beginRequestSecrets(ctx *web.Context) *secretStore {
	store := &secretStore{}
	if ctx != nil {
		requestSecrets.Store(ctx, store)
	}
	return store
}

func endRequestSecrets(ctx *web.Context) {
	if ctx != nil {
		requestSecrets.Delete(ctx)
	}
}

// activeRequestSecrets liefert den Speicher der laufenden Anfrage über den
// Ausführungskontext der VM. Ohne Anfragekontext wird nichts markiert.
func activeRequestSecrets(execCtx any) *secretStore {
	ctx, _ := execCtx.(*web.Context)
	if ctx == nil {
		return nil
	}
	if stored, ok := requestSecrets.Load(ctx); ok {
		return stored.(*secretStore)
	}
	return nil
}

func init() {
	stdlib.RegisterScoped("Mark", secureModule, "value",
		"Interne Markierung vertraulicher Werte für VBXW-Seiten.",
		func(execCtx any, args []value.Value) value.Value {
			if len(args) < 1 {
				return value.ErrorVal("__secure.Mark(value) benötigt ein Argument")
			}
			if store := activeRequestSecrets(execCtx); store != nil {
				store.addValue(args[0])
			}
			return args[0]
		})
}

// addValue registriert Zeichenketten rekursiv. Zahlen und Wahrheitswerte werden
// nicht gespeichert; sie werden von der statischen Analyse geschützt.
func (s *secretStore) addValue(v value.Value) {
	switch v.Kind {
	case value.KindStr:
		s.add(v.Str)
	case value.KindArr:
		for _, item := range v.Arr {
			s.addValue(item)
		}
	case value.KindArr2D:
		for _, row := range v.Arr2D {
			for _, item := range row {
				s.addValue(item)
			}
		}
	case value.KindMap:
		for _, item := range v.Map {
			s.addValue(item)
		}
	case value.KindObj:
		if v.Obj != nil {
			for _, item := range v.Obj.Fields {
				s.addValue(item)
			}
		}
	}
}

// add registriert einen Wert und seine gängigen kodierten Formen. Leere Werte
// werden nicht gespeichert.
func (s *secretStore) add(secret string) {
	if s == nil || secret == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil {
		s.seen = make(map[string]bool)
	}
	if s.seen[secret] {
		return
	}
	if len(s.entries) >= secureMaxSecrets {
		s.overflow = true
		return
	}
	s.seen[secret] = true

	forms := []string{secret}
	addForm := func(form string) {
		if form == "" || form == secret {
			return
		}
		for _, existing := range forms {
			if existing == form {
				return
			}
		}
		forms = append(forms, form)
	}
	addForm(html.EscapeString(secret))
	addForm(url.QueryEscape(secret))
	addForm(url.PathEscape(secret))
	if encoded, err := json.Marshal(secret); err == nil {
		raw := string(encoded)
		addForm(raw)
		if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
			addForm(raw[1 : len(raw)-1])
		}
	}
	addForm(texttemplate.JSEscapeString(secret))

	s.entries = append(s.entries, secretEntry{
		raw:   secret,
		forms: forms,
		short: len(secret) < secureMinSubstring,
	})
}

// limitReached meldet, ob die Obergrenze erreicht wurde.
func (s *secretStore) limitReached() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.overflow
}

// snapshot liefert eine Kopie der Einträge, damit die Suche nicht unter dem
// Mutex läuft.
func (s *secretStore) snapshot() []secretEntry {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.entries) == 0 {
		return nil
	}
	out := make([]secretEntry, len(s.entries))
	copy(out, s.entries)
	return out
}

// contains meldet, ob text einen geschützten Wert enthält. Bei Erreichen der
// Obergrenze kann der Speicher nicht mehr alle Werte aufnehmen; dann wird
// bewusst alles blockiert, statt einen nicht registrierten Wert durchzulassen.
func (s *secretStore) contains(text string) bool {
	entries := s.snapshot()
	if s.limitReached() {
		return true
	}
	if len(entries) == 0 || text == "" {
		return false
	}
	for _, entry := range entries {
		for _, form := range entry.forms {
			if entry.short {
				if shortValueMatch(text, form) {
					return true
				}
				continue
			}
			if strings.Contains(text, form) {
				return true
			}
		}
	}
	return false
}

// shortValueMatch erkennt kurze Geheimnisse nur als eigenständigen Wert. Ein
// einzelnes Zeichen oder eine kurze Zeichenkette soll nicht in beliebigem Text
// zu Fehlalarmen führen.
func shortValueMatch(text, form string) bool {
	if text == form || strings.TrimSpace(text) == form {
		return true
	}
	if !strings.ContainsRune(text, '\n') {
		return false
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == form {
			return true
		}
	}
	return false
}

// redact ersetzt erkannte Geheimnisse durch einen neutralen Platzhalter.
func (s *secretStore) redact(text string) (string, bool) {
	entries := s.snapshot()
	if len(entries) == 0 || text == "" {
		return text, false
	}
	found := false
	result := text
	for _, entry := range entries {
		for _, form := range entry.forms {
			if entry.short {
				if shortValueMatch(result, form) || strings.Contains(result, form) {
					result = strings.ReplaceAll(result, form, "[vertraulich]")
					found = true
				}
				continue
			}
			if strings.Contains(result, form) {
				result = strings.ReplaceAll(result, form, "[vertraulich]")
				found = true
			}
		}
	}
	return result, found
}

// responseLeak prüft die vollständige gepufferte Antwort. Rückgabe ist der
// betroffene Kanal (ohne den Geheimniswert) oder eine leere Zeichenkette.
func (s *secretStore) responseLeak(resp *web.Response) string {
	if s == nil || resp == nil {
		return ""
	}
	if s.limitReached() {
		return "secret-overflow"
	}
	_, headers, cookies, body := resp.Snapshot()
	if s.contains(body) {
		return "body"
	}
	for name, value := range headers {
		if s.contains(value) {
			return "header:" + name
		}
	}
	for _, cookie := range cookies {
		if s.contains(cookie.Value) || s.contains(cookie.Path) || s.contains(cookie.Domain) {
			return "cookie:" + cookie.Name
		}
	}
	return ""
}

// secureOutputWriter prüft Print-/Log-Ausgaben, bevor sie das Ziel erreichen.
type secureOutputWriter struct {
	target io.Writer
	store  *secretStore
	logger *slog.Logger
	page   string
}

func (w secureOutputWriter) Write(p []byte) (int, error) {
	text := string(p)
	if w.store.contains(text) || w.store.contains(stripANSI(text)) {
		if w.logger != nil {
			w.logger.Error("Sicherheitsverstoß: vertraulicher Wert in der Ausgabe blockiert",
				"page", w.page, "channel", "print")
		}
		return len(p), nil
	}
	return w.target.Write(p)
}

// stripANSI entfernt die von Print verwendeten Farbsequenzen, damit auch kurze
// Geheimnisse bei vollständiger Gleichheit erkannt werden.
func stripANSI(text string) string {
	if !strings.ContainsRune(text, '\x1b') {
		return text
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		if text[i] == '\x1b' && i+1 < len(text) && text[i+1] == '[' {
			i += 2
			for i < len(text) {
				c := text[i]
				i++
				if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
					break
				}
			}
			continue
		}
		b.WriteByte(text[i])
		i++
	}
	return b.String()
}

// preprocessSecure entfernt "Secure" vor "Dim" und liefert die deklarierten
// Variablennamen. Der vorhandene Lexer wird lesend verwendet; die Positionen
// der Zeichen bleiben beim Entfernen erhalten.
func preprocessSecure(src string) (string, []string, error) {
	tokens := lexer.Tokenize(src)
	secureLines := make(map[int]bool)
	var roots []string
	atStatementStart := true

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok.Type {
		case token.NEWLINE:
			atStatementStart = true
			continue
		case token.COMMENT:
			continue
		case token.EOF:
			i = len(tokens)
			continue
		}

		if atStatementStart && tok.Type == token.IDENT && strings.EqualFold(tok.Value, "secure") {
			dimIndex, dim := nextSignificant(tokens, i+1)
			if dim.Type != token.DIM {
				return "", nil, fmt.Errorf("Zeile %d: 'Secure' ist nur in der Form 'Secure Dim' zulässig", tok.Line)
			}
			if dim.Line != tok.Line {
				return "", nil, fmt.Errorf("Zeile %d: 'Secure' und 'Dim' müssen in derselben Zeile stehen", tok.Line)
			}
			names, err := collectSecureDeclarations(tokens, dimIndex)
			if err != nil {
				return "", nil, err
			}
			secureLines[tok.Line] = true
			roots = append(roots, names...)
		}
		atStatementStart = false
	}

	if len(secureLines) == 0 {
		return src, nil, nil
	}
	result, err := blankSecureWords(src, secureLines)
	if err != nil {
		return "", nil, err
	}
	return result, roots, nil
}

// nextSignificant liefert das nächste Token, das kein Kommentar ist.
func nextSignificant(tokens []token.Token, from int) (int, token.Token) {
	for i := from; i < len(tokens); i++ {
		if tokens[i].Type == token.COMMENT {
			continue
		}
		return i, tokens[i]
	}
	return len(tokens), token.Token{Type: token.EOF}
}

// collectSecureDeclarations liest die Variablennamen einer Secure-Dim-Anweisung.
// Arrays und fehlende Namen werden abgelehnt.
func collectSecureDeclarations(tokens []token.Token, dimIndex int) ([]string, error) {
	var names []string
	pos := dimIndex + 1
	depth := 0
	expectingName := true

	for {
		nextPos, tok := nextSignificant(tokens, pos)
		if tok.Type == token.EOF || (tok.Type == token.NEWLINE && depth == 0) {
			if expectingName && len(names) > 0 {
				return nil, fmt.Errorf("Zeile %d: Nach dem Komma in 'Secure Dim' wird ein Variablenname erwartet", tok.Line)
			}
			break
		}

		if expectingName {
			if tok.Type != token.IDENT {
				return nil, fmt.Errorf("Zeile %d: 'Secure Dim' erwartet einen Variablennamen", tok.Line)
			}
			names = append(names, tok.Value)
			expectingName = false

			if _, after := nextSignificant(tokens, nextPos+1); after.Type == token.LPAREN {
				return nil, fmt.Errorf("Zeile %d: 'Secure Dim' unterstützt keine Arrays ('%s')", tok.Line, tok.Value)
			}
			pos = nextPos + 1
			continue
		}

		switch tok.Type {
		case token.LPAREN, token.LBRACKET, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACKET, token.RBRACE:
			if depth > 0 {
				depth--
			}
		case token.COMMA:
			if depth == 0 {
				expectingName = true
			}
		}
		pos = nextPos + 1
	}

	if expectingName && len(names) == 0 {
		return nil, fmt.Errorf("Zeile %d: 'Secure Dim' benötigt mindestens einen Variablennamen", tokens[dimIndex].Line)
	}
	return names, nil
}

// blankSecureWords ersetzt das Wort "Secure" in den betroffenen Zeilen durch
// Leerzeichen. Zeilen- und Spaltenpositionen bleiben dadurch unverändert.
func blankSecureWords(src string, targets map[int]bool) (string, error) {
	lines := strings.Split(src, "\n")
	inBlockComment := false
	for i, line := range lines {
		mask, stillInBlock := codeMask(line, inBlockComment)
		inBlockComment = stillInBlock
		if !targets[i+1] {
			continue
		}
		updated, ok := blankSecureAt(line, mask)
		if !ok {
			return "", fmt.Errorf("Zeile %d: 'Secure Dim' konnte nicht vorverarbeitet werden", i+1)
		}
		lines[i] = updated
	}
	return strings.Join(lines, "\n"), nil
}

// codeMask markiert die Bytes, die außerhalb von Zeichenketten und Kommentaren
// liegen. Der Scanner überspringt nur Literale und Kommentare; die eigentliche
// Spracherkennung bleibt beim vorhandenen Lexer.
func codeMask(line string, inBlock bool) ([]bool, bool) {
	mask := make([]bool, len(line))
	for i := 0; i < len(line); {
		if inBlock {
			if line[i] == '\'' && i+1 < len(line) && line[i+1] == '/' {
				inBlock = false
				i += 2
				continue
			}
			i++
			continue
		}
		switch {
		case line[i] == '\'':
			// Einzeiliger Kommentar: Rest der Zeile ist kein Code.
			return mask, inBlock
		case line[i] == '/' && i+1 < len(line) && line[i+1] == '\'':
			inBlock = true
			i += 2
		case line[i] == '$' && i+1 < len(line) && line[i+1] == '"':
			i = skipString(line, i+2)
		case line[i] == '"':
			i = skipString(line, i+1)
		default:
			mask[i] = true
			i++
		}
	}
	return mask, inBlock
}

func skipString(line string, i int) int {
	for i < len(line) {
		if line[i] == '"' {
			if i+1 < len(line) && line[i+1] == '"' {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return i
}

func blankSecureAt(line string, mask []bool) (string, bool) {
	replaced := false
	for {
		lower := strings.ToLower(line)
		found := -1
		for i := 0; i+6 <= len(line); i++ {
			if !mask[i] || lower[i:i+6] != "secure" {
				continue
			}
			if i > 0 && isIdentifierByte(line[i-1]) {
				continue
			}
			if i+6 < len(line) && isIdentifierByte(line[i+6]) {
				continue
			}
			j := i + 6
			k := j
			for k < len(line) && (line[k] == ' ' || line[k] == '\t') {
				k++
			}
			if k == j || k+3 > len(line) || !strings.EqualFold(line[k:k+3], "dim") {
				continue
			}
			if k+3 < len(line) && isIdentifierByte(line[k+3]) {
				continue
			}
			found = i
			break
		}
		if found < 0 {
			break
		}
		line = line[:found] + "      " + line[found+6:]
		replaced = true
	}
	return line, replaced
}

func isIdentifierByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}
