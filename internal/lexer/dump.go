package lexer

import (
	"fmt"
	"strconv"
	"strings"
)

// Dump prints tokens one per line for golden tests and debugging:
//
//	3:5 LOWER x
//	3:6 "="
//	  note 2:1 "-- a note"
func Dump(toks []Token) string {
	var b strings.Builder
	for _, t := range toks {
		fmt.Fprintf(&b, "%s %s", t.Pos, kindLabel(t.Kind))
		switch t.Kind {
		case LOWER, UPPER, INT, BIG, FLOAT, DEC:
			b.WriteString(" " + t.Text)
		case STRING, RAW, RAWBLOCK:
			for _, p := range t.Parts {
				if p.IsExpr {
					b.WriteString(" {" + p.Text + "}")
				} else {
					b.WriteString(" " + strconv.Quote(p.Text))
				}
			}
		}
		b.WriteByte('\n')
		for _, n := range t.Notes {
			after := ""
			if n.After {
				after = " after"
			}
			fmt.Fprintf(&b, "  note%s %s %s\n", after, n.Pos, strconv.Quote(n.Text))
		}
	}
	return b.String()
}

func kindLabel(k Kind) string {
	if k.IsKeyword() || (k > keywordEnd && k < kindCount) {
		return strconv.Quote(k.String())
	}
	return k.String()
}
