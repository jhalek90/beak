package parser

import (
	"strconv"
	"strings"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/diag"
	"github.com/jhalek90/beak/internal/lexer"
)

// exprLine parses expr | block_if | block_match. value is true where the expression is a value
// (an if then needs an else).
func (p *Parser) exprLine(value bool) ast.Expr {
	switch p.kind() {
	case lexer.IF:
		mode := ifStmt
		if value {
			mode = ifValue
		}
		return p.ifExpr(mode)
	case lexer.MATCH:
		return p.matchExpr(true)
	}
	return p.expr()
}

type ifMode uint8

const (
	ifInline ifMode = iota // only the inline form fits here
	ifStmt                 // statement: else is optional
	ifValue                // a value: else is required
)

func (p *Parser) ifExpr(mode ifMode) ast.Expr {
	start := p.tok().Pos
	p.next()
	cond := p.expr()
	if p.at(lexer.THEN) {
		p.next()
		x := &ast.If{Inline: true, Cond: cond, ThenX: p.expr()}
		p.expect(lexer.ELSE)
		x.ElseX = p.expr()
		x.Sp = p.span(start)
		return x
	}
	if mode == ifInline {
		if p.at(lexer.NEWLINE) {
			p.fail("E109", start, "a block 'if' must be the last thing on its line and outside brackets; use 'if c then a else b' here", `"then"`, "end of line")
		}
		p.unexpected(`"then"`)
	}
	x := &ast.If{}
	br := &ast.IfBranch{Cond: cond}
	br.Body = p.block()
	br.Sp = p.span(start)
	x.Branches = append(x.Branches, br)
	for p.raw().Kind == lexer.ELSE {
		es, enotes := p.begin()
		p.next()
		if p.at(lexer.IF) {
			p.next()
			b := &ast.IfBranch{Cond: p.expr()}
			b.Body = p.block()
			b.Base = p.base(es, enotes)
			x.Branches = append(x.Branches, b)
			continue
		}
		x.Else = p.block()
		x.Else.Notes = append(enotes, x.Else.Notes...)
		break
	}
	if x.Else == nil && mode == ifValue {
		p.report("E202", start, "an 'if' used as a value needs an 'else' block", `"else"`, "")
	}
	x.Sp = p.span(start)
	p.lineEnded = true
	return x
}

func (p *Parser) matchExpr(lineOK bool) ast.Expr {
	start := p.tok().Pos
	p.next()
	m := &ast.Match{}
	m.Subjects = append(m.Subjects, p.expr())
	for p.at(lexer.COMMA) {
		p.next()
		m.Subjects = append(m.Subjects, p.expr())
	}
	if p.at(lexer.BAR) {
		m.Inline = true
		for p.at(lexer.BAR) {
			as := p.tok().Pos
			p.next()
			a := &ast.Arm{}
			p.armHead(a)
			a.Value = p.expr()
			a.Sp = p.span(as)
			m.Arms = append(m.Arms, a)
		}
		m.Sp = p.span(start)
		return m
	}
	if !p.at(lexer.NEWLINE) {
		if !lineOK && p.tok().Pos.Line > start.Line {
			p.fail("E109", start, "a block 'match' cannot sit inside brackets; use inline arms 'match x|A->1|B->2' here", "|", p.tok().Describe())
		}
		p.unexpected(`"|" (inline arms) or end of line (block arms)`)
	}
	if !lineOK {
		p.fail("E109", start, "a block 'match' must be the last thing on its line and outside brackets; use inline arms 'match x|A->1|B->2' here", `"|"`, "end of line")
	}
	p.expectBlockStart()
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			as, anotes := p.begin()
			a := &ast.Arm{}
			p.armHead(a)
			a.Value, a.Body = p.armBody()
			a.Base = p.base(as, anotes)
			m.Arms = append(m.Arms, a)
		})
	}
	var last ast.Node
	if len(m.Arms) > 0 {
		last = m.Arms[len(m.Arms)-1]
	} else {
		p.report("E107", p.raw().Pos, "a match needs at least one arm", "an arm", p.raw().Describe())
	}
	p.closeBlock(last)
	m.Sp = p.span(start)
	p.lineEnded = true
	return m
}

// armHead parses patterns [if guard] "->".
func (p *Parser) armHead(a *ast.Arm) {
	a.Patterns = append(a.Patterns, p.pattern())
	for p.at(lexer.COMMA) {
		p.next()
		a.Patterns = append(a.Patterns, p.pattern())
	}
	if p.at(lexer.IF) {
		p.next()
		a.Guard = p.expr()
	}
	p.expect(lexer.ARROW)
}

func (p *Parser) pattern() ast.Pattern {
	p.enter()
	defer p.leave()
	start := p.tok().Pos
	switch p.kind() {
	case lexer.WILD:
		p.next()
		w := &ast.WildPat{}
		w.Sp = p.span(start)
		return w
	case lexer.LOWER:
		b := &ast.BindPat{Name: p.next().Text}
		b.Sp = p.span(start)
		return b
	case lexer.MINUS, lexer.INT, lexer.BIG, lexer.FLOAT, lexer.DEC, lexer.STRING, lexer.RAW, lexer.TRUE, lexer.FALSE:
		l := &ast.LitPat{}
		lit := p.literal()
		if u, ok := lit.(*ast.Unary); ok {
			l.Neg, lit = true, u.X
		}
		l.Lit = lit
		l.Sp = p.span(start)
		return l
	case lexer.UPPER:
		c := &ast.CasePat{Name: p.next().Text}
		if p.at(lexer.DOT) {
			p.next()
			c.Enum = c.Name
			c.Name = p.expect(lexer.UPPER).Text
		}
		if p.at(lexer.LPAREN) {
			p.next()
			c.HasArgs = true
			c.Args = append(c.Args, p.pattern())
			for p.at(lexer.COMMA) {
				p.next()
				c.Args = append(c.Args, p.pattern())
			}
			p.expect(lexer.RPAREN)
		}
		c.Sp = p.span(start)
		return c
	}
	p.unexpected("a pattern")
	return nil
}

// expr parses a level-1 expression: lambda, inline if, inline match, spawn or an or-expression.
func (p *Parser) expr() ast.Expr {
	p.enter()
	defer p.leave()
	start := p.tok().Pos
	switch p.kind() {
	case lexer.LOWER, lexer.WILD:
		if p.peek(1) == lexer.FATARROW {
			name := p.next().Text
			p.next()
			l := &ast.Lambda{Params: []string{name}, Body: p.expr()}
			l.Sp = p.span(start)
			return l
		}
	case lexer.LPAREN:
		if p.isLambdaParams() {
			p.next()
			l := &ast.Lambda{Parens: true}
			for !p.at(lexer.RPAREN) {
				l.Params = append(l.Params, p.binder())
				if !p.at(lexer.COMMA) {
					break
				}
				p.next()
			}
			p.expect(lexer.RPAREN)
			p.expect(lexer.FATARROW)
			l.Body = p.expr()
			l.Sp = p.span(start)
			return l
		}
	case lexer.IF:
		return p.ifExpr(ifInline)
	case lexer.MATCH:
		return p.matchExpr(false)
	case lexer.SPAWN:
		p.next()
		call := p.postfix()
		if _, ok := call.(*ast.Call); !ok {
			p.fail("E107", start, "spawn needs a function call: spawn f(x)", "a call", "")
		}
		s := &ast.Spawn{Call: call}
		s.Sp = p.span(start)
		return s
	}
	return p.orExpr()
}

// isLambdaParams reports whether a '(' starts lambda parameters: (a,b)=>, (a)=>, ()=> (grammar
// section 6, a bounded peek).
func (p *Parser) isLambdaParams() bool {
	k1 := p.peek(1)
	if k1 == lexer.RPAREN {
		return p.peek(2) == lexer.FATARROW
	}
	if k1 != lexer.LOWER && k1 != lexer.WILD {
		return false
	}
	switch p.peek(2) {
	case lexer.COMMA:
		return true
	case lexer.RPAREN:
		return p.peek(3) == lexer.FATARROW
	}
	return false
}

func (p *Parser) binary(start diag.Pos, op string, x, y ast.Expr) ast.Expr {
	b := &ast.Binary{Op: op, X: x, Y: y}
	b.Sp = p.span(start)
	return b
}

func (p *Parser) orExpr() ast.Expr {
	start := p.tok().Pos
	x := p.andExpr()
	for p.at(lexer.OR) {
		p.next()
		x = p.binary(start, "or", x, p.andExpr())
	}
	return x
}

func (p *Parser) andExpr() ast.Expr {
	start := p.tok().Pos
	x := p.notExpr()
	for p.at(lexer.AND) {
		p.next()
		x = p.binary(start, "and", x, p.notExpr())
	}
	return x
}

func (p *Parser) notExpr() ast.Expr {
	p.enter()
	defer p.leave()
	if p.at(lexer.NOT) {
		start := p.tok().Pos
		p.next()
		u := &ast.Unary{Op: "not", X: p.notExpr()}
		u.Sp = p.span(start)
		return u
	}
	return p.cmpExpr()
}

func (p *Parser) cmpExpr() ast.Expr {
	start := p.tok().Pos
	x := p.pipeExpr()
	k := p.kind()
	switch {
	case isCmp(k) || k == lexer.IN:
		p.next()
		x = p.binary(start, k.String(), x, p.pipeExpr())
	case k == lexer.IS:
		p.next()
		is := &ast.Is{X: x, Case: p.expect(lexer.UPPER).Text}
		if p.at(lexer.DOT) {
			p.next()
			is.Enum = is.Case
			is.Case = p.expect(lexer.UPPER).Text
		}
		is.Sp = p.span(start)
		x = is
	default:
		return x
	}
	if k2 := p.kind(); isCmp(k2) || k2 == lexer.IN || k2 == lexer.IS {
		msg := "comparisons do not chain; join them with 'and'"
		if b, ok := x.(*ast.Binary); ok && k == lexer.LT && isTypeArgShape(b) {
			msg += " (explicit type arguments like f<T>(x) are not allowed: give the type with a typed let)"
		}
		p.fail("E106", p.tok().Pos, msg, "", p.tok().Describe())
	}
	return x
}

// isTypeArgShape reports whether a<B looks like an attempt at explicit type arguments.
func isTypeArgShape(b *ast.Binary) bool {
	switch b.X.(type) {
	case *ast.Ident, *ast.Selector:
	default:
		return false
	}
	c, ok := b.Y.(*ast.CaseLit)
	return ok && !c.HasArgs
}

func (p *Parser) pipeExpr() ast.Expr {
	start := p.tok().Pos
	x := p.addExpr()
	for p.at(lexer.PIPE) {
		p.next()
		pp := &ast.Pipe{X: x}
		if !p.at(lexer.LOWER) {
			p.unexpected("a function name after '|>'")
		}
		pp.Func = p.next().Text
		if p.at(lexer.DOT) && p.peek(1) == lexer.LOWER {
			p.next()
			pp.Module = pp.Func
			pp.Func = p.next().Text
		}
		if p.at(lexer.LPAREN) {
			p.next()
			pp.HasCall = true
			pp.Args = p.args(lexer.RPAREN)
			p.expect(lexer.RPAREN)
		}
		if p.at(lexer.QUESTION) {
			p.next()
			pp.Try = true
		}
		pp.Sp = p.span(start)
		x = pp
		switch p.kind() {
		case lexer.PLUS, lexer.MINUS, lexer.STAR, lexer.SLASH, lexer.PERCENT, lexer.DOT, lexer.LBRACK:
			p.fail("E107", p.tok().Pos, "a pipe stage is a name or a call and '|>' binds looser than arithmetic: write (xs|>f)+1 or f(xs)+1", "end of the pipe stage", p.tok().Describe())
		}
	}
	return x
}

func (p *Parser) addExpr() ast.Expr {
	start := p.tok().Pos
	x := p.mulExpr()
	for p.at(lexer.PLUS) || p.at(lexer.MINUS) {
		op := p.next().Kind.String()
		x = p.binary(start, op, x, p.mulExpr())
	}
	return x
}

func (p *Parser) mulExpr() ast.Expr {
	start := p.tok().Pos
	x := p.unary()
	for p.at(lexer.STAR) || p.at(lexer.SLASH) || p.at(lexer.PERCENT) {
		op := p.next().Kind.String()
		x = p.binary(start, op, x, p.unary())
	}
	return x
}

func (p *Parser) unary() ast.Expr {
	p.enter()
	defer p.leave()
	if !p.at(lexer.MINUS) {
		return p.postfix()
	}
	start := p.tok().Pos
	p.next()
	var x ast.Expr
	if p.at(lexer.INT) {
		switch p.peek(1) {
		case lexer.LPAREN, lexer.DOT, lexer.QUESTION:
			x = p.unary()
		default:
			x = p.numLit(true)
		}
	} else {
		x = p.unary()
	}
	u := &ast.Unary{Op: "-", X: x}
	u.Sp = p.span(start)
	return u
}

func (p *Parser) postfix() ast.Expr {
	start := p.tok().Pos
	x := p.primary()
	for {
		switch p.kind() {
		case lexer.LPAREN:
			p.next()
			c := &ast.Call{Fn: x, Args: p.args(lexer.RPAREN)}
			p.expect(lexer.RPAREN)
			c.Sp = p.span(start)
			x = c
		case lexer.DOT:
			p.next()
			switch p.kind() {
			case lexer.LOWER:
				s := &ast.Selector{X: x, Name: p.next().Text}
				s.Sp = p.span(start)
				x = s
			case lexer.UPPER:
				x = p.upperTail(start, x, p.next().Text)
			default:
				p.unexpected("a field name")
			}
		case lexer.QUESTION:
			p.next()
			t := &ast.Try{X: x}
			t.Sp = p.span(start)
			x = t
		default:
			return x
		}
	}
}

// args parses expr {"," expr} up to the closing token (which it does not consume).
func (p *Parser) args(close lexer.Kind) []ast.Expr {
	var xs []ast.Expr
	if p.at(close) {
		return xs
	}
	for {
		xs = append(xs, p.expr())
		if !p.at(lexer.COMMA) {
			return xs
		}
		p.next()
	}
}

func (p *Parser) primary() ast.Expr {
	start := p.tok().Pos
	switch p.kind() {
	case lexer.LOWER, lexer.RESULT:
		id := &ast.Ident{Name: p.next().Text}
		id.Sp = p.span(start)
		return id
	case lexer.INT, lexer.BIG, lexer.FLOAT, lexer.DEC:
		return p.numLit(false)
	case lexer.TRUE, lexer.FALSE:
		l := &ast.BasicLit{Kind: ast.LitBool, Raw: p.next().Text}
		l.Sp = p.span(start)
		return l
	case lexer.STRING, lexer.RAW, lexer.RAWBLOCK:
		return p.strLit(true, "")
	case lexer.LPAREN:
		p.next()
		if p.at(lexer.RPAREN) {
			p.next()
			l := &ast.BasicLit{Kind: ast.LitUnit, Raw: "()"}
			l.Sp = p.span(start)
			return l
		}
		x := &ast.Paren{X: p.expr()}
		p.expect(lexer.RPAREN)
		x.Sp = p.span(start)
		return x
	case lexer.LBRACK:
		p.next()
		l := &ast.ListLit{Elems: p.args(lexer.RBRACK)}
		p.expect(lexer.RBRACK)
		l.Sp = p.span(start)
		return l
	case lexer.LBRACE:
		p.next()
		m := &ast.MapLit{}
		for !p.at(lexer.RBRACE) {
			k := p.expr()
			p.expect(lexer.COLON)
			m.Entries = append(m.Entries, &ast.MapEntry{Key: k, Value: p.expr()})
			if !p.at(lexer.COMMA) {
				break
			}
			p.next()
		}
		p.expect(lexer.RBRACE)
		m.Sp = p.span(start)
		return m
	case lexer.DOT:
		p.next()
		s := &ast.Shorthand{}
		s.Path = append(s.Path, p.expect(lexer.LOWER).Text)
		for p.at(lexer.DOT) && p.peek(1) == lexer.LOWER {
			p.next()
			s.Path = append(s.Path, p.next().Text)
		}
		s.Sp = p.span(start)
		return s
	case lexer.UPPER:
		return p.upperTail(start, nil, p.next().Text)
	case lexer.WILD:
		p.fail("E107", start, "'_' is only a pattern, a binder or a lambda parameter", "an expression", `"_"`)
	case lexer.IF, lexer.MATCH, lexer.SPAWN:
		p.fail("E107", start, "'"+p.tok().Kind.String()+"' cannot be an operand here; wrap it in parentheses or bind it with let first", "an expression", p.tok().Describe())
	}
	p.unexpected("an expression")
	return nil
}

// upperTail parses what follows an UpperCase name in an expression: a record, a table, a case
// with payload, a qualified case, Type.all or a bare case.
func (p *Parser) upperTail(start diag.Pos, module ast.Expr, name string) ast.Expr {
	switch p.kind() {
	case lexer.LBRACE:
		p.next()
		r := &ast.RecordLit{Module: module, Type: name}
		for !p.at(lexer.RBRACE) {
			fs := p.tok().Pos
			f := &ast.FieldInit{Name: p.expect(lexer.LOWER).Text}
			if p.at(lexer.COLON) {
				p.next()
				f.Value = p.expr()
			}
			f.Sp = p.span(fs)
			r.Fields = append(r.Fields, f)
			if !p.at(lexer.COMMA) {
				break
			}
			p.next()
		}
		p.expect(lexer.RBRACE)
		r.Sp = p.span(start)
		return r
	case lexer.LBRACK:
		return p.table(start, module, name)
	case lexer.LPAREN:
		p.next()
		c := &ast.CaseLit{Module: module, Name: name, HasArgs: true, Args: p.args(lexer.RPAREN)}
		if len(c.Args) == 0 {
			p.unexpected("a payload value")
		}
		p.expect(lexer.RPAREN)
		c.Sp = p.span(start)
		return c
	case lexer.DOT:
		switch p.peek(1) {
		case lexer.UPPER:
			p.next()
			c := &ast.CaseLit{Module: module, Enum: name, Name: p.next().Text}
			if p.at(lexer.LPAREN) {
				p.next()
				c.HasArgs = true
				c.Args = p.args(lexer.RPAREN)
				if len(c.Args) == 0 {
					p.unexpected("a payload value")
				}
				p.expect(lexer.RPAREN)
			}
			c.Sp = p.span(start)
			return c
		case lexer.LOWER:
			p.next()
			if p.tok().Text != "all" {
				p.unexpected(`a case name or "all"`)
			}
			p.next()
			a := &ast.AllCases{Module: module, Enum: name}
			a.Sp = p.span(start)
			return a
		}
	}
	c := &ast.CaseLit{Module: module, Name: name}
	c.Sp = p.span(start)
	return c
}

func (p *Parser) table(start diag.Pos, module ast.Expr, name string) ast.Expr {
	p.next()
	t := &ast.Table{Module: module, Type: name}
	t.Cols = append(t.Cols, p.expect(lexer.LOWER).Text)
	for p.at(lexer.COMMA) {
		p.next()
		t.Cols = append(t.Cols, p.expect(lexer.LOWER).Text)
	}
	p.expect(lexer.RBRACK)
	if !p.at(lexer.NEWLINE) {
		p.fail("E109", start, "a table must be the last thing on its line, with its rows indented below", "end of line", p.tok().Describe())
	}
	p.expectBlockStart()
	for p.raw().Kind != lexer.DEDENT && p.raw().Kind != lexer.EOF {
		p.item(func() {
			rs, rnotes := p.begin()
			r := &ast.Row{}
			r.Values = append(r.Values, p.expr())
			for p.at(lexer.COMMA) {
				p.next()
				r.Values = append(r.Values, p.expr())
			}
			r.Base = p.base(rs, rnotes)
			p.endLine()
			t.Rows = append(t.Rows, r)
		})
	}
	var last ast.Node
	if len(t.Rows) > 0 {
		last = t.Rows[len(t.Rows)-1]
	}
	p.closeBlock(last)
	t.Sp = p.span(start)
	p.lineEnded = true
	return t
}

// numLit parses a number token. An Int must fit in 64 bits; neg says a unary minus is applied,
// which allows -9223372036854775808 (grammar section 2.3).
func (p *Parser) numLit(neg bool) ast.Expr {
	t := p.next()
	l := &ast.BasicLit{Raw: t.Text}
	switch t.Kind {
	case lexer.INT:
		l.Kind = ast.LitInt
		p.checkInt(t, neg)
	case lexer.BIG:
		l.Kind = ast.LitBig
	case lexer.FLOAT:
		l.Kind = ast.LitFloat
	case lexer.DEC:
		l.Kind = ast.LitDec
	default:
		p.fail("E107", t.Pos, "expected a number", "a number", t.Describe())
	}
	l.Sp = ast.Span{Start: t.Pos, End: t.End}
	return l
}

func (p *Parser) checkInt(t lexer.Token, neg bool) {
	s := strings.ReplaceAll(t.Text, "_", "")
	base := 10
	if strings.HasPrefix(s, "0x") {
		s, base = s[2:], 16
	}
	v, err := strconv.ParseUint(s, base, 64)
	limit := uint64(1<<63 - 1)
	if neg {
		limit++
	}
	if s != "" && (err != nil || v > limit) {
		p.report("E104", t.Pos, "Int literal "+t.Text+" does not fit in 64 bits (write it with the n suffix for Big)", "", "")
	}
}

// strLit parses a string token. Interpolation is allowed only when interp is true; where says
// what the string is for in the error.
func (p *Parser) strLit(interp bool, where string) *ast.StrLit {
	t := p.next()
	s := &ast.StrLit{Raw: t.Text}
	switch t.Kind {
	case lexer.RAW:
		s.Kind = ast.StrRaw
	case lexer.RAWBLOCK:
		s.Kind = ast.StrRawBlock
	}
	for _, part := range t.Parts {
		if !part.IsExpr {
			s.Parts = append(s.Parts, &ast.StrPart{Text: part.Text})
			continue
		}
		if !interp {
			p.report("E105", part.Pos, "interpolation is not allowed in "+where, "", "")
			continue
		}
		s.Parts = append(s.Parts, &ast.StrPart{X: p.interpolated(part),
			RawStart: part.Pos.Off - t.Pos.Off, RawEnd: part.End - t.Pos.Off})
	}
	s.Sp = ast.Span{Start: t.Pos, End: t.End}
	return s
}

// interpolated parses the expression inside {...} of a string with a sub-parser.
func (p *Parser) interpolated(part lexer.StrPart) (x ast.Expr) {
	sub := &Parser{src: p.src, diags: p.diags}
	sub.toks = lexer.LexRange(p.src, part.Pos, part.End, p.diags)
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(bailout); !ok {
				panic(r)
			}
			bad := &ast.Ident{Name: "<error>"}
			bad.Sp = ast.Span{Start: part.Pos, End: part.End}
			x = bad
		}
	}()
	x = sub.expr()
	if !sub.at(lexer.EOF) {
		sub.unexpected("'}' closing the interpolation")
	}
	return x
}
