// Package format prints a Beak syntax tree in the canonical tight format (D6, docs/format.md).
//
// The printer is deterministic and idempotent: formatting the text it prints gives the same text.
// It works on the tree, never on the source text, except for string literals, which it keeps as
// written (only the expressions inside "{...}" are reprinted). Besides the text it records, for
// every line-level node, the output lines it covers; the id sidecar uses that map.
package format

import (
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/parser"
)

// Range is the first and last output line (0-based) of a line-level node, notes excluded.
type Range struct{ First, Last int }

// Result is a formatted file.
type Result struct {
	Text string
	// Lines holds the line range of every line-level node: module, intent, needs, use,
	// definitions, fields, block enum cases, req and ens lines, statements, block arms, select
	// arms, given and expect lines, table rows and else-if branches.
	Lines map[ast.Node]Range
	// Forall is the line of each spec's forall line.
	Forall map[*ast.SpecDecl]int
	// InString marks lines whose end lies inside a multi-line raw string.
	InString map[int]bool
	// Inline holds the nodes that share a line with others but carry an id of their own: the
	// cases of a one-line enum and the arms of an inline match.
	Inline map[ast.Node]Inline
}

// Inline is where an inline node sits: its line range and its own text, written as it would
// stand on a line of its own (a case as "|Red", an arm as "Some(v)->v"), so a node keeps its
// fingerprint when it moves between the inline and the block form.
type Inline struct {
	Range
	Text string
}

// LineCount gives the number of lines in Text.
func (r *Result) LineCount() int { return strings.Count(r.Text, "\n") }

// File formats a parsed file. The tree should come from a parse without errors.
func File(f *ast.File) *Result {
	p := &printer{res: &Result{
		Lines:    map[ast.Node]Range{},
		Forall:   map[*ast.SpecDecl]int{},
		InString: map[int]bool{},
		Inline:   map[ast.Node]Inline{},
	}}
	p.file(f)
	p.closeLine()
	p.res.Text = strings.Join(p.lines, "\n") + "\n"
	return p.res
}

// Source parses and formats source text. When the text has syntax errors it returns a nil
// result and the diagnostics.
func Source(name, src string) (*Result, *ast.File, *diag.List) {
	f, dl := parser.ParseFile(name, src)
	if dl.Errors() > 0 {
		return nil, f, dl
	}
	return File(f), f, dl
}

// IsCanonical reports whether src equals the formatted text, ignoring \r before \n (a CRLF
// checkout of a canonical file is canonical).
func IsCanonical(src, formatted string) bool {
	return strings.ReplaceAll(src, "\r\n", "\n") == formatted
}

type printer struct {
	res   *Result
	lines []string
	cur   strings.Builder
	open  bool
	ind   int // indentation of the current line (raw-string continuation lines keep the statement's)
}

// ---- line handling ----

func (p *printer) openLine(ind int) {
	p.closeLine()
	p.cur.Reset()
	for i := 0; i < ind; i++ {
		p.cur.WriteByte(' ')
	}
	p.ind = ind
	p.open = true
}

func (p *printer) closeLine() {
	if !p.open {
		return
	}
	s := p.cur.String()
	if !p.res.InString[len(p.lines)] {
		s = strings.TrimRight(s, " ")
	}
	p.lines = append(p.lines, s)
	p.cur.Reset()
	p.open = false
}

func (p *printer) blank() {
	p.closeLine()
	p.lines = append(p.lines, "")
}

// w appends text to the current line. It inserts the only spaces the tight format keeps between
// pieces: between two word characters, between '-' and '-' (so "--" never starts a note) and
// between '>' and '=' (a closing '>' before '=' must not read as ">=").
func (p *printer) w(s string) {
	if s == "" {
		return
	}
	str := p.cur.String()
	if n := len(str); n > 0 {
		last, first := str[n-1], s[0]
		if (isWord(last) && isWord(first)) || (last == '-' && first == '-') || (last == '>' && first == '=') {
			p.cur.WriteByte(' ')
		}
	}
	p.cur.WriteString(s)
}

func isWord(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// kw writes a keyword followed by one space.
func (p *printer) kw(k string) {
	p.w(k)
	p.cur.WriteByte(' ')
}

// node prints a line-level node: its notes, then its lines at ind, then its trailing notes.
func (p *printer) node(n ast.Node, ind int, body func()) {
	p.closeLine()
	b := ast.NodeBase(n)
	for _, note := range b.Notes {
		if !note.After {
			p.note(note, ind)
		}
	}
	first := len(p.lines)
	p.openLine(ind)
	body()
	p.closeLine()
	p.res.Lines[n] = Range{first, len(p.lines) - 1}
	for _, note := range b.Notes {
		if note.After {
			p.note(note, ind)
		}
	}
}

// inline prints an inline node and records its place and text (prefix, then what body prints).
func (p *printer) inline(n ast.Node, prefix string, body func()) {
	first, start := len(p.lines), p.cur.Len()
	body()
	var text string
	if len(p.lines) == first {
		text = p.cur.String()[start:]
	} else {
		text = p.lines[first][start:] // a raw block string inside: its first line
	}
	p.res.Inline[n] = Inline{Range{first, len(p.lines)}, prefix + strings.TrimLeft(text, " ")}
}

func (p *printer) note(n ast.Note, ind int) {
	p.openLine(ind)
	p.cur.WriteString(strings.TrimRight(n.Text, " \t\r"))
	p.closeLine()
}

// ---- file and declarations ----

func (p *printer) file(f *ast.File) {
	for _, n := range f.Notes {
		p.note(n, 0)
	}
	prev := ""
	if f.Module != nil {
		p.module(f.Module)
		prev = "module"
	}
	for _, u := range f.Uses {
		if prev == "module" {
			p.blank()
		}
		p.node(u, 0, func() { p.kw("use"); p.w(u.Name) })
		prev = "use"
	}
	for _, d := range f.Decls {
		if prev != "" {
			p.blank()
		}
		p.decl(d)
		prev = "decl"
	}
}

func (p *printer) module(m *ast.Module) {
	p.node(m, 0, func() {
		p.kw("module")
		p.w(m.Name)
		if m.Intent != nil {
			p.intent(m.Intent, 2)
		}
		if n := m.Needs; n != nil {
			p.node(n, 2, func() {
				p.kw("needs")
				if n.None {
					p.w("none")
					return
				}
				for i, e := range n.Effects {
					if i > 0 {
						p.w(",")
					}
					p.w(e.Name)
				}
			})
		}
	})
}

func (p *printer) intent(in *ast.Intent, ind int) {
	p.node(in, ind, func() {
		p.kw("intent")
		p.str(in.Text)
	})
}

func (p *printer) typeParams(ps []string) {
	if len(ps) == 0 {
		return
	}
	p.w("<" + strings.Join(ps, ",") + ">")
}

func (p *printer) decl(d ast.Decl) {
	switch d := d.(type) {
	case *ast.TypeDecl:
		p.node(d, 0, func() {
			p.kw("type")
			p.w(d.Name)
			p.typeParams(d.Params)
			if d.Alias != nil {
				p.w("=")
				p.typ(d.Alias)
				return
			}
			for _, f := range d.Fields {
				p.node(f, 2, func() { p.field(f) })
			}
		})
	case *ast.EnumDecl:
		p.node(d, 0, func() {
			p.kw("enum")
			p.w(d.Name)
			p.typeParams(d.Params)
			if !EnumBlock(d) {
				p.w("=")
				for i, c := range d.Cases {
					if i > 0 {
						p.w("|")
					}
					p.inline(c, "|", func() { p.enumCase(c) })
				}
				return
			}
			for _, c := range d.Cases {
				p.node(c, 2, func() {
					p.w("|")
					p.enumCase(c)
				})
			}
		})
	case *ast.FnDecl:
		p.node(d, 0, func() {
			p.kw("fn")
			p.w(d.Name)
			p.typeParams(d.TParams)
			p.w("(")
			for i, pr := range d.Params {
				if i > 0 {
					p.w(",")
				}
				p.param(pr)
			}
			p.w(")")
			if d.Ret != nil {
				p.w("->")
				p.typIn(d.Ret, d.Effects != nil)
			}
			if d.Effects != nil {
				p.effects(d.Effects)
			}
			if d.Intent != nil {
				p.intent(d.Intent, 2)
			}
			for _, c := range d.Req {
				p.contract(c)
			}
			for _, c := range d.Ens {
				p.contract(c)
			}
			if d.Body != nil {
				p.stmts(d.Body.Stmts, 2)
			}
		})
	case *ast.ExampleDecl:
		p.node(d, 0, func() {
			p.kw("example")
			p.str(d.Name)
			p.stmts(d.Lines, 2)
		})
	case *ast.SpecDecl:
		p.node(d, 0, func() {
			p.kw("spec")
			p.str(d.Name)
			if len(d.Forall) > 0 {
				p.openLine(2)
				p.res.Forall[d] = len(p.lines)
				p.kw("forall")
				for i, pr := range d.Forall {
					if i > 0 {
						p.w(",")
					}
					p.param(pr)
				}
				p.closeLine()
			}
			p.stmts(d.Lines, 2)
		})
	}
}

// EnumBlock reports whether an enum is printed one case per line: when any case has a payload
// (D10), or when a case carries a note (notes must be kept, D7).
func EnumBlock(d *ast.EnumDecl) bool {
	for _, c := range d.Cases {
		if len(c.Fields) > 0 || len(c.Notes) > 0 {
			return true
		}
	}
	return false
}

func (p *printer) field(f *ast.Field) {
	p.w(f.Name)
	p.w(":")
	p.typ(f.Type)
}

func (p *printer) enumCase(c *ast.Case) {
	p.w(c.Name)
	if len(c.Fields) == 0 {
		return
	}
	p.w("(")
	for i, f := range c.Fields {
		if i > 0 {
			p.w(",")
		}
		p.field(f)
	}
	p.w(")")
}

func (p *printer) param(pr *ast.Param) {
	p.w(pr.Name)
	p.w(":")
	p.typ(pr.Type)
}

func (p *printer) contract(c *ast.Contract) {
	p.node(c, 2, func() {
		if c.Ens {
			p.kw("ens")
		} else {
			p.kw("req")
		}
		p.expr(c.Cond)
	})
}

func (p *printer) effects(e *ast.Effects) {
	p.w("!{")
	for i, x := range e.List {
		if i > 0 {
			p.w(",")
		}
		p.w(x.Name)
	}
	p.w("}")
}

// ---- types ----

func (p *printer) typ(t ast.Type) { p.typIn(t, false) }

// unparenType strips grouping parentheses from a type.
func unparenType(t ast.Type) ast.Type {
	for {
		pt, ok := t.(*ast.ParenType)
		if !ok {
			return t
		}
		t = pt.Inner
	}
}

// typIn prints a type without its written parentheses; a function type gets parentheses only
// when effects follow it that are not its own (beforeEffects), since effects after a function
// type always belong to it.
func (p *printer) typIn(t ast.Type, beforeEffects bool) {
	t = unparenType(t)
	if _, ok := t.(*ast.FnType); ok && beforeEffects {
		p.w("(")
		p.typIn(t, false)
		p.w(")")
		return
	}
	switch t := t.(type) {
	case *ast.NamedType:
		if t.Module != "" {
			p.w(t.Module)
			p.w(".")
		}
		p.w(t.Name)
		if len(t.Args) > 0 {
			p.w("<")
			for i, a := range t.Args {
				if i > 0 {
					p.w(",")
				}
				p.typ(a)
			}
			p.w(">")
		}
		if t.Refine != nil {
			p.refinement(t.Refine)
		}
	case *ast.FnType:
		p.w("Fn(")
		for i, a := range t.Params {
			if i > 0 {
				p.w(",")
			}
			p.typ(a)
		}
		p.w(")->")
		if t.Ret != nil {
			p.typIn(t.Ret, t.Effects != nil)
		}
		if t.Effects != nil {
			p.effects(t.Effects)
		}
	}
}

func (p *printer) refinement(r *ast.Refinement) {
	p.w("{")
	for i, pr := range r.Preds {
		if i > 0 {
			p.w(",")
		}
		switch pr.Kind {
		case ast.PredCmp:
			p.w(pr.Op)
			p.expr(pr.Lo)
		case ast.PredRange:
			p.expr(pr.Lo)
			p.w("..")
			p.expr(pr.Hi)
		case ast.PredLenCmp:
			p.w("len")
			p.w(pr.Op)
			p.expr(pr.Lo)
		case ast.PredLenRange:
			p.kw("len")
			p.expr(pr.Lo)
			p.w("..")
			p.expr(pr.Hi)
		case ast.PredRe:
			p.kw("re")
			p.expr(pr.Lo)
		}
	}
	p.w("}")
}

// ---- statements ----

func (p *printer) stmts(ss []ast.Stmt, ind int) {
	for _, s := range ss {
		p.stmt(s, ind)
	}
}

func (p *printer) stmt(s ast.Stmt, ind int) {
	p.node(s, ind, func() {
		switch s := s.(type) {
		case *ast.Let:
			p.binding("let", s.Name, s.Type, s.Value, true)
		case *ast.Var:
			p.binding("var", s.Name, s.Type, s.Value, true)
		case *ast.Given:
			p.binding("given", s.Name, s.Type, s.Value, false)
		case *ast.Assign:
			p.w(s.Name)
			p.w("=")
			p.value(s.Value)
		case *ast.ExprStmt:
			p.value(s.X)
		case *ast.Expect:
			p.kw("expect")
			p.expr(s.Cond)
		case *ast.For:
			p.kw("for")
			p.w(strings.Join(s.Names, ","))
			p.w(" ")
			p.kw("in")
			p.expr(s.Iter)
			p.block(s.Body, ind+2)
		case *ast.While:
			p.kw("while")
			p.expr(s.Cond)
			p.block(s.Body, ind+2)
		case *ast.Select:
			p.w("select")
			for _, a := range s.Arms {
				p.node(a, ind+2, func() {
					if a.Else {
						p.w("else")
					} else {
						p.w(a.Name)
						p.w("=recv(")
						p.expr(a.Chan)
						p.w(")")
					}
					p.w("->")
					p.armBody(a.Value, a.Body, ind+2)
				})
			}
		case *ast.Return:
			p.w("return")
			if s.Value != nil {
				p.w(" ")
				p.value(s.Value)
			}
		case *ast.Break:
			p.w("break")
		case *ast.Continue:
			p.w("continue")
		case *ast.Block:
			p.stmts(s.Stmts, ind)
		}
	})
}

func (p *printer) binding(kw, name string, t ast.Type, v ast.Expr, top bool) {
	p.kw(kw)
	p.w(name)
	if t != nil {
		p.w(":")
		p.typ(t)
	}
	p.w("=")
	if top {
		p.value(v)
	} else {
		p.expr(v)
	}
}

func (p *printer) block(b *ast.Block, ind int) {
	if b == nil {
		return
	}
	p.stmts(b.Stmts, ind)
}

func (p *printer) armBody(v ast.Expr, b *ast.Block, armInd int) {
	if b != nil {
		p.block(b, armInd+2)
		return
	}
	p.expr(v)
}

// PipeStages gives the stages of a pipeline chain x|>f|>g (outermost last) and its head.
func PipeStages(x ast.Expr) (ast.Expr, []*ast.Pipe) {
	var stages []*ast.Pipe
	for {
		x = Unparen(x)
		pp, ok := x.(*ast.Pipe)
		if !ok {
			break
		}
		stages = append(stages, pp)
		x = pp.X
	}
	for i, j := 0, len(stages)-1; i < j; i, j = i+1, j-1 {
		stages[i], stages[j] = stages[j], stages[i]
	}
	return x, stages
}

// value prints a whole statement expression or the whole right side of let, var, an assignment or
// return: a pipeline of three or more stages goes one stage per line at +2 (D6, D10).
func (p *printer) value(x ast.Expr) {
	head, stages := PipeStages(x)
	if len(stages) < 3 {
		p.sub(x, 1)
		return
	}
	base := p.ind
	p.sub(head, levelPipe)
	for _, st := range stages {
		p.openLine(base + 2)
		p.stage(st)
	}
}

func (p *printer) stage(st *ast.Pipe) {
	p.w("|>")
	if st.Module != "" {
		p.w(st.Module)
		p.w(".")
	}
	p.w(st.Func)
	if st.HasCall {
		p.w("(")
		p.list(st.Args)
		p.w(")")
	}
	if st.Try {
		p.w("?")
	}
}

// ---- expressions ----

func (p *printer) list(xs []ast.Expr) {
	for i, x := range xs {
		if i > 0 {
			p.w(",")
		}
		p.sub(x, 1)
	}
}

func (p *printer) qualifier(module ast.Expr) {
	if module != nil {
		p.postfixBase(module, true)
		p.w(".")
	}
}

// Precedence levels of grammar.md section 4.5, loosest first; primaries are levelPrimary.
const (
	levelLambda  = 1 // lambda, inline if, inline match, spawn
	levelOr      = 2
	levelAnd     = 3
	levelNot     = 4
	levelCmp     = 5 // == != < <= > >=, in, is
	levelPipe    = 6
	levelAdd     = 7
	levelMul     = 8
	levelNeg     = 9
	levelPostfix = 10 // call, field, ?
	levelPrimary = 11
)

// Unparen strips the parentheses written around an expression. The formatter never prints them
// as written: it adds exactly the parentheses the precedence rules need.
func Unparen(x ast.Expr) ast.Expr {
	for {
		pp, ok := x.(*ast.Paren)
		if !ok {
			return x
		}
		x = pp.X
	}
}

func level(x ast.Expr) int {
	switch x := x.(type) {
	case *ast.Lambda, *ast.Spawn:
		return levelLambda
	case *ast.If:
		if x.Inline {
			return levelLambda
		}
		return levelPrimary // a block if ends its line; never parenthesized
	case *ast.Match:
		if x.Inline {
			return levelLambda
		}
		return levelPrimary
	case *ast.Binary:
		switch x.Op {
		case "or":
			return levelOr
		case "and":
			return levelAnd
		case "+", "-":
			return levelAdd
		case "*", "/", "%":
			return levelMul
		}
		return levelCmp
	case *ast.Unary:
		if x.Op == "not" {
			return levelNot
		}
		return levelNeg
	case *ast.Is:
		return levelCmp
	case *ast.Pipe:
		return levelPipe
	case *ast.Call, *ast.Selector, *ast.Try:
		return levelPostfix
	}
	return levelPrimary
}

// endsOpen reports whether an expression ends with inline match arms, which would take any "|"
// arm written after it.
func endsOpen(x ast.Expr) bool {
	switch x := Unparen(x).(type) {
	case *ast.Match:
		return x.Inline
	case *ast.Lambda:
		return endsOpen(x.Body)
	case *ast.If:
		return x.Inline && endsOpen(x.ElseX)
	}
	return false
}

// sub prints an expression in a position that the parser reads at precedence min.
func (p *printer) sub(x ast.Expr, min int) { p.subBar(x, min, false) }

// subBar is sub for a position followed by "|" or "," of an inline match, where an expression
// ending with inline arms needs parentheses.
func (p *printer) subBar(x ast.Expr, min int, bar bool) {
	x = Unparen(x)
	if level(x) < min || (bar && endsOpen(x)) {
		p.w("(")
		p.expr(x)
		p.w(")")
		return
	}
	p.expr(x)
}

// postfixBase prints the operand of a call, a field access or a module qualifier. Besides the
// precedence rule, a case without payload needs parentheses there (Red(1) would read as a case
// with payload and Red.x as a qualified name), and so does a field shorthand before a field
// (.a.b would read as one shorthand).
func (p *printer) postfixBase(x ast.Expr, field bool) {
	x = Unparen(x)
	wrap := level(x) < levelPostfix
	switch x := x.(type) {
	case *ast.CaseLit:
		wrap = wrap || !x.HasArgs
	case *ast.Shorthand:
		wrap = wrap || field
	}
	if wrap {
		p.w("(")
		p.expr(x)
		p.w(")")
		return
	}
	p.expr(x)
}

func (p *printer) expr(x ast.Expr) {
	x = Unparen(x)
	switch x := x.(type) {
	case *ast.Ident:
		p.w(x.Name)
	case *ast.BasicLit:
		p.w(x.Raw)
	case *ast.StrLit:
		p.str(x)
	case *ast.Unary:
		if x.Op == "not" {
			p.kw("not")
			p.sub(x.X, levelNot)
		} else {
			p.w(x.Op)
			p.sub(x.X, levelNeg)
		}
	case *ast.Binary:
		lx, ly := operandLevels(x.Op)
		p.sub(x.X, lx)
		switch x.Op {
		case "and", "or", "in":
			p.w(" ")
			p.kw(x.Op)
		default:
			p.w(x.Op)
		}
		p.sub(x.Y, ly)
	case *ast.Is:
		p.sub(x.X, levelPipe)
		p.w(" ")
		p.kw("is")
		if x.Enum != "" {
			p.w(x.Enum)
			p.w(".")
		}
		p.w(x.Case)
	case *ast.Pipe:
		p.sub(x.X, levelPipe)
		p.stage(x)
	case *ast.Call:
		p.postfixBase(x.Fn, false)
		p.w("(")
		p.list(x.Args)
		p.w(")")
	case *ast.Selector:
		p.postfixBase(x.X, true)
		p.w(".")
		p.w(x.Name)
	case *ast.Try:
		p.sub(x.X, levelPostfix)
		p.w("?")
	case *ast.ListLit:
		p.w("[")
		p.list(x.Elems)
		p.w("]")
	case *ast.MapLit:
		p.w("{")
		for i, e := range x.Entries {
			if i > 0 {
				p.w(",")
			}
			p.sub(e.Key, 1)
			p.w(":")
			p.sub(e.Value, 1)
		}
		p.w("}")
	case *ast.Shorthand:
		p.w("." + strings.Join(x.Path, "."))
	case *ast.RecordLit:
		p.qualifier(x.Module)
		p.w(x.Type)
		p.w("{")
		for i, f := range x.Fields {
			if i > 0 {
				p.w(",")
			}
			p.w(f.Name)
			if !IsShorthand(f) {
				p.w(":")
				p.sub(f.Value, 1)
			}
		}
		p.w("}")
	case *ast.Table:
		base := p.ind
		p.qualifier(x.Module)
		p.w(x.Type)
		p.w("[" + strings.Join(x.Cols, ",") + "]")
		for _, r := range x.Rows {
			p.node(r, base+2, func() { p.list(r.Values) })
		}
	case *ast.CaseLit:
		p.qualifier(x.Module)
		if x.Enum != "" {
			p.w(x.Enum)
			p.w(".")
		}
		p.w(x.Name)
		if x.HasArgs {
			p.w("(")
			p.list(x.Args)
			p.w(")")
		}
	case *ast.AllCases:
		p.qualifier(x.Module)
		p.w(x.Enum)
		p.w(".all")
	case *ast.Lambda:
		if len(x.Params) == 1 {
			p.w(x.Params[0])
		} else {
			p.w("(" + strings.Join(x.Params, ",") + ")")
		}
		p.w("=>")
		p.sub(x.Body, 1)
	case *ast.If:
		p.ifExpr(x)
	case *ast.Match:
		p.matchExpr(x)
	case *ast.Spawn:
		p.kw("spawn")
		p.sub(x.Call, levelPostfix)
	}
}

// operandLevels gives the precedence the parser reads the left and right operand of a binary
// operator at (all are left-associative except comparisons, which do not chain).
func operandLevels(op string) (int, int) {
	switch op {
	case "or":
		return levelOr, levelAnd
	case "and":
		return levelAnd, levelNot
	case "+", "-":
		return levelAdd, levelMul
	case "*", "/", "%":
		return levelMul, levelNeg
	}
	return levelPipe, levelPipe
}

// IsShorthand reports whether a record field is written in shorthand form, Report{order}: when
// its value is the variable of the same name.
func IsShorthand(f *ast.FieldInit) bool {
	if f.Value == nil {
		return true
	}
	id, ok := Unparen(f.Value).(*ast.Ident)
	return ok && id.Name == f.Name
}

func (p *printer) ifExpr(x *ast.If) {
	p.kw("if")
	if x.Inline {
		p.sub(x.Cond, 1)
		p.w(" ")
		p.kw("then")
		p.sub(x.ThenX, 1)
		p.w(" ")
		p.kw("else")
		p.sub(x.ElseX, 1)
		return
	}
	base := p.ind
	for i, br := range x.Branches {
		if i == 0 {
			p.sub(br.Cond, 1)
			p.block(br.Body, base+2)
			continue
		}
		p.node(br, base, func() {
			p.kw("else")
			p.kw("if")
			p.sub(br.Cond, 1)
			p.block(br.Body, base+2)
		})
	}
	if x.Else != nil {
		p.node(x.Else, base, func() {
			p.w("else")
			p.block(x.Else, base+2)
		})
	}
}

func (p *printer) matchExpr(x *ast.Match) {
	base := p.ind
	p.kw("match")
	for i, s := range x.Subjects {
		if i > 0 {
			p.w(",")
		}
		p.subBar(s, 1, x.Inline)
	}
	if x.Inline {
		for i, a := range x.Arms {
			p.w("|")
			p.inline(a, "", func() {
				p.armHead(a, true)
				p.subBar(a.Value, 1, i < len(x.Arms)-1)
			})
		}
		return
	}
	for _, a := range x.Arms {
		p.node(a, base+2, func() {
			p.armHead(a, false)
			p.armBody(a.Value, a.Body, base+2)
		})
	}
}

func (p *printer) armHead(a *ast.Arm, inline bool) {
	for i, pt := range a.Patterns {
		if i > 0 {
			p.w(",")
		}
		p.pattern(pt)
	}
	if a.Guard != nil {
		p.w(" ")
		p.kw("if")
		p.subBar(a.Guard, 1, inline)
	}
	p.w("->")
}

func (p *printer) pattern(pt ast.Pattern) {
	switch pt := pt.(type) {
	case *ast.WildPat:
		p.w("_")
	case *ast.BindPat:
		p.w(pt.Name)
	case *ast.LitPat:
		if pt.Neg {
			p.w("-")
		}
		p.expr(pt.Lit)
	case *ast.CasePat:
		if pt.Enum != "" {
			p.w(pt.Enum)
			p.w(".")
		}
		p.w(pt.Name)
		if pt.HasArgs {
			p.w("(")
			for i, a := range pt.Args {
				if i > 0 {
					p.w(",")
				}
				p.pattern(a)
			}
			p.w(")")
		}
	}
}

// str writes a string literal as written, except that interpolated expressions are reprinted in
// canonical form. A raw block string keeps its lines verbatim (its value depends on them).
func (p *printer) str(s *ast.StrLit) {
	raw := strings.ReplaceAll(s.Raw, "\r\n", "\n")
	if s.Kind == ast.StrPlain && raw == s.Raw {
		var b strings.Builder
		last := 0
		ok := true
		for _, part := range s.Parts {
			if part.X == nil {
				continue
			}
			if part.RawStart < last || part.RawEnd > len(raw) || part.RawStart > part.RawEnd {
				ok = false
				break
			}
			b.WriteString(raw[last:part.RawStart])
			text := Expr(part.X)
			if strings.HasPrefix(text, "{") {
				text = "(" + text + ")" // "{{" would read as a literal brace
			}
			b.WriteString(text)
			last = part.RawEnd
		}
		if ok {
			b.WriteString(raw[last:])
			raw = b.String()
		}
	}
	parts := strings.Split(raw, "\n")
	p.w(parts[0])
	for _, line := range parts[1:] {
		p.res.InString[len(p.lines)] = true
		ind := p.ind
		p.closeLine()
		p.cur.Reset()
		p.cur.WriteString(line)
		p.open = true
		p.ind = ind
	}
}

// Expr formats one expression on its own (one line unless it holds a line-ending expression).
func Expr(x ast.Expr) string {
	p := &printer{res: &Result{Lines: map[ast.Node]Range{}, Forall: map[*ast.SpecDecl]int{}, InString: map[int]bool{}, Inline: map[ast.Node]Inline{}}}
	p.openLine(0)
	p.sub(x, 1)
	p.closeLine()
	return strings.Join(p.lines, "\n")
}
