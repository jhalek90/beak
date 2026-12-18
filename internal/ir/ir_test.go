package ir

import (
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/parser"
	"github.com/jhalek90/beak/internal/types"
)

var update = flag.Bool("update", false, "rewrite testdata/ir golden files")

// checkDir parses and checks every .beak file in dir (each must check without errors).
func checkDir(t testing.TB, dir string) []*types.Info {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.beak"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	var files []*types.File
	for _, n := range names {
		src, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		tree, dl := parser.ParseFile(filepath.Base(n), string(src))
		if dl.Errors() > 0 {
			t.Fatalf("%s: %s", n, dl.Items[0].Text())
		}
		files = append(files, &types.File{Name: filepath.Base(n), Src: string(src), AST: tree})
	}
	infos := types.Check(files)
	for _, info := range infos {
		for _, d := range info.Diags.Items {
			if !d.IsWarning() {
				t.Fatalf("%s", d.Text())
			}
		}
	}
	return infos
}

func golden(t *testing.T, path, got string) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/ir -update)", err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != got {
		t.Errorf("%s differs from the lowering (run go test ./internal/ir -update and review the diff)", path)
	}
}

// TestGoldenExamples lowers every example program and compares the dump with testdata/ir.
func TestGoldenExamples(t *testing.T) {
	infos := checkDir(t, "../../examples")
	p, err := Lower(infos)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range p.Modules {
		golden(t, filepath.Join("../../testdata/ir/examples", m.Name+".ir"), Dump(&Program{Modules: []*Module{m}}))
	}
}

// TestGoldenConformance lowers every conformance program and compares the dump.
func TestGoldenConformance(t *testing.T) {
	infos := checkDir(t, "../../testdata/conformance")
	p, err := Lower(infos)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range p.Modules {
		golden(t, filepath.Join("../../testdata/ir/conformance", m.Name+".ir"), Dump(&Program{Modules: []*Module{m}}))
	}
}

// TestDeterministic lowers the same input twice and compares the dumps.
func TestDeterministic(t *testing.T) {
	for _, dir := range []string{"../../examples", "../../testdata/conformance"} {
		a, err := Lower(checkDir(t, dir))
		if err != nil {
			t.Fatal(err)
		}
		b, err := Lower(checkDir(t, dir))
		if err != nil {
			t.Fatal(err)
		}
		if Dump(a) != Dump(b) {
			t.Errorf("%s: two lowerings differ", dir)
		}
	}
}

func BenchmarkLower(b *testing.B) {
	infos := checkDir(b, "../../testdata/conformance")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Lower(infos); err != nil {
			b.Fatal(err)
		}
	}
}

// FuzzLower lowers every input the checker accepts; lowering must not fail on it.
func FuzzLower(f *testing.F) {
	for _, dir := range []string{"../../examples", "../../testdata/conformance"} {
		names, _ := filepath.Glob(filepath.Join(dir, "*.beak"))
		for _, n := range names {
			src, err := os.ReadFile(n)
			if err == nil {
				f.Add(string(src))
			}
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		tree, dl := parser.ParseFile("fuzz.beak", src)
		if dl.Errors() > 0 || tree == nil || tree.Module == nil || len(tree.Uses) > 0 {
			return
		}
		infos := types.Check([]*types.File{{Name: "fuzz.beak", Src: src, AST: tree}})
		for _, d := range infos[0].Diags.Items {
			if !d.IsWarning() {
				return
			}
		}
		p, err := Lower(infos)
		if err != nil {
			t.Fatalf("%v", err)
		}
		_ = Dump(p)
	})
}
