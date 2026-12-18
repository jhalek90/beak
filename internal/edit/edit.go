// Package edit applies an edit batch (spec.md section 5.4, docs/edit-protocol.md) to one file:
// node-level replace, insert_before, insert_after and delete by id, checked against the file's
// checksum, applied atomically, reformatted, with ids kept for every node the batch did not touch.
package edit

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/format"
	"github.com/jhalek90/beak/internal/ids"
	"github.com/jhalek90/beak/internal/parser"
)

// Op is one edit operation.
type Op struct {
	Op   string `json:"op"`
	ID   string `json:"id"`
	Text string `json:"text,omitempty"`
}

// Batch is one edit batch for one file.
type Batch struct {
	File string `json:"file"`
	Sum  string `json:"sum"`
	Ops  []Op   `json:"ops"`
}

// Supported lists the ops this version applies; the others of spec.md 5.4 come in M7.
var Supported = map[string]bool{"replace": true, "insert_before": true, "insert_after": true, "delete": true}

// Planned lists the ops spec.md 5.4 defines that are not applied yet.
var Planned = map[string]bool{"append": true, "move": true, "rename": true}

// ParseBatch reads a batch and checks its shape (a malformed batch is a usage error, exit 2).
func ParseBatch(data []byte) (*Batch, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var b Batch
	if err := dec.Decode(&b); err != nil {
		return nil, fmt.Errorf("malformed edit batch: %v", err)
	}
	if b.File == "" || b.Sum == "" || len(b.Ops) == 0 {
		return nil, fmt.Errorf("malformed edit batch: file, sum and at least one op are required")
	}
	for i, op := range b.Ops {
		switch {
		case Planned[op.Op]:
			return nil, fmt.Errorf("op %d: %q is not implemented yet (milestone M7); supported: replace, insert_before, insert_after, delete", i, op.Op)
		case !Supported[op.Op]:
			return nil, fmt.Errorf("op %d: unknown op %q", i, op.Op)
		case op.ID == "":
			return nil, fmt.Errorf("op %d: id is required", i)
		case op.Op != "delete" && strings.TrimSpace(op.Text) == "":
			return nil, fmt.Errorf("op %d: %s needs text", i, op.Op)
		case op.Op == "delete" && op.Text != "":
			return nil, fmt.Errorf("op %d: delete takes no text", i)
		}
	}
	return &b, nil
}

// Result is an applied batch.
type Result struct {
	Text    string              // the new canonical text
	Sidecar *ids.Sidecar        // the new sidecar
	Sum     string              // the new checksum
	NewIDs  map[string][]string // op index -> ids of the nodes it created
	Lost    []string            // ids retired by the batch
}

// Reply is the JSON reply of beak edit.
type Reply struct {
	File   string              `json:"file"`
	Sum    string              `json:"sum"`
	NewIDs map[string][]string `json:"new_ids"`
	Lost   []string            `json:"lost"`
}

// Apply applies a batch to a file whose text src parses and whose sidecar sc matches it (the
// caller checks that). It returns the result, or the diagnostic that rejects the whole batch.
func Apply(file, src string, sc *ids.Sidecar, b *Batch) (*Result, *diag.Diagnostic) {
	reject := func(code, id, msg string) (*Result, *diag.Diagnostic) {
		d := diag.Diagnostic{Code: code, File: file, Pos: diag.Pos{Line: 1, Col: 1}, ID: id, Msg: msg, Sum: sc.Sum}
		return nil, &d
	}
	res, tree, dl := format.Source(file, src)
	if res == nil {
		return reject("E504", "", "the file does not parse: "+dl.Items[0].Msg)
	}
	sum := ids.Sum(res.Text)
	if b.Sum != sum || sc.Sum != sum {
		r, d := reject("E501", "", "stale checksum: the batch names sum "+b.Sum+" but the file's sum is "+sum+"; read the file again with beak show --ids")
		d.Expected, d.Got = sum, b.Sum
		return r, d
	}
	nodes := ids.Collect(tree, res)
	if err := ids.Attach(sc, nodes); err != nil {
		return reject("E505", "", "corrupt id sidecar: "+err.Error())
	}
	byID := map[string]*ids.Node{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	lines := strings.Split(strings.TrimSuffix(res.Text, "\n"), "\n")

	// every op becomes a splice of the base lines: replace lines [start,end) with text
	type splice struct {
		start, end int
		text       []string
		op         int
		node       *ids.Node // the replaced node
	}
	var splices []splice
	for i, op := range b.Ops {
		n := byID[op.ID]
		if n == nil {
			return reject("E502", op.ID, "op "+strconv.Itoa(i)+": unknown id #"+op.ID)
		}
		if n.Inline {
			ln := ids.LineNode(n, nodes)
			return reject("E506", op.ID, "op "+strconv.Itoa(i)+": #"+op.ID+" is an inline "+n.Kind+" (it shares a line); ops work on whole lines, so replace its line's node #"+ln.ID)
		}
		before, after := noteLines(n)
		ind := indentOf(lines[n.First])
		text := reindent(op.Text, ind)
		switch op.Op {
		case "replace":
			splices = append(splices, splice{n.First, n.Last + 1, text, i, n})
		case "delete":
			if n.Kind == "module" {
				return reject("E506", op.ID, "op "+strconv.Itoa(i)+": the module header cannot be deleted")
			}
			splices = append(splices, splice{n.First - before, n.Last + 1 + after, nil, i, nil})
		case "insert_before":
			at := n.First - before
			splices = append(splices, splice{at, at, text, i, nil})
		case "insert_after":
			at := n.Last + 1 + after
			splices = append(splices, splice{at, at, text, i, nil})
		}
	}
	// by start; at the same start, inserts (empty ranges) first; otherwise in op order
	sort.SliceStable(splices, func(i, j int) bool {
		a, b := splices[i], splices[j]
		if a.start != b.start {
			return a.start < b.start
		}
		return a.end == a.start && b.end > b.start
	})
	for i := 1; i < len(splices); i++ {
		p, c := splices[i-1], splices[i]
		if c.start < p.end {
			return reject("E506", b.Ops[c.op].ID, "ops "+strconv.Itoa(p.op)+" and "+strconv.Itoa(c.op)+" touch overlapping lines; send one op per node")
		}
	}

	// build the new text; origin maps each new line to its base line, or -1 for inserted text
	var out []string
	var origin, opOf []int
	pos := 0
	for _, s := range splices {
		for ; pos < s.start; pos++ {
			out, origin, opOf = append(out, lines[pos]), append(origin, pos), append(opOf, -1)
		}
		for _, l := range s.text {
			out, origin, opOf = append(out, l), append(origin, -1), append(opOf, s.op)
		}
		if s.end > pos {
			pos = s.end
		}
	}
	for ; pos < len(lines); pos++ {
		out, origin, opOf = append(out, lines[pos]), append(origin, pos), append(opOf, -1)
	}
	spliced := strings.Join(out, "\n") + "\n"
	tree2, dl2 := parser.ParseFile(file, spliced)
	if dl2.Errors() > 0 {
		d := dl2.Items[0]
		return reject("E504", "", "the edited file does not parse: "+d.Msg+" (at "+d.Pos.String()+" of the edited text)")
	}
	res2 := format.File(tree2)
	nodes2 := ids.Collect(tree2, res2)

	// ids: a node whose first line is an untouched base line keeps the id of a base node there
	// with the same kind (and the same fingerprint, for the inline nodes that share a line);
	// in a replace, the first new node takes the replaced node's id when the kind fits, and the
	// other new nodes take ids of the replaced subtree's nodes with the same kind and fingerprint,
	// in order
	baseAt := map[int][]*ids.Node{}
	for _, n := range nodes {
		baseAt[n.First] = append(baseAt[n.First], n)
	}
	replaced := map[int]*ids.Node{}
	for _, s := range splices {
		if s.node != nil {
			replaced[s.op] = s.node
		}
	}
	used := map[string]bool{}
	byOp := map[int][]*ids.Node{}
	for _, n := range nodes2 {
		line := srcLine(n, nodes2)
		if line < 0 || line >= len(origin) {
			continue
		}
		if o := origin[line]; o >= 0 {
			for _, bn := range baseAt[o] {
				if bn.Kind == n.Kind && bn.Inline == n.Inline && (!n.Inline || bn.FP == n.FP) && !used[bn.ID] {
					n.ID = bn.ID
					used[n.ID] = true
					break
				}
			}
			continue
		}
		byOp[opOf[line]] = append(byOp[opOf[line]], n)
	}
	for op, created := range byOp {
		old := replaced[op]
		if old == nil {
			continue
		}
		subtree := subtreeOf(old, nodes)
		if len(created) > 0 && created[0].Kind == old.Kind && !used[old.ID] {
			created[0].ID = old.ID
			used[old.ID] = true
		}
		k := 1
		for _, n := range created {
			if n.ID != "" {
				continue
			}
			// a new node with no match leaves the cursor where it was, so the nodes after it can
			// still match
			for j := k; j < len(subtree); j++ {
				c := subtree[j]
				if !used[c.ID] && c.Kind == n.Kind && c.FP == n.FP {
					n.ID = c.ID
					used[c.ID] = true
					k = j + 1
					break
				}
			}
		}
	}
	next := sc.Next
	r := &Result{NewIDs: map[string][]string{}, Text: res2.Text}
	for i := range b.Ops {
		r.NewIDs[strconv.Itoa(i)] = []string{}
	}
	sc2 := &ids.Sidecar{Sum: ids.Sum(res2.Text)}
	for _, n := range nodes2 {
		if n.ID == "" {
			n.ID = ids.FormatID(next)
			next++
			line := srcLine(n, nodes2)
			if line >= 0 && line < len(opOf) && opOf[line] >= 0 {
				k := strconv.Itoa(opOf[line])
				r.NewIDs[k] = append(r.NewIDs[k], n.ID)
			}
		}
		sc2.Rows = append(sc2.Rows, ids.Row{ID: n.ID, Path: n.Path, Kind: n.Kind, FP: n.FP, Name: n.Name})
	}
	sc2.Next = next
	r.Sidecar, r.Sum = sc2, sc2.Sum
	for _, n := range nodes {
		if !used[n.ID] {
			r.Lost = append(r.Lost, n.ID)
		}
	}
	if r.Lost == nil {
		r.Lost = []string{}
	}
	return r, nil
}

// noteLines gives how many note lines the formatter prints above and below a node.
func noteLines(n *ids.Node) (before, after int) {
	if n.AST == nil {
		return 0, 0
	}
	for _, note := range ast.NodeBase(n.AST).Notes {
		if note.After {
			after++
		} else {
			before++
		}
	}
	return before, after
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

// reindent puts text written at indentation 0 at ind spaces (blank lines stay empty).
func reindent(text string, ind int) []string {
	text = strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	pad := strings.Repeat(" ", ind)
	ls := strings.Split(text, "\n")
	for i, l := range ls {
		if strings.TrimSpace(l) != "" {
			ls[i] = pad + l
		} else {
			ls[i] = ""
		}
	}
	return ls
}

// srcLine gives the 0-based line of a node's first token in the text it was parsed from.
func srcLine(n *ids.Node, all []*ids.Node) int {
	if n.AST != nil {
		return n.AST.Span().Start.Line - 1
	}
	// a forall line: the line of its spec's first parameter
	if n.Parent >= 0 {
		if sp, ok := all[n.Parent].AST.(*ast.SpecDecl); ok && len(sp.Forall) > 0 {
			return sp.Forall[0].Sp.Start.Line - 1
		}
	}
	return -1
}

// subtreeOf gives a node and its descendants, in source order.
func subtreeOf(n *ids.Node, all []*ids.Node) []*ids.Node {
	out := []*ids.Node{n}
	prefix := n.PathString() + "."
	for _, m := range all {
		if strings.HasPrefix(m.PathString(), prefix) {
			out = append(out, m)
		}
	}
	return out
}
