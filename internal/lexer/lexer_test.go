package lexer

import (
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/diag"
)

var update = flag.Bool("update", false, "rewrite golden files")

// TestGolden lexes testdata/lexer/*.beak and compares the token dump (and any diagnostics) with
// the matching .tokens file. Run with -update to rewrite the golden files.
func TestGolden(t *testing.T) {
	files, err := filepath.Glob("../../testdata/lexer/*.beak")
	if err != nil || len(files) == 0 {
		t.Fatalf("no lexer test files: %v", err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			src, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			got := lexDump(string(src))
			golden := strings.TrimSuffix(f, ".beak") + ".tokens"
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("missing golden file (run go test -update): %v", err)
			}
			if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
				t.Errorf("token dump differs from %s\n--- got ---\n%s", golden, got)
			}
		})
	}
}

func lexDump(src string) string {
	var dl diag.List
	toks := Lex(src, &dl)
	out := Dump(toks)
	for _, d := range dl.Items {
		out += "diag " + d.Text() + "\n"
	}
	return out
}

func kinds(toks []Token) string {
	var parts []string
	for _, t := range toks {
		parts = append(parts, kindLabel(t.Kind))
	}
	return strings.Join(parts, " ")
}

func TestLayout(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"blank lines between blocks", "a\n\n  \nb\n", `LOWER NEWLINE LOWER NEWLINE EOF`},
		{"dedent two levels", "a\n  b\n    c\nd\n", `LOWER NEWLINE INDENT LOWER NEWLINE INDENT LOWER NEWLINE DEDENT DEDENT LOWER NEWLINE EOF`},
		{"dedent at end of file", "a\n  b\n    c", `LOWER NEWLINE INDENT LOWER NEWLINE INDENT LOWER NEWLINE DEDENT DEDENT EOF`},
		{"pipe continuation", "x\n  |>f\n  |>g\ny\n", `LOWER "|>" LOWER "|>" LOWER NEWLINE LOWER NEWLINE EOF`},
		{"continuation over blank and note lines", "x\n\n  -- n\n  |>f\n", `LOWER "|>" LOWER NEWLINE EOF`},
		{"brackets join lines", "f(a,\n    b,\n c)\nd\n", `LOWER "(" LOWER "," LOWER "," LOWER ")" NEWLINE LOWER NEWLINE EOF`},
		{"note only lines make nothing", "-- a\n-- b\n", `EOF`},
		{"crlf", "a\r\n  b\r\n", `LOWER NEWLINE INDENT LOWER NEWLINE DEDENT EOF`},
		{"raw block spans lines", "let s=r\"\"\"\n  x\n  \"\"\"\ny\n", `"let" LOWER "=" RAWBLOCK NEWLINE LOWER NEWLINE EOF`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var dl diag.List
			got := kinds(Lex(c.src, &dl))
			if got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
			if len(dl.Items) > 0 {
				t.Errorf("unexpected diagnostics: %v", dl.Items[0].Text())
			}
		})
	}
}

func TestErrors(t *testing.T) {
	cases := []struct{ name, src, code string }{
		{"tab", "a\n\tb\n", "E101"},
		{"hash", "let x=1 #k2\n", "E102"},
		{"odd indent", "a\n   b\n", "E103"},
		{"bad dedent", "a\n  b\n    c\n c\n", "E103"},
		{"shallow continuation", "  x\n  |>f\n", "E103"},
		{"number dot", "let x=1.\n", "E104"},
		{"number underscore", "let x=1_\n", "E104"},
		{"hex no digits", "let x=0x\n", "E104"},
		{"float big", "let x=1.5n\n", "E104"},
		{"unterminated", "let s=\"abc\n", "E105"},
		{"lone brace", "let s=\"a}b\"\n", "E105"},
		{"bad escape", "let s=\"\\q\"\n", "E105"},
		{"string in interpolation", "let s=\"{f(\"x\")}\"\n", "E105"},
		{"raw block indent", "let s=r\"\"\"\nab\n  \"\"\"\n", "E105"},
		{"lone bang", "if !x\n", "E107"},
		{"unclosed", "f(a,\n", "E108"},
		{"mismatched", "f(a]\n", "E108"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var dl diag.List
			Lex(c.src, &dl)
			if len(dl.Items) == 0 || dl.Items[0].Code != c.code {
				var got []string
				for _, d := range dl.Items {
					got = append(got, d.Text())
				}
				t.Errorf("want %s, got %v", c.code, got)
			}
		})
	}
}

func TestLiterals(t *testing.T) {
	cases := []struct{ src, kind string }{
		{"1_000", "INT"}, {"0xFF", "INT"}, {"0x1Fd", "INT"}, {"123n", "BIG"}, {"0xFFn", "BIG"},
		{"1.5", "FLOAT"}, {"1e3", "FLOAT"}, {"2.5e-3", "FLOAT"}, {"12.50d", "DEC"}, {"5d", "DEC"},
	}
	for _, c := range cases {
		var dl diag.List
		toks := Lex(c.src, &dl)
		if toks[0].Kind.String() != c.kind || toks[0].Text != c.src || len(dl.Items) > 0 {
			t.Errorf("%s: got %s %q, %d diagnostics", c.src, toks[0].Kind, toks[0].Text, len(dl.Items))
		}
	}
	var dl diag.List
	if got := kinds(Lex("1..10", &dl)); got != `INT ".." INT NEWLINE EOF` {
		t.Errorf("1..10: %s", got)
	}
}

func TestStringValues(t *testing.T) {
	cases := []struct{ src, want string }{
		{`"a{{b}}c"`, `"a{b}c"`},
		{`"x={x} y={Tally{written:1}}"`, `"x=" {x} " y=" {Tally{written:1}}`},
		{`"\u{41}\n"`, `"A\n"`},
		{`r"[A-Z]{3}\d"`, `"[A-Z]{3}\\d"`},
		{"r\"\"\"\n    [1,\n     2]\n    \"\"\"", `"[1,\n 2]"`},
		{`r"""[{"k":1}]"""`, `"[{\"k\":1}]"`},
	}
	for _, c := range cases {
		var dl diag.List
		toks := Lex(c.src, &dl)
		got := strings.TrimSpace(strings.SplitN(Dump(toks[:1]), " ", 3)[2])
		if got != c.want || len(dl.Items) > 0 {
			t.Errorf("%s: got %s, want %s (%d diagnostics)", c.src, got, c.want, len(dl.Items))
		}
	}
}

func TestNotes(t *testing.T) {
	src := "-- lead\nfn f()\n  x=1 -- trailing\n  y\n  -- end of block\nfn g()\n"
	var dl diag.List
	toks := Lex(src, &dl)
	var got []string
	for _, tk := range toks {
		for _, n := range tk.Notes {
			s := tk.Kind.String() + ":" + n.Text
			if n.After {
				s += ":after"
			}
			got = append(got, s)
		}
	}
	want := "fn:-- lead|LOWER:-- trailing|DEDENT:-- end of block:after"
	if strings.Join(got, "|") != want {
		t.Errorf("got %s\nwant %s", strings.Join(got, "|"), want)
	}
}

// TestCoverage checks that tokens and notes cover the source: between tokens there is only
// whitespace (and notes inside them), for every example file.
func TestCoverage(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.beak")
	for _, f := range files {
		src, _ := os.ReadFile(f)
		if msg := checkCoverage(string(src)); msg != "" {
			t.Errorf("%s: %s", f, msg)
		}
	}
}

func checkCoverage(src string) string {
	var dl diag.List
	toks := Lex(src, &dl)
	var notes []Note
	for _, tk := range toks {
		notes = append(notes, tk.Notes...)
	}
	covered := make([]bool, len(src))
	for _, tk := range toks {
		if tk.Pos.Off < 0 || tk.End > len(src) || tk.Pos.Off > tk.End {
			return "token out of range"
		}
		for i := tk.Pos.Off; i < tk.End; i++ {
			covered[i] = true
		}
	}
	for _, n := range notes {
		for i := n.Pos.Off; i < n.Pos.Off+len(n.Text) && i < len(src); i++ {
			covered[i] = true
		}
	}
	for i, c := range []byte(src) {
		if !covered[i] && c != ' ' && c != '\n' && c != '\r' && c != '\t' {
			return "byte not covered at offset " + strconv.Itoa(i)
		}
	}
	return ""
}

// FuzzLex checks lexer invariants on any input: no panic, tokens in order and inside the input,
// a final EOF, and nothing but whitespace left uncovered by tokens and notes.
// Run: go test ./internal/lexer -run '^$' -fuzz FuzzLex -fuzztime 60s
func FuzzLex(f *testing.F) {
	files, _ := filepath.Glob("../../examples/*.beak")
	more, _ := filepath.Glob("../../testdata/*/*.beak")
	for _, name := range append(files, more...) {
		if src, err := os.ReadFile(name); err == nil {
			f.Add(string(src))
		}
	}
	f.Add("let s=r\"\"\"\n  a\n  \"\"\" -- n\n\"{x}{{\\u{41}\"")
	f.Fuzz(func(t *testing.T, src string) {
		var dl diag.List
		toks := Lex(src, &dl)
		if len(toks) == 0 || toks[len(toks)-1].Kind != EOF {
			t.Fatal("no final EOF")
		}
		prev := 0
		for _, tk := range toks {
			if tk.Pos.Off < prev || tk.End < tk.Pos.Off || tk.End > len(src) {
				t.Fatalf("token %s at %d..%d out of order or range (prev end %d, len %d)", tk.Kind, tk.Pos.Off, tk.End, prev, len(src))
			}
			if tk.Pos.Line < 1 || tk.Pos.Col < 1 {
				t.Fatalf("bad position %s", tk.Pos)
			}
			if tk.End > tk.Pos.Off {
				prev = tk.End
			}
		}
		if msg := checkCoverage(src); msg != "" && dl.Errors() == 0 {
			t.Fatalf("%s in a file without errors", msg)
		}
	})
}
