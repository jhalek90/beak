// Package parser is a hand-written recursive-descent parser for Beak (docs/grammar.md), with
// precedence climbing for expressions.
//
// It recovers at line items (statements, fields, cases, arms, rows) and at top-level
// definitions, so one run reports many errors (at most diag.MaxErrors). It never panics on bad
// input: internal bailouts are recovered, and any other panic becomes an E901 diagnostic.
package parser

import (
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/lexer"
)

type (
	bailout struct{} // abandon the current line item or definition
	stopAll struct{} // the error cap is reached
)

// Parser holds the state for one file.
type Parser struct {
	src       string
	toks      []lexer.Token
	pos       int
	diags     *diag.List
	lineEnded bool         // a line-ending expression consumed the end of its line
	pending   []lexer.Note // notes passed inside a node, waiting for the next line-level node
	prevEnd   int          // end offset of the last real token consumed
	lastDecl  ast.Node
	virtual   lexer.Token // the virtual NEWLINE given by tok after a line-ending expression
	depth     int         // nesting depth of expressions, types, patterns and blocks
}

// maxDepth bounds recursion so that deeply nested input cannot overflow the stack.
const maxDepth = 500

// enter counts one level of nesting; call leave when done.
func (p *Parser) enter() {
	p.depth++
	if p.depth > maxDepth {
		p.depth = 0
		p.report("E107", p.tok().Pos, "nesting is too deep (more than 500 levels)", "", "")
		panic(stopAll{})
	}
}

func (p *Parser) leave() { p.depth-- }

// ParseFile parses one file. file is the path used in diagnostics. The tree is never nil, but
// parts of it may be missing when there are errors.
func ParseFile(file, src string) (*ast.File, *diag.List) {
	dl := &diag.List{File: file}
	return Parse(src, dl), dl
}

// Parse parses src and reports problems to dl.
func Parse(src string, dl *diag.List) (f *ast.File) {
	f = &ast.File{}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(stopAll); ok {
				return
			}
			dl.Add(diag.Diagnostic{Code: "E901", Msg: fmt.Sprintf("internal error: %v", r)})
			if debugPanics {
				fmt.Printf("%s\n", debug.Stack())
			}
		}
	}()
	toks := lexer.Lex(src, dl)
	p := &Parser{src: src, toks: toks, diags: dl}
	defer dl.Sort()
	p.file(f)
	return f
}

var debugPanics = false

// ---- token access ----

func (p *Parser) raw() *lexer.Token { return &p.toks[p.pos] }

// tok gives the current token; after a line-ending expression it is a virtual NEWLINE.
func (p *Parser) tok() *lexer.Token {
	if p.lineEnded {
		p.virtual = lexer.Token{Kind: lexer.NEWLINE, Pos: p.raw().Pos, End: p.raw().Pos.Off}
		return &p.virtual
	}
	return &p.toks[p.pos]
}

func (p *Parser) kind() lexer.Kind {
	if p.lineEnded {
		return lexer.NEWLINE
	}
	return p.toks[p.pos].Kind
}

func (p *Parser) peek(n int) lexer.Kind {
	i := p.pos + n
	if i >= len(p.toks) {
		return lexer.EOF
	}
	return p.toks[i].Kind
}

func (p *Parser) at(k lexer.Kind) bool { return p.kind() == k }

// next consumes the current token. Notes on it that no node claimed move to pending.
func (p *Parser) next() lexer.Token {
	if p.lineEnded {
		t := *p.tok()
		p.lineEnded = false
		return t
	}
	t := p.toks[p.pos]
	if len(t.Notes) > 0 {
		for _, n := range t.Notes {
			n.After = false
			p.pending = append(p.pending, n)
		}
		p.toks[p.pos].Notes = nil
	}
	switch t.Kind {
	case lexer.NEWLINE, lexer.INDENT, lexer.DEDENT:
	case lexer.EOF:
		return t
	default:
		p.prevEnd = t.End
	}
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

// begin starts a line-level node: it gives the start position and claims pending notes and the
// notes on the current token.
func (p *Parser) begin() (diag.Pos, []lexer.Note) {
	notes := p.pending
	p.pending = nil
	if !p.lineEnded {
		t := p.raw()
		if len(t.Notes) > 0 {
			notes = append(notes, t.Notes...)
			t.Notes = nil
		}
	}
	return p.tok().Pos, notes
}

func (p *Parser) span(start diag.Pos) ast.Span {
	end := p.prevEnd
	if end < start.Off {
		end = start.Off
	}
	return ast.Span{Start: start, End: end}
}

func (p *Parser) base(start diag.Pos, notes []lexer.Note) ast.Base {
	return ast.Base{Sp: p.span(start), Notes: notes}
}

// ---- errors ----

func (p *Parser) report(code string, pos diag.Pos, msg, expected, got string) {
	expected, got = plain(expected), plain(got)
	p.diags.Add(diag.Diagnostic{Code: code, Pos: pos, Msg: msg, Expected: expected, Got: got})
	if p.diags.Full() {
		panic(stopAll{})
	}
}

// plain removes the quotes around a single quoted token: "else" becomes else (expected and got
// are Beak text).
func plain(s string) string {
	if len(s) >= 3 && s[0] == '"' && s[len(s)-1] == '"' && !strings.ContainsAny(s[1:len(s)-1], "\" ") {
		return s[1 : len(s)-1]
	}
	return s
}

// fail reports an error and abandons the current line item.
func (p *Parser) fail(code string, pos diag.Pos, msg, expected, got string) {
	p.report(code, pos, msg, expected, got)
	panic(bailout{})
}

// unexpected fails at the current token.
func (p *Parser) unexpected(expected string) {
	t := p.tok()
	msg := "unexpected " + t.Describe()
	if expected != "" {
		msg = "expected " + expected + ", got " + t.Describe()
	}
	p.fail("E107", t.Pos, msg, expected, t.Describe())
}

func (p *Parser) expect(k lexer.Kind) lexer.Token {
	if p.kind() != k {
		p.unexpected(describeKind(k))
	}
	return p.next()
}

func describeKind(k lexer.Kind) string {
	switch k {
	case lexer.LOWER:
		return "a lower-case name"
	case lexer.UPPER:
		return "an UpperCase name"
	case lexer.NEWLINE:
		return "end of line"
	case lexer.INDENT:
		return "an indented block"
	case lexer.DEDENT:
		return "end of block"
	case lexer.EOF:
		return "end of file"
	case lexer.STRING:
		return "a string"
	case lexer.INT:
		return "an Int literal"
	}
	return k.String()
}

// endLine consumes the NEWLINE that ends a line (or accepts that a line-ending expression already
// did).
func (p *Parser) endLine() {
	if p.lineEnded {
		p.lineEnded = false
		return
	}
	switch p.raw().Kind {
	case lexer.NEWLINE:
		p.next()
	case lexer.EOF, lexer.DEDENT:
	default:
		p.unexpected("end of line")
	}
}

// ---- recovery ----

// item runs f as one line item; on a syntax error it skips to the end of the line (and of any
// block that belongs to it).
func (p *Parser) item(f func()) {
	start := p.pos
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(bailout); !ok {
				panic(r)
			}
			p.syncLine(start)
		}
	}()
	f()
}

func (p *Parser) syncLine(start int) {
	p.lineEnded = false
	depth := 0
	for {
		switch p.raw().Kind {
		case lexer.EOF:
			return
		case lexer.INDENT:
			depth++
		case lexer.DEDENT:
			if depth == 0 {
				if p.pos == start {
					p.next()
				}
				return
			}
			depth--
			if depth == 0 {
				p.next()
				return
			}
		case lexer.NEWLINE:
			if depth == 0 {
				p.next()
				if p.raw().Kind != lexer.INDENT {
					return
				}
				continue
			}
		}
		p.next()
	}
}

func isDeclStart(k lexer.Kind) bool {
	switch k {
	case lexer.TYPE, lexer.ENUM, lexer.FN, lexer.EXAMPLE, lexer.SPEC, lexer.USE:
		return true
	}
	return false
}

// top runs f as one top-level definition; on a syntax error it skips to the next definition that
// starts in column 1.
func (p *Parser) top(f func()) {
	start := p.pos
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(bailout); !ok {
				panic(r)
			}
			p.lineEnded = false
			if p.pos == start {
				p.next()
			}
			for p.raw().Kind != lexer.EOF {
				t := p.raw()
				if (isDeclStart(t.Kind) || t.Kind == lexer.MODULE) && t.Pos.Col == 1 {
					break
				}
				p.next()
			}
		}
	}()
	f()
}

// ---- blocks ----

// block parses NEWLINE INDENT stmt {stmt} DEDENT.
func (p *Parser) block() *ast.Block {
	p.enter()
	defer p.leave()
	start := p.tok().Pos
	p.expectBlockStart()
	b := &ast.Block{}
	b.Sp.Start = p.raw().Pos
	errsBefore := p.diags.Errors()
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			if s := p.stmt(); s != nil {
				b.Stmts = append(b.Stmts, s)
			}
		})
	}
	if len(b.Stmts) == 0 && p.diags.Errors() == errsBefore {
		p.report("E107", p.raw().Pos, "empty block", "a statement", p.raw().Describe())
	}
	p.closeBlock(lastStmt(b.Stmts))
	b.Sp = p.span(start)
	return b
}

func lastStmt(ss []ast.Stmt) ast.Node {
	if len(ss) == 0 {
		return nil
	}
	return ss[len(ss)-1]
}

// expectBlockStart consumes NEWLINE INDENT.
func (p *Parser) expectBlockStart() {
	if p.lineEnded {
		p.unexpected("an indented block")
	}
	if p.raw().Kind != lexer.NEWLINE {
		p.unexpected("end of line")
	}
	p.next()
	if p.raw().Kind != lexer.INDENT {
		p.fail("E107", p.raw().Pos, "expected an indented block", "an indented block", p.raw().Describe())
	}
	p.next()
}

// closeBlock consumes the DEDENT of a block and attaches its notes to the block's last node.
func (p *Parser) closeBlock(last ast.Node) {
	t := p.raw()
	if t.Kind == lexer.EOF {
		return
	}
	if t.Kind != lexer.DEDENT {
		p.unexpected("end of block")
	}
	if len(t.Notes) > 0 && last != nil {
		b := ast.NodeBase(last)
		b.Notes = append(b.Notes, t.Notes...)
		t.Notes = nil
	}
	p.next()
}

// ---- file ----

func (p *Parser) file(f *ast.File) {
	f.Sp.Start = p.raw().Pos
	if p.raw().Kind == lexer.MODULE {
		p.top(func() { f.Module = p.module() })
	} else {
		p.report("E107", p.raw().Pos, "a file starts with its module header", `"module"`, p.raw().Describe())
	}
	for p.raw().Kind != lexer.EOF {
		k := p.raw().Kind
		p.top(func() {
			switch k {
			case lexer.USE:
				if len(f.Decls) > 0 {
					p.report("E107", p.raw().Pos, "use lines go before the definitions", "", "")
				}
				f.Uses = append(f.Uses, p.use())
			case lexer.MODULE:
				p.fail("E107", p.raw().Pos, "a file holds one module", "a definition", `"module"`)
			default:
				d := p.decl()
				f.Decls = append(f.Decls, d)
				p.lastDecl = d
			}
		})
	}
	eof := p.raw()
	notes := append(p.pending, eof.Notes...)
	if len(notes) > 0 {
		for i := range notes {
			notes[i].After = true
		}
		var last ast.Node
		if p.lastDecl != nil {
			last = p.lastDecl
		} else if len(f.Uses) > 0 {
			last = f.Uses[len(f.Uses)-1]
		} else if f.Module != nil {
			last = f.Module
		}
		if last == nil {
			f.Notes = append(f.Notes, notes...)
		} else {
			b := ast.NodeBase(last)
			b.Notes = append(b.Notes, notes...)
		}
	}
	f.Sp.End = len(p.src)
}

func (p *Parser) module() *ast.Module {
	start, notes := p.begin()
	p.next()
	m := &ast.Module{Name: p.expect(lexer.LOWER).Text}
	p.expectBlockStart()
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			switch p.raw().Kind {
			case lexer.INTENT:
				if m.Intent != nil || m.Needs != nil {
					p.report("E107", p.raw().Pos, "the module has one intent line, first", "", "")
				}
				m.Intent = p.intent()
			case lexer.NEEDS:
				if m.Needs != nil {
					p.report("E107", p.raw().Pos, "the module has at most one needs line", "", "")
				}
				m.Needs = p.needs()
			default:
				p.unexpected(`"intent" or "needs"`)
			}
		})
	}
	var last ast.Node
	if m.Needs != nil {
		last = m.Needs
	} else if m.Intent != nil {
		last = m.Intent
	}
	p.closeBlock(last)
	if m.Intent == nil {
		p.report("E107", start, "the module header needs an intent line", `"intent"`, "")
	}
	m.Base = p.base(start, notes)
	return m
}

func (p *Parser) intent() *ast.Intent {
	start, notes := p.begin()
	p.next()
	if p.kind() != lexer.STRING {
		p.unexpected("a plain string")
	}
	s := p.strLit(false, "an intent")
	in := &ast.Intent{Text: s}
	in.Base = p.base(start, notes)
	p.endLine()
	return in
}

func (p *Parser) needs() *ast.Needs {
	start, notes := p.begin()
	p.next()
	n := &ast.Needs{}
	if p.at(lexer.LOWER) && p.tok().Text == "none" {
		p.next()
		n.None = true
	} else {
		n.Effects = append(n.Effects, p.effect())
		for p.at(lexer.COMMA) {
			p.next()
			n.Effects = append(n.Effects, p.effect())
		}
	}
	n.Base = p.base(start, notes)
	p.endLine()
	return n
}

func (p *Parser) effect() *ast.Effect {
	start := p.tok().Pos
	name := p.expect(lexer.LOWER).Text
	if p.at(lexer.DOT) {
		p.next()
		name += "." + p.expect(lexer.LOWER).Text
	}
	e := &ast.Effect{Name: name}
	e.Sp = p.span(start)
	return e
}

func (p *Parser) use() *ast.Use {
	start, notes := p.begin()
	p.next()
	u := &ast.Use{Name: p.expect(lexer.LOWER).Text}
	u.Base = p.base(start, notes)
	p.endLine()
	return u
}

func (p *Parser) decl() ast.Decl {
	switch p.raw().Kind {
	case lexer.TYPE:
		return p.typeDecl()
	case lexer.ENUM:
		return p.enumDecl()
	case lexer.FN:
		return p.fnDecl()
	case lexer.EXAMPLE:
		return p.exampleDecl()
	case lexer.SPEC:
		return p.specDecl()
	}
	p.unexpected(`a definition ("type", "enum", "fn", "example" or "spec")`)
	return nil
}

// typeParams parses <A,B>.
func (p *Parser) typeParams() []string {
	if !p.at(lexer.LT) {
		return nil
	}
	p.next()
	var ps []string
	ps = append(ps, p.expect(lexer.UPPER).Text)
	for p.at(lexer.COMMA) {
		p.next()
		ps = append(ps, p.expect(lexer.UPPER).Text)
	}
	p.closeAngle()
	return ps
}

// closeAngle consumes the '>' that closes a <...> list, splitting '>=' into '>' and '=' (grammar
// section 2.4).
func (p *Parser) closeAngle() {
	t := p.raw()
	if !p.lineEnded && t.Kind == lexer.GE {
		p.prevEnd = t.Pos.Off + 1
		t.Kind = lexer.ASSIGN
		t.Pos.Off++
		t.Pos.Col++
		t.Text = t.Text[1:]
		return
	}
	p.expect(lexer.GT)
}

func (p *Parser) typeDecl() *ast.TypeDecl {
	start, notes := p.begin()
	p.next()
	d := &ast.TypeDecl{Name: p.expect(lexer.UPPER).Text}
	d.Params = p.typeParams()
	if p.at(lexer.ASSIGN) {
		p.next()
		d.Alias = p.typ()
		d.Base = p.base(start, notes)
		p.endLine()
		return d
	}
	p.expectBlockStart()
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			fs, fnotes := p.begin()
			f := &ast.Field{Name: p.expect(lexer.LOWER).Text}
			p.expect(lexer.COLON)
			f.Type = p.typ()
			f.Base = p.base(fs, fnotes)
			p.endLine()
			d.Fields = append(d.Fields, f)
		})
	}
	var last ast.Node
	if len(d.Fields) > 0 {
		last = d.Fields[len(d.Fields)-1]
	}
	p.closeBlock(last)
	d.Base = p.base(start, notes)
	return d
}

func (p *Parser) enumDecl() *ast.EnumDecl {
	start, notes := p.begin()
	p.next()
	d := &ast.EnumDecl{Name: p.expect(lexer.UPPER).Text}
	d.Params = p.typeParams()
	if p.at(lexer.ASSIGN) {
		p.next()
		d.Cases = append(d.Cases, p.enumCase())
		for p.at(lexer.BAR) {
			p.next()
			d.Cases = append(d.Cases, p.enumCase())
		}
		d.Base = p.base(start, notes)
		p.endLine()
		return d
	}
	d.Block = true
	p.expectBlockStart()
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			cs, cnotes := p.begin()
			p.expect(lexer.BAR)
			c := p.enumCase()
			c.Base = p.base(cs, append(cnotes, c.Notes...))
			p.endLine()
			d.Cases = append(d.Cases, c)
		})
	}
	var last ast.Node
	if len(d.Cases) > 0 {
		last = d.Cases[len(d.Cases)-1]
	}
	p.closeBlock(last)
	d.Base = p.base(start, notes)
	return d
}

func (p *Parser) enumCase() *ast.Case {
	start := p.tok().Pos
	c := &ast.Case{Name: p.expect(lexer.UPPER).Text}
	if p.at(lexer.LPAREN) {
		p.next()
		for {
			fs := p.tok().Pos
			f := &ast.Field{Name: p.expect(lexer.LOWER).Text}
			p.expect(lexer.COLON)
			f.Type = p.typ()
			f.Sp = p.span(fs)
			c.Fields = append(c.Fields, f)
			if !p.at(lexer.COMMA) {
				break
			}
			p.next()
		}
		p.expect(lexer.RPAREN)
	}
	c.Sp = p.span(start)
	return c
}

func (p *Parser) param() *ast.Param {
	start := p.tok().Pos
	pr := &ast.Param{Name: p.expect(lexer.LOWER).Text}
	p.expect(lexer.COLON)
	pr.Type = p.typ()
	pr.Sp = p.span(start)
	return pr
}

func (p *Parser) fnDecl() *ast.FnDecl {
	start, notes := p.begin()
	p.next()
	d := &ast.FnDecl{Name: p.expect(lexer.LOWER).Text}
	d.TParams = p.typeParams()
	p.expect(lexer.LPAREN)
	if !p.at(lexer.RPAREN) {
		d.Params = append(d.Params, p.param())
		for p.at(lexer.COMMA) {
			p.next()
			d.Params = append(d.Params, p.param())
		}
	}
	p.expect(lexer.RPAREN)
	if p.at(lexer.ARROW) {
		p.next()
		d.Ret = p.typ()
	}
	if p.at(lexer.BANGBRACE) {
		d.Effects = p.effects()
	}
	bodyStart := p.tok().Pos
	errsBefore := p.diags.Errors()
	p.expectBlockStart()
	body := &ast.Block{}
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			t := p.raw()
			switch t.Kind {
			case lexer.INTENT:
				if d.Intent != nil || len(d.Req)+len(d.Ens)+len(body.Stmts) > 0 {
					p.report("E107", t.Pos, "intent comes first in a function, once", "", "")
				}
				d.Intent = p.intent()
			case lexer.REQ, lexer.ENS:
				if len(body.Stmts) > 0 || (t.Kind == lexer.REQ && len(d.Ens) > 0) {
					p.report("E107", t.Pos, "req lines come before ens lines, and both before the body", "", "")
				}
				cs, cnotes := p.begin()
				p.next()
				c := &ast.Contract{Ens: t.Kind == lexer.ENS, Cond: p.expr()}
				c.Base = p.base(cs, cnotes)
				p.endLine()
				if c.Ens {
					d.Ens = append(d.Ens, c)
				} else {
					d.Req = append(d.Req, c)
				}
			default:
				if s := p.stmt(); s != nil {
					body.Stmts = append(body.Stmts, s)
				}
			}
		})
	}
	if len(body.Stmts) == 0 && p.diags.Errors() == errsBefore {
		p.report("E107", p.raw().Pos, "a function needs a body", "a statement", p.raw().Describe())
	}
	var last ast.Node = lastStmt(body.Stmts)
	if last == nil {
		if n := len(d.Ens); n > 0 {
			last = d.Ens[n-1]
		} else if n := len(d.Req); n > 0 {
			last = d.Req[n-1]
		} else if d.Intent != nil {
			last = d.Intent
		}
	}
	p.closeBlock(last)
	body.Sp = p.span(bodyStart)
	d.Body = body
	d.Base = p.base(start, notes)
	return d
}

func (p *Parser) effects() *ast.Effects {
	start := p.tok().Pos
	p.expect(lexer.BANGBRACE)
	e := &ast.Effects{}
	e.List = append(e.List, p.effect())
	for p.at(lexer.COMMA) {
		p.next()
		e.List = append(e.List, p.effect())
	}
	p.expect(lexer.RBRACE)
	e.Sp = p.span(start)
	return e
}

func (p *Parser) exampleDecl() *ast.ExampleDecl {
	start, notes := p.begin()
	p.next()
	if !p.at(lexer.STRING) {
		p.unexpected("the example's name as a string")
	}
	d := &ast.ExampleDecl{Name: p.strLit(false, "an example name")}
	d.Lines = p.testLines(false)
	d.Base = p.base(start, notes)
	return d
}

func (p *Parser) specDecl() *ast.SpecDecl {
	start, notes := p.begin()
	p.next()
	if !p.at(lexer.STRING) {
		p.unexpected("the spec's name as a string")
	}
	d := &ast.SpecDecl{Name: p.strLit(false, "a spec name")}
	p.expectBlockStart()
	if p.raw().Kind == lexer.FORALL {
		p.item(func() {
			p.next()
			d.Forall = append(d.Forall, p.param())
			for p.at(lexer.COMMA) {
				p.next()
				d.Forall = append(d.Forall, p.param())
			}
			p.endLine()
		})
	} else {
		p.report("E107", p.raw().Pos, "a spec starts with a forall line", `"forall"`, p.raw().Describe())
	}
	d.Lines = p.testBody(true)
	d.Base = p.base(start, notes)
	return d
}

// testLines parses the indented given/expect block of an example.
func (p *Parser) testLines(spec bool) []ast.Stmt {
	p.expectBlockStart()
	return p.testBody(spec)
}

func (p *Parser) testBody(spec bool) []ast.Stmt {
	var lines []ast.Stmt
	expects := 0
	errsBefore := p.diags.Errors()
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			t := p.raw()
			switch t.Kind {
			case lexer.GIVEN:
				if spec && expects > 0 {
					p.report("E107", t.Pos, "in a spec, given lines come before the expect lines", "", "")
				}
				start, notes := p.begin()
				p.next()
				g := &ast.Given{Name: p.expect(lexer.LOWER).Text}
				if p.at(lexer.COLON) {
					p.next()
					g.Type = p.typ()
				}
				p.expect(lexer.ASSIGN)
				g.Value = p.exprLine(true)
				g.Base = p.base(start, notes)
				p.endLine()
				lines = append(lines, g)
			case lexer.EXPECT:
				start, notes := p.begin()
				p.next()
				e := &ast.Expect{Cond: p.exprLine(true)}
				e.Base = p.base(start, notes)
				p.endLine()
				expects++
				lines = append(lines, e)
			case lexer.FORALL:
				p.fail("E107", t.Pos, "forall is the first line of a spec, once", "", "")
			default:
				p.unexpected(`"given" or "expect"`)
			}
		})
	}
	if expects == 0 && p.diags.Errors() == errsBefore {
		p.report("E107", p.raw().Pos, "an example or spec needs at least one expect line", `"expect"`, p.raw().Describe())
	}
	p.closeBlock(lastStmt(lines))
	return lines
}
