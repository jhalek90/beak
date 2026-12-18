package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
)

// FuzzParse checks that no input makes the parser panic or report an internal error, that every
// diagnostic points inside the input, and that the error cap holds. Seeds: every example and
// every parser test file. Run: go test ./internal/parser -run '^$' -fuzz FuzzParse -fuzztime 60s
func FuzzParse(f *testing.F) {
	for _, pattern := range []string{"../../examples/*.beak", "../../testdata/parser/*/*.beak", "../../testdata/lexer/*.beak"} {
		files, _ := filepath.Glob(pattern)
		for _, name := range files {
			src, err := os.ReadFile(name)
			if err == nil {
				f.Add(string(src))
			}
		}
	}
	f.Add("module m\n  intent \"x\"\nfn f()\n  intent \"y\"\n  g(\"{a}\")\n")
	f.Fuzz(func(t *testing.T, src string) {
		tree, dl := ParseFile("fuzz.beak", src)
		if tree == nil {
			t.Fatal("nil tree")
		}
		errs := 0
		for _, d := range dl.Items {
			if d.Code == "E901" {
				t.Fatalf("internal error: %s", d.Text())
			}
			if d.Pos.Off < 0 || d.Pos.Off > len(src) || d.Pos.Line < 1 || d.Pos.Col < 1 {
				t.Fatalf("position out of range: %s (len %d)", d.Text(), len(src))
			}
			if !d.IsWarning() {
				errs++
			}
		}
		if errs > diag.MaxErrors {
			t.Fatalf("%d errors, more than the cap", errs)
		}
		_ = ast.Dump(tree, true)
	})
}

// TestDeepNesting feeds very deep nesting of every recursive kind: the parser must stop with a
// diagnostic, not overflow the stack.
func TestDeepNesting(t *testing.T) {
	n := 100000
	head := "module m\n  intent \"x\"\n\n"
	cases := map[string]string{
		"parens":   "fn f()->Int\n  intent \"y\"\n  " + strings.Repeat("(", n) + "1" + strings.Repeat(")", n) + "\n",
		"lists":    "fn f()->Int\n  intent \"y\"\n  " + strings.Repeat("[", n) + "\n",
		"minus":    "fn f()->Int\n  intent \"y\"\n  " + strings.Repeat("- ", n) + "1\n",
		"not":      "fn f()->Bool\n  intent \"y\"\n  " + strings.Repeat("not ", n) + "true\n",
		"types":    "type T=" + strings.Repeat("List<", n) + "Int\n",
		"patterns": "fn f(x:Int)->Int\n  intent \"y\"\n  match x\n    " + strings.Repeat("A(", n) + "\n",
		"lambdas":  "fn f()->Int\n  intent \"y\"\n  " + strings.Repeat("x=>", n) + "1\n",
	}
	for name, body := range cases {
		_, dl := ParseFile("deep.beak", head+body)
		if len(dl.Items) == 0 {
			t.Errorf("%s: no diagnostic", name)
		}
		for _, d := range dl.Items {
			if d.Code == "E901" {
				t.Errorf("%s: %s", name, d.Text())
			}
		}
	}
}
