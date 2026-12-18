package types

import (
	"flag"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/format"
	"github.com/jhalek90/beak/internal/ids"
	"github.com/jhalek90/beak/internal/parser"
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
		t.Fatalf("missing golden file (run go test ./internal/types -update): %v", err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != got {
		t.Errorf("%s differs from the golden file (run go test ./internal/types -update and review the diff)\ngot:\n%s", path, got)
	}
}

// withIDs parses a canonical source file and gives its nodes fresh ids, as a first beak sync
// would, so diagnostics point at ids and carry fixes.
func withIDs(t *testing.T, name, src string) *File {
	t.Helper()
	res, tree, dl := format.Source(name, src)
	if dl.Errors() > 0 {
		t.Fatalf("%s: syntax error: %s", name, dl.Items[0].Text())
	}
	if !format.IsCanonical(src, res.Text) {
		t.Fatalf("%s is not canonical (run beak fmt on it)", name)
	}
	nodes := ids.Collect(tree, res)
	sum := ids.Sum(res.Text)
	ids.Reconcile(nil, nodes, sum)
	SetIDs(nodes)
	return &File{Name: name, Src: src, AST: tree, Sum: sum}
}

func readSorted(t *testing.T, pattern string) []string {
	t.Helper()
	names, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	return names
}

func diagLines(info *Info) string {
	var b strings.Builder
	for _, d := range info.Diags.Items {
		b.WriteString(d.JSON())
		b.WriteByte('\n')
	}
	return b.String()
}

// TestInvalid checks each program in testdata/types/invalid against its golden JSON diagnostics.
func TestInvalid(t *testing.T) {
	for _, path := range readSorted(t, "../../testdata/types/invalid/*.beak") {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		name := "invalid/" + filepath.Base(path)
		f := withIDs(t, name, string(src))
		info := Check([]*File{f})[0]
		if info.Diags.Errors() == 0 {
			t.Errorf("%s: expected errors, got none", name)
		}
		golden(t, strings.TrimSuffix(path, ".beak")+".json", diagLines(info))
	}
}

// TestValid checks that each program in testdata/types/valid has no diagnostics, and compares
// its types dump with the golden file.
func TestValid(t *testing.T) {
	for _, path := range readSorted(t, "../../testdata/types/valid/*.beak") {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		name := "valid/" + filepath.Base(path)
		f := withIDs(t, name, string(src))
		info := Check([]*File{f})[0]
		for _, d := range info.Diags.Items {
			t.Errorf("%s", d.Text())
		}
		golden(t, strings.TrimSuffix(path, ".beak")+".types", Dump(info, true))
	}
}

// TestExamplesDump keeps the types dump of every example stable.
func TestExamplesDump(t *testing.T) {
	for _, info := range Check(loadDir(t, "../../examples")) {
		base := strings.TrimSuffix(filepath.Base(info.File.Name), ".beak")
		golden(t, "../../testdata/types/examples/"+base+".types", Dump(info, true))
	}
}

// TestModules checks modules that use each other, in one run.
func TestModules(t *testing.T) {
	var files []*File
	for _, path := range readSorted(t, "../../testdata/types/modules/*.beak") {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, withIDs(t, "modules/"+filepath.Base(path), string(src)))
	}
	var out strings.Builder
	for _, info := range Check(files) {
		out.WriteString(Dump(info, true))
		out.WriteString(diagLines(info))
	}
	golden(t, "../../testdata/types/modules/modules.golden", out.String())
}

var _ = ast.NodeBase
var _ = parser.ParseFile
