package python

import (
	"encoding/json"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ir"
)

// The source map: <module>.beakmap next to each generated module maps the first Python line of
// every statement to its Beak location (the node id, else file:line:col). The runtime reads it
// when a trap escapes, so trap messages name the Beak line even for traps raised inside the
// runtime (Int overflow, division by zero), docs/python-target.md "Source map".

type mark struct {
	buf *strings.Builder
	off int
	at  string
}

// markStmt records where a statement's Python code starts.
func (w *writer) markStmt(s ir.Stmt) {
	src, ok := stmtSrc(s)
	if !ok || src.Pos == "" {
		return
	}
	at := filepath.Base(filepath.ToSlash(w.mg.m.File)) + ":" + src.Pos
	if src.ID != "" {
		at += " #" + src.ID
	}
	w.mg.marks = append(w.mg.marks, mark{buf: w.b, off: w.b.Len(), at: at})
}

func stmtSrc(s ir.Stmt) (ir.Src, bool) {
	switch s := s.(type) {
	case *ir.Let:
		return s.Src, true
	case *ir.Assign:
		return s.Src, true
	case *ir.Eval:
		return s.Src, true
	case *ir.If:
		return s.Src, true
	case *ir.Match:
		return s.Src, true
	case *ir.For:
		return s.Src, true
	case *ir.While:
		return s.Src, true
	case *ir.Return:
		return s.Src, true
	case *ir.Expect:
		return s.Src, true
	case *ir.Select:
		return s.Src, true
	}
	return ir.Src{}, false
}

// lineMap turns the recorded marks into Python line numbers of the final module text.
func (mg *modGen) lineMap(out string, base map[*strings.Builder]int) {
	seen := map[int]bool{}
	type entry struct {
		line int
		at   string
	}
	var es []entry
	for _, m := range mg.marks {
		b, ok := base[m.buf]
		if !ok {
			continue // a statement written into a scratch buffer (probes, hoisted lambdas)
		}
		off := b + m.off
		if off > len(out) {
			continue
		}
		line := strings.Count(out[:off], "\n") + 1
		if seen[line] {
			continue
		}
		seen[line] = true
		es = append(es, entry{line, m.at})
	}
	sort.Slice(es, func(i, j int) bool { return es[i].line < es[j].line })
	for _, e := range es {
		mg.srcMap = append(mg.srcMap, strconv.Itoa(e.line)+" "+e.at)
	}
}

// beakmap gives the sidecar: {"file": "x.beak", "lines": [[pyline, "x.beak:L:C #id"], ...]}.
func (mg *modGen) beakmap() []byte {
	var b strings.Builder
	file, _ := json.Marshal(filepath.Base(filepath.ToSlash(mg.m.File)))
	b.WriteString(`{"file":` + string(file) + `,"lines":[`)
	for i, l := range mg.srcMap {
		n, at, _ := strings.Cut(l, " ")
		q, _ := json.Marshal(at)
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("\n[" + n + "," + string(q) + "]")
	}
	b.WriteString("\n]}\n")
	return []byte(b.String())
}
