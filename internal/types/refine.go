package types

import (
	"math/big"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jhalek90/beak/internal/ast"
)

// Pred is one checked refinement predicate (spec.md 10.2, grammar 4.1).
type Pred struct {
	Kind ast.PredKind
	Op   string   // PredCmp and PredLenCmp
	Lo   *big.Rat // the operand, or the low end of a range
	Hi   *big.Rat // the high end of a range
	Re   *regexp.Regexp
	Text string // Beak text: ">=0", "1..30", "len>=1", "len 1..64", re r"..."
}

func (p *Pred) isLen() bool { return p.Kind == ast.PredLenCmp || p.Kind == ast.PredLenRange }

// constVal is the value of a constant expression, as far as it is known.
type constVal struct {
	num   *big.Rat // a number
	str   *string  // a string
	n     int      // the length of a collection literal
	hasN  bool
	isLit bool // a plain literal (not folded arithmetic)
}

func (v *constVal) length() (int, bool) {
	if v.str != nil {
		return utf8.RuneCountInString(*v.str), true
	}
	return v.n, v.hasN
}

// parseNum reads a number literal's spelling (1_000, 0x1F, 123n, 12.50d, 2.5e-3).
func parseNum(raw string) *big.Rat {
	s := strings.ReplaceAll(raw, "_", "")
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var r *big.Rat
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = strings.TrimSuffix(s[2:], "n")
		i, ok := new(big.Int).SetString(s, 16)
		if !ok {
			return nil
		}
		r = new(big.Rat).SetInt(i)
	} else {
		s = strings.TrimSuffix(strings.TrimSuffix(s, "n"), "d")
		var ok bool
		r, ok = new(big.Rat).SetString(s)
		if !ok {
			return nil
		}
	}
	if neg {
		r.Neg(r)
	}
	return r
}

// litKind gives the type kind of a literal expression in a refinement and its value.
func refineLit(x ast.Expr) (Kind, *big.Rat, string) {
	neg := false
	if u, ok := x.(*ast.Unary); ok && u.Op == "-" {
		neg = true
		x = u.X
	}
	switch l := x.(type) {
	case *ast.BasicLit:
		raw := l.Raw
		if neg {
			raw = "-" + raw
		}
		k := map[ast.LitKind]Kind{ast.LitInt: KInt, ast.LitBig: KBig, ast.LitFloat: KFloat, ast.LitDec: KDec, ast.LitBool: KBool}[l.Kind]
		if k == KBool {
			return KBool, nil, raw
		}
		return k, parseNum(raw), raw
	case *ast.StrLit:
		return KStr, nil, l.Raw
	}
	return KErr, nil, ""
}

func strValue(l *ast.StrLit) (string, bool) {
	var b strings.Builder
	for _, p := range l.Parts {
		if p.X != nil {
			return "", false
		}
		b.WriteString(p.Text)
	}
	return b.String(), true
}

// holds reports whether a known constant satisfies p; known is false when it cannot tell.
func (p *Pred) holds(v *constVal) (ok, known bool) {
	switch p.Kind {
	case ast.PredCmp, ast.PredRange:
		if v.num == nil {
			return false, false
		}
		return cmpHolds(p, v.num), true
	case ast.PredLenCmp, ast.PredLenRange:
		n, known := v.length()
		if !known {
			return false, false
		}
		return cmpHolds(p, new(big.Rat).SetInt64(int64(n))), true
	case ast.PredRe:
		if v.str == nil || p.Re == nil {
			return false, false
		}
		return p.Re.MatchString(*v.str), true
	}
	return false, false
}

func cmpHolds(p *Pred, x *big.Rat) bool {
	if p.Kind == ast.PredRange || p.Kind == ast.PredLenRange {
		return x.Cmp(p.Lo) >= 0 && x.Cmp(p.Hi) <= 0
	}
	c := x.Cmp(p.Lo)
	switch p.Op {
	case "==":
		return c == 0
	case "!=":
		return c != 0
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	case ">=":
		return c >= 0
	}
	return false
}

// bound is one end of an interval.
type bound struct {
	v    *big.Rat
	incl bool
}

// interval gives the tightest bounds the predicates put on the value (or on its length).
func interval(ps []*Pred, lenMode bool) (lo, hi *bound, eq []*big.Rat) {
	tighterLo := func(b bound) {
		if lo == nil || b.v.Cmp(lo.v) > 0 || (b.v.Cmp(lo.v) == 0 && !b.incl) {
			lo = &b
		}
	}
	tighterHi := func(b bound) {
		if hi == nil || b.v.Cmp(hi.v) < 0 || (b.v.Cmp(hi.v) == 0 && !b.incl) {
			hi = &b
		}
	}
	for _, p := range ps {
		if p.isLen() != lenMode || p.Kind == ast.PredRe {
			continue
		}
		if p.Kind == ast.PredRange || p.Kind == ast.PredLenRange {
			tighterLo(bound{p.Lo, true})
			tighterHi(bound{p.Hi, true})
			continue
		}
		switch p.Op {
		case ">=":
			tighterLo(bound{p.Lo, true})
		case ">":
			tighterLo(bound{p.Lo, false})
		case "<=":
			tighterHi(bound{p.Lo, true})
		case "<":
			tighterHi(bound{p.Lo, false})
		case "==":
			tighterLo(bound{p.Lo, true})
			tighterHi(bound{p.Lo, true})
			eq = append(eq, p.Lo)
		}
	}
	if lenMode {
		tighterLo(bound{new(big.Rat), true}) // a length is never negative
	}
	return lo, hi, eq
}

// implies reports whether every value satisfying src also satisfies p. It decides comparisons,
// ranges and lengths by intervals and a pattern only by the same pattern text; anything else is
// left to a runtime check.
func implies(src []*Pred, p *Pred) bool {
	if p.Kind == ast.PredRe {
		for _, s := range src {
			if s.Kind == ast.PredRe && s.Text == p.Text {
				return true
			}
		}
		return false
	}
	lo, hi, _ := interval(src, p.isLen())
	atLeast := func(c *big.Rat, strict bool) bool { // value >= c (or > c)
		if lo == nil {
			return false
		}
		k := lo.v.Cmp(c)
		if strict {
			return k > 0 || (k == 0 && !lo.incl)
		}
		return k >= 0
	}
	atMost := func(c *big.Rat, strict bool) bool {
		if hi == nil {
			return false
		}
		k := hi.v.Cmp(c)
		if strict {
			return k < 0 || (k == 0 && !hi.incl)
		}
		return k <= 0
	}
	if p.Kind == ast.PredRange || p.Kind == ast.PredLenRange {
		return atLeast(p.Lo, false) && atMost(p.Hi, false)
	}
	switch p.Op {
	case ">=":
		return atLeast(p.Lo, false)
	case ">":
		return atLeast(p.Lo, true)
	case "<=":
		return atMost(p.Lo, false)
	case "<":
		return atMost(p.Lo, true)
	case "==":
		return atLeast(p.Lo, false) && atMost(p.Lo, false)
	case "!=":
		if atLeast(p.Lo, true) || atMost(p.Lo, true) {
			return true
		}
		for _, s := range src {
			if s.Kind == p.Kind && s.Op == "!=" && s.Lo.Cmp(p.Lo) == 0 {
				return true
			}
		}
	}
	return false
}

// predsText prints predicates as a refinement: {>=0,<=9}.
func predsText(ps []*Pred) string {
	var parts []string
	for _, p := range ps {
		parts = append(parts, p.Text)
	}
	return "{" + strings.Join(parts, ",") + "}"
}

// compileFull compiles a refinement pattern for a full match (RE2 syntax).
func compileFull(pat string) (*regexp.Regexp, error) {
	if _, err := regexp.Compile(pat); err != nil {
		return nil, err
	}
	return regexp.Compile("^(?:" + pat + ")$")
}

// ReDialectOK reports whether pat is in the portable regex dialect (docs/semantics.md section 9). It is false for the RE2 features that not every target regex engine has in the same form:
// flags and named groups ((?...) other than (?:), Unicode classes (\p \P), \Q...\E, \C, \A, \z,
// and POSIX classes ([[:alpha:]]).
func ReDialectOK(pat string) bool {
	for i := 0; i < len(pat); i++ {
		switch pat[i] {
		case '\\':
			if i+1 < len(pat) && strings.ContainsRune("pPQECAz", rune(pat[i+1])) {
				return false
			}
			i++
		case '(':
			if i+1 < len(pat) && pat[i+1] == '?' && !(i+2 < len(pat) && pat[i+2] == ':') {
				return false
			}
		case '[':
			if strings.HasPrefix(pat[i:], "[[:") || strings.HasPrefix(pat[i:], "[^[:") {
				return false
			}
		}
	}
	return true
}

// patternProblem says why pat is not a usable portable pattern, or "" when it is.
func patternProblem(pat string) string {
	if !ReDialectOK(pat) {
		return "the pattern uses a feature outside the portable regex dialect (flags, named groups, \\p classes, \\Q..\\E, \\A, \\z, POSIX classes): " + pat
	}
	if _, err := regexp.Compile(pat); err != nil {
		return "the pattern does not compile: " + err.Error()
	}
	return ""
}
