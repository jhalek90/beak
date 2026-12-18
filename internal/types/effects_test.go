package types

import (
	"os"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/parser"
)

func TestEffectSets(t *testing.T) {
	if !covers("db", "db.read") || !covers("db.read", "db.read") || covers("db.read", "db") || covers("db", "dbx.read") {
		t.Error("covers")
	}
	if got := strings.Join(normEffects([]string{"db.read", "log", "db", "log"}), ","); got != "log,db" {
		t.Errorf("normEffects: %s", got)
	}
	for _, e := range EffectNames() {
		if !knownEffects[e] {
			t.Errorf("%s not known", e)
		}
	}
	if len(EffectNames()) != len(knownEffects) {
		t.Error("EffectNames and knownEffects differ")
	}
}

// TestExamplesEffects: every example's functions use exactly the effects they declare, and the
// inferred module effects fit the needs line.
func TestExamplesEffects(t *testing.T) {
	for _, info := range Check(loadDir(t, "../../examples")) {
		me := EffectsOf(info)
		for _, f := range me.Fns {
			if strings.Join(sortedNorm(f.Declared), ",") != strings.Join(f.Used, ",") {
				t.Errorf("%s: fn %s declares %v, uses %v", info.File.Name, f.Name, f.Declared, f.Used)
			}
		}
		for _, e := range me.Inferred {
			if me.Needs != nil && !coveredBy(e, me.Needs) {
				t.Errorf("%s: inferred %s outside needs %v", info.File.Name, e, me.Needs)
			}
		}
	}
}

// TestGenerators: spec parameters are listed with their refined types for the interpreter.
func TestGenerators(t *testing.T) {
	for _, info := range Check(loadDir(t, "../../examples")) {
		if !strings.HasSuffix(info.File.Name, "fanout.beak") {
			continue
		}
		var got []string
		for _, g := range info.Generators {
			got = append(got, g.Param.Name+":"+g.Type.String())
		}
		if strings.Join(got, " ") != "batches:List<Batch> workers:Int{1..8}" {
			t.Errorf("generators: %v", got)
		}
	}
}

// TestReservedWords: req, ens and result cannot name a binding (D8); the parser rejects them.
func TestReservedWords(t *testing.T) {
	for _, line := range []string{"let result=1", "var req=1", "let ens=2"} {
		src := "module m\n  intent \"x\"\n\nfn f()->Int\n  intent \"x\"\n  " + line + "\n  1\n"
		if _, dl := parser.ParseFile("m.beak", src); dl.Errors() == 0 {
			t.Errorf("%s: no syntax error", line)
		}
	}
}

// TestNoSharedMutableState: no lambda or spawn argument reaches a var, however deeply nested.
func TestNoSharedMutableState(t *testing.T) {
	body := []string{
		"xs|>map(x=>x+k)",
		"xs|>map(x=>xs|>map(y=>y+k))|>len",
		"xs|>filter(x=>if x>0 then x<k else false)|>len",
		"xs|>map(x=>match x|0->k|_->x)|>len",
	}
	for _, b := range body {
		src := "module m\n  intent \"x\"\n\nfn f(xs:List<Int>)->Int\n  intent \"x\"\n  var k=1\n  k=k+1\n  let r=" + b + "\n  len([r])\n"
		f := &File{Name: "m.beak", Src: src}
		tree, dl := parser.ParseFile("m.beak", src)
		if dl.Errors() > 0 {
			t.Fatalf("%s: %s", b, dl.Items[0].Text())
		}
		f.AST = tree
		info := Check([]*File{f})[0]
		if !strings.Contains(codes(info), "E214") {
			t.Errorf("%s: no E214, got %s", b, codes(info))
		}
	}
}

// TestEffectTableInSync: docs/effects.md names every effect and every prelude function that has
// one, with that effect in the same table row.
func TestEffectTableInSync(t *testing.T) {
	b, err := os.ReadFile("../../docs/effects.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(b), "\r\n", "\n")
	rows := map[string]string{}
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "| `") {
			cells := strings.Split(line, "|")
			rows[strings.Trim(strings.TrimSpace(cells[1]), "`")] = line
		}
	}
	for _, e := range EffectNames() {
		if rows[e] == "" {
			t.Errorf("docs/effects.md has no row for effect %s", e)
		}
	}
	for name, sigs := range sharedPrelude().fns {
		for _, s := range sigs {
			for _, e := range s.Effects {
				if !strings.Contains(rows[e], "`"+name+"`") {
					t.Errorf("docs/effects.md: the %s row does not name %s", e, name)
				}
			}
		}
	}
}
