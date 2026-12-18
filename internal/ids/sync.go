package ids

// How a new node got its id (Report.Matched).
const (
	HowSame   = "same"   // same path, kind and fingerprint
	HowMoved  = "moved"  // same kind and fingerprint, another path
	HowName   = "name"   // same kind and name, the first line changed
	HowEdited = "edited" // same kind and place among its siblings under the same parent
)

// Entry describes one node in a sync report.
type Entry struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name,omitempty"`
	Path    string `json:"path,omitempty"`
	OldPath string `json:"old_path,omitempty"`
	How     string `json:"how,omitempty"`
	Line    int    `json:"line,omitempty"` // 1-based line in the canonical text
}

// Report says what a sync did.
type Report struct {
	First   bool    // there was no sidecar: every id is new
	Same    int     // ids kept at the same path with the same first line
	Matched []Entry // ids re-attached in another way (moved, name, edited)
	New     []Entry // fresh ids
	Lost    []Entry // ids of nodes that could not be matched; retired, never reused (W508)
}

// Changed reports whether the sync changed any id.
func (r *Report) Changed() bool { return len(r.Matched)+len(r.New)+len(r.Lost) > 0 }

// Reconcile gives every node an id. With no old sidecar every node gets a fresh id, from 1 in
// source order. Otherwise each node takes the id of the old row it matches, tried in this order
// (docs/ids.md): (1) same path, kind and fingerprint; (2) same kind and fingerprint elsewhere (a
// move), when that pairing is unambiguous; (3) same kind and name elsewhere, when unambiguous;
// (4) under a parent that kept its id, the same kind at the same place between the siblings that
// were matched (edited in place). Unmatched nodes get fresh ids from the old next counter; old
// ids left over are retired. Reconcile sets Node.ID and returns the new sidecar and a report.
func Reconcile(old *Sidecar, nodes []*Node, sum string) (*Sidecar, *Report) {
	rep := &Report{First: old == nil}
	next := 1
	var rows []Row
	if old != nil {
		next = old.Next
		rows = old.Rows
	}
	for _, n := range nodes {
		n.ID = ""
	}
	m := &matcher{nodes: nodes, rows: rows, rowOf: make([]int, len(nodes)), how: make([]string, len(nodes)), used: make([]bool, len(rows))}
	for i := range m.rowOf {
		m.rowOf[i] = -1
	}
	if len(rows) > 0 {
		m.exact()
		m.unique(func(r Row) string { return r.Kind + " " + r.FP }, func(n *Node) string { return n.Kind + " " + n.FP }, HowMoved)
		m.unique(func(r Row) string {
			if r.Name == "" {
				return ""
			}
			return r.Kind + " " + r.Name
		}, func(n *Node) string {
			if n.Name == "" {
				return ""
			}
			return n.Kind + " " + n.Name
		}, HowName)
		m.align()
	}
	out := &Sidecar{Sum: sum}
	for i, n := range nodes {
		e := Entry{Kind: n.Kind, Name: n.Name, Path: n.PathString(), Line: n.First + 1}
		if r := m.rowOf[i]; r >= 0 {
			n.ID = rows[r].ID
			e.ID, e.How = n.ID, m.how[i]
			if m.how[i] == HowSame {
				rep.Same++
			} else {
				e.OldPath = PathString(rows[r].Path)
				rep.Matched = append(rep.Matched, e)
			}
		} else {
			n.ID = FormatID(next)
			next++
			e.ID = n.ID
			rep.New = append(rep.New, e)
		}
		out.Rows = append(out.Rows, Row{ID: n.ID, Path: n.Path, Kind: n.Kind, FP: n.FP, Name: n.Name})
	}
	for r, used := range m.used {
		if !used {
			row := rows[r]
			rep.Lost = append(rep.Lost, Entry{ID: row.ID, Kind: row.Kind, Name: row.Name, OldPath: PathString(row.Path)})
		}
	}
	out.Next = next
	return out, rep
}

type matcher struct {
	nodes []*Node
	rows  []Row
	rowOf []int    // node index -> row index, or -1
	how   []string // node index -> how it matched
	used  []bool   // row index -> matched
}

func (m *matcher) pair(n, r int, how string) {
	m.rowOf[n] = r
	m.how[n] = how
	m.used[r] = true
}

func (m *matcher) exact() {
	byKey := map[string]int{}
	for r, row := range m.rows {
		byKey[PathString(row.Path)+" "+row.Kind+" "+row.FP] = r
	}
	for i, n := range m.nodes {
		if r, ok := byKey[n.PathString()+" "+n.Kind+" "+n.FP]; ok && !m.used[r] {
			m.pair(i, r, HowSame)
		}
	}
}

// unique pairs unmatched nodes and rows that share a key, when the key has as many unmatched
// rows as unmatched nodes (then they pair in source order); other keys are left to align.
func (m *matcher) unique(rowKey func(Row) string, nodeKey func(*Node) string, how string) {
	rowsBy := map[string][]int{}
	for r, row := range m.rows {
		if !m.used[r] {
			if k := rowKey(row); k != "" {
				rowsBy[k] = append(rowsBy[k], r)
			}
		}
	}
	nodesBy := map[string][]int{}
	var keys []string
	for i, n := range m.nodes {
		if m.rowOf[i] < 0 {
			if k := nodeKey(n); k != "" {
				if _, seen := nodesBy[k]; !seen {
					keys = append(keys, k)
				}
				nodesBy[k] = append(nodesBy[k], i)
			}
		}
	}
	for _, k := range keys {
		ns, rs := nodesBy[k], rowsBy[k]
		if len(ns) != len(rs) {
			continue
		}
		for j := range ns {
			m.pair(ns[j], rs[j], how)
		}
	}
}

// align walks the new tree top-down. For every node with an id from an old row (and for the file
// root), it lines up the node's unmatched children with the old row's unmatched children: the
// matched children that keep their order split both lists into gaps, and inside a gap children
// of the same kind pair in order.
func (m *matcher) align() {
	// children of every new node and every old row; -1 is the root
	newKids := map[int][]int{}
	for i, n := range m.nodes {
		newKids[n.Parent] = append(newKids[n.Parent], i)
	}
	rowIndex := map[string]int{}
	for r, row := range m.rows {
		rowIndex[PathString(row.Path)] = r
	}
	oldKids := map[int][]int{}
	for r, row := range m.rows {
		parent := -1
		if len(row.Path) > 1 {
			parent = rowIndex[PathString(row.Path[:len(row.Path)-1])]
		}
		oldKids[parent] = append(oldKids[parent], r)
	}
	m.alignKids(newKids[-1], oldKids[-1])
	for i := range m.nodes {
		if r := m.rowOf[i]; r >= 0 {
			m.alignKids(newKids[i], oldKids[r])
		}
	}
}

func (m *matcher) alignKids(kids, old []int) {
	if len(kids) == 0 || len(old) == 0 {
		return
	}
	pos := map[int]int{} // row -> index in old
	for j, r := range old {
		pos[r] = j
	}
	// anchors: matched children whose rows are children of this old parent, kept in increasing order
	type anchor struct{ n, o int }
	var anchors []anchor
	last := -1
	for j, i := range kids {
		if r := m.rowOf[i]; r >= 0 {
			if o, ok := pos[r]; ok && o > last {
				anchors = append(anchors, anchor{j, o})
				last = o
			}
		}
	}
	anchors = append(anchors, anchor{len(kids), len(old)})
	ns, os := 0, 0
	for _, a := range anchors {
		o := os
		for j := ns; j < a.n; j++ {
			i := kids[j]
			if m.rowOf[i] >= 0 {
				continue
			}
			for k := o; k < a.o; k++ {
				r := old[k]
				if !m.used[r] && m.rows[r].Kind == m.nodes[i].Kind {
					m.pair(i, r, HowEdited)
					o = k + 1
					break
				}
			}
		}
		ns, os = a.n+1, a.o+1
	}
}
