package interp

import (
	"math"
	"math/big"
	"regexp/syntax"
	"strings"
	"unicode/utf8"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/types"
)

// Spec generators (docs/semantics.md section 11). Case c (0-based) draws with size c: numbers
// lie within ±(2+10c) unless a refinement moves the range, and lists, maps and strings have at
// most min(8, 1+c/4) entries unless a len refinement asks for more. One SplitMix64 stream per
// spec, drawn in parameter order. A draw that violates a predicate the range cannot express
// (!=, re with len, nested) is retried up to 100 times.

const maxColl = 8

// numRange gives the bounds the comparison and range predicates put on a value (or its length).
func numRange(ps []*types.Pred, lenMode bool) (lo, hi *big.Rat) {
	for _, p := range ps {
		if p.IsLen() != lenMode || p.Kind == ast.PredRe {
			continue
		}
		setLo := func(v *big.Rat, strict bool) {
			if strict {
				v = new(big.Rat).Add(v, big.NewRat(1, 1))
			}
			if lo == nil || v.Cmp(lo) > 0 {
				lo = v
			}
		}
		setHi := func(v *big.Rat, strict bool) {
			if strict {
				v = new(big.Rat).Sub(v, big.NewRat(1, 1))
			}
			if hi == nil || v.Cmp(hi) < 0 {
				hi = v
			}
		}
		if p.Kind == ast.PredRange || p.Kind == ast.PredLenRange {
			setLo(p.Lo, false)
			setHi(p.Hi, false)
			continue
		}
		switch p.Op {
		case ">=":
			setLo(p.Lo, false)
		case ">":
			setLo(p.Lo, true)
		case "<=":
			setHi(p.Lo, false)
		case "<":
			setHi(p.Lo, true)
		case "==":
			setLo(p.Lo, false)
			setHi(p.Lo, false)
		}
	}
	return lo, hi
}

func ratFloor(r *big.Rat) int64 {
	q := new(big.Int).Div(r.Num(), r.Denom())
	if !q.IsInt64() {
		if q.Sign() < 0 {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return q.Int64()
}

func ratCeil(r *big.Rat) int64 {
	n := new(big.Int).Neg(r.Num())
	q := new(big.Int).Div(n, r.Denom())
	q.Neg(q)
	if !q.IsInt64() {
		if q.Sign() < 0 {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return q.Int64()
}

// intRange gives the window to draw an integer from.
func intRange(ps []*types.Pred, size int, lenMode bool) (int64, int64) {
	b := int64(2 + 10*size)
	if lenMode {
		b = int64(1 + size/4)
		if b > maxColl {
			b = maxColl
		}
	}
	rlo, rhi := numRange(ps, lenMode)
	lo, hi := -b, b
	if lenMode {
		lo = 0
	}
	if rlo != nil {
		l := ratCeil(rlo)
		if l > lo {
			lo = l
		}
	}
	if rhi != nil {
		h := ratFloor(rhi)
		if h < hi {
			hi = h
		}
	}
	if lo > hi {
		// the refinement lies outside the window: take a window at its near end
		switch {
		case rlo != nil && (rhi == nil || ratFloor(rhi) >= lo):
			hi = lo + b
			if rhi != nil && ratFloor(rhi) < hi {
				hi = ratFloor(rhi)
			}
		case rhi != nil:
			hi = ratFloor(rhi)
			lo = hi - b
		}
	}
	return lo, hi
}

func drawInt(r *splitMix, lo, hi int64) int64 {
	if hi <= lo {
		return lo
	}
	switch r.intn(8) {
	case 0:
		return lo
	case 1:
		return hi
	}
	span := uint64(hi - lo)
	if span == math.MaxUint64 {
		return int64(r.next())
	}
	return lo + int64(r.intn(span+1))
}

// generate draws a value of t that satisfies its refinements.
func generate(t *types.Type, r *splitMix, size, depth int) (Value, string) {
	t = types.Resolved(t)
	if depth > 6 {
		return nil, "type nested too deeply"
	}
	for try := 0; try < 100; try++ {
		v, err := generate1(t, r, size, depth)
		if err != "" {
			return nil, err
		}
		if refineFails(v, t, 0) == "" {
			return v, ""
		}
	}
	return nil, "no value of " + t.Text("") + " found in 100 draws"
}

const strAlphabet = "abcxyzABZ019 _-.é€"

func generate1(t *types.Type, r *splitMix, size, depth int) (Value, string) {
	switch t.Kind {
	case types.KInt:
		lo, hi := intRange(t.Refine, size, false)
		return drawInt(r, lo, hi), ""
	case types.KBig:
		lo, hi := intRange(t.Refine, size, false)
		return big.NewInt(drawInt(r, lo, hi)), ""
	case types.KFloat:
		lo, hi := intRange(t.Refine, size, false)
		x := float64(drawInt(r, lo, hi))
		if r.intn(2) == 0 {
			x += float64(r.intn(100)) / 100
			if x > float64(hi) {
				x = float64(hi)
			}
		}
		return x, ""
	case types.KDec:
		lo, hi := intRange(t.Refine, size, false)
		u := drawInt(r, lo*100, hi*100)
		return Dec{Unscaled: big.NewInt(u), Scale: 2}, ""
	case types.KBool:
		return r.intn(2) == 1, ""
	case types.KUnit:
		return Unit{}, ""
	case types.KStr:
		for _, p := range t.Refine {
			if p.Kind == ast.PredRe && p.Re != nil {
				return genRegex(p.Re.String(), r)
			}
		}
		lo, hi := intRange(t.Refine, size, true)
		n := drawInt(r, lo, hi)
		alpha := []rune(strAlphabet)
		var b strings.Builder
		for i := int64(0); i < n; i++ {
			b.WriteRune(alpha[r.intn(uint64(len(alpha)))])
		}
		return b.String(), ""
	case types.KList:
		lo, hi := intRange(t.Refine, size, true)
		n := drawInt(r, lo, hi)
		l := &List{}
		for i := int64(0); i < n; i++ {
			v, err := generate(t.Args[0], r, size, depth+1)
			if err != "" {
				return nil, err
			}
			l.Elems = append(l.Elems, v)
		}
		return l, ""
	case types.KMap:
		lo, hi := intRange(t.Refine, size, true)
		n := int(drawInt(r, lo, hi))
		var ks, vs []Value
		m := &Map{}
		for try := 0; len(m.Keys) < n && try < 10*n+10; try++ {
			k, err := generate(t.Args[0], r, size, depth+1)
			if err != "" {
				return nil, err
			}
			if _, dup := m.Get(k); dup {
				continue
			}
			v, err := generate(t.Args[1], r, size, depth+1)
			if err != "" {
				return nil, err
			}
			m = m.Put(k, v)
		}
		_, _ = ks, vs
		return m, ""
	case types.KNamed:
		args := map[string]*types.Type{}
		for i, p := range t.Decl.Params {
			if i < len(t.Args) {
				args[p] = t.Args[i]
			}
		}
		d := t.Decl
		if !d.Enum {
			rec := &Record{Decl: d, Fields: make([]Value, len(d.Fields))}
			for i, f := range d.Fields {
				v, err := generate(types.Subst(f.Type, args), r, size, depth+1)
				if err != "" {
					return nil, err
				}
				rec.Fields[i] = v
			}
			return rec, ""
		}
		var ci int
		if d == optDecl && r.intn(4) == 0 {
			ci = 1
		} else if d == optDecl {
			ci = 0
		} else {
			ci = int(r.intn(uint64(len(d.Cases))))
		}
		// deep in a recursive type, prefer a case without fields
		if depth > 3 {
			for i, c := range d.Cases {
				if len(c.Fields) == 0 {
					ci = i
					break
				}
			}
		}
		c := &Case{Decl: d, Index: ci}
		for _, f := range d.Cases[ci].Fields {
			v, err := generate(types.Subst(f.Type, args), r, size, depth+1)
			if err != "" {
				return nil, err
			}
			c.Fields = append(c.Fields, v)
		}
		return c, ""
	}
	return nil, "no generator for " + t.Text("")
}

// genRegex draws a string matching pat (a full-match pattern ^(?:...)$ from the checker).
func genRegex(pat string, r *splitMix) (Value, string) {
	re, err := syntax.Parse(pat, syntax.Perl)
	if err != nil {
		return nil, "bad pattern: " + err.Error()
	}
	var b strings.Builder
	genRe(re.Simplify(), r, &b, 0)
	return b.String(), ""
}

func genRe(re *syntax.Regexp, r *splitMix, b *strings.Builder, depth int) {
	if depth > 30 {
		return
	}
	switch re.Op {
	case syntax.OpLiteral:
		for _, c := range re.Rune {
			b.WriteRune(c)
		}
	case syntax.OpCharClass:
		total := 0
		for i := 0; i+1 < len(re.Rune); i += 2 {
			total += int(re.Rune[i+1]-re.Rune[i]) + 1
		}
		if total == 0 {
			return
		}
		// prefer printable ASCII when the class allows it
		k := int(r.intn(uint64(total)))
		for i := 0; i+1 < len(re.Rune); i += 2 {
			n := int(re.Rune[i+1]-re.Rune[i]) + 1
			if k < n {
				c := re.Rune[i] + rune(k)
				if c > 0x7e && re.Rune[i] <= 0x7e && re.Rune[i] >= 0x20 {
					c = re.Rune[i] + rune(k%(0x7f-int(re.Rune[i])))
				}
				if !utf8.ValidRune(c) {
					c = 'a'
				}
				b.WriteRune(c)
				return
			}
			k -= n
		}
	case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		b.WriteByte("abcxyz019"[r.intn(9)])
	case syntax.OpCapture:
		genRe(re.Sub[0], r, b, depth+1)
	case syntax.OpConcat:
		for _, s := range re.Sub {
			genRe(s, r, b, depth+1)
		}
	case syntax.OpAlternate:
		genRe(re.Sub[r.intn(uint64(len(re.Sub)))], r, b, depth+1)
	case syntax.OpStar, syntax.OpPlus, syntax.OpQuest, syntax.OpRepeat:
		lo, hi := 0, 4
		switch re.Op {
		case syntax.OpPlus:
			lo = 1
		case syntax.OpQuest:
			hi = 1
		case syntax.OpRepeat:
			lo, hi = re.Min, re.Max
			if hi < 0 {
				hi = lo + 4
			}
		}
		n := lo + int(r.intn(uint64(hi-lo+1)))
		for i := 0; i < n; i++ {
			genRe(re.Sub[0], r, b, depth+1)
		}
	}
}

// shrinkCandidates gives smaller variants of v, simplest first (docs/semantics.md section 11).
// The caller drops candidates that violate the type's refinements.
func shrinkCandidates(v Value, t *types.Type, depth int) []Value {
	t = types.Resolved(t)
	if depth > 4 || t == nil {
		return nil
	}
	var out []Value
	switch x := v.(type) {
	case int64:
		lo, hi := numRange(t.Refine, false)
		target := int64(0)
		if lo != nil && ratCeil(lo) > 0 {
			target = ratCeil(lo)
		}
		if hi != nil && ratFloor(hi) < 0 {
			target = ratFloor(hi)
		}
		if x != target {
			out = append(out, target)
			if mid := x - (x-target)/2; mid != x && mid != target {
				out = append(out, mid)
			}
			if x > target {
				out = append(out, x-1)
			} else {
				out = append(out, x+1)
			}
		}
	case *big.Int:
		if x.IsInt64() {
			for _, c := range shrinkCandidates(x.Int64(), t, depth) {
				out = append(out, big.NewInt(c.(int64)))
			}
		}
	case float64:
		if x != 0 {
			out = append(out, 0.0)
		}
		if tr := math.Trunc(x); tr != x {
			out = append(out, tr)
		}
		if h := math.Trunc(x / 2); h != x && h != 0 {
			out = append(out, h)
		}
	case Dec:
		if x.Unscaled.Sign() != 0 {
			out = append(out, Dec{Unscaled: new(big.Int), Scale: x.Scale})
			tr := new(big.Int).Quo(x.Unscaled, pow10(x.Scale))
			tr.Mul(tr, pow10(x.Scale))
			if tr.Cmp(x.Unscaled) != 0 {
				out = append(out, Dec{Unscaled: tr, Scale: x.Scale})
			}
		}
	case bool:
		if x {
			out = append(out, false)
		}
	case string:
		rs := []rune(x)
		if len(rs) > 0 {
			out = append(out, "")
			if len(rs) > 1 {
				out = append(out, string(rs[:len(rs)/2]), string(rs[len(rs)/2:]))
			}
			for i := range rs {
				out = append(out, string(rs[:i])+string(rs[i+1:]))
			}
			for i, c := range rs {
				if c != 'a' {
					s := append([]rune{}, rs...)
					s[i] = 'a'
					out = append(out, string(s))
				}
			}
		}
	case *List:
		n := len(x.Elems)
		if n > 0 {
			out = append(out, &List{})
			if n > 1 {
				out = append(out, &List{Elems: x.Elems[:n/2]}, &List{Elems: x.Elems[n/2:]})
			}
			for i := range x.Elems {
				out = append(out, &List{Elems: append(append([]Value{}, x.Elems[:i]...), x.Elems[i+1:]...)})
			}
			for i, el := range x.Elems {
				for _, c := range shrinkCandidates(el, t.Args[0], depth+1) {
					if refineFails(c, t.Args[0], 0) != "" {
						continue
					}
					l := append([]Value{}, x.Elems...)
					l[i] = c
					out = append(out, &List{Elems: l})
				}
			}
		}
	case *Map:
		if len(x.Keys) > 0 {
			out = append(out, &Map{})
			for _, k := range x.Keys {
				out = append(out, x.Remove(k))
			}
			for i, val := range x.Vals {
				for _, c := range shrinkCandidates(val, t.Args[1], depth+1) {
					if refineFails(c, t.Args[1], 0) != "" {
						continue
					}
					out = append(out, x.Put(x.Keys[i], c))
				}
			}
		}
	case *Record:
		args := declArgMap(t)
		for i, f := range x.Decl.Fields {
			ft := types.Subst(f.Type, args)
			for _, c := range shrinkCandidates(x.Fields[i], ft, depth+1) {
				if refineFails(c, ft, 0) != "" {
					continue
				}
				fs := append([]Value{}, x.Fields...)
				fs[i] = c
				out = append(out, &Record{Decl: x.Decl, Fields: fs})
			}
		}
	case *Case:
		for i := 0; i < x.Index; i++ {
			if len(x.Decl.Cases[i].Fields) == 0 {
				out = append(out, &Case{Decl: x.Decl, Index: i})
			}
		}
		args := declArgMap(t)
		for i, f := range x.Decl.Cases[x.Index].Fields {
			ft := types.Subst(f.Type, args)
			for _, c := range shrinkCandidates(x.Fields[i], ft, depth+1) {
				if refineFails(c, ft, 0) != "" {
					continue
				}
				fs := append([]Value{}, x.Fields...)
				fs[i] = c
				out = append(out, &Case{Decl: x.Decl, Index: x.Index, Fields: fs})
			}
		}
	}
	return out
}

func declArgMap(t *types.Type) map[string]*types.Type {
	args := map[string]*types.Type{}
	if t.Kind == types.KNamed {
		for i, p := range t.Decl.Params {
			if i < len(t.Args) {
				args[p] = t.Args[i]
			}
		}
	}
	return args
}
