package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/ast"
)

// TestExamplesParse fails if any file in examples/ has a syntax error.
func TestExamplesParse(t *testing.T) {
	files, err := filepath.Glob("../../examples/*.beak")
	if err != nil || len(files) == 0 {
		t.Fatalf("no examples found: %v", err)
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		_, dl := ParseFile(filepath.Base(f), string(src))
		for _, d := range dl.Items {
			t.Errorf("%s", d.Text())
		}
	}
}

// countNotes counts "--" notes in source (outside strings is good enough for these files).
func countNotes(src string) int {
	n := 0
	for _, line := range strings.Split(src, "\n") {
		if strings.Contains(line, "--") {
			n++
		}
	}
	return n
}

// TestNotesKept checks that no note is dropped: every note in the source appears in the dump.
func TestNotesKept(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.beak")
	files = append(files, "../../testdata/parser/valid/notes.beak", "../../testdata/parser/valid/constructs.beak")
	for _, f := range files {
		src, _ := os.ReadFile(f)
		tree, _ := ParseFile(f, string(src))
		dump := ast.Dump(tree, false)
		got := strings.Count(dump, "(note ") + strings.Count(dump, "(note-after ")
		if want := countNotes(string(src)); got != want {
			t.Errorf("%s: %d notes in the source, %d in the tree", f, want, got)
		}
	}
}

// TestDeclSpans checks the spans of top-level definitions: each starts at its keyword and ends
// at the end of a line.
func TestDeclSpans(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.beak")
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		src := string(raw)
		tree, _ := ParseFile(f, src)
		for _, d := range tree.Decls {
			sp := d.Span()
			text := src[sp.Start.Off:sp.End]
			kw := strings.SplitN(text, " ", 2)[0]
			switch kw {
			case "fn", "type", "enum", "example", "spec":
			default:
				t.Errorf("%s: a definition span starts with %q", f, kw)
			}
			if sp.End < len(src) && src[sp.End] != '\n' && src[sp.End] != '\r' {
				t.Errorf("%s:%s: span of %q ends mid-line", f, sp.Start, kw)
			}
		}
	}
}

// TestDumpStable parses each example twice and compares the dumps, with and without spans.
func TestDumpStable(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.beak")
	for _, f := range files {
		src, _ := os.ReadFile(f)
		a, _ := ParseFile(f, string(src))
		b, _ := ParseFile(f, string(src))
		for _, spans := range []bool{false, true} {
			if ast.Dump(a, spans) != ast.Dump(b, spans) {
				t.Errorf("%s: dump differs between two parses", f)
			}
		}
	}
}
