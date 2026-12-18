package format

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/parser"
)

var update = flag.Bool("update", false, "rewrite golden files")

// validFiles lists every program that must parse without errors: the examples, the parser's valid
// test programs and the formatter's golden inputs.
func validFiles(t testing.TB) []string {
	var out []string
	for _, pattern := range []string{"../../examples/*.beak", "../../testdata/parser/valid/*.beak", "../../testdata/format/*.beak"} {
		files, _ := filepath.Glob(pattern)
		out = append(out, files...)
	}
	if len(out) == 0 {
		t.Fatal("no test programs")
	}
	return out
}

func read(t testing.TB, path string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(src)
}

// checkRoundTrip formats src and checks the properties every formatted text has: it parses
// without errors to the same tree, formatting it again changes nothing, it has no tabs, no
// trailing spaces outside raw strings and ends with exactly one newline, and no note is lost.
func checkRoundTrip(t testing.TB, name, src string) string {
	t.Helper()
	r, tree, dl := Source(name, src)
	if r == nil {
		t.Fatalf("%s: does not parse: %v", name, dl.Items[0].Text())
	}
	tree2, dl2 := parser.ParseFile(name, r.Text)
	if dl2.Errors() > 0 {
		t.Fatalf("%s: formatted text does not parse: %s\n%s", name, dl2.Items[0].Text(), r.Text)
	}
	if d := ast.Diff(tree, tree2); d != "" {
		t.Fatalf("%s: formatting changed the tree at %s\n%s", name, d, r.Text)
	}
	r2 := File(tree2)
	if r2.Text != r.Text {
		t.Fatalf("%s: not idempotent\n--- once ---\n%s--- twice ---\n%s", name, r.Text, r2.Text)
	}
	if !strings.HasSuffix(r.Text, "\n") || strings.HasSuffix(r.Text, "\n\n") {
		t.Errorf("%s: must end with exactly one newline", name)
	}
	for i, line := range strings.Split(strings.TrimSuffix(r.Text, "\n"), "\n") {
		if strings.HasSuffix(line, " ") && !r.InString[i] {
			t.Errorf("%s:%d: trailing space", name, i+1)
		}
	}
	if a, b := countNotes(tree), countNotes(tree2); a != b {
		t.Errorf("%s: %d notes before, %d after", name, a, b)
	}
	return r.Text
}

// countNotes counts notes through the dump, which lists each note once.
func countNotes(f *ast.File) int {
	return strings.Count(ast.Dump(f, false), "(note")
}

// TestRoundTrip: for every valid program, parse -> format -> parse gives the same tree and
// formatting is idempotent.
func TestRoundTrip(t *testing.T) {
	for _, f := range validFiles(t) {
		t.Run(filepath.Base(f), func(t *testing.T) {
			checkRoundTrip(t, filepath.Base(f), read(t, f))
		})
	}
}

// TestExamplesCanonical: every example is committed in canonical form (spec.md section 18, M1).
func TestExamplesCanonical(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.beak")
	for _, f := range files {
		src := read(t, f)
		r, _, _ := Source(f, src)
		if r == nil || !IsCanonical(src, r.Text) {
			t.Errorf("%s is not in canonical form: run beak fmt examples", f)
		}
	}
}

// TestGolden formats testdata/format/*.beak and compares with the .golden file next to it.
func TestGolden(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/format/*.beak")
	if len(files) == 0 {
		t.Fatal("no golden inputs")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			got := checkRoundTrip(t, filepath.Base(f), read(t, f))
			path := strings.TrimSuffix(f, ".beak") + ".golden"
			if *update {
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want := strings.ReplaceAll(read(t, path), "\r\n", "\n")
			if got != want {
				t.Errorf("output differs from %s\n--- got ---\n%s", path, got)
			}
		})
	}
}

// TestRules checks single rules on small inputs.
func TestRules(t *testing.T) {
	head := "module m\n  intent \"x\"\n\nfn f()\n  intent \"y\"\n"
	cases := []struct{ in, want string }{
		{"  let a = x - -y", "  let a=x- -y"},
		{"  let a = - - y", "  let a=- -y"},
		{"  let a = x - - 1", "  let a=x- -1"},
		{"  let m : Map<Str,Int> = {}", "  let m:Map<Str,Int> ={}"},
		{"  let b = not (a) and b", "  let b=not a and b"},
		{"  let b = not (a or b)", "  let b=not (a or b)"},
		{"  let b = not (1 in xs)", "  let b=not 1 in xs"},
		{"  let p = ((a + b)) * (c)", "  let p=(a+b)*c"},
		{"  let p = a - (b - c) - (d * e)", "  let p=a-(b-c)-d*e"},
		{"  let p = (a < b) == c", "  let p=(a<b)==c"},
		{"  let p = (xs |> len) + 1", "  let p=(xs|>len)+1"},
		{"  let p = (xs |> a |> b) |> c", "  let p=xs\n    |>a\n    |>b\n    |>c"},
		{"  let p = -(-x) + -(1)", "  let p=- -x+-1"},
		{"  let p = (-x).abs", "  let p=(-x).abs"},
		{"  let p = (f(x)).y", "  let p=f(x).y"},
		{"  let p = (Red).x + (Red)(1) + (Light.Red).x", "  let p=(Red).x+(Red)(1)+(Light.Red).x"},
		{"  let p = (.a).b", "  let p=(.a).b"},
		{"  let p = (x => x)(1)", "  let p=(x=>x)(1)"},
		{"  let p = f((x => x + 1), (if c then 1 else 2))", "  let p=f(x=>x+1,if c then 1 else 2)"},
		{"  let p = (if c then 1 else 2) + 1", "  let p=(if c then 1 else 2)+1"},
		{"  let p = match x | A -> (match y | B -> 1 | C -> 2) | D -> 3", "  let p=match x|A->(match y|B->1|C->2)|D->3"},
		{"  let p = match x | A -> 1 | D -> (match y | B -> 1)", "  let p=match x|A->1|D->match y|B->1"},
		{"  let p = (spawn w(1))", "  let p=spawn w(1)"},
		{"  let r = Report{order : order, n : (n), m : k}", "  let r=Report{order,n,m:k}"},
		{"  let s = \"{ ({1:2}) }\"", "  let s=\"{({1:2})}\""},
		{"  let c = x is Red or k in m", "  let c=x is Red or k in m"},
		{"  let l = (a) => a", "  let l=a=>a"},
		{"  let l = (a , b) => a", "  let l=(a,b)=>a"},
		{"  xs |> a |> b", "  xs|>a|>b"},
		{"  xs |> a |> b |> c", "  xs\n    |>a\n    |>b\n    |>c"},
		{"  g(xs |> a |> b |> c)", "  g(xs|>a|>b|>c)"},
		{"  let s = \"{ a + 1 }\"", "  let s=\"{a+1}\""},
		{"  let t = spawn  w( 1 )", "  let t=spawn w(1)"},
		{"  x = if a then  b else c", "  x=if a then b else c"},
	}
	for _, c := range cases {
		r, _, dl := Source("t.beak", head+c.in+"\n")
		if r == nil {
			t.Errorf("%q: %s", c.in, dl.Items[0].Text())
			continue
		}
		got := strings.TrimSuffix(strings.TrimPrefix(r.Text, head), "\n")
		if got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

// TestEnumForms: an enum without payloads goes on one line, unless a case carries a note; any
// payload makes it one case per line.
func TestEnumForms(t *testing.T) {
	head := "module m\n  intent \"x\"\n\n"
	cases := []struct{ in, want string }{
		{"enum E\n  |A\n  |B\n", "enum E=A|B\n"},
		{"enum E=A|B(x:Int)\n", "enum E\n  |A\n  |B(x:Int)\n"},
		{"enum E\n  -- keep me\n  |A\n  |B\n", "enum E\n  -- keep me\n  |A\n  |B\n"},
		{"enum E<T> =A|B\n", "enum E<T> =A|B\n"},
	}
	for _, c := range cases {
		got := strings.TrimPrefix(checkRoundTrip(t, "e.beak", head+c.in), head)
		if got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

// TestCRLF: a CRLF file formats like its LF form, and a CRLF copy of a canonical file counts as
// canonical.
func TestCRLF(t *testing.T) {
	src := strings.ReplaceAll(read(t, "../../examples/plan.beak"), "\r\n", "\n")
	crlf := strings.ReplaceAll(src, "\n", "\r\n")
	r, _, _ := Source("plan.beak", crlf)
	if r == nil || r.Text != src || !IsCanonical(crlf, r.Text) {
		t.Fatal("CRLF input does not format to the LF canonical text")
	}
}

// TestLineMap: every line-level node's recorded range starts on a line holding its first token.
func TestLineMap(t *testing.T) {
	src := read(t, "../../examples/order_events.beak")
	r, tree, _ := Source("order_events.beak", src)
	lines := strings.Split(r.Text, "\n")
	fn := tree.Decls[4].(*ast.FnDecl)
	if got := strings.TrimSpace(lines[r.Lines[fn].First]); !strings.HasPrefix(got, "fn verdict(") {
		t.Errorf("fn starts on %q", got)
	}
	last := fn.Body.Stmts[len(fn.Body.Stmts)-1]
	if got := strings.TrimSpace(lines[r.Lines[last].First]); got != "Complete" {
		t.Errorf("last statement on %q", got)
	}
	if rg := r.Lines[fn]; rg.Last != r.Lines[last].Last {
		t.Errorf("fn ends on line %d, its last statement on %d", rg.Last, r.Lines[last].Last)
	}
}

// FuzzFormat formats every input the parser accepts and checks the round-trip properties.
// Run: go test ./internal/format -run '^$' -fuzz FuzzFormat -fuzztime 60s
func FuzzFormat(f *testing.F) {
	for _, name := range validFiles(f) {
		f.Add(read(f, name))
	}
	f.Add("module m\n  intent \"x\"\n\nfn f()\n  intent \"y\"\n  a- -b\n")
	f.Fuzz(func(t *testing.T, src string) {
		_, dl := parser.ParseFile("fuzz.beak", src)
		if dl.Errors() > 0 {
			return
		}
		checkRoundTrip(t, "fuzz.beak", src)
	})
}

// BenchmarkFormat formats the biggest example repeated 200 times (about 420 KB).
func BenchmarkFormat(b *testing.B) {
	src := benchInput(b)
	tree, dl := parser.ParseFile("bench.beak", src)
	if dl.Errors() > 0 {
		b.Fatal(dl.Items[0].Text())
	}
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		File(tree)
	}
}

// BenchmarkParseAndFormat includes parsing, as beak fmt does.
func BenchmarkParseAndFormat(b *testing.B) {
	src := benchInput(b)
	b.SetBytes(int64(len(src)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Source("bench.beak", src)
	}
}

func benchInput(b *testing.B) string {
	files, _ := filepath.Glob("../../examples/*.beak")
	var biggest string
	for _, f := range files {
		if src := read(b, f); len(src) > len(biggest) {
			biggest = src
		}
	}
	biggest = strings.ReplaceAll(biggest, "\r\n", "\n")
	head, body := biggest, ""
	if i := strings.Index(biggest, "\n\n"); i >= 0 {
		head, body = biggest[:i+2], biggest[i+2:]
	}
	var sb strings.Builder
	sb.WriteString(head)
	for i := 0; i < 200; i++ {
		sb.WriteString(body)
		sb.WriteString("\n")
	}
	return sb.String()
}

// TestTypeParens: written type parentheses go; a function type keeps them only before effects
// that belong to something else (effects after a function type are always its own).
func TestTypeParens(t *testing.T) {
	head := "module m\n  intent \"x\"\n\n"
	cases := []struct{ in, want string }{
		{"type A=(Opt<(Int)>)\n", "type A=Opt<Int>\n"},
		{"type F=Fn()->(Fn(Int)->Int)!{db}\n", "type F=Fn()->(Fn(Int)->Int)!{db}\n"},
		{"type F=Fn()->(Fn(Int)->Int)\n", "type F=Fn()->Fn(Int)->Int\n"},
		{"fn f()->(Fn(Int)->Int)!{db}\n  intent \"y\"\n  g\n", "fn f()->(Fn(Int)->Int)!{db}\n  intent \"y\"\n  g\n"},
		{"fn f()->(Fn(Int)->Int)\n  intent \"y\"\n  g\n", "fn f()->Fn(Int)->Int\n  intent \"y\"\n  g\n"},
	}
	for _, c := range cases {
		got := strings.TrimPrefix(checkRoundTrip(t, "t.beak", head+c.in), head)
		if got != c.want {
			t.Errorf("%q\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}
