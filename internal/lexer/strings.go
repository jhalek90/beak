package lexer

import (
	"strings"

	"github.com/jhalek90/beak/internal/diag"
)

// lexString reads a plain string "..." with escapes, {{ }} and {expr} parts.
func (l *Lexer) lexString() {
	start := l.pos()
	l.adv(1)
	// fast path: plain ASCII text up to the closing quote needs no copy
	i := l.off
	for i < l.end {
		c := l.src[i]
		if c == '"' || c == '\\' || c == '{' || c == '}' || c == '\n' || c == '\r' || c >= 0x80 {
			break
		}
		i++
	}
	if i < l.end && l.src[i] == '"' {
		vpos := l.pos()
		text := l.src[l.off:i]
		l.adv(i - l.off + 1)
		t := l.emit(STRING, start)
		if text != "" {
			t.Parts = []StrPart{{Text: text, Pos: vpos, End: i}}
		}
		return
	}
	var parts []StrPart
	var buf strings.Builder
	litPos := l.pos()
	flush := func() {
		if buf.Len() > 0 {
			parts = append(parts, StrPart{Text: buf.String(), Pos: litPos, End: l.off})
			buf.Reset()
		}
	}
	closed := false
loop:
	for l.off < l.end {
		c := l.src[l.off]
		switch c {
		case '"':
			flush()
			l.adv(1)
			closed = true
			break loop
		case '\n':
			break loop
		case '\r':
			if l.peek(1) == '\n' {
				break loop
			}
			buf.WriteByte(c)
			l.adv(1)
		case '\\':
			if buf.Len() == 0 {
				litPos = l.pos()
			}
			l.escape(&buf)
		case '{':
			if l.peek(1) == '{' {
				if buf.Len() == 0 {
					litPos = l.pos()
				}
				buf.WriteByte('{')
				l.adv(2)
				continue
			}
			flush()
			switch l.interpolation(&parts) {
			case interpClosedString:
				closed = true
				break loop
			case interpAbort:
				closed = true // already reported
				break loop
			}
			litPos = l.pos()
		case '}':
			if buf.Len() == 0 {
				litPos = l.pos()
			}
			if l.peek(1) == '}' {
				buf.WriteByte('}')
				l.adv(2)
				continue
			}
			l.errorf("E105", l.pos(), "a lone '}' in a string (write '}}' for a literal brace)")
			buf.WriteByte('}')
			l.adv(1)
		default:
			if buf.Len() == 0 {
				litPos = l.pos()
			}
			buf.WriteByte(c)
			l.advAny()
		}
	}
	if !closed {
		flush()
		l.errorf("E105", start, "unterminated string (a plain string ends on its line)")
	}
	t := l.emit(STRING, start)
	t.Parts = parts
}

const (
	interpOK           = iota // the string goes on
	interpClosedString        // a '"' ended the string inside the braces (reported)
	interpAbort               // end of line or input inside the braces (reported)
)

// interpolation reads {expr} starting at '{'.
func (l *Lexer) interpolation(parts *[]StrPart) int {
	open := l.pos()
	l.adv(1)
	exprPos := l.pos()
	depth := 1
	for l.off < l.end {
		c := l.src[l.off]
		switch c {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				text := l.src[exprPos.Off:l.off]
				if strings.TrimSpace(text) == "" {
					l.errorf("E105", open, "empty interpolation '{}' (write '{{}}' for literal braces)")
				} else {
					*parts = append(*parts, StrPart{IsExpr: true, Text: text, Pos: exprPos, End: l.off})
				}
				l.adv(1)
				return interpOK
			}
		case '"':
			l.errorf("E105", open, "unclosed '{' in a string (or a string literal inside '{...}', which is not allowed; write '{{' for a literal brace)")
			l.adv(1)
			return interpClosedString
		case '\n':
			l.errorf("E105", open, "unclosed '{' in a string interpolation")
			return interpAbort
		case '-':
			if l.peek(1) == '-' {
				l.errorf("E105", l.pos(), "a note cannot appear inside '{...}' interpolation")
				for l.off < l.end && l.src[l.off] != '\n' {
					l.advAny()
				}
				return interpAbort
			}
		}
		l.advAny()
	}
	l.errorf("E105", open, "unclosed '{' in a string interpolation")
	return interpAbort
}

func (l *Lexer) escape(buf *strings.Builder) {
	p := l.pos()
	n := l.peek(1)
	switch n {
	case '"', '\\':
		buf.WriteByte(n)
	case 'n':
		buf.WriteByte('\n')
	case 't':
		buf.WriteByte('\t')
	case 'r':
		buf.WriteByte('\r')
	case '0':
		buf.WriteByte(0)
	case 'u':
		if l.peek(2) != '{' {
			break
		}
		i := 3
		var r rune
		for isHex(l.peek(i)) && i < 3+8 {
			r = r*16 + rune(hexVal(l.peek(i)))
			i++
		}
		if i == 3 || l.peek(i) != '}' || r > 0x10FFFF || (r >= 0xD800 && r <= 0xDFFF) {
			l.errorf("E105", p, "bad unicode escape (write \\u{hex}, at most 10FFFF)")
			l.adv(2)
			return
		}
		buf.WriteRune(r)
		l.adv(i + 1)
		return
	}
	switch n {
	case '"', '\\', 'n', 't', 'r', '0':
		l.adv(2)
		return
	}
	if n == '\n' || n == 0 {
		l.errorf("E105", p, "unknown escape '\\'")
		l.adv(1)
		return
	}
	l.errorf("E105", p, "unknown escape '\\%c' (escapes: \\\" \\\\ \\n \\t \\r \\0 \\u{hex})", n)
	l.adv(1)
	l.advAny()
}

func hexVal(c byte) int {
	switch {
	case isDigit(c):
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	default:
		return int(c-'A') + 10
	}
}

// lexRaw reads r"..." or r"""...""" starting at 'r'.
func (l *Lexer) lexRaw() {
	start := l.pos()
	if l.peek(2) == '"' && l.peek(3) == '"' {
		l.lexRawBlock(start)
		return
	}
	l.adv(2)
	vpos := l.pos()
	for l.off < l.end && l.src[l.off] != '"' && l.src[l.off] != '\n' {
		l.advAny()
	}
	value := l.src[vpos.Off:l.off]
	if l.off < l.end && l.src[l.off] == '"' {
		l.adv(1)
	} else {
		l.errorf("E105", start, "unterminated raw string (r\"...\" ends on its line and cannot contain '\"')")
	}
	value = strings.TrimSuffix(value, "\r")
	t := l.emit(RAW, start)
	t.Parts = []StrPart{{Text: value, Pos: vpos, End: vpos.Off + len(value)}}
}

func (l *Lexer) lexRawBlock(start diag.Pos) {
	l.adv(4)
	vpos := l.pos()
	closeAt := strings.Index(l.src[l.off:l.end], `"""`)
	if closeAt < 0 {
		for l.off < l.end {
			l.advAny()
		}
		l.errorf("E105", start, `unterminated raw block string (no closing """)`)
		t := l.emit(RAWBLOCK, start)
		t.Parts = []StrPart{{Text: l.src[vpos.Off:l.off], Pos: vpos, End: l.off}}
		return
	}
	stop := l.off + closeAt
	for l.off < stop {
		l.advAny()
	}
	raw := l.src[vpos.Off:stop]
	l.adv(3)
	value, ok := rawBlockValue(raw)
	if !ok {
		l.errorf("E105", start, `a line in a raw block string is indented less than its closing """`)
	}
	t := l.emit(RAWBLOCK, start)
	t.Parts = []StrPart{{Text: value, Pos: vpos, End: stop}}
}

// rawBlockValue applies the raw block rule (grammar.md section 2.3): drop a newline right after
// the opening quotes; if the closing quotes sit on their own line, drop the newline before that
// line and remove its indentation from every content line.
func rawBlockValue(raw string) (string, bool) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	if strings.HasPrefix(raw, "\n") {
		raw = raw[1:]
	}
	nl := strings.LastIndexByte(raw, '\n')
	last := raw[nl+1:]
	if strings.Trim(last, " ") != "" || (nl < 0 && last != "") {
		return raw, true
	}
	if nl < 0 {
		return "", true
	}
	indent := len(last)
	body := raw[:nl]
	if indent == 0 {
		return body, true
	}
	lines := strings.Split(body, "\n")
	ok := true
	for i, ln := range lines {
		if strings.Trim(ln, " ") == "" {
			if len(ln) >= indent {
				lines[i] = ln[indent:]
			} else {
				lines[i] = ""
			}
			continue
		}
		if len(ln) < indent || strings.Trim(ln[:indent], " ") != "" {
			ok = false
			lines[i] = strings.TrimLeft(ln, " ")
			continue
		}
		lines[i] = ln[indent:]
	}
	return strings.Join(lines, "\n"), ok
}
