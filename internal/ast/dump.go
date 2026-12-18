package ast

import (
	"strconv"
	"strings"
)

// Dump prints a tree as an indented S-expression. Declarations, statements, fields, cases, arms
// and table rows start their own lines; expressions, types and patterns print inline. Notes print
// as (note "...") before their node and (note-after "...") after it. With spans, every node that
// starts a line shows @line:col. The format is stable: golden tests depend on it.
func Dump(n Node, spans bool) string {
	d := &dumper{spans: spans}
	d.node(n)
	lines := strings.Split(d.b.String(), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.Join(lines, "\n") + "\n"
}

type dumper struct {
	b      strings.Builder
	indent int
	spans  bool
}

func (d *dumper) nl() {
	d.b.WriteByte('\n')
	for i := 0; i < d.indent; i++ {
		d.b.WriteString("  ")
	}
}

func (d *dumper) w(s ...string) {
	for _, x := range s {
		d.b.WriteString(x)
	}
}

// line starts a line-level node: its notes, then "(head".
func (d *dumper) open(n Node, head string, first bool) {
	b := n.base()
	for _, note := range b.Notes {
		if !note.After {
			if !first {
				d.nl()
			}
			first = false
			d.w("(note ", strconv.Quote(note.Text), ")")
		}
	}
	if !first {
		d.nl()
	}
	d.w("(", head)
	if d.spans {
		d.w(" @", b.Sp.Start.String())
	}
}

func (d *dumper) close(n Node) {
	d.w(")")
	for _, note := range n.base().Notes {
		if note.After {
			d.nl()
			d.w("(note-after ", strconv.Quote(note.Text), ")")
		}
	}
}

// child prints a line-level child on a new, deeper line.
func (d *dumper) child(f func()) {
	d.indent++
	d.nl()
	f()
	d.indent--
}

func (d *dumper) node(n Node) {
	switch n := n.(type) {
	case *File:
		d.open(n, "file", true)
		if n.Module != nil {
			d.child(func() { d.module(n.Module) })
		}
		for _, u := range n.Uses {
			d.child(func() { d.open(u, "use "+u.Name, true); d.close(u) })
		}
		for _, x := range n.Decls {
			d.child(func() { d.node(x) })
		}
		d.close(n)
	case *TypeDecl:
		d.open(n, "type "+n.Name+params(n.Params), true)
		if n.Alias != nil {
			d.w(" (alias ", TypeText(n.Alias), ")")
		}
		for _, f := range n.Fields {
			d.child(func() { d.field(f) })
		}
		d.close(n)
	case *EnumDecl:
		h := "enum " + n.Name + params(n.Params)
		if n.Block {
			h += " block"
		}
		d.open(n, h, true)
		for _, c := range n.Cases {
			d.child(func() {
				d.open(c, "case "+c.Name, true)
				for _, f := range c.Fields {
					d.w(" (", f.Name, " ", TypeText(f.Type), ")")
				}
				d.close(c)
			})
		}
		d.close(n)
	case *FnDecl:
		d.fn(n)
	case *ExampleDecl:
		d.open(n, "example "+strLitText(n.Name), true)
		d.stmts(n.Lines)
		d.close(n)
	case *SpecDecl:
		d.open(n, "spec "+strLitText(n.Name), true)
		d.child(func() {
			d.w("(forall")
			for _, p := range n.Forall {
				d.w(" (", p.Name, " ", TypeText(p.Type), ")")
			}
			d.w(")")
		})
		d.stmts(n.Lines)
		d.close(n)
	case Stmt:
		d.stmt(n)
	case Expr:
		d.expr(n)
	default:
		d.w("(?)")
	}
}

func params(ps []string) string {
	if len(ps) == 0 {
		return ""
	}
	return " <" + strings.Join(ps, ",") + ">"
}

func (d *dumper) module(m *Module) {
	d.open(m, "module "+m.Name, true)
	if m.Intent != nil {
		d.child(func() { d.intent(m.Intent) })
	}
	if m.Needs != nil {
		d.child(func() {
			h := "needs"
			if m.Needs.None {
				h += " none"
			}
			for _, e := range m.Needs.Effects {
				h += " " + e.Name
			}
			d.open(m.Needs, h, true)
			d.close(m.Needs)
		})
	}
	d.close(m)
}

func (d *dumper) intent(in *Intent) {
	d.open(in, "intent "+strLitText(in.Text), true)
	d.close(in)
}

func (d *dumper) field(f *Field) {
	d.open(f, "field "+f.Name+" "+TypeText(f.Type), true)
	d.close(f)
}

func (d *dumper) fn(n *FnDecl) {
	d.open(n, "fn "+n.Name+params(n.TParams), true)
	d.child(func() {
		d.w("(params")
		for _, p := range n.Params {
			d.w(" (", p.Name, " ", TypeText(p.Type), ")")
		}
		d.w(")")
	})
	if n.Ret != nil {
		d.child(func() { d.w("(ret ", TypeText(n.Ret), ")") })
	}
	if n.Effects != nil {
		d.child(func() { d.w("(effects ", effectsText(n.Effects), ")") })
	}
	if n.Intent != nil {
		d.child(func() { d.intent(n.Intent) })
	}
	for _, c := range append(append([]*Contract{}, n.Req...), n.Ens...) {
		d.child(func() {
			h := "req"
			if c.Ens {
				h = "ens"
			}
			d.open(c, h, true)
			d.w(" ")
			d.expr(c.Cond)
			d.close(c)
		})
	}
	if n.Body != nil {
		d.child(func() { d.block("body", n.Body) })
	}
	d.close(n)
}

func (d *dumper) block(head string, b *Block) {
	d.open(b, head, true)
	d.stmts(b.Stmts)
	d.close(b)
}

func (d *dumper) stmts(list []Stmt) {
	for _, s := range list {
		d.child(func() { d.stmt(s) })
	}
}

func (d *dumper) stmt(s Stmt) {
	switch s := s.(type) {
	case *Let:
		d.binding(s, "let", s.Name, s.Type, s.Value)
	case *Var:
		d.binding(s, "var", s.Name, s.Type, s.Value)
	case *Given:
		d.binding(s, "given", s.Name, s.Type, s.Value)
	case *Assign:
		d.binding(s, "assign", s.Name, nil, s.Value)
	case *ExprStmt:
		d.open(s, "expr", true)
		d.w(" ")
		d.expr(s.X)
		d.close(s)
	case *Expect:
		d.open(s, "expect", true)
		d.w(" ")
		d.expr(s.Cond)
		d.close(s)
	case *Return:
		d.open(s, "return", true)
		if s.Value != nil {
			d.w(" ")
			d.expr(s.Value)
		}
		d.close(s)
	case *Break:
		d.open(s, "break", true)
		d.close(s)
	case *Continue:
		d.open(s, "continue", true)
		d.close(s)
	case *For:
		d.open(s, "for ("+strings.Join(s.Names, " ")+")", true)
		d.w(" ")
		d.expr(s.Iter)
		d.stmts(s.Body.Stmts)
		d.close(s)
	case *While:
		d.open(s, "while", true)
		d.w(" ")
		d.expr(s.Cond)
		d.stmts(s.Body.Stmts)
		d.close(s)
	case *Select:
		d.open(s, "select", true)
		for _, a := range s.Arms {
			d.child(func() {
				if a.Else {
					d.open(a, "else", true)
				} else {
					d.open(a, "recv "+a.Name, true)
					d.w(" ")
					d.expr(a.Chan)
				}
				d.armBody(a.Value, a.Body)
				d.close(a)
			})
		}
		d.close(s)
	case *Block:
		d.block("block", s)
	default:
		d.w("(?stmt)")
	}
}

func (d *dumper) binding(n Node, head, name string, t Type, v Expr) {
	h := head + " " + name
	if t != nil {
		h += " " + TypeText(t)
	}
	d.open(n, h, true)
	d.w(" ")
	d.expr(v)
	d.close(n)
}

func (d *dumper) armBody(v Expr, b *Block) {
	if b != nil {
		d.stmts(b.Stmts)
		return
	}
	d.w(" -> ")
	d.expr(v)
}

func (d *dumper) inlineNotes(n Node) {
	for _, note := range n.base().Notes {
		d.w("(note ", strconv.Quote(note.Text), ") ")
	}
}

func (d *dumper) exprs(xs []Expr) {
	for _, x := range xs {
		d.w(" ")
		d.expr(x)
	}
}

func (d *dumper) expr(e Expr) {
	if e == nil {
		d.w("<nil>")
		return
	}
	switch e.(type) {
	case *If, *Match, *Table:
	default:
		d.inlineNotes(e)
	}
	switch e := e.(type) {
	case *Ident:
		d.w(e.Name)
	case *BasicLit:
		d.w(e.Raw)
	case *StrLit:
		d.w(strLitText(e))
	case *Unary:
		d.w("(", e.Op, " ")
		d.expr(e.X)
		d.w(")")
	case *Binary:
		d.w("(", e.Op, " ")
		d.expr(e.X)
		d.w(" ")
		d.expr(e.Y)
		d.w(")")
	case *Is:
		d.w("(is ")
		d.expr(e.X)
		d.w(" ", qual(e.Enum, e.Case), ")")
	case *Pipe:
		d.w("(|> ")
		d.expr(e.X)
		f := qual(e.Module, e.Func)
		if e.HasCall {
			d.w(" (", f)
			d.exprs(e.Args)
			d.w(")")
		} else {
			d.w(" ", f)
		}
		if e.Try {
			d.w(" ?")
		}
		d.w(")")
	case *Call:
		d.w("(call ")
		d.expr(e.Fn)
		d.exprs(e.Args)
		d.w(")")
	case *Selector:
		d.w("(. ")
		d.expr(e.X)
		d.w(" ", e.Name, ")")
	case *Try:
		d.w("(? ")
		d.expr(e.X)
		d.w(")")
	case *Paren:
		d.w("(paren ")
		d.expr(e.X)
		d.w(")")
	case *ListLit:
		d.w("(list")
		d.exprs(e.Elems)
		d.w(")")
	case *MapLit:
		d.w("(map")
		for _, en := range e.Entries {
			d.w(" (: ")
			d.expr(en.Key)
			d.w(" ")
			d.expr(en.Value)
			d.w(")")
		}
		d.w(")")
	case *Shorthand:
		d.w("(.", strings.Join(e.Path, "."), ")")
	case *RecordLit:
		d.w("(record ", d.modQual(e.Module), e.Type)
		for _, f := range e.Fields {
			d.w(" (", f.Name)
			if f.Value != nil {
				d.w(" ")
				d.expr(f.Value)
			}
			d.w(")")
		}
		d.w(")")
	case *Table:
		d.indent++
		defer func() { d.indent-- }()
		d.open(e, "table "+d.modQual(e.Module)+e.Type+" ("+strings.Join(e.Cols, " ")+")", false)
		for _, r := range e.Rows {
			d.child(func() {
				d.open(r, "row", true)
				d.exprs(r.Values)
				d.close(r)
			})
		}
		d.close(e)
	case *CaseLit:
		name := d.modQual(e.Module) + qual(e.Enum, e.Name)
		if e.HasArgs {
			d.w("(", name)
			d.exprs(e.Args)
			d.w(")")
		} else {
			d.w(name)
		}
	case *AllCases:
		d.w(d.modQual(e.Module), e.Enum, ".all")
	case *Lambda:
		ps := strings.Join(e.Params, " ")
		if e.Parens {
			ps = "(" + ps + ")"
		}
		d.w("(=> ", ps, " ")
		d.expr(e.Body)
		d.w(")")
	case *Spawn:
		d.w("(spawn ")
		d.expr(e.Call)
		d.w(")")
	case *If:
		if e.Inline {
			d.w("(if ")
			d.expr(e.Cond)
			d.w(" ")
			d.expr(e.ThenX)
			d.w(" ")
			d.expr(e.ElseX)
			d.w(")")
			return
		}
		d.indent++
		defer func() { d.indent-- }()
		d.open(e, "if", false)
		for _, br := range e.Branches {
			d.child(func() {
				d.open(br, "branch", true)
				d.w(" ")
				d.expr(br.Cond)
				d.stmts(br.Body.Stmts)
				d.close(br)
			})
		}
		if e.Else != nil {
			d.child(func() { d.block("else", e.Else) })
		}
		d.close(e)
	case *Match:
		if e.Inline {
			d.w("(match")
			d.exprs(e.Subjects)
			for _, a := range e.Arms {
				d.w(" | ")
				d.armHead(a)
				d.w(" -> ")
				d.expr(a.Value)
				d.w(")")
			}
			d.w(")")
			return
		}
		d.indent++
		defer func() { d.indent-- }()
		d.open(e, "match", false)
		d.exprs(e.Subjects)
		for _, a := range e.Arms {
			d.child(func() {
				d.open(a, "arm", true)
				d.w(" ")
				d.armHead(a)
				d.w(")")
				d.armBody(a.Value, a.Body)
				d.close(a)
			})
		}
		d.close(e)
	default:
		d.w("(?expr)")
	}
}

func (d *dumper) armHead(a *Arm) {
	d.w("(")
	for i, p := range a.Patterns {
		if i > 0 {
			d.w(" ")
		}
		d.w(PatternText(p))
	}
	if a.Guard != nil {
		d.w(" if ")
		d.expr(a.Guard)
	}
}

func (d *dumper) modQual(m Expr) string {
	if m == nil {
		return ""
	}
	if id, ok := m.(*Ident); ok {
		return id.Name + "."
	}
	sub := &dumper{}
	sub.expr(m)
	return sub.b.String() + "."
}

func qual(q, name string) string {
	if q == "" {
		return name
	}
	return q + "." + name
}

func strLitText(s *StrLit) string {
	if s == nil {
		return `""`
	}
	prefix := ""
	switch s.Kind {
	case StrRaw:
		prefix = "raw "
	case StrRawBlock:
		prefix = "rawblock "
	}
	if len(s.Parts) == 1 && s.Parts[0].X == nil && prefix == "" {
		return strconv.Quote(s.Parts[0].Text)
	}
	if len(s.Parts) == 0 && prefix == "" {
		return `""`
	}
	var b strings.Builder
	b.WriteString("(str ")
	b.WriteString(prefix)
	for i, p := range s.Parts {
		if i > 0 {
			b.WriteByte(' ')
		}
		if p.X != nil {
			sub := &dumper{}
			sub.expr(p.X)
			b.WriteString("{" + sub.b.String() + "}")
		} else {
			b.WriteString(strconv.Quote(p.Text))
		}
	}
	if len(s.Parts) == 0 {
		b.WriteString(`""`)
	}
	b.WriteByte(')')
	return b.String()
}

// TypeText prints a type in Beak text form: Map<Str,Int>, Int{>=0}, Fn(Int)->Int!{db}.
func TypeText(t Type) string {
	switch t := t.(type) {
	case nil:
		return "<nil>"
	case *NamedType:
		s := qual(t.Module, t.Name)
		if len(t.Args) > 0 {
			args := make([]string, len(t.Args))
			for i, a := range t.Args {
				args[i] = TypeText(a)
			}
			s += "<" + strings.Join(args, ",") + ">"
		}
		if t.Refine != nil {
			preds := make([]string, len(t.Refine.Preds))
			for i, p := range t.Refine.Preds {
				preds[i] = predText(p)
			}
			s += "{" + strings.Join(preds, ",") + "}"
		}
		return s
	case *FnType:
		ps := make([]string, len(t.Params))
		for i, p := range t.Params {
			ps[i] = TypeText(p)
		}
		s := "Fn(" + strings.Join(ps, ",") + ")->" + TypeText(t.Ret)
		if t.Effects != nil {
			s += effectsText(t.Effects)
		}
		return s
	case *ParenType:
		return "(" + TypeText(t.Inner) + ")"
	}
	return "?"
}

func effectsText(e *Effects) string {
	names := make([]string, len(e.List))
	for i, x := range e.List {
		names[i] = x.Name
	}
	return "!{" + strings.Join(names, ",") + "}"
}

func litText(e Expr) string {
	switch e := e.(type) {
	case *BasicLit:
		return e.Raw
	case *StrLit:
		return e.Raw
	case *Unary:
		return "-" + litText(e.X)
	}
	return "?"
}

func predText(p *Pred) string {
	switch p.Kind {
	case PredCmp:
		return p.Op + litText(p.Lo)
	case PredRange:
		return litText(p.Lo) + ".." + litText(p.Hi)
	case PredLenCmp:
		return "len" + p.Op + litText(p.Lo)
	case PredLenRange:
		return "len " + litText(p.Lo) + ".." + litText(p.Hi)
	case PredRe:
		return "re " + litText(p.Lo)
	}
	return "?"
}

// PatternText prints a pattern: _, x, -1, "a", Ready, (Ready a), Signal.Success.
func PatternText(p Pattern) string {
	switch p := p.(type) {
	case *WildPat:
		return "_"
	case *BindPat:
		return p.Name
	case *LitPat:
		s := litText(p.Lit)
		if p.Neg {
			s = "-" + s
		}
		return s
	case *CasePat:
		name := qual(p.Enum, p.Name)
		if !p.HasArgs {
			return name
		}
		args := make([]string, len(p.Args))
		for i, a := range p.Args {
			args[i] = PatternText(a)
		}
		return "(" + name + " " + strings.Join(args, " ") + ")"
	}
	return "?"
}
