package ids

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/format"
)

const base = `module shop
  intent "Synthetic module for sync tests"

type Item
  name:Str
  qty:Int

fn total(items:List<Item>)->Int
  intent "Sum quantities"
  let qs=items|>map(.qty)
  sum(qs)

fn count(items:List<Item>)->Int
  intent "Count items"
  len(items)

example "two items"
  given xs=Item[name,qty]
    "a",1
    "b",2
  expect total(xs)==3
`

func build(t testing.TB, src string) ([]*Node, *format.Result) {
	t.Helper()
	r, f, dl := format.Source("t.beak", src)
	if r == nil {
		t.Fatalf("does not parse: %s", dl.Items[0].Text())
	}
	return Collect(f, r), r
}

// fresh gives the sidecar of a file synced for the first time.
func fresh(t testing.TB, src string) *Sidecar {
	nodes, r := build(t, src)
	s, _ := Reconcile(nil, nodes, Sum(r.Text))
	return s
}

// sync re-attaches ids after src was edited to edited, and gives id by first-line text.
func sync(t testing.TB, old *Sidecar, edited string) (map[string]string, *Report, *Sidecar) {
	t.Helper()
	nodes, r := build(t, edited)
	s, rep := Reconcile(old, nodes, Sum(r.Text))
	lines := strings.Split(r.Text, "\n")
	byLine := map[string]string{}
	for _, n := range nodes {
		byLine[strings.TrimSpace(lines[n.First])] = n.ID
	}
	return byLine, rep, s
}

func idsByLine(t testing.TB, src string) (map[string]string, *Sidecar) {
	old := fresh(t, src)
	m, _, _ := sync(t, old, src)
	return m, old
}

func TestFreshIDs(t *testing.T) {
	s := fresh(t, base)
	want := `beak-ids 1
sum ` + Sum(base) + `
next i
1 0 module ` + Fingerprint("module shop") + ` shop
2 0.0 intent ` + Fingerprint(`intent "Synthetic module for sync tests"`) + `
3 1 type ` + Fingerprint("type Item") + ` Item
4 1.0 field ` + Fingerprint("name:Str") + ` name
5 1.1 field ` + Fingerprint("qty:Int") + ` qty
6 2 fn ` + Fingerprint("fn total(items:List<Item>)->Int") + ` total
7 2.0 intent ` + Fingerprint(`intent "Sum quantities"`) + `
8 2.1 let ` + Fingerprint("let qs=items|>map(.qty)") + ` qs
9 2.2 expr ` + Fingerprint("sum(qs)") + `
a 3 fn ` + Fingerprint("fn count(items:List<Item>)->Int") + ` count
b 3.0 intent ` + Fingerprint(`intent "Count items"`) + `
c 3.1 expr ` + Fingerprint("len(items)") + `
d 4 example ` + Fingerprint(`example "two items"`) + `
e 4.0 given ` + Fingerprint("given xs=Item[name,qty]") + ` xs
f 4.0.0 row ` + Fingerprint(`"a",1`) + `
g 4.0.1 row ` + Fingerprint(`"b",2`) + `
h 4.1 expect ` + Fingerprint("expect total(xs)==3") + `
`
	if got := s.Text(); got != want {
		t.Errorf("sidecar:\n%s\nwant:\n%s", got, want)
	}
	back, err := Parse(s.Text())
	if err != nil {
		t.Fatal(err)
	}
	if back.Text() != s.Text() {
		t.Error("parse and print does not round trip")
	}
}

// TestDeterminism: syncing the same text twice gives byte-identical sidecars, and a sync with no
// change reports nothing.
func TestDeterminism(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*.beak")
	for _, f := range files {
		src, _ := os.ReadFile(f)
		a, b := fresh(t, string(src)), fresh(t, string(src))
		if a.Text() != b.Text() {
			t.Errorf("%s: two fresh syncs differ", f)
		}
		_, rep, again := sync(t, a, string(src))
		if rep.Changed() || again.Text() != a.Text() {
			t.Errorf("%s: a sync without edits changed ids: %+v", f, rep)
		}
	}
}

func TestSyncAddNode(t *testing.T) {
	before, old := idsByLine(t, base)
	edited := strings.Replace(base, "  let qs=items|>map(.qty)\n", "  let n=len(items)\n  let qs=items|>map(.qty)\n", 1)
	after, rep, s := sync(t, old, edited)
	for _, line := range []string{"let qs=items|>map(.qty)", "sum(qs)", "fn count(items:List<Item>)->Int", "expect total(xs)==3"} {
		if after[line] != before[line] {
			t.Errorf("%s: id %s became %s", line, before[line], after[line])
		}
	}
	if after["let n=len(items)"] != "i" || len(rep.New) != 1 || len(rep.Lost) != 0 {
		t.Errorf("new node: id %q, report %+v", after["let n=len(items)"], rep)
	}
	if s.Next != 19 {
		t.Errorf("next is %d, want 19", s.Next)
	}
}

func TestSyncRemoveNode(t *testing.T) {
	before, old := idsByLine(t, base)
	edited := strings.Replace(base, "  let qs=items|>map(.qty)\n  sum(qs)\n", "  sum(items|>map(.qty))\n", 1)
	after, rep, s := sync(t, old, edited)
	if after["expect total(xs)==3"] != before["expect total(xs)==3"] {
		t.Error("expect lost its id")
	}
	// the let is gone; the edited last statement keeps the id of the statement it replaced in place
	lost := map[string]bool{}
	for _, e := range rep.Lost {
		lost[e.ID] = true
	}
	if len(rep.Lost) != 1 || !lost[before["let qs=items|>map(.qty)"]] && !lost[before["sum(qs)"]] {
		t.Errorf("report: %+v", rep)
	}
	// removing then adding never reuses the lost id
	again := strings.Replace(edited, "  sum(items|>map(.qty))\n", "  let ws=items\n  sum(items|>map(.qty))\n", 1)
	after2, rep2, _ := sync(t, s, again)
	if id := after2["let ws=items"]; lost[id] || id != "i" {
		t.Errorf("new node got id %q (lost: %v), report %+v", id, lost, rep2)
	}
}

func TestSyncRenameNode(t *testing.T) {
	before, old := idsByLine(t, base)
	edited := strings.ReplaceAll(base, "count", "how_many")
	after, rep, _ := sync(t, old, edited)
	if after["fn how_many(items:List<Item>)->Int"] != before["fn count(items:List<Item>)->Int"] {
		t.Errorf("renamed fn: %+v", rep)
	}
	if after["len(items)"] != before["len(items)"] {
		t.Error("the renamed fn's body lost its id")
	}
	if len(rep.New) != 0 || len(rep.Lost) != 0 || len(rep.Matched) != 1 || rep.Matched[0].How != HowEdited {
		t.Errorf("report: %+v", rep)
	}
}

func TestSyncMoveNode(t *testing.T) {
	before, old := idsByLine(t, base)
	// move fn count above fn total and change the signature of total
	count := "fn count(items:List<Item>)->Int\n  intent \"Count items\"\n  len(items)\n\n"
	edited := strings.Replace(base, count, "", 1)
	edited = strings.Replace(edited, "fn total(items:List<Item>)->Int", count+"fn total(items:List<Item>,k:Int)->Int", 1)
	after, rep, _ := sync(t, old, edited)
	if after["fn count(items:List<Item>)->Int"] != before["fn count(items:List<Item>)->Int"] {
		t.Errorf("moved fn lost its id: %+v", rep)
	}
	if after["fn total(items:List<Item>,k:Int)->Int"] != before["fn total(items:List<Item>)->Int"] {
		t.Errorf("moved and edited fn lost its id: %+v", rep)
	}
	if after["let qs=items|>map(.qty)"] != before["let qs=items|>map(.qty)"] {
		t.Error("statement of the moved fn lost its id")
	}
	if len(rep.New) != 0 || len(rep.Lost) != 0 {
		t.Errorf("report: %+v", rep)
	}
	hows := map[string]string{}
	for _, e := range rep.Matched {
		hows[e.Name] = e.How
	}
	if hows["count"] != HowMoved || hows["total"] != HowName {
		t.Errorf("hows: %v", hows)
	}
}

func TestSyncInsertAndEdit(t *testing.T) {
	// a new statement at the top and an edit of an unnamed statement further down: the edited one
	// keeps its id through gap alignment
	before, old := idsByLine(t, base)
	edited := strings.Replace(base, "  let qs=items|>map(.qty)\n  sum(qs)\n", "  let z=0\n  let qs=items|>map(.qty)\n  sum(qs)+z\n", 1)
	after, rep, _ := sync(t, old, edited)
	if after["sum(qs)+z"] != before["sum(qs)"] {
		t.Errorf("edited statement: %+v", rep)
	}
	if after["let z=0"] != "i" {
		t.Errorf("new statement got %q", after["let z=0"])
	}
}

func TestChecksum(t *testing.T) {
	s := Sum(base)
	if !isHex(s, 8) {
		t.Fatalf("sum %q", s)
	}
	_, r1 := build(t, base)
	_, r2 := build(t, strings.Replace(base, "qty:Int", "qty : Int", 1))
	if Sum(r1.Text) != Sum(r2.Text) {
		t.Error("spacing changes the checksum of the canonical text")
	}
	_, r3 := build(t, strings.Replace(base, "qty:Int", "qty:Big", 1))
	if Sum(r1.Text) == Sum(r3.Text) {
		t.Error("an edit does not change the checksum")
	}
}

func TestParseErrors(t *testing.T) {
	good := fresh(t, base).Text()
	cases := map[string]string{
		"version":     strings.Replace(good, "beak-ids 1", "beak-ids 2", 1),
		"sum":         strings.Replace(good, "sum ", "sum x", 1),
		"next":        strings.Replace(good, "next i", "next 0", 1),
		"id >= next":  strings.Replace(good, "next i", "next 5", 1),
		"duplicate":   strings.Replace(good, "\n5 1.1", "\n4 1.1", 1),
		"bad path":    strings.Replace(good, " 1.1 ", " 1.x ", 1),
		"orphan path": strings.Replace(good, " 1.1 ", " 9.1 ", 1),
		"kind":        strings.Replace(good, " field ", " widget ", 1),
		"columns":     good + "z\n",
		"empty":       "",
	}
	for name, text := range cases {
		if _, err := Parse(text); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := Parse(strings.ReplaceAll(good, "\n", "\r\n")); err != nil {
		t.Errorf("CRLF sidecar: %v", err)
	}
}

func TestEditView(t *testing.T) {
	nodes, r := build(t, base)
	s, _ := Reconcile(nil, nodes, Sum(r.Text))
	v := EditView("src/shop.beak", s.Sum, r, nodes)
	lines := strings.Split(v, "\n")
	if lines[0] != "-- src/shop.beak sum "+s.Sum {
		t.Errorf("header %q", lines[0])
	}
	for _, want := range []string{"module shop #1", "  intent \"Synthetic module for sync tests\" #2", "  intent \"Sum quantities\" #7", "  let qs=items|>map(.qty) #8", "    \"b\",2 #g"} {
		if !strings.Contains(v, want+"\n") {
			t.Errorf("edit view lacks %q:\n%s", want, v)
		}
	}
	// stripping the ids and the header gives the canonical text back
	var plain []string
	for _, l := range lines[1:] {
		if i := strings.Index(l, " #"); i >= 0 {
			l = l[:i]
		}
		plain = append(plain, l)
	}
	if strings.Join(plain, "\n") != r.Text {
		t.Error("edit view minus ids is not the canonical text")
	}
	one, ok := NodeView("src/shop.beak", s.Sum, r, nodes, "a")
	if !ok || !strings.HasSuffix(one, "fn count(items:List<Item>)->Int #a\n  intent \"Count items\" #b\n  len(items) #c\n") {
		t.Errorf("node view:\n%s", one)
	}
	if _, ok := NodeView("src/shop.beak", s.Sum, r, nodes, "zz"); ok {
		t.Error("unknown id found")
	}
}

func TestEditViewRawBlock(t *testing.T) {
	src := "module m\n  intent \"x\"\n\nexample \"raw\"\n  given body=r\"\"\"\n    a\n    \"\"\"\n  expect body==\"a\"\n"
	nodes, r := build(t, src)
	s, _ := Reconcile(nil, nodes, Sum(r.Text))
	v := EditView("m.beak", s.Sum, r, nodes)
	if !strings.Contains(v, "  given body=r\"\"\"\n    a\n    \"\"\" #4\n") {
		t.Errorf("id inside the raw string:\n%s", v)
	}
}

func TestAttach(t *testing.T) {
	nodes, r := build(t, base)
	s, _ := Reconcile(nil, nodes, Sum(r.Text))
	again, _ := build(t, base)
	if err := Attach(s, again); err != nil || again[5].ID != "6" {
		t.Fatalf("attach: %v", err)
	}
	other, _ := build(t, strings.Replace(base, "  sum(qs)\n", "", 1))
	if err := Attach(s, other); err == nil {
		t.Error("attach to another text succeeded")
	}
}

func TestParseID(t *testing.T) {
	for _, c := range []struct {
		s  string
		n  int
		ok bool
	}{{"1", 1, true}, {"z", 35, true}, {"10", 36, true}, {"2c3", 2*1296 + 12*36 + 3, true}, {"0", 0, false}, {"01", 0, false}, {"A", 0, false}, {"", 0, false}} {
		n, ok := ParseID(c.s)
		if ok != c.ok || (ok && n != c.n) {
			t.Errorf("ParseID(%q) = %d, %v", c.s, n, ok)
		}
	}
}

// FuzzSync syncs one valid program against the sidecar of another and checks the invariants:
// every node gets a unique id, old ids are used at most once, fresh ids start at the old next,
// kept plus lost equals the old rows, the result parses, and a second run is byte-identical.
// Run: go test ./internal/ids -run '^$' -fuzz FuzzSync -fuzztime 60s
func FuzzSync(f *testing.F) {
	files, _ := filepath.Glob("../../examples/*.beak")
	var srcs []string
	for _, name := range files {
		b, _ := os.ReadFile(name)
		srcs = append(srcs, string(b))
	}
	srcs = append(srcs, base)
	for i := range srcs {
		f.Add(srcs[i], srcs[(i+1)%len(srcs)])
		f.Add(srcs[i], srcs[i])
	}
	f.Add(base, strings.ReplaceAll(base, "count", "tally"))
	f.Fuzz(func(t *testing.T, a, b string) {
		ra, fa, dla := format.Source("a.beak", a)
		rb, fb, dlb := format.Source("b.beak", b)
		if dla.Errors() > 0 || dlb.Errors() > 0 {
			return
		}
		oldNodes := Collect(fa, ra)
		old, _ := Reconcile(nil, oldNodes, Sum(ra.Text))
		nodes := Collect(fb, rb)
		s, rep := Reconcile(old, nodes, Sum(rb.Text))
		seen := map[string]bool{}
		oldIDs := map[string]bool{}
		for _, r := range old.Rows {
			oldIDs[r.ID] = true
		}
		for _, n := range nodes {
			if n.ID == "" || seen[n.ID] {
				t.Fatalf("missing or repeated id %q", n.ID)
			}
			seen[n.ID] = true
			if num, _ := ParseID(n.ID); !oldIDs[n.ID] && num < old.Next {
				t.Fatalf("fresh id %s below the old next %d", n.ID, old.Next)
			}
		}
		if len(nodes)-len(rep.New)+len(rep.Lost) != len(old.Rows) {
			t.Fatalf("kept %d + lost %d != old %d", len(nodes)-len(rep.New), len(rep.Lost), len(old.Rows))
		}
		if s.Next < old.Next {
			t.Fatal("next went down")
		}
		back, err := Parse(s.Text())
		if err != nil {
			t.Fatalf("sidecar does not parse: %v", err)
		}
		if back.Text() != s.Text() {
			t.Fatal("sidecar does not round trip")
		}
		s2, _ := Reconcile(old, Collect(fb, rb), Sum(rb.Text))
		if s2.Text() != s.Text() {
			t.Fatal("not deterministic")
		}
	})
}

const inlineSrc = `module paint
  intent "Synthetic module for inline ids"

enum Color=Red|Green|Blue

fn code(c:Color)->Int
  intent "Number a color"
  let n=match c|Red->1|Green->2|Blue->3
  n
`

// inlineIDs gives the id of every node by "kind text": an inline node's own text, or the first
// line of any other node (so a block arm "Red->1" and an inline arm "Red->1" share a key).
func inlineIDs(nodes []*Node, r *format.Result) map[string]string {
	lines := strings.Split(r.Text, "\n")
	m := map[string]string{}
	for _, n := range nodes {
		text := strings.TrimSpace(lines[n.First])
		if n.Inline {
			text = r.Inline[n.AST].Text
		}
		m[n.Kind+" "+text] = n.ID
	}
	return m
}

func TestInlineNodes(t *testing.T) {
	nodes, r := build(t, inlineSrc)
	s, _ := Reconcile(nil, nodes, Sum(r.Text))
	var got []string
	for _, n := range nodes {
		got = append(got, n.ID+" "+n.PathString()+" "+n.Kind)
		if n.Inline != (n.Kind == "case" || n.Kind == "arm") {
			t.Errorf("#%s %s: inline is %v", n.ID, n.Kind, n.Inline)
		}
	}
	want := "1 0 module|2 0.0 intent|3 1 enum|4 1.0 case|5 1.1 case|6 1.2 case|7 2 fn|8 2.0 intent|9 2.1 let|a 2.1.0 arm|b 2.1.1 arm|c 2.1.2 arm|d 2.2 expr"
	if strings.Join(got, "|") != want {
		t.Errorf("nodes:\n%s\nwant\n%s", strings.Join(got, "|"), want)
	}
	// an inline node's fingerprint is that of its own text as it stands in the block form
	for _, c := range []struct{ id, text string }{{"4", "|Red"}, {"6", "|Blue"}, {"a", "Red->1"}, {"c", "Blue->3"}} {
		for _, n := range nodes {
			if n.ID == c.id && n.FP != Fingerprint(c.text) {
				t.Errorf("#%s: fingerprint %s, want that of %q", c.id, n.FP, c.text)
			}
		}
	}
	v := EditView("src/paint.beak", s.Sum, r, nodes)
	for _, line := range []string{"enum Color=Red|Green|Blue #3 #4 #5 #6\n", "  let n=match c|Red->1|Green->2|Blue->3 #9 #a #b #c\n"} {
		if !strings.Contains(v, line) {
			t.Errorf("edit view lacks %q:\n%s", line, v)
		}
	}
	one, ok := NodeView("src/paint.beak", s.Sum, r, nodes, "b")
	if !ok || !strings.HasSuffix(one, "  let n=match c|Red->1|Green->2|Blue->3 #9 #a #b #c\n") {
		t.Errorf("node view of an arm:\n%s", one)
	}
}

func TestSyncInlineNodes(t *testing.T) {
	nodes, r := build(t, inlineSrc)
	old, _ := Reconcile(nil, nodes, Sum(r.Text))
	before := inlineIDs(nodes, r)
	check := func(name, edited string, keep []string, fresh int) {
		t.Helper()
		nodes, r := build(t, edited)
		_, rep := Reconcile(old, nodes, Sum(r.Text))
		after := inlineIDs(nodes, r)
		for _, k := range keep {
			if before[k] == "" || after[k] != before[k] {
				t.Errorf("%s: %q id %q became %q", name, k, before[k], after[k])
			}
		}
		if len(rep.New) != fresh || len(rep.Lost) != 0 {
			t.Errorf("%s: %d new %d lost, want %d new", name, len(rep.New), len(rep.Lost), fresh)
		}
	}
	all := []string{"case |Red", "case |Green", "case |Blue", "arm Red->1", "arm Green->2", "arm Blue->3"}
	check("add a case", strings.Replace(inlineSrc, "Red|Green", "Red|Yellow|Green", 1), all, 1)
	check("reorder", strings.Replace(strings.Replace(inlineSrc, "=Red|Green|Blue", "=Blue|Red|Green", 1),
		"|Red->1|Green->2|Blue->3", "|Blue->3|Red->1|Green->2", 1), all, 0)
	check("inline match to block", strings.Replace(inlineSrc, "  let n=match c|Red->1|Green->2|Blue->3\n",
		"  let n=match c\n    Red->1\n    Green->2\n    Blue->3\n", 1), all, 0)
}

// TestSyncIntent: a function's intent line has an id, and rewording it by hand keeps that id.
func TestSyncIntent(t *testing.T) {
	before, old := idsByLine(t, base)
	edited := strings.Replace(base, `intent "Sum quantities"`, `intent "Add up the quantities"`, 1)
	after, rep, _ := sync(t, old, edited)
	if id := before[`intent "Sum quantities"`]; id == "" || after[`intent "Add up the quantities"`] != id || len(rep.New) != 0 || len(rep.Lost) != 0 {
		t.Errorf("reworded intent: before %v after %v report %+v", before, after, rep)
	}
}

// TestModuleLines: the module's intent and needs lines have ids of their own, as children of the
// module, and keep them when reworded by hand.
func TestModuleLines(t *testing.T) {
	src := strings.Replace(base, "  intent \"Synthetic module for sync tests\"\n", "  intent \"Synthetic module for sync tests\"\n  needs db\n", 1)
	nodes, r := build(t, src)
	old, _ := Reconcile(nil, nodes, Sum(r.Text))
	var got []string
	for _, n := range nodes[:4] {
		got = append(got, n.ID+" "+n.PathString()+" "+n.Kind)
	}
	if strings.Join(got, "|") != "1 0 module|2 0.0 intent|3 0.1 needs|4 1 type" {
		t.Errorf("nodes: %s", strings.Join(got, "|"))
	}
	edited := strings.Replace(strings.Replace(src, "needs db", "needs db,clock", 1), "Synthetic module", "A synthetic module", 1)
	after, rep, _ := sync(t, old, edited)
	if after["needs db,clock"] != "3" || after[`intent "A synthetic module for sync tests"`] != "2" || len(rep.New) != 0 || len(rep.Lost) != 0 {
		t.Errorf("reworded module lines: %v %+v", after, rep)
	}
}
