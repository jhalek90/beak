// Package lexer turns Beak source text into tokens (docs/grammar.md section 2).
//
// The lexer is hand-written and uses no regular expressions. It produces NEWLINE, INDENT and
// DEDENT tokens the way Python's tokenizer does, joins lines inside brackets and before a line
// starting with "|>", reads every string literal as one token (with its interpolation parts), and
// keeps "--" agent notes as trivia attached to tokens instead of dropping them.
package lexer

import "github.com/jhalek90/beak/internal/diag"

// Kind is a token kind.
type Kind uint8

// Token kinds.
const (
	EOF Kind = iota
	NEWLINE
	INDENT
	DEDENT
	LOWER    // lower_case name
	UPPER    // UpperCase name
	WILD     // _
	INT      // 42, 1_000, 0xFF
	BIG      // 123n
	FLOAT    // 1.5, 1e3
	DEC      // 12.50d
	STRING   // "..."
	RAW      // r"..."
	RAWBLOCK // r"""..."""

	keywordStart
	MODULE
	INTENT
	NEEDS
	USE
	TYPE
	ENUM
	FN
	REQ
	ENS
	RESULT
	LET
	VAR
	IF
	THEN
	ELSE
	MATCH
	FOR
	IN
	WHILE
	BREAK
	CONTINUE
	RETURN
	AND
	OR
	NOT
	IS
	TRUE
	FALSE
	SPAWN
	SELECT
	EXAMPLE
	SPEC
	GIVEN
	EXPECT
	FORALL
	keywordEnd

	PIPE      // |>
	ARROW     // ->
	FATARROW  // =>
	EQ        // ==
	NE        // !=
	LE        // <=
	GE        // >=
	DOTDOT    // ..
	BANGBRACE // !{
	PLUS      // +
	MINUS     // -
	STAR      // *
	SLASH     // /
	PERCENT   // %
	LT        // <
	GT        // >
	ASSIGN    // =
	BAR       // |
	DOT       // .
	COMMA     // ,
	COLON     // :
	QUESTION  // ?
	LPAREN    // (
	RPAREN    // )
	LBRACK    // [
	RBRACK    // ]
	LBRACE    // {
	RBRACE    // }
	kindCount
)

var kindNames = [kindCount]string{
	EOF: "EOF", NEWLINE: "NEWLINE", INDENT: "INDENT", DEDENT: "DEDENT",
	LOWER: "LOWER", UPPER: "UPPER", WILD: "_", INT: "INT", BIG: "BIG", FLOAT: "FLOAT", DEC: "DEC",
	STRING: "STRING", RAW: "RAW", RAWBLOCK: "RAWBLOCK",
	MODULE: "module", INTENT: "intent", NEEDS: "needs", USE: "use", TYPE: "type", ENUM: "enum",
	FN: "fn", REQ: "req", ENS: "ens", RESULT: "result", LET: "let", VAR: "var", IF: "if",
	THEN: "then", ELSE: "else", MATCH: "match", FOR: "for", IN: "in", WHILE: "while",
	BREAK: "break", CONTINUE: "continue", RETURN: "return", AND: "and", OR: "or", NOT: "not",
	IS: "is", TRUE: "true", FALSE: "false", SPAWN: "spawn", SELECT: "select",
	EXAMPLE: "example", SPEC: "spec", GIVEN: "given", EXPECT: "expect", FORALL: "forall",
	PIPE: "|>", ARROW: "->", FATARROW: "=>", EQ: "==", NE: "!=", LE: "<=", GE: ">=",
	DOTDOT: "..", BANGBRACE: "!{", PLUS: "+", MINUS: "-", STAR: "*", SLASH: "/", PERCENT: "%",
	LT: "<", GT: ">", ASSIGN: "=", BAR: "|", DOT: ".", COMMA: ",", COLON: ":", QUESTION: "?",
	LPAREN: "(", RPAREN: ")", LBRACK: "[", RBRACK: "]", LBRACE: "{", RBRACE: "}",
}

// String gives the kind's name: the keyword or operator itself, or an upper-case class name.
func (k Kind) String() string {
	if k < kindCount {
		return kindNames[k]
	}
	return "?"
}

// IsKeyword reports whether k is one of the 35 keywords.
func (k Kind) IsKeyword() bool { return k > keywordStart && k < keywordEnd }

var keywords = func() map[string]Kind {
	m := make(map[string]Kind, keywordEnd-keywordStart)
	for k := keywordStart + 1; k < keywordEnd; k++ {
		m[kindNames[k]] = k
	}
	return m
}()

// Keyword finds the keyword kind of a word.
func Keyword(word string) (Kind, bool) {
	k, ok := keywords[word]
	return k, ok
}

// Note is an agent note ("-- text"), kept as trivia. Text includes the leading "--".
type Note struct {
	Pos   diag.Pos
	Text  string
	After bool // the note sits after the last node of a block, not before a node
}

// StrPart is one piece of a string literal: literal text or an interpolated expression.
type StrPart struct {
	IsExpr bool
	Text   string   // decoded literal text, or the expression's source text
	Pos    diag.Pos // start of the text in the source
	End    int      // byte offset just past the text
}

// Token is one token. Text is the token's source text (a slice of the input, no copy).
type Token struct {
	Kind  Kind
	Pos   diag.Pos
	End   int // byte offset just past the token
	Text  string
	Notes []Note    // notes attached to this token (see grammar.md section 2.5)
	Parts []StrPart // STRING, RAW, RAWBLOCK: the decoded value in parts
}

// Describe gives the token as an "expected/got" text: the keyword or operator in quotes, a
// name or literal with its text, or a layout token's name.
func (t Token) Describe() string {
	switch t.Kind {
	case EOF:
		return "end of file"
	case NEWLINE:
		return "end of line"
	case INDENT:
		return "indented block"
	case DEDENT:
		return "end of block"
	case LOWER, UPPER, INT, BIG, FLOAT, DEC:
		return t.Text
	case STRING, RAW, RAWBLOCK:
		if len(t.Text) > 24 {
			return "a string literal"
		}
		return t.Text
	}
	return t.Kind.String()
}
