package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/diag"
)

// effectTemplates are pure (or partly effectful) functions; @@ marks where a statement goes.
var effectTemplates = []string{
	`fn total(qs:List<Int>)->Int
  intent "Sum"
  @@
  qs|>sum`,
	`fn note(msg:Str)
  intent "Unit result"
  let n=len(msg)
  @@
  let _=n`,
	`fn pick<T>(xs:List<T>,d:T)->T
  intent "Generic"
  @@
  unwrap_or(first(xs),d)`,
	`fn logged(n:Int)->Int!{log}
  intent "Already declares log"
  log.info("n={n}")
  @@
  n+1`,
	`fn branchy(n:Int)->Int
  intent "Inside an if block"
  if n>0
    @@
    return n
  0`,
	`fn checked(n:Int{>=0})->Int{>=0}
  intent "With contracts"
  req n<100
  ens result>=n
  @@
  n+1`,
}

// effectStmts are statements that use an effect, with the effect they need.
var effectStmts = []struct{ stmt, eff string }{
	{`log.info("x")`, "log"},
	{`let _=clock.now()`, "clock"},
	{`let _=random.int(0,9)`, "random"},
	{`let _=env.get("HOME")`, "env"},
	{`let _=db.has("t","k")`, "db.read"},
	{`let _=db.delete("t","k")`, "db.write"},
	{`let _=fs.read("a.txt")`, "fs.read"},
	{`let _=http.get("x")`, "http"},
	{`let _=[1,2]|>map(x=>clock.now()+x)`, "clock"},
	{`let _=known("k")`, "db.read"},
	{`let _=["a"]|>map(known)`, "db.read"},
	{`let _=wait(spawn helper(1))`, "task"},
}

const effectModule = `module shop
  intent "Property test module"

fn known(k:Str)->Result<Bool,Str>!{db.read}
  intent "An effectful user function"
  db.has("t",k)

fn helper(n:Int)->Int
  intent "Pure helper for spawn"
  n*2

`

// TestE301FixProperty: adding an undeclared effect to a function always gives E301 (or E304
// for a spawned call) with a fix that, applied through beak edit, makes the file check clean.
func TestE301FixProperty(t *testing.T) {
	for ti, tmpl := range effectTemplates {
		for si, es := range effectStmts {
			if strings.Contains(tmpl, "!{"+es.eff+"}") {
				continue // already declared: not an undeclared effect
			}
			t.Run(fmt.Sprintf("t%d_s%d", ti, si), func(t *testing.T) {
				ind := ""
				for _, line := range strings.Split(tmpl, "\n") {
					if s := strings.TrimLeft(line, " "); s == "@@" {
						ind = line[:len(line)-2]
					}
				}
				src := effectModule + strings.Replace(tmpl, ind+"@@", ind+es.stmt, 1) + "\n"
				dir, file, _ := project(t, src)
				if code, out, errOut := runBeak("fmt", file); code != exitOK {
					t.Fatalf("fmt: exit %d %s %s\n%s", code, out, errOut, src)
				}
				t.Chdir(dir)
				code, out, _ := runBeak("check", "--json", "src/shop.beak")
				if code != exitProblems {
					t.Fatalf("check: exit %d, want 1\n%s\n%s", code, out, src)
				}
				var fix *diag.Diagnostic
				for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
					var d struct {
						Code string
						Fix  []diag.FixOp
						Sum  string
					}
					if err := json.Unmarshal([]byte(line), &d); err != nil {
						t.Fatalf("bad JSON %q: %v", line, err)
					}
					if d.Code != "E301" && d.Code != "E304" {
						t.Fatalf("unexpected diagnostic %s\n%s", line, src)
					}
					if fix == nil {
						fix = &diag.Diagnostic{Code: d.Code, Fix: d.Fix, Sum: d.Sum}
					}
				}
				if fix == nil || len(fix.Fix) == 0 || fix.Sum == "" {
					t.Fatalf("no E301 with a fix: %s", out)
				}
				if !strings.Contains(fix.Fix[0].Text, es.eff) {
					t.Errorf("the fix does not add %s: %q", es.eff, fix.Fix[0].Text)
				}
				ops, _ := json.Marshal(fix.Fix)
				batch := `{"file":"src/shop.beak","sum":"` + fix.Sum + `","ops":` + string(ops) + `}`
				var eout, eerr strings.Builder
				if code := editCmd(nil, &eout, &eerr, strings.NewReader(batch)); code != exitOK {
					t.Fatalf("edit: exit %d %s %s", code, eout.String(), eerr.String())
				}
				if code, out, _ := runBeak("check", "--json", "src/shop.beak"); code != exitOK || strings.TrimSpace(out) != "" {
					b, _ := os.ReadFile(file)
					t.Fatalf("after the fix: exit %d\n%s\n%s", code, out, b)
				}
			})
		}
	}
}

// TestShowEffects checks the text form of beak show --effects.
func TestShowEffects(t *testing.T) {
	code, out, _ := runBeak("show", "--effects", "../../examples/ingest.beak")
	want := "-- ../../examples/ingest.beak effects\n" +
		"module ingest inferred clock,db.read,db.write needs db,clock\n" +
		"fn store_all db.read,db.write blocking\n" +
		"fn handle db.read,db.write,clock blocking\n"
	if code != exitOK || out != want {
		t.Errorf("exit %d\n%s", code, out)
	}
	code, out, _ = runBeak("show", "--effects", "--json", "../../examples/fanout.beak")
	var me struct {
		Module   string
		Inferred []string
		Fns      []struct {
			Name     string
			Declared []string
			Used     []string
		}
	}
	if err := json.Unmarshal([]byte(out), &me); code != exitOK || err != nil || me.Module != "fanout" ||
		strings.Join(me.Inferred, ",") != "task" || len(me.Fns) != 5 || len(me.Fns[0].Declared) != 0 {
		t.Errorf("json: exit %d %v\n%s", code, err, out)
	}
}
