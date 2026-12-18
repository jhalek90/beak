package lexer

import (
	"strings"

	"github.com/jhalek90/beak/internal/diag"
)

type bracket struct {
	ch  byte // '(', '[' or '{'
	pos diag.Pos
}

// Lexer state. Use Lex or LexRange.
type Lexer struct {
	src   string
	end   int
	off   int
	line  int
	col   int
	diags *diag.List
	toks  []Token

	interp bool // lexing an interpolation: no layout tokens, no notes, no strings

	indents       []int
	brackets      []bracket
	pending       []Note // notes waiting for the next token
	pendingNL     bool   // a logical line ended; NEWLINE is emitted unless "|>" continues it
	nlPos         diag.Pos
	lineHasTokens bool // the current logical line has a token
	newLogical    bool // the next token starts a logical line
	stmtFirst     int  // index of the first token of the current logical line, or -1
	stmtIndent    int  // indentation of the line that started the current logical line
}

// Lex reads a whole file. Problems go to diags; the result always ends with EOF.
func Lex(src string, diags *diag.List) []Token {
	l := &Lexer{src: src, end: len(src), line: 1, col: 1, diags: diags, indents: []int{0}, stmtFirst: -1}
	l.toks = make([]Token, 0, len(src)/3+16) // about one token per 3 bytes in real files
	if strings.HasPrefix(src, "\uFEFF") {
		l.errorf("E107", l.pos(), "byte-order mark at the start of the file (Beak files are UTF-8 without a BOM)")
		l.off += 3
	}
	l.run()
	return l.toks
}

// LexRange reads src[start.Off:end] as the expression inside a string interpolation. It makes no
// layout tokens; positions are positions in src.
func LexRange(src string, start diag.Pos, end int, diags *diag.List) []Token {
	l := &Lexer{src: src, end: end, off: start.Off, line: start.Line, col: start.Col, diags: diags, interp: true, indents: []int{0}, stmtFirst: -1}
	l.run()
	return l.toks
}

func (l *Lexer) pos() diag.Pos { return diag.Pos{Off: l.off, Line: l.line, Col: l.col} }

func (l *Lexer) errorf(code string, p diag.Pos, format string, args ...any) {
	if l.diags != nil {
		l.diags.Errorf(code, p, format, args...)
	}
}

func (l *Lexer) peek(n int) byte {
	if l.off+n < l.end {
		return l.src[l.off+n]
	}
	return 0
}

// adv moves over n bytes of ASCII.
func (l *Lexer) adv(n int) { l.off += n; l.col += n }

// advAny moves over one byte that may be part of a multi-byte character.
func (l *Lexer) advAny() {
	c := l.src[l.off]
	l.off++
	if c == '\n' {
		l.line++
		l.col = 1
	} else if c&0xC0 != 0x80 {
		l.col++
	}
}

func (l *Lexer) emit(k Kind, start diag.Pos) *Token {
	l.toks = append(l.toks, Token{Kind: k, Pos: start, End: l.off, Text: l.src[start.Off:l.off]})
	t := &l.toks[len(l.toks)-1]
	if k != NEWLINE && k != INDENT && k != DEDENT && k != EOF {
		if len(l.pending) > 0 {
			t.Notes = l.pending
			l.pending = nil
		}
		l.lineHasTokens = true
		if l.newLogical {
			l.newLogical = false
			l.stmtFirst = len(l.toks) - 1
		}
	}
	return t
}

func (l *Lexer) layout(k Kind, p diag.Pos) *Token {
	l.toks = append(l.toks, Token{Kind: k, Pos: p, End: p.Off})
	return &l.toks[len(l.toks)-1]
}

func (l *Lexer) run() {
	if !l.interp {
		if !l.lineStart() {
			l.finish()
			return
		}
	}
	for l.off < l.end {
		c := l.src[l.off]
		switch {
		case c == ' ':
			l.adv(1)
		case c == '\n' || (c == '\r' && l.peek(1) == '\n'):
			if l.interp {
				l.errorf("E105", l.pos(), "line break inside a string interpolation")
				return
			}
			p := l.pos()
			if c == '\r' {
				l.off++
			}
			l.off++
			l.line++
			l.col = 1
			if len(l.brackets) > 0 {
				if !l.topLevelLineAhead() {
					continue
				}
				// an unclosed bracket before a new definition: report it and recover there
				b := l.brackets[0]
				l.errorf("E108", b.pos, "unclosed '%c' (the next definition starts on line %d)", b.ch, l.line)
				l.brackets = l.brackets[:0]
				if l.diags != nil {
					l.diags.Quiet(b.pos.Off+1, l.off)
				}
			}
			if l.lineHasTokens {
				l.pendingNL = true
				l.nlPos = p
				l.lineHasTokens = false
			}
			if !l.lineStart() {
				l.finish()
				return
			}
		case c == '\t':
			l.errorf("E101", l.pos(), "tab character (indent with 2 spaces)")
			l.adv(1)
		case c == '\r':
			l.adv(1)
		case c == '-' && l.peek(1) == '-':
			if l.interp {
				l.errorf("E105", l.pos(), "note inside a string interpolation")
				l.off = l.end
				return
			}
			n := l.readNote()
			if l.stmtFirst >= 0 && l.lineHasTokens {
				// a note after code on the same line belongs to the node that starts the line
				t := &l.toks[l.stmtFirst]
				t.Notes = append(t.Notes, n)
			} else {
				l.pending = append(l.pending, n)
			}
		case isLower(c) || c == '_':
			if c == 'r' && l.peek(1) == '"' {
				l.lexRaw()
			} else {
				l.lexWord()
			}
		case isUpper(c):
			l.lexWord()
		case isDigit(c):
			l.lexNumber()
		case c == '"':
			if l.interp {
				l.errorf("E105", l.pos(), "string literal inside a string interpolation")
				l.off = l.end
				return
			}
			l.lexString()
		default:
			l.lexOp(c)
		}
	}
	l.finish()
}

func (l *Lexer) finish() {
	if l.interp {
		l.emit(EOF, l.pos())
		return
	}
	if len(l.brackets) > 0 {
		b := l.brackets[0]
		l.errorf("E108", b.pos, "unclosed '%c'", b.ch)
	}
	p := l.pos()
	if l.lineHasTokens || l.pendingNL {
		np := p
		if l.pendingNL {
			np = l.nlPos
		}
		l.layout(NEWLINE, np)
		l.pendingNL = false
		l.lineHasTokens = false
	}
	first := true
	for len(l.indents) > 1 {
		l.indents = l.indents[:len(l.indents)-1]
		d := l.layout(DEDENT, p)
		if first && len(l.pending) > 0 {
			d.Notes = markAfter(l.pending)
			l.pending = nil
		}
		first = false
	}
	eof := l.layout(EOF, p)
	if len(l.pending) > 0 {
		eof.Notes = markAfter(l.pending)
		l.pending = nil
	}
}

// topLevelLineAhead reports whether the line at the current offset starts in column 1 with a
// definition keyword. Inside brackets that means a bracket was left open.
func (l *Lexer) topLevelLineAhead() bool {
	rest := l.src[l.off:l.end]
	for _, kw := range [...]string{"fn ", "type ", "enum ", "example ", "spec ", "use "} {
		if strings.HasPrefix(rest, kw) {
			return true
		}
	}
	return false
}

func markAfter(ns []Note) []Note {
	for i := range ns {
		ns[i].After = true
	}
	return ns
}

// readNote reads "--" to the end of the line (not including the line break).
func (l *Lexer) readNote() Note {
	start := l.pos()
	for l.off < l.end && l.src[l.off] != '\n' && !(l.src[l.off] == '\r' && l.peek(1) == '\n') {
		l.advAny()
	}
	text := strings.TrimRight(l.src[start.Off:l.off], " \r\t")
	return Note{Pos: start, Text: text}
}

// lineStart handles the start of a physical line outside brackets: indentation, blank and note
// lines, "|>" continuation and the pending NEWLINE. It returns false at the end of the input.
func (l *Lexer) lineStart() bool {
	for {
		indent := 0
		tabbed := false
		for l.off < l.end {
			c := l.src[l.off]
			if c == ' ' {
				indent++
			} else if c == '\r' && l.peek(1) != '\n' {
				// a lone carriage return is whitespace; it does not count as indentation
			} else if c == '\t' {
				if !tabbed {
					l.errorf("E101", l.pos(), "tab character in indentation (indent with 2 spaces)")
					tabbed = true
				}
				indent += 2
			} else {
				break
			}
			l.adv(1)
		}
		if l.off >= l.end {
			return false
		}
		c := l.src[l.off]
		switch {
		case c == '\n':
			l.off++
			l.line++
			l.col = 1
			continue
		case c == '\r' && l.peek(1) == '\n':
			l.off += 2
			l.line++
			l.col = 1
			continue
		case c == '-' && l.peek(1) == '-':
			l.pending = append(l.pending, l.readNote())
			continue
		case c == '|' && l.peek(1) == '>' && l.pendingNL:
			// continuation: the previous logical line goes on
			l.pendingNL = false
			l.lineHasTokens = true
			if indent <= l.stmtIndent || (indent-l.stmtIndent)%2 != 0 {
				l.errorf("E103", l.pos(),
					"a '|>' continuation line must be indented deeper than its statement by a multiple of 2 (statement at %d spaces, this line at %d)", l.stmtIndent, indent)
			}
			if len(l.pending) > 0 && l.stmtFirst >= 0 {
				t := &l.toks[l.stmtFirst]
				t.Notes = append(t.Notes, l.pending...)
				l.pending = nil
			}
			return true
		}
		// a new logical line
		if l.pendingNL {
			l.layout(NEWLINE, l.nlPos)
			l.pendingNL = false
		}
		p := diag.Pos{Off: l.off, Line: l.line, Col: l.col}
		top := l.indents[len(l.indents)-1]
		switch {
		case indent == top:
		case indent > top:
			if indent != top+2 {
				l.errorf("E103", p, "indentation of %d spaces where %d was expected (blocks indent by exactly 2)", indent, top+2)
			}
			l.indents = append(l.indents, indent)
			l.layout(INDENT, p)
		default:
			// pop to the level of this line; a line between two levels stays in the inner one
			target := 0
			for i := len(l.indents) - 1; i >= 0; i-- {
				if l.indents[i] <= indent {
					target = i
					break
				}
			}
			if l.indents[target] != indent {
				l.errorf("E103", p, "dedent to %d spaces does not match any enclosing block", indent)
				target++
			}
			first := true
			for len(l.indents)-1 > target {
				l.indents = l.indents[:len(l.indents)-1]
				d := l.layout(DEDENT, p)
				if first {
					first = false
					// notes indented deeper than this line close the block they sit in
					var after, rest []Note
					for _, n := range l.pending {
						if n.Pos.Col-1 > indent {
							after = append(after, n)
						} else {
							rest = append(rest, n)
						}
					}
					if len(after) > 0 {
						d.Notes = markAfter(after)
						l.pending = rest
					}
				}
			}
		}
		l.stmtIndent = indent
		l.newLogical = true
		l.lineHasTokens = false
		return true
	}
}

func isLower(c byte) bool { return c >= 'a' && c <= 'z' }
func isUpper(c byte) bool { return c >= 'A' && c <= 'Z' }
func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isHex(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
func isWordChar(c byte) bool { return isLower(c) || isUpper(c) || isDigit(c) || c == '_' }

func (l *Lexer) lexWord() {
	start := l.pos()
	hasUpper, hasUnderscore := false, false
	for l.off < l.end {
		c := l.src[l.off]
		if isLower(c) || isDigit(c) {
		} else if isUpper(c) {
			hasUpper = true
		} else if c == '_' {
			hasUnderscore = true
		} else {
			break
		}
		l.off++
	}
	l.col += l.off - start.Off
	word := l.src[start.Off:l.off]
	first := word[0]
	switch {
	case word == "_":
		l.emit(WILD, start)
	case isUpper(first):
		if hasUnderscore {
			l.errorf("E107", start, "type and case names are UpperCamelCase without '_': %s", word)
		}
		l.emit(UPPER, start)
	default:
		if k, ok := keywords[word]; ok {
			l.emit(k, start)
			return
		}
		if hasUpper {
			l.errorf("E107", start, "value names use only a-z, 0-9 and '_': %s", word)
		}
		l.emit(LOWER, start)
	}
}

// digits reads digit { [ "_" ] digit } for the given digit class and reports whether any digit
// was read. A misplaced '_' is E104.
func (l *Lexer) digits(isD func(byte) bool, numStart diag.Pos) bool {
	any := false
	for l.off < l.end {
		c := l.src[l.off]
		if isD(c) {
			any = true
			l.adv(1)
		} else if c == '_' {
			if !any || !isD(l.peek(1)) {
				l.errorf("E104", numStart, "'_' in a number must sit between two digits")
			}
			l.adv(1)
		} else {
			break
		}
	}
	return any
}

func (l *Lexer) lexNumber() {
	start := l.pos()
	kind := INT
	if l.src[l.off] == '0' && l.peek(1) == 'x' {
		l.adv(2)
		if !l.digits(isHex, start) {
			l.errorf("E104", start, "'0x' needs hex digits")
		}
		if l.off < l.end && l.src[l.off] == 'n' {
			l.adv(1)
			kind = BIG
		}
	} else {
		l.digits(isDigit, start)
		hasExp := false
		if l.off < l.end && l.src[l.off] == '.' {
			n := l.peek(1)
			if isDigit(n) {
				l.adv(1)
				l.digits(isDigit, start)
				kind = FLOAT
			} else if n != '.' && !isWordChar(n) {
				l.adv(1)
				l.errorf("E104", start, "a number needs digits on both sides of '.'")
				kind = FLOAT
			}
		}
		if l.off < l.end && (l.src[l.off] == 'e' || l.src[l.off] == 'E') {
			n := l.peek(1)
			if isDigit(n) || ((n == '+' || n == '-') && isDigit(l.peek(2))) {
				l.adv(1)
				if n == '+' || n == '-' {
					l.adv(1)
				}
				l.digits(isDigit, start)
				kind = FLOAT
				hasExp = true
			}
		}
		if l.off < l.end {
			switch l.src[l.off] {
			case 'n':
				if kind != INT {
					l.errorf("E104", start, "the 'n' suffix (Big) needs an integer")
				}
				l.adv(1)
				kind = BIG
			case 'd':
				if hasExp {
					l.errorf("E104", start, "the 'd' suffix (Dec) cannot follow an exponent")
				}
				l.adv(1)
				kind = DEC
			}
		}
	}
	if l.off < l.end && isWordChar(l.src[l.off]) {
		for l.off < l.end && isWordChar(l.src[l.off]) {
			l.adv(1)
		}
		l.errorf("E104", start, "malformed number %s", l.src[start.Off:l.off])
	}
	l.emit(kind, start)
}

func (l *Lexer) lexOp(c byte) {
	start := l.pos()
	n := l.peek(1)
	k := EOF
	w := 1
	switch c {
	case '|':
		k = BAR
		if n == '>' {
			k, w = PIPE, 2
		}
	case '-':
		k = MINUS
		if n == '>' {
			k, w = ARROW, 2
		}
	case '=':
		k = ASSIGN
		if n == '>' {
			k, w = FATARROW, 2
		} else if n == '=' {
			k, w = EQ, 2
		}
	case '!':
		if n == '=' {
			k, w = NE, 2
		} else if n == '{' {
			k, w = BANGBRACE, 2
		} else {
			l.errorf("E107", start, "a lone '!' is not an operator (negation is 'not')")
			l.adv(1)
			return
		}
	case '<':
		k = LT
		if n == '=' {
			k, w = LE, 2
		}
	case '>':
		k = GT
		if n == '=' {
			k, w = GE, 2
		}
	case '.':
		k = DOT
		if n == '.' {
			k, w = DOTDOT, 2
		}
	case '+':
		k = PLUS
	case '*':
		k = STAR
	case '/':
		k = SLASH
	case '%':
		k = PERCENT
	case ',':
		k = COMMA
	case ':':
		k = COLON
	case '?':
		k = QUESTION
	case '(':
		k = LPAREN
	case '[':
		k = LBRACK
	case '{':
		k = LBRACE
	case ')', ']', '}':
		var open byte = '('
		k = RPAREN
		if c == ']' {
			open, k = '[', RBRACK
		} else if c == '}' {
			open, k = '{', RBRACE
		}
		if len(l.brackets) == 0 {
			l.errorf("E108", start, "'%c' without a matching open bracket", c)
			l.adv(1)
			return
		}
		top := l.brackets[len(l.brackets)-1]
		if top.ch != open {
			l.errorf("E108", start, "'%c' does not match '%c' at %s", c, top.ch, top.pos)
		}
		l.brackets = l.brackets[:len(l.brackets)-1]
	case '#':
		l.errorf("E102", start, "'#' is not allowed in source text (ids appear only in the edit view)")
		l.adv(1)
		for l.off < l.end && isWordChar(l.src[l.off]) {
			l.adv(1)
		}
		return
	default:
		if c >= 0x80 {
			l.advAny()
			for l.off < l.end && l.src[l.off]&0xC0 == 0x80 {
				l.off++
			}
			l.errorf("E107", start, "unexpected character %q outside a string", l.src[start.Off:l.off])
		} else {
			l.errorf("E107", start, "unexpected character %q", string(c))
			l.adv(1)
		}
		return
	}
	switch k {
	case LPAREN:
		l.brackets = append(l.brackets, bracket{'(', start})
	case LBRACK:
		l.brackets = append(l.brackets, bracket{'[', start})
	case LBRACE, BANGBRACE:
		l.brackets = append(l.brackets, bracket{'{', start})
	}
	l.adv(w)
	l.emit(k, start)
}
