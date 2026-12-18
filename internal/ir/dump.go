package ir

import (
	"strconv"
	"strings"
)

// Dump prints a program as stable text (docs/ir.md section 6): `beak build --dump-ir` and the
// golden tests use it. Statements are one per line, indented by two spaces per level;
// expressions are S-expressions; every line-level node ends with its source (@#id or @line:col).
func Dump(p *Program) string {
	var d dumper
	for i, m := range p.Modules {
		if i > 0 {
			d.b.WriteByte('\n')
		}
		d.module(m)
	}
	return d.b.String()
}

type dumper struct {
	b     strings.Builder
	depth int
}

func (d *dumper) line(src *Src, format string, args ...string) {
	d.b.WriteString(strings.Repeat("  ", d.depth))
	d.b.WriteString(format)
	for _, a := range args {
		d.b.WriteString(a)
	}
	if src != nil && (src.ID != "" || src.Pos != "") {
		d.b.WriteString(" @")
		d.b.WriteString(src.At())
	}
	d.b.WriteByte('\n')
}

func q(s string) string { return strconv.Quote(s) }

func (d *dumper) module(m *Module) {
	d.line(nil, "module ", m.Name, " ", q(m.File))
	d.depth++
	if m.Intent != "" {
		d.line(nil, "intent ", q(m.Intent))
	}
	if m.Needs != nil {
		d.line(nil, "needs ", strings.Join(m.Needs, ","))
	}
	for _, u := range m.Uses {
		d.line(nil, "use ", u)
	}
	for _, t := range m.Types {
		d.typeDef(t)
	}
	for _, f := range m.Funcs {
		d.fn(f)
	}
	for _, t := range m.Tests {
		d.test(t)
	}
	d.depth--
}

func params(ps []string) string {
	if len(ps) == 0 {
		return ""
	}
	return "<" + strings.Join(ps, ",") + ">"
}

func (d *dumper) typeDef(t *TypeDef) {
	kind := "record"
	if t.Enum {
		kind = "enum"
	}
	d.line(&t.Src, kind, " ", t.Name, params(t.Params))
	d.depth++
	for _, f := range t.Fields {
		d.line(nil, "field ", f.Name, ":", TypeText(f.Type))
	}
	for _, c := range t.Cases {
		d.line(&c.Src, "case ", strconv.Itoa(c.Index), " ", c.Name, fieldList(c.Fields))
	}
	d.depth--
}

func fieldList(fs []*Field) string {
	if len(fs) == 0 {
		return ""
	}
	var parts []string
	for _, f := range fs {
		parts = append(parts, f.Name+":"+TypeText(f.Type))
	}
	return "(" + strings.Join(parts, ",") + ")"
}

func paramList(ps []*Param) string {
	var parts []string
	for _, p := range ps {
		parts = append(parts, p.Name+":"+TypeText(p.Type))
	}
	return "(" + strings.Join(parts, ",") + ")"
}

func effText(es []string) string {
	if len(es) == 0 {
		return ""
	}
	return "!{" + strings.Join(es, ",") + "}"
}

func (d *dumper) fn(f *Func) {
	d.line(&f.Src, "fn ", f.Name, params(f.TParams), paramList(f.Params), "->", TypeText(f.Ret), effText(f.Effects))
	d.depth++
	if f.Intent != "" {
		d.line(nil, "intent ", q(f.Intent))
	}
	for _, c := range f.Req {
		d.contract("req", c)
	}
	for _, c := range f.Ens {
		kw := "ens"
		if f.EnsUnwrap {
			kw = "ens-unwrap"
		}
		d.contract(kw, c)
	}
	d.line(nil, "body")
	d.stmts(f.Body)
	d.depth--
}

func (d *dumper) contract(kw string, c *Contract) {
	d.line(&c.Src, kw, " ", c.Code, " ", q(c.Text))
	d.depth++
	d.stmts(c.Pre)
	d.line(nil, "check ", Expr2(c.Cond))
	d.depth--
}

func (d *dumper) test(t *Test) {
	kw := "example"
	if t.Spec {
		kw = "spec"
	}
	head := kw + " " + q(t.Name)
	if t.Spec {
		head += " forall" + paramList(t.Forall)
	}
	d.line(&t.Src, head)
	d.stmts(t.Body)
}

func (d *dumper) stmts(ss []Stmt) {
	d.depth++
	for _, s := range ss {
		d.stmt(s)
	}
	d.depth--
}

func (d *dumper) stmt(s Stmt) {
	switch s := s.(type) {
	case *Let:
		kw := "let"
		switch {
		case s.Fake != "":
			kw = "given-fake{" + s.Fake + "}"
		case s.Given:
			kw = "given"
		case s.Mutable:
			kw = "var"
		}
		if s.Value == nil {
			d.line(&s.Src, "decl ", s.Name, ":", TypeText(s.Type))
			return
		}
		d.line(&s.Src, kw, " ", s.Name, ":", TypeText(s.Type), " = ", Expr2(s.Value))
	case *Assign:
		d.line(&s.Src, "set ", s.Name, " = ", Expr2(s.Value))
	case *Eval:
		d.line(&s.Src, "eval ", Expr2(s.X))
	case *If:
		d.line(&s.Src, "if ", Expr2(s.Cond))
		d.stmts(s.Then)
		if len(s.Else) > 0 {
			d.line(nil, "else")
			d.stmts(s.Else)
		}
	case *Match:
		var subj []string
		for _, x := range s.Subjects {
			subj = append(subj, Expr2(x))
		}
		d.line(&s.Src, "match ", strings.Join(subj, " "))
		d.depth++
		for _, a := range s.Arms {
			var ps []string
			for _, p := range a.Patterns {
				ps = append(ps, patText(p))
			}
			head := "arm " + strings.Join(ps, " ")
			d.line(&a.Src, head)
			if a.Guard != nil {
				d.depth++
				d.stmts(a.GuardPre)
				d.line(nil, "guard ", Expr2(a.Guard))
				d.depth--
			}
			d.stmts(a.Body)
		}
		d.depth--
	case *For:
		kinds := [...]string{"list", "map", "chan"}
		var vs []string
		for i, n := range s.Names {
			t := "?"
			if i < len(s.Types) && s.Types[i] != nil {
				t = TypeText(s.Types[i])
			}
			vs = append(vs, n+":"+t)
		}
		d.line(&s.Src, "for-", kinds[s.Kind], " ", strings.Join(vs, ","), " in ", Expr2(s.Iter))
		d.stmts(s.Body)
	case *While:
		d.line(&s.Src, "while")
		d.depth++
		d.stmts(s.Pre)
		d.line(nil, "cond ", Expr2(s.Cond))
		d.depth--
		d.stmts(s.Body)
	case *Return:
		if s.Value == nil {
			d.line(&s.Src, "return")
		} else {
			d.line(&s.Src, "return ", Expr2(s.Value))
		}
	case *Break:
		d.line(&s.Src, "break")
	case *Continue:
		d.line(&s.Src, "continue")
	case *Expect:
		if s.Cond != nil {
			d.line(&s.Src, "expect ", Expr2(s.Cond))
		} else {
			d.line(&s.Src, "expect-eq ", Expr2(s.Got), " ", Expr2(s.Want))
		}
	case *Select:
		d.line(&s.Src, "select")
		d.depth++
		for _, a := range s.Arms {
			if a.Else {
				d.line(&a.Src, "else")
			} else {
				d.line(&a.Src, "recv ", a.Name, ":", TypeText(a.Type), " ", Expr2(a.Chan))
			}
			d.stmts(a.Body)
		}
		d.depth--
	}
}

func patText(p Pattern) string {
	switch p := p.(type) {
	case *PWild:
		return "_"
	case *PBind:
		return p.Name
	case *PLit:
		return Expr2(p.Lit)
	case *PCase:
		s := p.Case
		if len(p.Args) > 0 {
			var as []string
			for _, a := range p.Args {
				as = append(as, patText(a))
			}
			s += "(" + strings.Join(as, ",") + ")"
		}
		return s
	}
	return "?"
}

// Expr2 prints an expression as an S-expression.
func Expr2(e Expr) string {
	var b strings.Builder
	writeExpr(&b, e)
	return b.String()
}

func list(b *strings.Builder, head string, xs ...Expr) {
	b.WriteByte('(')
	b.WriteString(head)
	for _, x := range xs {
		b.WriteByte(' ')
		writeExpr(b, x)
	}
	b.WriteByte(')')
}

func trapText(ts []string) string {
	if len(ts) == 0 {
		return ""
	}
	return "!" + strings.Join(ts, "!")
}

func writeExpr(b *strings.Builder, e Expr) {
	switch e := e.(type) {
	case nil:
		b.WriteString("()")
	case *Lit:
		switch e.T.Kind {
		case TStr:
			b.WriteString(q(e.Value))
		case TBig:
			b.WriteString(e.Value + "n")
		case TDec:
			b.WriteString(e.Value + "d")
		case TFloat:
			b.WriteString(e.Value + "f")
		default:
			b.WriteString(e.Value)
		}
	case *Local:
		b.WriteString(e.Name)
	case *FuncRef:
		b.WriteString("(fn ")
		if e.Module != "" {
			b.WriteString(e.Module + ".")
		}
		b.WriteString(e.Name + ")")
	case *PreludeRef:
		b.WriteString("(prelude " + e.Op + ")")
	case *Unary:
		list(b, e.Op+":"+TypeText(e.T)+trapText(e.Traps), e.X)
	case *Binary:
		list(b, e.Op+":"+TypeText(e.Operand)+trapText(e.Traps), e.X, e.Y)
	case *Cond:
		list(b, "cond", e.C, e.Th, e.El)
	case *Call:
		name := e.Name
		if e.Module != "" {
			name = e.Module + "." + name
		}
		list(b, "call "+name+effText(e.Effects), e.Args...)
	case *CallValue:
		list(b, "call-value"+effText(e.Effects), append([]Expr{e.Fn}, e.Args...)...)
	case *Prim:
		head := "prim " + e.Op + trapText(e.Traps) + effText(e.Effects)
		if e.TypeArg != nil {
			head += " <" + TypeText(e.TypeArg) + ">"
		}
		list(b, head, e.Args...)
	case *GetField:
		list(b, "field "+e.Name, e.X)
	case *CaseName:
		list(b, "case-name", e.X)
	case *IsCase:
		list(b, "is "+e.Case, e.X)
	case *ListLit:
		list(b, "list:"+TypeText(e.T), e.Elems...)
	case *MapLit:
		var xs []Expr
		for i := range e.Keys {
			xs = append(xs, e.Keys[i], e.Vals[i])
		}
		list(b, "map:"+TypeText(e.T), xs...)
	case *RecordLit:
		b.WriteString("(record " + TypeText(e.T))
		for i, n := range e.Names {
			b.WriteString(" " + n + "=")
			writeExpr(b, e.Fields[i])
		}
		b.WriteByte(')')
	case *CaseLit:
		list(b, "case "+TypeText(e.T)+"."+e.Case, e.Args...)
	case *Lambda:
		b.WriteString("(lambda " + paramList(e.Params) + "->" + TypeText(e.T.Ret))
		if len(e.Captures) > 0 {
			var cs []string
			for _, c := range e.Captures {
				s := c.Name
				if c.PerIter {
					s += "*"
				}
				cs = append(cs, s)
			}
			b.WriteString(" [" + strings.Join(cs, ",") + "]")
		}
		var sub dumper
		sub.depth = 1
		for _, s := range e.Body {
			sub.stmt(s)
		}
		body := strings.TrimSpace(strings.ReplaceAll(sub.b.String(), "\n", "; "))
		body = strings.Join(strings.Fields(body), " ")
		b.WriteString(" {" + body + "})")
	case *Format:
		list(b, "format", e.Parts...)
	case *Check:
		list(b, "check E615 "+TypeText(e.Want), e.X)
	case *Spawn:
		list(b, "spawn", append([]Expr{e.Fn}, e.Args...)...)
	default:
		b.WriteString("?")
	}
}

// TypeText prints a type in Beak syntax (module-qualified names as module.Name).
func TypeText(t *Type) string {
	if t == nil {
		return "?"
	}
	var s string
	args := func() string {
		var as []string
		for _, a := range t.Args {
			as = append(as, TypeText(a))
		}
		return strings.Join(as, ",")
	}
	switch t.Kind {
	case TInt:
		s = "Int"
	case TBig:
		s = "Big"
	case TFloat:
		s = "Float"
	case TDec:
		s = "Dec"
	case TStr:
		s = "Str"
	case TBool:
		s = "Bool"
	case TUnit:
		s = "Unit"
	case TNever:
		s = "Never"
	case TList:
		s = "List<" + args() + ">"
	case TMap:
		s = "Map<" + args() + ">"
	case TChan:
		s = "Chan<" + args() + ">"
	case TTask:
		s = "Task<" + args() + ">"
	case TFn:
		s = "Fn(" + args() + ")->" + TypeText(t.Ret) + effText(t.Effects)
	case TNamed:
		s = t.Name
		if t.Module != "" {
			s = t.Module + "." + s
		}
		if len(t.Args) > 0 {
			s += "<" + args() + ">"
		}
	case TParam:
		s = t.Name
	}
	if len(t.Refine) > 0 {
		var ps []string
		for _, p := range t.Refine {
			ps = append(ps, p.Text)
		}
		s += "{" + strings.Join(ps, ",") + "}"
	}
	return s
}
