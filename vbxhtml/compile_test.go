package vbxhtml

import (
	"fmt"
	"strings"
	"testing"
)

func TestSplitPage(t *testing.T) {
	src := "<p>eins</p>\n<vbx>web.Write(\"a\")</vbx>\n<p>zwei</p>\n"
	segments, err := splitPage(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 3 {
		t.Fatalf("%d Abschnitte, erwartet 3: %#v", len(segments), segments)
	}
	if segments[0].code || segments[0].line != 1 || segments[0].text != "<p>eins</p>\n" {
		t.Errorf("Abschnitt 0 = %#v", segments[0])
	}
	if !segments[1].code || segments[1].line != 2 || segments[1].text != `web.Write("a")` {
		t.Errorf("Abschnitt 1 = %#v", segments[1])
	}
	if segments[2].code || segments[2].line != 2 || segments[2].text != "\n<p>zwei</p>\n" {
		t.Errorf("Abschnitt 2 = %#v", segments[2])
	}
}

func TestTagMatching(t *testing.T) {
	cases := []struct {
		src  string
		kind int
	}{
		{"<vbx>", tagOpen},
		{"<VBX>", tagOpen},
		{"<vbx >", tagOpen},
		{"<vbx\n>", tagOpen},
		{"</vbx>", tagClose},
		{"<vbxfoo>", tagNone},
		{"<vbx/>", tagNone},
		{"<vbx", tagNone},
	}
	for _, tc := range cases {
		kind, _, ok := matchTag(strings.ToLower(tc.src), 0)
		if tc.kind == tagNone {
			if ok {
				t.Errorf("%q wurde erkannt", tc.src)
			}
			continue
		}
		if !ok || kind != tc.kind {
			t.Errorf("%q: kind=%d ok=%t, erwartet kind=%d", tc.src, kind, ok, tc.kind)
		}
	}
}

func TestCompileErrorUsesPageLine(t *testing.T) {
	src := "<p>eins</p>\n<vbx>\nIf Then\n</vbx>\n"
	_, err := compilePage("seite.html", src)
	if err == nil {
		t.Fatal("Seite wurde ohne Fehler übersetzt")
	}
	if !strings.Contains(err.Error(), "Zeile 3") {
		t.Errorf("Fehler nennt nicht die Seitenzeile 3: %v", err)
	}
}

func TestLineMapping(t *testing.T) {
	lineMap := []sourceRef{{line: 5}, {}, {line: 9}}
	cases := []struct {
		in   int
		want sourceRef
	}{
		{1, sourceRef{line: 5}}, {2, sourceRef{}}, {3, sourceRef{line: 9}},
		{0, sourceRef{}}, {4, sourceRef{line: 4}}, {99, sourceRef{line: 99}},
	}
	for _, tc := range cases {
		if got := originalSource(lineMap, tc.in); got != tc.want {
			t.Errorf("originalSource(%d) = %#v, erwartet %#v", tc.in, got, tc.want)
		}
	}
	if got, want := translateLines("Zeile 1: a; Zeile 3: b", lineMap), "Zeile 5: a; Zeile 9: b"; got != want {
		t.Errorf("translateLines = %q, erwartet %q", got, want)
	}

	withFile := []sourceRef{{line: 1}, {file: "partials/header.html", line: 2}}
	if got, want := translateLines("Zeile 2: x", withFile), "partials/header.html: Zeile 2: x"; got != want {
		t.Errorf("translateLines = %q, erwartet %q", got, want)
	}
}

func TestIncludeExpansion(t *testing.T) {
	partial := "A\n<vbx>web.Write(\"B\")</vbx>\nC\n"
	resolve := func(from, target string) (includeFile, error) {
		if target != "teil.html" {
			return includeFile{}, fmt.Errorf("unbekannt: %s", target)
		}
		return includeFile{path: "/mem/teil.html", name: "teil.html", data: []byte(partial)}, nil
	}
	expanded, origins, err := expandIncludes("seite.html", "", "eins\n<!-- vbx:include teil.html -->\nzwei\n", resolve, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "eins\nA\n<vbx>web.Write(\"B\")</vbx>\nC\nzwei\n"
	if expanded != want {
		t.Fatalf("erweitert = %q, erwartet %q", expanded, want)
	}
	if len(origins) != len(strings.Split(want, "\n")) {
		t.Fatalf("%d Herkünfte für %d Zeilen", len(origins), len(strings.Split(want, "\n")))
	}
	for i, want := range []sourceRef{
		{line: 1}, {file: "teil.html", line: 1}, {file: "teil.html", line: 2},
		{file: "teil.html", line: 3}, {line: 3}, {line: 4},
	} {
		if origins[i] != want {
			t.Errorf("Herkunft %d = %#v, erwartet %#v", i+1, origins[i], want)
		}
	}
}

func TestIncludeCompileErrorNamesPartial(t *testing.T) {
	resolve := func(from, target string) (includeFile, error) {
		return includeFile{path: "/mem/defekt.html", name: "partials/defekt.html", data: []byte("<vbx>\nIf Then\n</vbx>\n")}, nil
	}
	_, err := compilePageWithResolver("seite.html", "<!-- vbx:include partials/defekt.html -->\n", resolve)
	if err == nil {
		t.Fatal("fehlerhaftes Partial wurde übersetzt")
	}
	if !strings.Contains(err.Error(), "partials/defekt.html: Zeile 2") {
		t.Errorf("Fehler nennt nicht das Partial: %v", err)
	}
}

func TestIncludeInsideBlockIsRejected(t *testing.T) {
	resolve := func(from, target string) (includeFile, error) {
		return includeFile{path: "/mem/x.html", name: "x.html", data: []byte("x")}, nil
	}
	_, err := compilePageWithResolver("seite.html", "<vbx>\n<!-- vbx:include x.html -->\n</vbx>\n", resolve)
	if err == nil || !strings.Contains(err.Error(), "innerhalb eines <vbx>-Blocks") {
		t.Fatalf("Include im Block wurde nicht abgelehnt: %v", err)
	}
}

func TestIncludeLoopIsRejected(t *testing.T) {
	resolve := func(from, target string) (includeFile, error) {
		return includeFile{path: "/mem/a.html", name: "a.html", data: []byte("<!-- vbx:include a.html -->")}, nil
	}
	_, err := compilePageWithResolver("seite.html", "<!-- vbx:include a.html -->", resolve)
	if err == nil || !strings.Contains(err.Error(), "Include-Schleife") {
		t.Fatalf("Include-Schleife wurde nicht erkannt: %v", err)
	}
}

func TestIncludeNeedsResolver(t *testing.T) {
	_, err := compilePage("seite.html", "<!-- vbx:include x.html -->")
	if err == nil || !strings.Contains(err.Error(), "nicht unterstützt") {
		t.Fatalf("Include ohne Resolver wurde nicht abgelehnt: %v", err)
	}
}

func TestLiteralWritesEscapeQuotes(t *testing.T) {
	writes := literalWrites(`<p title="x">`)
	if len(writes) != 1 {
		t.Fatalf("%d Schreibeaufrufe, erwartet 1", len(writes))
	}
	if want := `web.Write("<p title=""x"">")`; writes[0].text != want {
		t.Errorf("Aufruf = %q, erwartet %q", writes[0].text, want)
	}
}
