package interp

import (
	"math"
	"math/big"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/types"
)

// refineFails checks a value against the refinements of its type, at the top level and inside
// (list elements, map keys and values, record and case fields, type arguments). It gives "" when
// every predicate holds, else a short reason.
func refineFails(v Value, t *types.Type, depth int) string {
	t = types.Resolved(t)
	if t == nil || depth > 64 {
		return ""
	}
	for _, p := range t.Refine {
		if !predHolds(p, v) {
			return Literal(v) + " violates " + p.Text
		}
	}
	switch t.Kind {
	case types.KList:
		if l, ok := v.(*List); ok && len(t.Args) == 1 {
			for _, el := range l.Elems {
				if w := refineFails(el, t.Args[0], depth+1); w != "" {
					return w
				}
			}
		}
	case types.KMap:
		if m, ok := v.(*Map); ok && len(t.Args) == 2 {
			for i := range m.Keys {
				if w := refineFails(m.Keys[i], t.Args[0], depth+1); w != "" {
					return w
				}
				if w := refineFails(m.Vals[i], t.Args[1], depth+1); w != "" {
					return w
				}
			}
		}
	case types.KNamed:
		args := map[string]*types.Type{}
		for i, p := range t.Decl.Params {
			if i < len(t.Args) {
				args[p] = t.Args[i]
			}
		}
		switch x := v.(type) {
		case *Record:
			for i, f := range x.Decl.Fields {
				if i < len(x.Fields) {
					if w := refineFails(x.Fields[i], types.Subst(f.Type, args), depth+1); w != "" {
						return f.Name + ": " + w
					}
				}
			}
		case *Case:
			for i, f := range x.Decl.Cases[x.Index].Fields {
				if i < len(x.Fields) {
					if w := refineFails(x.Fields[i], types.Subst(f.Type, args), depth+1); w != "" {
						return w
					}
				}
			}
		}
	}
	return ""
}

func numRat(v Value) *big.Rat {
	switch x := v.(type) {
	case int64:
		return new(big.Rat).SetInt64(x)
	case *big.Int:
		return new(big.Rat).SetInt(x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil
		}
		return new(big.Rat).SetFloat64(x)
	case Dec:
		return decRat(x)
	}
	return nil
}

func predHolds(p *types.Pred, v Value) bool {
	var x *big.Rat
	switch p.Kind {
	case ast.PredRe:
		s, ok := v.(string)
		return ok && p.Re != nil && p.Re.MatchString(s)
	case ast.PredLenCmp, ast.PredLenRange:
		var n int
		switch c := v.(type) {
		case string:
			n = runeLen(c)
		case *List:
			n = len(c.Elems)
		case *Map:
			n = len(c.Keys)
		}
		x = new(big.Rat).SetInt64(int64(n))
	default:
		x = numRat(v)
		if x == nil {
			// NaN fails every comparison; an infinity compares by sign
			if f, ok := v.(float64); ok && math.IsInf(f, 0) {
				return infHolds(p, f)
			}
			return false
		}
	}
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

func infHolds(p *types.Pred, f float64) bool {
	if p.Kind == ast.PredRange {
		return false
	}
	switch p.Op {
	case "!=":
		return true
	case ">", ">=":
		return f > 0
	case "<", "<=":
		return f < 0
	}
	return false
}
