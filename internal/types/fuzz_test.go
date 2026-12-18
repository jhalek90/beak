package types

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jhalek90/beak/internal/format"
	"github.com/jhalek90/beak/internal/parser"
)

func seedFiles(t testing.TB) []string {
	var out []string
	for _, pat := range []string{"../../examples/*.beak", "../../testdata/types/*/*.beak", "../../testdata/parser/valid/*.beak"} {
		names, _ := filepath.Glob(pat)
		out = append(out, names...)
	}
	return out
}

// FuzzCheck: the checker never panics (E901) on any input the parser accepts.
func FuzzCheck(f *testing.F) {
	for _, n := range seedFiles(f) {
		src, err := os.ReadFile(n)
		if err == nil {
			f.Add(string(src))
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		tree, dl := parser.ParseFile("fuzz.beak", src)
		if dl.Errors() > 0 {
			return
		}
		for _, info := range Check([]*File{{Name: "fuzz.beak", Src: src, AST: tree}}) {
			for _, d := range info.Diags.Items {
				if d.Code == "E901" {
					t.Fatalf("internal error: %s", d.Msg)
				}
			}
			Dump(info, true)
		}
	})
}

// TestFormatRoundTrip: the checked types and the diagnostic codes of a program do not change
// when it is formatted (the type of every binding is stable under fmt).
func TestFormatRoundTrip(t *testing.T) {
	for _, n := range seedFiles(t) {
		src, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		tree, dl := parser.ParseFile(n, string(src))
		if dl.Errors() > 0 {
			t.Fatalf("%s: %s", n, dl.Items[0].Text())
		}
		formatted := format.File(tree).Text
		tree2, dl2 := parser.ParseFile(n, formatted)
		if dl2.Errors() > 0 {
			t.Fatalf("%s: formatted text does not parse: %s", n, dl2.Items[0].Text())
		}
		a := Check([]*File{{Name: n, Src: string(src), AST: tree}})[0]
		b := Check([]*File{{Name: n, Src: formatted, AST: tree2}})[0]
		if da, db := Dump(a, false), Dump(b, false); da != db {
			t.Errorf("%s: types differ after fmt\nbefore:\n%s\nafter:\n%s", n, da, db)
		}
		if ca, cb := codes(a), codes(b); ca != cb {
			t.Errorf("%s: diagnostics differ after fmt: %s / %s", n, ca, cb)
		}
		if len(a.Checks) != len(b.Checks) {
			t.Errorf("%s: %d runtime checks before fmt, %d after", n, len(a.Checks), len(b.Checks))
		}
	}
}

func codes(info *Info) string {
	s := ""
	for _, d := range info.Diags.Items {
		s += d.Code + " "
	}
	return s
}

// BenchmarkCheck type-checks all example programs together.
func BenchmarkCheck(b *testing.B) {
	var files []*File
	names, _ := filepath.Glob("../../examples/*.beak")
	for _, n := range names {
		src, _ := os.ReadFile(n)
		tree, _ := parser.ParseFile(n, string(src))
		files = append(files, &File{Name: n, Src: string(src), AST: tree})
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Check(files)
	}
}
