package interp

import (
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/parser"
	"github.com/jhalek90/beak/internal/types"
)

func TestFormatFloat(t *testing.T) {
	cases := []struct {
		f    float64
		want string
	}{
		{1, "1.0"}, {-2.5, "-2.5"}, {1e21, "1e+21"},
		{1e20, "100000000000000000000.0"}, {1e-7, "1e-7"}, {1e-6, "0.000001"}, {1.5e-10, "1.5e-10"},
		{123456.789, "123456.789"}, {math.NaN(), "NaN"}, {math.Inf(1), "Inf"}, {math.Inf(-1), "-Inf"},
		{0, "0.0"}, {math.Copysign(0, -1), "-0.0"}, {math.MaxFloat64, "1.7976931348623157e+308"},
		{5e-324, "5e-324"}, {2.5e21, "2.5e+21"}, {999999999999999900000, "999999999999999900000.0"},
	}
	for _, c := range cases {
		if got := FormatFloat(c.f); got != c.want {
			t.Errorf("FormatFloat(%v) = %s, want %s", c.f, got, c.want)
		}
	}
}

func TestDec(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"12.50", "12.50"}, {"-0.05", "-0.05"}, {"1e3", "1000"}, {"1.5e-2", "0.015"}, {"7", "7"},
		{"0.000", "0.000"},
	} {
		d, ok := parseDec(c.in)
		if !ok || d.String() != c.want {
			t.Errorf("parseDec(%s) = %s %v, want %s", c.in, d, ok, c.want)
		}
	}
	for _, c := range []struct {
		n, d int64
		want int64
	}{{5, 2, 2}, {7, 2, 4}, {-5, 2, -2}, {-7, 2, -4}, {1, 3, 0}, {2, 3, 1}, {-2, 3, -1}, {6, -4, -2}} {
		if got := roundHalfEven(big.NewInt(c.n), big.NewInt(c.d)).Int64(); got != c.want {
			t.Errorf("roundHalfEven(%d/%d) = %d, want %d", c.n, c.d, got, c.want)
		}
	}
	if _, ok := parseDec("1.2.3"); ok {
		t.Error("parseDec accepted 1.2.3")
	}
}

// TestSplitMix pins the first outputs of SplitMix64 for seed 0 (docs/semantics.md section 8).
func TestSplitMix(t *testing.T) {
	r := newSplitMix(0)
	want := []uint64{0xe220a8397b1dcdaf, 0x6e789e6aa1b965f4, 0x06c45d188009454f}
	for i, w := range want {
		if got := r.next(); got != w {
			t.Fatalf("output %d = %#x, want %#x", i, got, w)
		}
	}
}

func TestTextForm(t *testing.T) {
	m := mapFrom([]Value{"b", "a"}, []Value{int64(1), &List{Elems: []Value{"x\"{"}}})
	if got := Text(m); got != `{"a":["x\"{{"],"b":1}` {
		t.Errorf("Text(map) = %s", got)
	}
	if got := Text("plain"); got != "plain" {
		t.Errorf("Text(str) = %s", got)
	}
	if got := Text(someV(Unit{})); got != "Some(())" {
		t.Errorf("Text(Some(())) = %s", got)
	}
	if got := Literal("tab\there\x01"); got != `"tab\there\u{1}"` {
		t.Errorf("Literal = %s", got)
	}
}

func TestCompareAndEqual(t *testing.T) {
	if Compare("Z", "a") >= 0 || Compare("é", "z") <= 0 {
		t.Error("strings must compare by code point")
	}
	if Equal(math.NaN(), math.NaN()) {
		t.Error("NaN must not equal NaN")
	}
	a, _ := parseDec("1.0")
	b, _ := parseDec("1.00")
	if !Equal(a, b) || Compare(a, b) != 0 {
		t.Error("1.0d and 1.00d are equal numbers")
	}
	if runeSlice("héllo", 1, 3) != "él" || runeSlice("abc", -1, 99) != "abc" {
		t.Error("runeSlice")
	}
}

func TestReDialect(t *testing.T) {
	for pat, ok := range map[string]bool{`[a-z]+\d`: true, `(?:ab)+`: true, `(?i)a`: false, `\pL`: false,
		`[[:alpha:]]`: false, `\Qa\E`: false, `\z`: false, `a\\p`: true} {
		if reDialectOK(pat) != ok {
			t.Errorf("reDialectOK(%q) = %v, want %v", pat, !ok, ok)
		}
	}
}

// load parses and checks one source text.
func load(t testing.TB, name, src string) (*Program, *Module) {
	t.Helper()
	tree, dl := parser.ParseFile(name, src)
	if dl.Errors() > 0 {
		t.Fatalf("%s", dl.Items[0].Text())
	}
	infos := types.Check([]*types.File{{Name: name, Src: src, AST: tree}})
	for _, d := range infos[0].Diags.Items {
		if !d.IsWarning() {
			t.Fatalf("%s", d.Text())
		}
	}
	p := NewProgram(infos)
	return p, p.Order[0]
}

func TestRunLines(t *testing.T) {
	p, m := load(t, "calc.beak", "module calc\n  intent \"t\"\n\nfn sq(n:Int)->Int\n  intent \"Square\"\n  n*n\n\nexample \"e\"\n  given r=sq(7)\n  expect r==49\n")
	res := p.Test(m, Options{})
	if len(res) != 1 || !res[0].Pass {
		t.Fatalf("results: %+v", res)
	}
}

func TestSpecSeedAndShrink(t *testing.T) {
	src := "module s\n  intent \"t\"\n\nspec \"small\"\n  forall n:Int{>=3}\n  expect n<20\n"
	p, m := load(t, "s.beak", src)
	r1 := p.Test(m, Options{})
	r2 := p.Test(m, Options{})
	if r1[0].Pass || r1[0].Counterexample != "n=20" || r1[0].Seed != SpecSeed("s", "small") {
		t.Fatalf("got %+v", r1[0])
	}
	if r1[0].Diags[0].Msg != r2[0].Diags[0].Msg {
		t.Fatal("same seed, different result")
	}
	r3 := p.Test(m, Options{Seed: 7, HasSeed: true})
	if r3[0].Seed != 7 || r3[0].Counterexample != "n=20" {
		t.Fatalf("seed 7: %+v", r3[0])
	}
}

func TestExamplesPass(t *testing.T) {
	p, mods := loadDir(t, "../../examples")
	for _, m := range mods {
		for _, r := range p.Test(m, Options{}) {
			if !r.Pass {
				for _, d := range r.Diags {
					t.Errorf("%s", d.Text())
				}
			}
		}
	}
}

// FuzzRun: any program that checks runs its examples and specs without an internal error, and
// twice gives the same outcome.
func FuzzRun(f *testing.F) {
	for _, pat := range []string{"../../examples/*.beak", "../../testdata/conformance/*.beak"} {
		names, _ := filepath.Glob(pat)
		for _, n := range names {
			if src, err := os.ReadFile(n); err == nil {
				f.Add(string(src))
			}
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		tree, dl := parser.ParseFile("fuzz.beak", src)
		if dl.Errors() > 0 {
			return
		}
		infos := types.Check([]*types.File{{Name: "fuzz.beak", Src: src, AST: tree}})
		for _, d := range infos[0].Diags.Items {
			if !d.IsWarning() {
				return
			}
		}
		p := NewProgram(infos)
		if len(p.Order) == 0 {
			return
		}
		opt := Options{Cases: 5, MaxSteps: 20000}
		run := func() string {
			var b strings.Builder
			for _, r := range p.Test(p.Order[0], opt) {
				for _, d := range r.Diags {
					if d.Code == "E901" && strings.Contains(d.Msg, "internal error") {
						t.Fatalf("internal error: %s", d.Msg)
					}
					b.WriteString(d.Text() + "\n")
				}
			}
			return b.String()
		}
		if a, b := run(), run(); a != b {
			t.Fatalf("two runs differ:\n%s\n---\n%s", a, b)
		}
	})
}

func BenchmarkExamples(b *testing.B) {
	p, mods := loadDir(b, "../../examples")
	b.ResetTimer()
	n := 0
	for i := 0; i < b.N; i++ {
		for _, m := range mods {
			n += len(p.Test(m, Options{Cases: 100}))
		}
	}
	b.ReportMetric(float64(n)/b.Elapsed().Seconds(), "tests/s")
}

const loopSrc = `module loop
  intent "A loop-heavy program for the interpreter benchmark"

fn collatz(n:Int{>=1})->Int
  intent "Steps to reach 1"
  var x=n
  var steps=0
  while x!=1
    if x%2==0
      x=x/2
    else
      x=3*x+1
    steps=steps+1
  steps

fn total(n:Int{>=1})->Int
  intent "Sum of collatz steps for 1..n"
  var t=0
  for i in range(1,n+1)
    t=t+collatz(i)
  t

example "total"
  expect total(3000)==215_063
`

func BenchmarkLoop(b *testing.B) {
	p, m := load(b, "loop.beak", loopSrc)
	b.ResetTimer()
	var steps int64
	ex := m.Info.File.AST.Decls[len(m.Info.File.AST.Decls)-1].(*ast.ExampleDecl)
	for i := 0; i < b.N; i++ {
		o := p.runLines(m, ex.Lines, nil, nil, 0, 0)
		if o.failed() {
			b.Fatalf("%+v", o.diags)
		}
		steps += o.steps
	}
	b.ReportMetric(float64(steps)/b.Elapsed().Seconds(), "steps/s")
}
