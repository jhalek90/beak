package ids

import (
	"fmt"
	"strings"

	"github.com/jhalek90/beak/internal/format"
)

// Attach gives the nodes the ids of a sidecar that describes the same canonical text (its sum
// matches). It fails when the rows do not fit the nodes one to one (a corrupt sidecar, E505).
func Attach(s *Sidecar, nodes []*Node) error {
	if len(s.Rows) != len(nodes) {
		return fmt.Errorf("the sidecar has %d rows but the file has %d nodes with ids", len(s.Rows), len(nodes))
	}
	for i, n := range nodes {
		r := s.Rows[i]
		if PathString(r.Path) != n.PathString() || r.Kind != n.Kind || r.FP != n.FP {
			return fmt.Errorf("row %s (%s %s) does not fit the node at %s (%s)", r.ID, PathString(r.Path), r.Kind, n.PathString(), n.Kind)
		}
		n.ID = r.ID
	}
	return nil
}

// Header gives the first line of the edit view: a note naming the file and its checksum.
func Header(rel, sum string) string { return "-- " + rel + " sum " + sum }

// EditView prints the canonical text with " #id" at the end of the first line of every node that
// has an id (grammar.md section 2.8), after a header line "-- <file> sum <checksum>". A node whose
// first line ends inside a multi-line raw string gets its id on the line where the string ends.
func EditView(rel, sum string, r *format.Result, nodes []*Node) string {
	lines := strings.Split(strings.TrimSuffix(r.Text, "\n"), "\n")
	tags := idLines(r, nodes, len(lines))
	var b strings.Builder
	b.WriteString(Header(rel, sum))
	b.WriteByte('\n')
	for i, l := range lines {
		b.WriteString(l)
		for _, id := range tags[i] {
			b.WriteString(" #")
			b.WriteString(id)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// NodeView prints one node and its children (its lines of the edit view), with the header.
func NodeView(rel, sum string, r *format.Result, nodes []*Node, id string) (string, bool) {
	var target *Node
	for _, n := range nodes {
		if n.ID == id {
			target = n
		}
	}
	if target == nil {
		return "", false
	}
	lines := strings.Split(strings.TrimSuffix(r.Text, "\n"), "\n")
	tags := idLines(r, nodes, len(lines))
	var b strings.Builder
	b.WriteString(Header(rel, sum))
	b.WriteByte('\n')
	for i := target.First; i <= target.Last && i < len(lines); i++ {
		b.WriteString(lines[i])
		for _, t := range tags[i] {
			b.WriteString(" #")
			b.WriteString(t)
		}
		b.WriteByte('\n')
	}
	return b.String(), true
}

func idLines(r *format.Result, nodes []*Node, n int) [][]string {
	tags := make([][]string, n)
	for _, nd := range nodes {
		line := nd.First
		for line >= 0 && line < n-1 && r.InString[line] {
			line++
		}
		if line >= 0 && line < n {
			tags[line] = append(tags[line], nd.ID)
		}
	}
	return tags
}
