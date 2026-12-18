// Package ids keeps Beak node ids in the sidecar files under .beak/ids/ (D5, spec.md section 5,
// docs/ids.md).
//
// Ids are never in the canonical text. Collect lists the nodes of a formatted file that carry an
// id, in source order, with their structural path, kind, name and first-line fingerprint.
// Reconcile matches those nodes against the previous sidecar so that ids survive edits made to the
// text directly, assigns fresh ids to new nodes and retires the ids of deleted ones (never
// reused). EditView prints the canonical text with the ids inline.
package ids

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/format"
)

// Node is one node that carries an id.
type Node struct {
	AST    ast.Node // nil for a forall line
	Kind   string   // module, use, type, enum, fn, field, case, req, ens, let, ... (docs/ids.md)
	Name   string   // the defined or bound name, when there is one
	Path   []int    // child indexes from the file root, counting only id-bearing nodes
	Parent int      // index of the parent node in the list, -1 for children of the file root
	First  int      // first line in the canonical text (0-based)
	Last   int      // last line in the canonical text
	FP     string   // fingerprint: 4 hex digits of the SHA-256 of the first line, trimmed
	ID     string   // the id, once assigned
	// Inline marks a node that shares its line with others (a case of a one-line enum, an arm of
	// an inline match); its fingerprint is taken over its own text.
	Inline bool
}

// LineNode gives the nearest node, the node itself or an ancestor, that starts its own line:
// the node an edit of an inline node has to go through.
func LineNode(n *Node, all []*Node) *Node {
	for n.Inline && n.Parent >= 0 {
		n = all[n.Parent]
	}
	return n
}

// PathString gives the dotted path, "1.0.3".
func (n *Node) PathString() string { return PathString(n.Path) }

// PathString gives a dotted path.
func PathString(p []int) string {
	parts := make([]string, len(p))
	for i, x := range p {
		parts[i] = strconv.Itoa(x)
	}
	return strings.Join(parts, ".")
}

// Sum gives the file checksum: the first 8 hex digits of the SHA-256 of the canonical text.
func Sum(canonical string) string {
	h := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(h[:])[:8]
}

// Fingerprint gives 4 hex digits of the SHA-256 of a line without its indentation.
func Fingerprint(line string) string {
	h := sha256.Sum256([]byte(strings.TrimLeft(line, " ")))
	return hex.EncodeToString(h[:])[:4]
}

// Collect lists the id-bearing nodes of a file in source order (a preorder walk, which is also
// path order). r must be the formatter's result for the same tree.
func Collect(f *ast.File, r *format.Result) []*Node {
	c := &collector{res: r, lines: strings.Split(r.Text, "\n")}
	c.file(f)
	return c.nodes
}

type collector struct {
	res   *format.Result
	lines []string
	nodes []*Node
	stack []int // indexes of the open parents
	count []int // children counted so far for each open parent (count[0] is the file root)
}

func (c *collector) add(n ast.Node, kind, name string, first, last int, children func()) {
	parent := -1
	var path []int
	if len(c.stack) > 0 {
		parent = c.stack[len(c.stack)-1]
		path = append(path, c.nodes[parent].Path...)
	}
	path = append(path, c.count[len(c.count)-1])
	c.count[len(c.count)-1]++
	if name == "_" {
		name = ""
	}
	line := ""
	if first >= 0 && first < len(c.lines) {
		line = c.lines[first]
	}
	nd := &Node{AST: n, Kind: kind, Name: name, Path: path, Parent: parent, First: first, Last: last, FP: Fingerprint(line)}
	c.nodes = append(c.nodes, nd)
	if children != nil {
		c.stack = append(c.stack, len(c.nodes)-1)
		c.count = append(c.count, 0)
		children()
		c.stack = c.stack[:len(c.stack)-1]
		c.count = c.count[:len(c.count)-1]
	}
}

// inline adds a node that shares its line with others.
func (c *collector) inline(n ast.Node, kind, name string, children func()) {
	in, ok := c.res.Inline[n]
	if !ok {
		in = format.Inline{Range: format.Range{First: -1, Last: -1}}
	}
	i := len(c.nodes)
	c.add(n, kind, name, in.First, in.Last, children)
	c.nodes[i].Inline = true
	c.nodes[i].FP = Fingerprint(in.Text)
}

func (c *collector) node(n ast.Node, kind, name string, children func()) {
	rg, ok := c.res.Lines[n]
	if !ok {
		rg = format.Range{First: -1, Last: -1}
	}
	c.add(n, kind, name, rg.First, rg.Last, children)
}

func (c *collector) file(f *ast.File) {
	c.count = []int{0}
	if f.Module != nil {
		m := f.Module
		c.node(m, "module", m.Name, func() {
			if m.Intent != nil {
				c.node(m.Intent, "intent", "", nil)
			}
			if m.Needs != nil {
				c.node(m.Needs, "needs", "", nil)
			}
		})
	}
	for _, u := range f.Uses {
		c.node(u, "use", u.Name, nil)
	}
	for _, d := range f.Decls {
		c.decl(d)
	}
}

func (c *collector) decl(d ast.Decl) {
	switch d := d.(type) {
	case *ast.TypeDecl:
		c.node(d, "type", d.Name, func() {
			for _, fl := range d.Fields {
				c.node(fl, "field", fl.Name, nil)
			}
		})
	case *ast.EnumDecl:
		c.node(d, "enum", d.Name, func() {
			for _, cs := range d.Cases {
				if format.EnumBlock(d) {
					c.node(cs, "case", cs.Name, nil)
				} else {
					c.inline(cs, "case", cs.Name, nil)
				}
			}
		})
	case *ast.FnDecl:
		c.node(d, "fn", d.Name, func() {
			if d.Intent != nil {
				c.node(d.Intent, "intent", "", nil)
			}
			for _, k := range d.Req {
				c.node(k, "req", "", func() { c.expr(k.Cond) })
			}
			for _, k := range d.Ens {
				c.node(k, "ens", "", func() { c.expr(k.Cond) })
			}
			if d.Body != nil {
				c.stmts(d.Body.Stmts)
			}
		})
	case *ast.ExampleDecl:
		c.node(d, "example", "", func() { c.stmts(d.Lines) })
	case *ast.SpecDecl:
		c.node(d, "spec", "", func() {
			if line, ok := c.res.Forall[d]; ok {
				c.add(nil, "forall", "", line, line, nil)
			}
			c.stmts(d.Lines)
		})
	}
}

func (c *collector) stmts(ss []ast.Stmt) {
	for _, s := range ss {
		c.stmt(s)
	}
}

// StmtKind gives the id kind of a statement.
func StmtKind(s ast.Stmt) (kind, name string) {
	switch s := s.(type) {
	case *ast.Let:
		return "let", s.Name
	case *ast.Var:
		return "var", s.Name
	case *ast.Assign:
		return "set", s.Name
	case *ast.ExprStmt:
		switch x := s.X.(type) {
		case *ast.If:
			if !x.Inline {
				return "if", ""
			}
		case *ast.Match:
			if !x.Inline {
				return "match", ""
			}
		}
		return "expr", ""
	case *ast.For:
		return "for", s.Names[0]
	case *ast.While:
		return "while", ""
	case *ast.Select:
		return "select", ""
	case *ast.Return:
		return "return", ""
	case *ast.Break:
		return "break", ""
	case *ast.Continue:
		return "continue", ""
	case *ast.Given:
		return "given", s.Name
	case *ast.Expect:
		return "expect", ""
	}
	return "stmt", ""
}

func (c *collector) stmt(s ast.Stmt) {
	if b, ok := s.(*ast.Block); ok {
		c.stmts(b.Stmts)
		return
	}
	kind, name := StmtKind(s)
	c.node(s, kind, name, func() {
		switch s := s.(type) {
		case *ast.Let:
			c.expr(s.Value)
		case *ast.Var:
			c.expr(s.Value)
		case *ast.Assign:
			c.expr(s.Value)
		case *ast.ExprStmt:
			c.expr(s.X)
		case *ast.For:
			c.expr(s.Iter)
			c.block(s.Body)
		case *ast.While:
			c.expr(s.Cond)
			c.block(s.Body)
		case *ast.Select:
			for _, a := range s.Arms {
				c.node(a, "arm", a.Name, func() {
					c.expr(a.Chan)
					c.expr(a.Value)
					c.block(a.Body)
				})
			}
		case *ast.Return:
			c.expr(s.Value)
		case *ast.Given:
			c.expr(s.Value)
		case *ast.Expect:
			c.expr(s.Cond)
		}
	})
}

func (c *collector) block(b *ast.Block) {
	if b != nil {
		c.stmts(b.Stmts)
	}
}

// expr walks an expression for the line-level nodes it may hold: the statements of a block if,
// the arms of a block match and the rows of a table.
func (c *collector) expr(x ast.Expr) {
	switch x := x.(type) {
	case nil:
	case *ast.Unary:
		c.expr(x.X)
	case *ast.Binary:
		c.expr(x.X)
		c.expr(x.Y)
	case *ast.Is:
		c.expr(x.X)
	case *ast.Pipe:
		c.expr(x.X)
		c.exprs(x.Args)
	case *ast.Call:
		c.expr(x.Fn)
		c.exprs(x.Args)
	case *ast.Selector:
		c.expr(x.X)
	case *ast.Try:
		c.expr(x.X)
	case *ast.Paren:
		c.expr(x.X)
	case *ast.ListLit:
		c.exprs(x.Elems)
	case *ast.MapLit:
		for _, e := range x.Entries {
			c.expr(e.Key)
			c.expr(e.Value)
		}
	case *ast.RecordLit:
		c.expr(x.Module)
		for _, f := range x.Fields {
			c.expr(f.Value)
		}
	case *ast.Table:
		c.expr(x.Module)
		for _, r := range x.Rows {
			c.node(r, "row", "", func() { c.exprs(r.Values) })
		}
	case *ast.CaseLit:
		c.expr(x.Module)
		c.exprs(x.Args)
	case *ast.AllCases:
		c.expr(x.Module)
	case *ast.Lambda:
		c.expr(x.Body)
	case *ast.If:
		if x.Inline {
			c.expr(x.Cond)
			c.expr(x.ThenX)
			c.expr(x.ElseX)
			return
		}
		for _, br := range x.Branches {
			c.expr(br.Cond)
			c.block(br.Body)
		}
		c.block(x.Else)
	case *ast.Match:
		c.exprs(x.Subjects)
		for _, a := range x.Arms {
			if x.Inline {
				c.inline(a, "arm", "", func() {
					c.expr(a.Guard)
					c.expr(a.Value)
				})
				continue
			}
			c.node(a, "arm", "", func() {
				c.expr(a.Guard)
				c.expr(a.Value)
				c.block(a.Body)
			})
		}
	case *ast.Spawn:
		c.expr(x.Call)
	}
}

func (c *collector) exprs(xs []ast.Expr) {
	for _, x := range xs {
		c.expr(x)
	}
}

// FormatID gives the base-36 spelling of an id number.
func FormatID(n int) string { return strconv.FormatInt(int64(n), 36) }

// ParseID reads a base-36 id; ok is false for anything else.
func ParseID(s string) (int, bool) {
	if s == "" || len(s) > 6 {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z') {
			return 0, false
		}
	}
	v, err := strconv.ParseInt(s, 36, 64)
	if err != nil || v < 1 || FormatID(int(v)) != s {
		return 0, false
	}
	return int(v), true
}
