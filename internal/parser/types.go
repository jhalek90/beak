package parser

import (
	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/lexer"
)

// typ parses a type (grammar section 4.1).
func (p *Parser) typ() ast.Type {
	p.enter()
	defer p.leave()
	start := p.tok().Pos
	switch p.kind() {
	case lexer.LPAREN:
		p.next()
		inner := p.typ()
		p.expect(lexer.RPAREN)
		t := &ast.ParenType{Inner: inner}
		t.Sp = p.span(start)
		return t
	case lexer.UPPER:
		if p.tok().Text == "Fn" && p.peek(1) == lexer.LPAREN {
			p.next()
			p.next()
			t := &ast.FnType{}
			if !p.at(lexer.RPAREN) {
				t.Params = append(t.Params, p.typ())
				for p.at(lexer.COMMA) {
					p.next()
					t.Params = append(t.Params, p.typ())
				}
			}
			p.expect(lexer.RPAREN)
			p.expect(lexer.ARROW)
			t.Ret = p.typ()
			if p.at(lexer.BANGBRACE) {
				t.Effects = p.effects()
			}
			t.Sp = p.span(start)
			return t
		}
	case lexer.LOWER:
	default:
		p.unexpected("a type")
	}
	t := &ast.NamedType{}
	if p.at(lexer.LOWER) {
		t.Module = p.next().Text
		p.expect(lexer.DOT)
	}
	t.Name = p.expect(lexer.UPPER).Text
	if p.at(lexer.LT) {
		p.next()
		t.Args = append(t.Args, p.typ())
		for p.at(lexer.COMMA) {
			p.next()
			t.Args = append(t.Args, p.typ())
		}
		p.closeAngle()
	}
	if p.at(lexer.LBRACE) {
		t.Refine = p.refinement()
	}
	t.Sp = p.span(start)
	return t
}

func isCmp(k lexer.Kind) bool {
	switch k {
	case lexer.EQ, lexer.NE, lexer.LT, lexer.LE, lexer.GT, lexer.GE:
		return true
	}
	return false
}

func (p *Parser) refinement() *ast.Refinement {
	start := p.tok().Pos
	p.expect(lexer.LBRACE)
	r := &ast.Refinement{}
	for {
		r.Preds = append(r.Preds, p.pred())
		if !p.at(lexer.COMMA) {
			break
		}
		p.next()
	}
	p.expect(lexer.RBRACE)
	r.Sp = p.span(start)
	return r
}

func (p *Parser) pred() *ast.Pred {
	start := p.tok().Pos
	pr := &ast.Pred{}
	switch {
	case isCmp(p.kind()):
		pr.Kind = ast.PredCmp
		pr.Op = p.next().Kind.String()
		pr.Lo = p.literal()
	case p.at(lexer.LOWER) && p.tok().Text == "len":
		p.next()
		if isCmp(p.kind()) {
			pr.Kind = ast.PredLenCmp
			pr.Op = p.next().Kind.String()
			pr.Lo = p.intLit()
		} else {
			pr.Kind = ast.PredLenRange
			pr.Lo = p.intLit()
			p.expect(lexer.DOTDOT)
			pr.Hi = p.intLit()
		}
	case p.at(lexer.LOWER) && p.tok().Text == "re":
		p.next()
		pr.Kind = ast.PredRe
		if !p.at(lexer.RAW) && !p.at(lexer.STRING) {
			p.unexpected("a pattern string (r\"...\")")
		}
		pr.Lo = p.strLit(false, "a refinement")
	default:
		pr.Kind = ast.PredRange
		pr.Lo = p.literal()
		p.expect(lexer.DOTDOT)
		pr.Hi = p.literal()
	}
	pr.Sp = p.span(start)
	return pr
}

func (p *Parser) intLit() ast.Expr {
	if !p.at(lexer.INT) {
		p.unexpected("an Int literal")
	}
	return p.numLit(false)
}

// literal parses a refinement literal: [-]number, string, raw string, true or false.
func (p *Parser) literal() ast.Expr {
	start := p.tok().Pos
	switch p.kind() {
	case lexer.MINUS:
		p.next()
		if !isNumber(p.kind()) {
			p.unexpected("a number")
		}
		u := &ast.Unary{Op: "-", X: p.numLit(true)}
		u.Sp = p.span(start)
		return u
	case lexer.INT, lexer.BIG, lexer.FLOAT, lexer.DEC:
		return p.numLit(false)
	case lexer.STRING, lexer.RAW:
		return p.strLit(false, "a literal")
	case lexer.TRUE, lexer.FALSE:
		t := p.next()
		l := &ast.BasicLit{Kind: ast.LitBool, Raw: t.Text}
		l.Sp = p.span(start)
		return l
	}
	p.unexpected("a literal")
	return nil
}

func isNumber(k lexer.Kind) bool {
	return k == lexer.INT || k == lexer.BIG || k == lexer.FLOAT || k == lexer.DEC
}
