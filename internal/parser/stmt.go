package parser

import (
	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/lexer"
)

// stmt parses one statement, including its end of line.
func (p *Parser) stmt() ast.Stmt {
	start, notes := p.begin()
	t := p.raw()
	switch t.Kind {
	case lexer.LET, lexer.VAR:
		p.next()
		var name string
		if t.Kind == lexer.LET && p.at(lexer.WILD) {
			name = p.next().Text
		} else {
			name = p.expect(lexer.LOWER).Text
		}
		var ty ast.Type
		if p.at(lexer.COLON) {
			p.next()
			ty = p.typ()
		}
		p.expect(lexer.ASSIGN)
		v := p.exprLine(true)
		var s ast.Stmt
		if t.Kind == lexer.LET {
			s = &ast.Let{Base: p.base(start, notes), Name: name, Type: ty, Value: v}
		} else {
			s = &ast.Var{Base: p.base(start, notes), Name: name, Type: ty, Value: v}
		}
		p.endLine()
		return s
	case lexer.IF, lexer.MATCH:
		x := p.exprLine(false)
		s := &ast.ExprStmt{Base: p.base(start, notes), X: x}
		p.endLine()
		return s
	case lexer.SELECT:
		return p.selectStmt(start, notes)
	case lexer.FOR:
		p.next()
		f := &ast.For{}
		f.Names = append(f.Names, p.binder())
		if p.at(lexer.COMMA) {
			p.next()
			f.Names = append(f.Names, p.binder())
		}
		p.expect(lexer.IN)
		f.Iter = p.expr()
		f.Body = p.block()
		f.Base = p.base(start, notes)
		return f
	case lexer.WHILE:
		p.next()
		w := &ast.While{Cond: p.expr()}
		w.Body = p.block()
		w.Base = p.base(start, notes)
		return w
	case lexer.BREAK, lexer.CONTINUE:
		p.next()
		var s ast.Stmt
		if t.Kind == lexer.BREAK {
			s = &ast.Break{Base: p.base(start, notes)}
		} else {
			s = &ast.Continue{Base: p.base(start, notes)}
		}
		p.endLine()
		return s
	case lexer.RETURN:
		p.next()
		r := &ast.Return{}
		if !p.at(lexer.NEWLINE) && !p.at(lexer.DEDENT) && !p.at(lexer.EOF) {
			r.Value = p.exprLine(true)
		}
		r.Base = p.base(start, notes)
		p.endLine()
		return r
	case lexer.ELSE:
		p.fail("E107", t.Pos, "'else' without a matching 'if' block above it", "a statement", `"else"`)
	case lexer.INTENT, lexer.REQ, lexer.ENS:
		p.fail("E107", t.Pos, t.Kind.String()+" lines belong at the top of a function", "a statement", t.Describe())
	case lexer.GIVEN, lexer.EXPECT, lexer.FORALL:
		p.fail("E107", t.Pos, t.Kind.String()+" lines belong in an example or spec", "a statement", t.Describe())
	case lexer.INDENT:
		p.fail("E103", t.Pos, "unexpected indentation", "a statement", "an indented block")
	}
	x := p.exprLine(true)
	if p.at(lexer.ASSIGN) {
		id, ok := x.(*ast.Ident)
		if !ok || id.Name == "result" {
			p.fail("E107", p.tok().Pos, "only a plain name can be assigned to", "end of line", `"="`)
		}
		p.next()
		v := p.exprLine(true)
		s := &ast.Assign{Base: p.base(start, notes), Name: id.Name, Value: v}
		p.endLine()
		return s
	}
	s := &ast.ExprStmt{Base: p.base(start, notes), X: x}
	p.endLine()
	return s
}

func (p *Parser) binder() string {
	if p.at(lexer.WILD) {
		return p.next().Text
	}
	return p.expect(lexer.LOWER).Text
}

func (p *Parser) selectStmt(start diag.Pos, notes []lexer.Note) ast.Stmt {
	p.next()
	s := &ast.Select{}
	p.expectBlockStart()
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			as, anotes := p.begin()
			a := &ast.SelArm{}
			if p.at(lexer.ELSE) {
				p.next()
				a.Else = true
			} else {
				a.Name = p.binder()
				p.expect(lexer.ASSIGN)
				if !p.at(lexer.LOWER) || p.tok().Text != "recv" {
					p.unexpected(`"recv"`)
				}
				p.next()
				p.expect(lexer.LPAREN)
				a.Chan = p.expr()
				p.expect(lexer.RPAREN)
			}
			p.expect(lexer.ARROW)
			a.Value, a.Body = p.armBody()
			a.Base = p.base(as, anotes)
			s.Arms = append(s.Arms, a)
		})
	}
	var last ast.Node
	if len(s.Arms) > 0 {
		last = s.Arms[len(s.Arms)-1]
	} else {
		p.report("E107", p.raw().Pos, "a select needs at least one arm", "an arm", p.raw().Describe())
	}
	p.closeBlock(last)
	s.Base = p.base(start, notes)
	return s
}

// armBody parses what follows "->" in a block arm: an expression to the end of the line, or an
// indented block.
func (p *Parser) armBody() (ast.Expr, *ast.Block) {
	if p.at(lexer.NEWLINE) {
		return nil, p.block()
	}
	v := p.exprLine(true)
	p.endLine()
	return v, nil
}
