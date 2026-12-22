// Package vbxhtml verarbeitet HTML-/HTM-Seiten mit eingebettetem VBX-Code.
//
// Eine Seite besteht aus normalem HTML und beliebig vielen Blöcken
// <vbx> ... </vbx>. Das HTML außerhalb der Blöcke wird unverändert
// ausgeliefert; jeder Block wird serverseitig ausgeführt und seine Ausgabe
// ersetzt den Block.
//
// Das Paket übersetzt dazu die Seite einmalig in ein VBX-Programm: Das
// umgebende HTML wird zu web.Write-Aufrufen, die Codeblöcke werden
// unverändert eingefügt. Dadurch teilen sich alle Blöcke einer Seite
// Variablen und Prozeduren. Jede Anfrage führt das Programm in einer eigenen
// VM aus; globale Variablen einer Seite sind daher je Anfrage frisch.
package vbxhtml

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"vbx-core/bytecode"
	"vbx-core/compiler"
	"vbx-core/jit"
	"vbx-core/parser"
)

// segment ist ein Teil einer Seite: entweder HTML-Text oder VBX-Code.
type segment struct {
	code bool
	text string
	// line ist die 1-basierte Zeile der Seite, in der text beginnt.
	line int
}

// sourceRef benennt die Herkunft einer generierten Zeile. file ist bei der
// Hauptseite leer; bei eingebundenen Dateien steht dort der Anzeigename.
type sourceRef struct {
	file string
	line int
}

// page ist eine übersetzte Seite.
type page struct {
	chunk   *bytecode.Chunk
	prog    *jit.Program
	lineMap []sourceRef

	// fragments enthält die separat übersetzten Teilbereiche der Seite. Ein
	// Fragment wird nur auf Anfrage ausgeführt (Teilaktualisierung).
	fragments map[string]*page
}

// splitPage zerlegt eine HTML-Seite in HTML- und VBX-Abschnitte.
//
// Die Erkennung ist textuell und unabhängig von der HTML-Struktur. Ein
// <vbx>-Block darf nicht verschachtelt sein; ein schließendes </vbx> ohne
// öffnendes Tag und ein nicht geschlossener Block sind Fehler.
func splitPage(src string) ([]segment, error) {
	lower := strings.ToLower(src)
	var segments []segment
	pos := 0
	i := 0
	for {
		kind, tagEnd, at := findTag(lower, i)
		switch kind {
		case tagNone:
			// Kein weiteres Tag: Rest ist HTML.
			if pos < len(src) {
				segments = append(segments, segment{text: src[pos:], line: lineAt(src, pos)})
			}
			return segments, nil
		case tagClose:
			return nil, fmt.Errorf("Zeile %d: </vbx> ohne vorheriges <vbx>", lineAt(src, at))
		}

		if at > pos {
			segments = append(segments, segment{text: src[pos:at], line: lineAt(src, pos)})
		}
		closeStart, closeEnd := findClosing(lower, tagEnd)
		if closeStart < 0 {
			return nil, fmt.Errorf("Zeile %d: <vbx> wurde nicht mit </vbx> geschlossen", lineAt(src, at))
		}
		if nested, found := findOpening(lower, tagEnd, closeStart); found {
			return nil, fmt.Errorf("Zeile %d: verschachteltes <vbx> ist nicht zulässig", lineAt(src, nested))
		}
		segments = append(segments, segment{
			code: true,
			text: src[tagEnd:closeStart],
			line: lineAt(src, tagEnd),
		})
		pos = closeEnd
		i = closeEnd
	}
}

const (
	tagNone = iota
	tagOpen
	tagClose
)

// findTag sucht ab offset das nächste <vbx> oder </vbx>.
func findTag(s string, offset int) (kind, end, at int) {
	for i := offset; i < len(s); i++ {
		if s[i] != '<' {
			continue
		}
		if k, e, ok := matchTag(s, i); ok {
			return k, e, i
		}
	}
	return tagNone, 0, -1
}

// findOpening sucht ein öffnendes <vbx> im Bereich [from, to).
func findOpening(s string, from, to int) (at int, found bool) {
	for i := from; i < to; i++ {
		if s[i] != '<' {
			continue
		}
		if k, _, ok := matchTag(s, i); ok && k == tagOpen {
			return i, true
		}
	}
	return -1, false
}

// findClosing sucht das nächste </vbx> ab offset.
func findClosing(s string, offset int) (start, end int) {
	for i := offset; i < len(s); i++ {
		if s[i] != '<' {
			continue
		}
		if k, e, ok := matchTag(s, i); ok && k == tagClose {
			return i, e
		}
	}
	return -1, 0
}

// matchTag erkennt "<vbx...>" und "</vbx...>" an Position i. s muss bereits
// kleingeschrieben sein.
func matchTag(s string, i int) (kind, end int, ok bool) {
	j := i + 1
	kind = tagOpen
	if j < len(s) && s[j] == '/' {
		kind = tagClose
		j++
	}
	if !strings.HasPrefix(s[j:], "vbx") {
		return 0, 0, false
	}
	j += 3
	// Nach dem Namen muss ein Trennzeichen oder direkt '>' folgen; sonst
	// handelt es sich um ein anderes Element wie <vbxfoo>.
	if j < len(s) {
		switch s[j] {
		case ' ', '\t', '\r', '\n':
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\r' || s[j] == '\n') {
				j++
			}
		case '>':
		default:
			return 0, 0, false
		}
	}
	if j >= len(s) || s[j] != '>' {
		return 0, 0, false
	}
	return kind, j + 1, true
}

// lineAt liefert die 1-basierte Zeile der Position pos.
func lineAt(src string, pos int) int {
	if pos <= 0 {
		return 1
	}
	if pos > len(src) {
		pos = len(src)
	}
	return 1 + strings.Count(src[:pos], "\n")
}

// includeResolver löst eine vbx:include-Angabe relativ zur einbindenden Datei
// auf. path dient der Schleifenerkennung, name der Fehlerausgabe.
type includeResolver func(fromFile, target string) (includeFile, error)

// includeFile ist eine aufgelöste einzubindende Datei.
type includeFile struct {
	path string // aufgelöster Pfad für Schleifenerkennung und Includes
	name string // Anzeigename für Fehlermeldungen
	data []byte
}

var includeDirectivePattern = regexp.MustCompile(`(?i)^[\t ]*<!--[\t ]*vbx:include[\t ]+(.+?)[\t ]*-->[\t ]*$`)

var (
	fragmentOpenPattern  = regexp.MustCompile(`(?i)^[\t ]*<!--[\t ]*vbx:fragment[\t ]+([A-Za-z0-9_-]+)[\t ]*-->[\t ]*$`)
	fragmentClosePattern = regexp.MustCompile(`(?i)^[\t ]*<!--[\t ]*/vbx:fragment[\t ]*-->[\t ]*$`)
)

// extractFragments entfernt die Fragment-Markierungen aus dem vollen
// Quelltext und liefert je Fragment einen Quelltext, in dem nur die Zeilen
// des Fragments belegt sind. Alle anderen Zeilen bleiben leer, damit die
// Zeilennummern und die Herkunftszuordnung erhalten bleiben.
func extractFragments(src string) (string, map[string]string, error) {
	lines := strings.Split(src, "\n")
	full := make([]string, len(lines))
	copy(full, lines)
	fragments := map[string]string{}
	inCode := false
	current := ""
	start := -1

	for i, line := range lines {
		lineNo := i + 1
		if !inCode {
			if match := fragmentOpenPattern.FindStringSubmatch(line); match != nil {
				name := match[1]
				if current != "" {
					return "", nil, fmt.Errorf("Zeile %d: vbx:fragment %q liegt innerhalb von %q", lineNo, name, current)
				}
				if _, exists := fragments[name]; exists {
					return "", nil, fmt.Errorf("Zeile %d: vbx:fragment %q ist doppelt vorhanden", lineNo, name)
				}
				current = name
				start = i
				full[i] = ""
				continue
			}
			if fragmentClosePattern.MatchString(line) {
				if current == "" {
					return "", nil, fmt.Errorf("Zeile %d: vbx:fragment wurde nicht geöffnet", lineNo)
				}
				fragmentLines := make([]string, len(lines))
				copy(fragmentLines, full)
				for j := range fragmentLines {
					if j <= start || j >= i {
						fragmentLines[j] = ""
					}
				}
				fragments[current] = strings.Join(fragmentLines, "\n")
				current = ""
				start = -1
				full[i] = ""
				continue
			}
		}
		for _, kind := range tagKinds(line) {
			inCode = kind == tagOpen
		}
	}
	if current != "" {
		return "", nil, fmt.Errorf("vbx:fragment %q wurde nicht geschlossen", current)
	}
	return strings.Join(full, "\n"), fragments, nil
}

// expandIncludes ersetzt vbx:include-Zeilen durch den Inhalt der jeweiligen
// Datei. Eine Direktive muss allein auf ihrer Zeile stehen und außerhalb eines
// <vbx>-Blocks liegen. Rückgabe ist der erweiterte Quelltext und je Zeile
// deren Herkunft.
func expandIncludes(fromFile, originName, src string, resolve includeResolver, stack []string) (string, []sourceRef, error) {
	lines := strings.Split(src, "\n")
	out := make([]string, 0, len(lines))
	origins := make([]sourceRef, 0, len(lines))
	inCode := false
	for i, line := range lines {
		lineNo := i + 1
		if match := includeDirectivePattern.FindStringSubmatch(line); match != nil {
			if resolve == nil {
				return "", nil, fmt.Errorf("Zeile %d: vbx:include wird hier nicht unterstützt", lineNo)
			}
			if inCode {
				return "", nil, fmt.Errorf("Zeile %d: vbx:include ist innerhalb eines <vbx>-Blocks nicht zulässig", lineNo)
			}
			target := strings.Trim(strings.TrimSpace(match[1]), `"'`)
			inc, err := resolve(fromFile, target)
			if err != nil {
				return "", nil, fmt.Errorf("Zeile %d: %w", lineNo, err)
			}
			if containsPath(stack, inc.path) {
				return "", nil, fmt.Errorf("Zeile %d: Include-Schleife über %q", lineNo, inc.name)
			}
			child, childOrigins, err := expandIncludes(inc.path, inc.name, string(inc.data), resolve, append(stack, inc.path))
			if err != nil {
				return "", nil, err
			}
			// Die Direktive selbst liefert den Zeilenumbruch. Den abschließenden
			// Umbruch der eingebundenen Datei entfernen, damit keine Leerzeile
			// entsteht.
			child = strings.TrimSuffix(child, "\n")
			child = strings.TrimSuffix(child, "\r")
			if child != "" {
				childLines := strings.Split(child, "\n")
				out = append(out, childLines...)
				origins = append(origins, childOrigins[:len(childLines)]...)
			}
			continue
		}
		out = append(out, line)
		origins = append(origins, sourceRef{file: originName, line: lineNo})
		for _, kind := range tagKinds(line) {
			inCode = kind == tagOpen
		}
	}
	return strings.Join(out, "\n"), origins, nil
}

// tagKinds liefert die <vbx>- und </vbx>-Treffer einer Zeile in Reihenfolge.
func tagKinds(line string) []int {
	lower := strings.ToLower(line)
	var kinds []int
	for i := 0; ; {
		kind, end, _ := findTag(lower, i)
		if kind == tagNone {
			return kinds
		}
		kinds = append(kinds, kind)
		i = end
	}
}

func containsPath(stack []string, file string) bool {
	for _, entry := range stack {
		if entry == file {
			return true
		}
	}
	return false
}

// buildProgram übersetzt die Abschnitte in VBX-Quelltext. Rückgabe sind der
// Quelltext, die Zuordnung generierter Zeilen zu ihrer Herkunft und die in
// Codeblöcken angegebenen Module.
func buildProgram(segments []segment, origins []sourceRef) (string, []sourceRef, []string) {
	var b strings.Builder
	var lineMap []sourceRef
	var modules []string
	add := func(text string, line int) {
		b.WriteString(text)
		b.WriteByte('\n')
		lineMap = append(lineMap, sourceAt(origins, line))
	}
	for _, seg := range segments {
		if !seg.code {
			for _, call := range literalWrites(seg.text) {
				add(call.text, seg.line+call.offset)
			}
			continue
		}
		lines := strings.Split(seg.text, "\n")
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "#") {
				if rest, ok := cutUseDirective(trimmed); ok {
					for _, module := range strings.Split(rest, ",") {
						module = strings.Trim(strings.TrimSpace(module), `"'`)
						if module != "" {
							modules = append(modules, module)
						}
					}
				}
				// Zeile bleibt leer, damit die Zeilennummern erhalten bleiben.
				add("", seg.line+i)
				continue
			}
			add(line, seg.line+i)
		}
	}
	// Ein leerer Ausdruck am Ende stellt sicher, dass auch eine Seite ohne
	// HTML und ohne Blöcke ein gültiges Programm ergibt.
	add(`web.Write("")`, 0)
	return b.String(), lineMap, modules
}

// sourceAt liefert die Herkunft einer 1-basierten Zeile. Ohne Zuordnung bleibt
// die Zeilennummer erhalten.
func sourceAt(origins []sourceRef, line int) sourceRef {
	if line >= 1 && line <= len(origins) {
		return origins[line-1]
	}
	return sourceRef{line: line}
}

type literalWrite struct {
	text   string
	offset int
}

// literalWrites erzeugt für einen HTML-Abschnitt je Zeile einen
// web.Write-Aufruf. VBX-Zeichenketten dürfen keine Zeilenumbrüche enthalten;
// Zeilenenden werden deshalb mit Chr(10) beziehungsweise Chr(13) angehängt.
func literalWrites(text string) []literalWrite {
	if text == "" {
		return nil
	}
	var writes []literalWrite
	offset := 0
	for i := 0; i < len(text); {
		lineEnd := i
		for lineEnd < len(text) && text[lineEnd] != '\n' && text[lineEnd] != '\r' {
			lineEnd++
		}
		content := text[i:lineEnd]
		var endings []string
		for lineEnd < len(text) && (text[lineEnd] == '\n' || text[lineEnd] == '\r') {
			if text[lineEnd] == '\r' && lineEnd+1 < len(text) && text[lineEnd+1] == '\n' {
				endings = []string{"Chr(13)", "Chr(10)"}
				lineEnd += 2
				break
			}
			if text[lineEnd] == '\r' {
				endings = []string{"Chr(13)"}
			} else {
				endings = []string{"Chr(10)"}
			}
			lineEnd++
			break
		}
		writes = append(writes, literalWrite{text: writeCall(content, endings), offset: offset})
		offset++
		i = lineEnd
	}
	return writes
}

func writeCall(content string, endings []string) string {
	parts := make([]string, 0, 1+len(endings))
	if content != "" {
		parts = append(parts, `"`+strings.ReplaceAll(content, `"`, `""`)+`"`)
	}
	parts = append(parts, endings...)
	if len(parts) == 0 {
		return `web.Write("")`
	}
	return "web.Write(" + strings.Join(parts, " & ") + ")"
}

// cutUseDirective erkennt eine #use-Zeile und liefert die Modulangaben.
func cutUseDirective(line string) (string, bool) {
	if len(line) < 4 || !strings.EqualFold(line[:4], "#use") {
		return "", false
	}
	rest := line[4:]
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' && rest[0] != ':' {
		return "", false
	}
	rest = strings.TrimPrefix(strings.TrimSpace(rest), ":")
	return strings.TrimSpace(rest), true
}

var lineNumberPattern = regexp.MustCompile(`Zeile (\d+)`)

// webModules sind die optionalen stdlib-Module, deren Funktionen typische
// Webanwendungsaufgaben abdecken. Administrations- und Systemmodule bleiben
// außerhalb von VBXW-Seiten.
var webModules = map[string]struct{}{
	"array": {}, "convert": {}, "crypt": {}, "date": {}, "db": {},
	"debug": {}, "file": {}, "folder": {}, "json": {}, "map": {}, "math": {},
	"net": {}, "password": {}, "smtp": {}, "string": {}, "template": {}, "web": {},
}

// originalSource liefert die Herkunft einer generierten Zeile. Liegt keine
// Zuordnung vor, bleibt die Zeilennummer unverändert.
func originalSource(lineMap []sourceRef, n int) sourceRef {
	if n >= 1 && n <= len(lineMap) {
		return lineMap[n-1]
	}
	return sourceRef{line: n}
}

// translateLines ersetzt generierte Zeilennummern in Fehlermeldungen durch die
// Zeilen der Seite beziehungsweise der eingebundenen Datei.
func translateLines(message string, lineMap []sourceRef) string {
	return lineNumberPattern.ReplaceAllStringFunc(message, func(match string) string {
		digits := strings.TrimPrefix(match, "Zeile ")
		n, err := strconv.Atoi(digits)
		if err != nil {
			return match
		}
		ref := originalSource(lineMap, n)
		if ref.file != "" {
			return ref.file + ": Zeile " + strconv.Itoa(ref.line)
		}
		return "Zeile " + strconv.Itoa(ref.line)
	})
}

// translateCompileError übernimmt Datei und Zeile aus einem Compilerfehler in
// die Herkunft der generierten Zeile.
func translateCompileError(err error, lineMap []sourceRef) string {
	var compileErr *compiler.Error
	if errors.As(err, &compileErr) {
		ref := originalSource(lineMap, compileErr.Line)
		file := compileErr.File
		if ref.file != "" {
			file = ref.file
		}
		if file != "" {
			return fmt.Sprintf("%s: Zeile %d: %s", file, ref.line, compileErr.Msg)
		}
		return fmt.Sprintf("Zeile %d: %s", ref.line, compileErr.Msg)
	}
	return translateLines(err.Error(), lineMap)
}

// compilePage zerlegt und übersetzt eine Seite ohne Datei-Includes.
func compilePage(name, src string) (*page, error) {
	return compilePageWithResolver(name, src, nil)
}

// compilePageWithResolver zerlegt und übersetzt eine Seite. resolve löst
// vbx:include-Direktiven auf; nil lehnt sie ab.
func compilePageWithResolver(name, src string, resolve includeResolver) (*page, error) {
	expanded, origins, err := expandIncludes(name, "", src, resolve, nil)
	if err != nil {
		return nil, err
	}
	full, fragments, err := extractFragments(expanded)
	if err != nil {
		return nil, err
	}
	compiled, err := compileExpandedPage(name, full, origins)
	if err != nil {
		return nil, err
	}
	if len(fragments) == 0 {
		return compiled, nil
	}
	names := make([]string, 0, len(fragments))
	for fragment := range fragments {
		names = append(names, fragment)
	}
	sort.Strings(names)
	compiled.fragments = make(map[string]*page, len(names))
	for _, fragment := range names {
		part, err := compileExpandedPage(name, fragments[fragment], origins)
		if err != nil {
			return nil, fmt.Errorf("Fragment %q: %w", fragment, err)
		}
		compiled.fragments[fragment] = part
	}
	return compiled, nil
}

// compileExpandedPage übersetzt einen bereits um Includes erweiterten und um
// Fragment-Markierungen bereinigten Quelltext.
func compileExpandedPage(name, src string, origins []sourceRef) (*page, error) {
	segments, err := splitPage(src)
	if err != nil {
		return nil, err
	}
	source, lineMap, modules := buildProgram(segments, origins)
	source, secureRoots, err := preprocessSecure(source)
	if err != nil {
		return nil, fmt.Errorf("VBX-Code: %s", translateLines(err.Error(), lineMap))
	}
	stmts, err := parser.ParseSource(source, parser.Options{
		File:    name,
		BaseDir: filepath.Dir(name),
	})
	if err != nil {
		return nil, fmt.Errorf("VBX-Code: %s", translateLines(err.Error(), lineMap))
	}
	if err := secureAnalyzeAndTransform(stmts, secureRoots); err != nil {
		return nil, fmt.Errorf("VBX-Code: %s", translateLines(err.Error(), lineMap))
	}
	chunk, err := compiler.Compile(name, stmts)
	if err != nil {
		return nil, fmt.Errorf("VBX-Code: %s", translateCompileError(err, lineMap))
	}
	modules = withModule(modules, "web")
	for _, module := range modules {
		name := strings.ToLower(strings.TrimSpace(module))
		if name == "api" {
			return nil, fmt.Errorf("das Modul api gehört zu VBXD und steht in VBXW nicht zur Verfügung")
		}
		if name == secureModule {
			return nil, fmt.Errorf("das Modul %s ist intern und darf nicht verwendet werden", secureModule)
		}
		if _, ok := webModules[name]; !ok {
			return nil, fmt.Errorf("das Modul %s ist in VBXW nicht freigegeben", module)
		}
	}
	if len(secureRoots) > 0 {
		modules = withModule(modules, secureModule)
	}
	chunk.Modules = modules
	return &page{chunk: chunk, prog: jit.Prepare(chunk, 0), lineMap: lineMap}, nil
}

// withModule ergänzt einen Modulnamen, falls er noch nicht vorhanden ist.
func withModule(modules []string, module string) []string {
	for _, existing := range modules {
		if strings.EqualFold(existing, module) {
			return modules
		}
	}
	return append(modules, module)
}
