package interp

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

var update = flag.Bool("update", false, "rewrite testdata/conformance/manifest.txt")

const confDir = "../../testdata/conformance"

const manifestHead = `-- The Beak conformance suite (docs/conformance.md): the expected outcome of every example and
-- spec in testdata/conformance, as the reference interpreter gives it. One line per test:
--   file|example|name|outcome            outcome: pass, or the failure code (a trap code, E601, E606)
--   file|spec|name|E603 CAUSE|INPUT       a spec counterexample: the failing line's code and the
--                                        shrunk input (reproducible only with the same generator)
-- Regenerate with go test ./internal/interp -run Conformance -update and review the diff.
`

// loadDir parses and checks every .beak file in dir; each must check without errors.
func loadDir(t testing.TB, dir string) (*Program, []*Module) {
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
		name := filepath.Base(n)
		tree, dl := parser.ParseFile(name, string(src))
		if dl.Errors() > 0 {
			t.Fatalf("%s: %s", name, dl.Items[0].Text())
		}
		files = append(files, &types.File{Name: name, Src: string(src), AST: tree})
	}
	infos := types.Check(files)
	for _, info := range infos {
		for _, d := range info.Diags.Items {
			if !d.IsWarning() {
				t.Fatalf("%s", d.Text())
			}
		}
	}
	p := NewProgram(infos)
	return p, p.Order
}

func manifestLines(t testing.TB, p *Program, mods []*Module) []string {
	var lines []string
	for _, m := range mods {
		for _, r := range p.Test(m, Options{}) {
			line := m.Info.File.Name + "|" + r.Kind + "|" + r.Name + "|" + r.Outcome
			if r.Outcome == "E603" {
				line += " " + r.Cause + "|" + r.Counterexample
			}
			lines = append(lines, line)
		}
	}
	return lines
}

func TestConformance(t *testing.T) {
	p, mods := loadDir(t, confDir)
	if len(mods) < 60 {
		t.Errorf("the conformance suite has %d programs; it needs at least 60", len(mods))
	}
	got := manifestHead + strings.Join(manifestLines(t, p, mods), "\n") + "\n"
	path := filepath.Join(confDir, "manifest.txt")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	w := strings.Split(strings.ReplaceAll(string(want), "\r\n", "\n"), "\n")
	g := strings.Split(got, "\n")
	for i := 0; i < len(w) || i < len(g); i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			t.Errorf("manifest line %d:\n want %s\n  got %s", i+1, a, b)
		}
	}
}

// TestConformanceDeterministic runs the suite twice and expects identical outcomes.
func TestConformanceDeterministic(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	p, mods := loadDir(t, confDir)
	a := manifestLines(t, p, mods)
	b := manifestLines(t, p, mods)
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatal("two runs of the conformance suite differ")
	}
}
