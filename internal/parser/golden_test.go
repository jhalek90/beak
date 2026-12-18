package parser

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/ast"
)

var update = flag.Bool("update", false, "rewrite golden files")

func golden(t *testing.T, path, got string) {
	t.Helper()
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("missing golden file (run go test ./internal/parser -update): %v", err)
	}
	if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("output differs from %s\n--- got ---\n%s", path, got)
	}
}

func parseFile(t *testing.T, path string) (string, *ast.File, []string) {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, dl := ParseFile(filepath.Base(path), string(src))
	var lines []string
	for _, d := range dl.Items {
		lines = append(lines, d.JSON())
	}
	return string(src), f, lines
}

// TestValidGolden parses testdata/parser/valid/*.beak (no errors allowed) and compares the AST
// dump with the .ast file next to it.
func TestValidGolden(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/parser/valid/*.beak")
	if len(files) == 0 {
		t.Fatal("no valid test files")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			_, tree, diags := parseFile(t, f)
			for _, d := range diags {
				t.Errorf("unexpected diagnostic: %s", d)
			}
			golden(t, strings.TrimSuffix(f, ".beak")+".ast", ast.Dump(tree, false))
		})
	}
}

// TestInvalidGolden parses testdata/parser/invalid/*.beak and compares the diagnostics, one JSON
// object per line, with the .json file next to it.
func TestInvalidGolden(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/parser/invalid/*.beak")
	if len(files) == 0 {
		t.Fatal("no invalid test files")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			_, _, diags := parseFile(t, f)
			if len(diags) == 0 {
				t.Error("expected diagnostics, got none")
			}
			golden(t, strings.TrimSuffix(f, ".beak")+".json", strings.Join(diags, "\n")+"\n")
		})
	}
}

// TestExamplesGolden keeps a dump of every example's AST so that a parser change that alters
// the tree shows up in review.
func TestExamplesGolden(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.beak")
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			_, tree, _ := parseFile(t, f)
			name := strings.TrimSuffix(filepath.Base(f), ".beak") + ".ast"
			golden(t, filepath.Join("../../testdata/parser/examples", name), ast.Dump(tree, false))
		})
	}
}

// TestCRLF checks that CRLF line endings (a Windows checkout) give the same tree and the same
// diagnostic positions as LF.
func TestCRLF(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/parser/*/*.beak")
	ex, _ := filepath.Glob("../../examples/*.beak")
	for _, f := range append(files, ex...) {
		raw, _ := os.ReadFile(f)
		lf := strings.ReplaceAll(string(raw), "\r\n", "\n")
		crlf := strings.ReplaceAll(lf, "\n", "\r\n")
		a, da := ParseFile("x", lf)
		b, db := ParseFile("x", crlf)
		if ast.Dump(a, false) != ast.Dump(b, false) {
			t.Errorf("%s: CRLF changes the tree", f)
		}
		if len(da.Items) != len(db.Items) {
			t.Errorf("%s: %d diagnostics with LF, %d with CRLF", f, len(da.Items), len(db.Items))
			continue
		}
		for i := range da.Items {
			if da.Items[i].At() != db.Items[i].At() || da.Items[i].Code != db.Items[i].Code {
				t.Errorf("%s: %s with LF, %s with CRLF", f, da.Items[i].Text(), db.Items[i].Text())
			}
		}
	}
}
