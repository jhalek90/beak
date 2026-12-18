package edit

import (
	"strings"
	"testing"

	"github.com/jhalek90/beak/internal/format"
	"github.com/jhalek90/beak/internal/ids"
)

const shop = `module shop
  intent "Synthetic module for edit tests"

enum Size
  |Small
  |Large(kg:Int)

fn total(qs:List<Int>)->Int
  intent "Sum"
  -- a note that moves with its statement
  let n=qs|>sum
  n

fn label(s:Size)->Str
  intent "Name a size"
  match s
    Small->"small"
    Large(_)->"large"

example "sum"
  given qs=Item[name,qty]
    "a",1
  expect total([1,2])==3
`

// setup gives the canonical text, its fresh sidecar and id by first line.
func setup(t *testing.T) (string, *ids.Sidecar, map[string]string) {
	t.Helper()
	r, f, dl := format.Source("shop.beak", shop)
	if r == nil {
		t.Fatal(dl.Items[0].Text())
	}
	nodes := ids.Collect(f, r)
	sc, _ := ids.Reconcile(nil, nodes, ids.Sum(r.Text))
	return r.Text, sc, idMap(r, nodes)
}

func idMap(r *format.Result, nodes []*ids.Node) map[string]string {
	lines := strings.Split(r.Text, "\n")
	m := map[string]string{}
	for _, n := range nodes {
		m[strings.TrimSpace(lines[n.First])] = n.ID
	}
	return m
}

// apply runs a batch and gives the result with id by first line of the new text.
func apply(t *testing.T, src string, sc *ids.Sidecar, ops ...Op) (*Result, map[string]string) {
	t.Helper()
	res, d := Apply("src/shop.beak", src, sc, &Batch{File: "src/shop.beak", Sum: sc.Sum, Ops: ops})
	if d != nil {
		t.Fatalf("rejected: %s", d.Text())
	}
	r, f, dl := format.Source("shop.beak", res.Text)
	if r == nil || r.Text != res.Text {
		t.Fatalf("result is not canonical: %v\n%s", dl.Items, res.Text)
	}
	nodes := ids.Collect(f, r)
	if err := ids.Attach(res.Sidecar, nodes); err != nil {
		t.Fatalf("sidecar does not fit the result: %v", err)
	}
	if res.Sidecar.Sum != ids.Sum(res.Text) {
		t.Fatal("sidecar sum is not the new text's sum")
	}
	return res, idMap(r, nodes)
}

func sameIDs(t *testing.T, before, after map[string]string, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if before[l] == "" || before[l] != after[l] {
			t.Errorf("%q: id %q became %q", l, before[l], after[l])
		}
	}
}

func TestReplace(t *testing.T) {
	src, sc, before := setup(t)
	res, after := apply(t, src, sc, Op{Op: "replace", ID: before["let n=qs|>sum"], Text: "let n = qs |> sum |> abs"})
	if !strings.Contains(res.Text, "  -- a note that moves with its statement\n  let n=qs|>sum|>abs\n") {
		t.Errorf("text:\n%s", res.Text)
	}
	if after["let n=qs|>sum|>abs"] != before["let n=qs|>sum"] {
		t.Error("the replaced node lost its id")
	}
	sameIDs(t, before, after, "n", "fn label(s:Size)->Str", "Small->\"small\"", "expect total([1,2])==3")
	if len(res.NewIDs["0"]) != 0 || len(res.Lost) != 0 {
		t.Errorf("new %v lost %v", res.NewIDs, res.Lost)
	}
}

func TestReplaceFunctionKeepsUnchangedBody(t *testing.T) {
	src, sc, before := setup(t)
	text := "fn total(qs:List<Int>,k:Int)->Int\n  intent \"Sum times k\"\n  let n=qs|>sum\n  n*k\n"
	res, after := apply(t, src, sc, Op{Op: "replace", ID: before["fn total(qs:List<Int>)->Int"], Text: text})
	if after["fn total(qs:List<Int>,k:Int)->Int"] != before["fn total(qs:List<Int>)->Int"] {
		t.Error("fn lost its id")
	}
	if after["let n=qs|>sum"] != before["let n=qs|>sum"] {
		t.Error("unchanged body statement lost its id")
	}
	// the intent changed too, so it gets a fresh id like any other changed line inside a replace
	if len(res.NewIDs["0"]) != 2 || res.NewIDs["0"][1] != after["n*k"] || res.NewIDs["0"][0] != after["intent \"Sum times k\""] ||
		len(res.Lost) != 2 || res.Lost[0] != before["intent \"Sum\""] || res.Lost[1] != before["n"] {
		t.Errorf("new %v lost %v", res.NewIDs, res.Lost)
	}
	if strings.Contains(res.Text, "a note that moves") {
		t.Error("the replaced fn kept a note its new text does not have")
	}
}

func TestInsertAndDelete(t *testing.T) {
	src, sc, before := setup(t)
	res, after := apply(t, src, sc,
		Op{Op: "insert_after", ID: before["let n=qs|>sum"], Text: "-- checked\nlet m=len(qs)"},
		Op{Op: "insert_before", ID: before["Large(_)->\"large\""], Text: "Large(0)->\"none\""},
		Op{Op: "insert_after", ID: before[`"a",1`], Text: `"b",2`},
		Op{Op: "delete", ID: before["n"]},
		Op{Op: "insert_after", ID: before["|Large(kg:Int)"], Text: "|Huge"},
	)
	for _, want := range []string{
		"  let n=qs|>sum\n  -- checked\n  let m=len(qs)\n\nfn label",
		"    Small->\"small\"\n    Large(0)->\"none\"\n    Large(_)->\"large\"\n",
		"    \"a\",1\n    \"b\",2\n",
		"  |Large(kg:Int)\n  |Huge\n",
	} {
		if !strings.Contains(res.Text, want) {
			t.Errorf("missing %q in\n%s", want, res.Text)
		}
	}
	// fresh ids go in source order: the enum case, the let, the arm, the row
	next := sc.Next
	want := map[string]string{"4": "|Huge", "0": "let m=len(qs)", "1": "Large(0)->\"none\"", "2": `"b",2`}
	order := []string{"4", "0", "1", "2"}
	for k, op := range order {
		got := res.NewIDs[op]
		if len(got) != 1 || got[0] != ids.FormatID(next+k) || after[want[op]] != got[0] {
			t.Errorf("op %s created %v; %q has %q", op, got, want[op], after[want[op]])
		}
	}
	if len(res.Lost) != 1 || res.Lost[0] != before["n"] {
		t.Errorf("lost %v", res.Lost)
	}
	sameIDs(t, before, after, "let n=qs|>sum", "fn label(s:Size)->Str", "Large(_)->\"large\"", `"a",1`, "|Small")
	if res.Sidecar.Next != next+4 {
		t.Errorf("next %d, want %d", res.Sidecar.Next, next+4)
	}
}

func TestDeleteTakesNotes(t *testing.T) {
	src, sc, before := setup(t)
	res, _ := apply(t, src, sc, Op{Op: "delete", ID: before["let n=qs|>sum"]}, Op{Op: "replace", ID: before["n"], Text: "sum(qs)"})
	if strings.Contains(res.Text, "a note that moves") {
		t.Errorf("the deleted statement's note stayed:\n%s", res.Text)
	}
}

func TestRejections(t *testing.T) {
	src, sc, before := setup(t)
	cases := []struct {
		name, code string
		b          Batch
	}{
		{"stale", "E501", Batch{Sum: "00000000", Ops: []Op{{Op: "delete", ID: before["n"]}}}},
		{"unknown id", "E502", Batch{Sum: sc.Sum, Ops: []Op{{Op: "delete", ID: "zz"}}}},
		{"does not parse", "E504", Batch{Sum: sc.Sum, Ops: []Op{{Op: "replace", ID: before["n"], Text: "let =)"}}}},
		{"overlap", "E506", Batch{Sum: sc.Sum, Ops: []Op{{Op: "delete", ID: before["fn total(qs:List<Int>)->Int"]}, {Op: "replace", ID: before["n"], Text: "1"}}}},
		{"same node twice", "E506", Batch{Sum: sc.Sum, Ops: []Op{{Op: "replace", ID: before["n"], Text: "1"}, {Op: "replace", ID: before["n"], Text: "2"}}}},
		{"module", "E506", Batch{Sum: sc.Sum, Ops: []Op{{Op: "delete", ID: before["module shop"]}}}},
	}
	for _, c := range cases {
		c.b.File = "src/shop.beak"
		res, d := Apply("src/shop.beak", src, sc, &c.b)
		if res != nil || d == nil || d.Code != c.code {
			t.Errorf("%s: got %v, want %s", c.name, d, c.code)
		}
	}
}

func TestParseBatch(t *testing.T) {
	good := `{"file":"src/a.beak","sum":"3f9a1c07","ops":[{"op":"replace","id":"1k","text":"let x=1"},{"op":"delete","id":"2"}]}`
	if _, err := ParseBatch([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{`,
		`{"file":"a","sum":"1","ops":[]}`,
		`{"file":"a","sum":"1","ops":[{"op":"frob","id":"1"}]}`,
		`{"file":"a","sum":"1","ops":[{"op":"move","id":"1","after":"2"}]}`,
		`{"file":"a","sum":"1","ops":[{"op":"replace","id":"1"}]}`,
		`{"file":"a","sum":"1","ops":[{"op":"delete","id":"1","text":"x"}]}`,
		`{"file":"a","sum":"1","ops":[{"op":"delete"}]}`,
		`{"file":"a","sum":"1","extra":1,"ops":[{"op":"delete","id":"1"}]}`,
	} {
		if _, err := ParseBatch([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// TestInlineNodes: an op on an inline node (a case of a one-line enum, an arm of an inline match)
// is refused and names the node of its line; editing that line keeps the arms' ids.
func TestInlineNodes(t *testing.T) {
	src := "module paint\n  intent \"x\"\n\nenum Color=Red|Green\n\nfn code(c:Color)->Int\n  intent \"y\"\n  let n=match c|Red->1|Green->2\n  n\n"
	r, f, dl := format.Source("paint.beak", src)
	if r == nil {
		t.Fatal(dl.Items[0].Text())
	}
	nodes := ids.Collect(f, r)
	sc, _ := ids.Reconcile(nil, nodes, ids.Sum(r.Text))
	byText := func(r *format.Result, nodes []*ids.Node) map[string]string {
		m := map[string]string{}
		for _, n := range nodes {
			if n.Inline {
				m[r.Inline[n.AST].Text] = n.ID
			}
		}
		return m
	}
	before := byText(r, nodes)
	_, d := Apply("src/paint.beak", r.Text, sc, &Batch{File: "src/paint.beak", Sum: sc.Sum, Ops: []Op{{Op: "delete", ID: before["Red->1"]}}})
	if d == nil || d.Code != "E506" || !strings.Contains(d.Msg, "#8") {
		t.Errorf("op on an inline arm: %v", d)
	}
	res, d := Apply("src/paint.beak", r.Text, sc, &Batch{File: "src/paint.beak", Sum: sc.Sum,
		Ops: []Op{{Op: "replace", ID: "8", Text: "let n=match c|Red->10|Green->2"}, {Op: "insert_after", ID: "1", Text: "use util"}}})
	if d != nil {
		t.Fatal(d.Text())
	}
	r2, f2, _ := format.Source("paint.beak", res.Text)
	nodes2 := ids.Collect(f2, r2)
	if err := ids.Attach(res.Sidecar, nodes2); err != nil {
		t.Fatal(err)
	}
	after := byText(r2, nodes2)
	for _, k := range []string{"|Red", "|Green", "Green->2"} {
		if after[k] != before[k] {
			t.Errorf("%q: id %q became %q", k, before[k], after[k])
		}
	}
	if after["Red->10"] == "" || after["Red->10"] == before["Red->1"] {
		t.Errorf("changed arm: id %q (was %q)", after["Red->10"], before["Red->1"])
	}
}

// TestReplaceChangedThenUnchanged: in a replace, a changed inner node does not stop the
// unchanged nodes after it from keeping their ids.
func TestReplaceChangedThenUnchanged(t *testing.T) {
	src, sc, before := setup(t)
	text := "fn total(qs:List<Int>)->Int\n  intent \"Sum\"\n  let n=qs|>sum|>abs\n  n\n"
	res, after := apply(t, src, sc, Op{Op: "replace", ID: before["fn total(qs:List<Int>)->Int"], Text: text})
	sameIDs(t, before, after, "fn total(qs:List<Int>)->Int", "n")
	if len(res.NewIDs["0"]) != 1 || res.NewIDs["0"][0] != after["let n=qs|>sum|>abs"] {
		t.Errorf("new %v", res.NewIDs)
	}
}

// TestIntent: a function's intent line is a node of its own: it can be replaced by id, and
// nothing can go before it.
func TestIntent(t *testing.T) {
	src, sc, before := setup(t)
	id := before[`intent "Sum"`]
	res, after := apply(t, src, sc, Op{Op: "replace", ID: id, Text: `intent "Sum all quantities"`})
	if after[`intent "Sum all quantities"`] != id || len(res.NewIDs["0"]) != 0 || len(res.Lost) != 0 {
		t.Errorf("replaced intent: id %q (was %s), new %v lost %v", after[`intent "Sum all quantities"`], id, res.NewIDs, res.Lost)
	}
	sameIDs(t, before, after, "fn total(qs:List<Int>)->Int", "let n=qs|>sum", "n")
	if _, d := Apply("src/shop.beak", src, sc, &Batch{File: "src/shop.beak", Sum: sc.Sum, Ops: []Op{{Op: "insert_before", ID: id, Text: "let z=0"}}}); d == nil || d.Code != "E504" {
		t.Errorf("statement before the intent: %v", d)
	}
}

// TestModuleLines: the module's intent line can be replaced by id, and needs inserted after it;
// deleting it is refused, since the module header needs one.
func TestModuleLines(t *testing.T) {
	src, sc, before := setup(t)
	id := before[`intent "Synthetic module for edit tests"`]
	res, after := apply(t, src, sc, Op{Op: "replace", ID: id, Text: `intent "A synthetic module"`}, Op{Op: "insert_after", ID: id, Text: "needs db"})
	if after[`intent "A synthetic module"`] != id || len(res.NewIDs["1"]) != 1 || after["needs db"] != res.NewIDs["1"][0] {
		t.Errorf("module lines: %v new %v", after, res.NewIDs)
	}
	sameIDs(t, before, after, "module shop", "fn total(qs:List<Int>)->Int")
	if _, d := Apply("src/shop.beak", src, sc, &Batch{File: "src/shop.beak", Sum: sc.Sum, Ops: []Op{{Op: "delete", ID: id}}}); d == nil || d.Code != "E504" {
		t.Errorf("deleting the module intent: %v", d)
	}
}
