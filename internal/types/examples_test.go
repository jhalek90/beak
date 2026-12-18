package types

import (
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/jhalek90/beak/internal/parser"
)

// loadDir parses every .beak file of a directory.
func loadDir(t *testing.T, dir string) []*File {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.beak"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	var files []*File
	for _, n := range names {
		src, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.ToSlash(n)
		f, dl := parser.ParseFile(name, string(src))
		if dl.Errors() > 0 {
			t.Fatalf("%s: syntax errors: %v", name, dl.Items[0].Text())
		}
		files = append(files, &File{Name: name, Src: string(src), AST: f})
	}
	return files
}

// TestPrelude checks that the embedded prelude parses and resolves.
func TestPrelude(t *testing.T) {
	if e := PreludeProblem(); e != "" {
		t.Fatal(e)
	}
}

// TestExamplesTypeCheck: every example program type-checks with no errors and no warnings.
func TestExamplesTypeCheck(t *testing.T) {
	files := loadDir(t, "../../examples")
	if len(files) == 0 {
		t.Fatal("no examples")
	}
	for _, info := range Check(files) {
		for _, d := range info.Diags.Items {
			t.Errorf("%s", d.Text())
		}
	}
}

// TestModuleFileName: a module must be named like its file (E801), and two files may not
// define one module (E207).
func TestModuleFileName(t *testing.T) {
	src := "module orders\n  intent \"Orders\"\n"
	tree, _ := parser.ParseFile("src/order.beak", src)
	tree2, _ := parser.ParseFile("lib/orders.beak", src)
	infos := Check([]*File{{Name: "src/order.beak", Src: src, AST: tree}, {Name: "lib/orders.beak", Src: src, AST: tree2}})
	if got := codes(infos[0]); got != "E801 " {
		t.Errorf("file name: got %q", got)
	}
	if got := codes(infos[1]); got != "E207 " {
		t.Errorf("duplicate module: got %q", got)
	}
}
