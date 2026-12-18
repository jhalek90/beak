package beakrt

import (
	"math"
	"math/big"
	"strings"
)

// Type is a runtime type descriptor: generated code builds one for every type a refinement
// check (Check), json.decode (JsonDecode) or a spec input (Decode) needs. It is opaque.
type Type interface {
	desc() *tdesc
}

type kind int

const (
	kInt kind = iota
	kBig
	kFloat
	kDec
	kStr
	kBool
	kUnit
	kList
	kMap
	kOpt
	kResult
	kRecord
	kEnum
	kOpaque
	kLazy
	kRefine
)

type tdesc struct {
	kind   kind
	name   string // records, enums, opaque types: the Beak name for messages
	args   []Type // List: elem; Map: key, value; Opt: T; Result: T, E
	fields []Field
	cases  []CaseT
	mk     func(vals []any) any
	mkList func(elems []any) any
	mkMap  func(keys, vals []any) any
	mkOpt  func(v any, ok bool) any
	lazy   func() Type
	base   Type
	preds  []Pred
}

func (t *tdesc) desc() *tdesc { return t }

// Field is a record field or case payload field of a descriptor.
type Field struct {
	Name string
	Type Type
}

// CaseT is one case of an enum descriptor; Make builds the case value from its payload.
type CaseT struct {
	Name   string
	Fields []Field
	Make   func(vals []any) any
}

// The descriptors of the scalar types.
var (
	TInt    Type = &tdesc{kind: kInt}
	TBig    Type = &tdesc{kind: kBig}
	TFloat  Type = &tdesc{kind: kFloat}
	TDec    Type = &tdesc{kind: kDec}
	TStr    Type = &tdesc{kind: kStr}
	TBool   Type = &tdesc{kind: kBool}
	TUnit   Type = &tdesc{kind: kUnit}
	TFake   Type = &tdesc{kind: kOpaque, name: "Fake"}
	TOpaque Type = &tdesc{kind: kOpaque, name: "Fn"}
)

// TList describes List<T>.
func TList[T any](elem Type) Type {
	return &tdesc{kind: kList, args: []Type{elem}, mkList: func(es []any) any {
		out := make([]T, len(es))
		for i, e := range es {
			out[i] = e.(T)
		}
		return out
	}}
}

// TMap describes Map<K,V>.
func TMap[K, V any](k, v Type) Type {
	return &tdesc{kind: kMap, args: []Type{k, v}, mkMap: func(ks, vs []any) any {
		es := make([]Entry[K, V], len(ks))
		for i := range ks {
			es[i] = Entry[K, V]{Key: ks[i].(K), Value: vs[i].(V)}
		}
		return MapOf(es...)
	}}
}

// TOpt describes Opt<T>.
func TOpt[T any](t Type) Type {
	return &tdesc{kind: kOpt, args: []Type{t}, mkOpt: func(v any, ok bool) any {
		if !ok {
			return None[T]()
		}
		return Some(v.(T))
	}}
}

// TResult describes Result<T,E>.
func TResult[T, E any](t, e Type) Type {
	return &tdesc{kind: kResult, args: []Type{t, e}, mkOpt: func(v any, ok bool) any {
		if ok {
			return Ok[T, E](v.(T))
		}
		return Err[T, E](v.(E))
	}}
}

// TRecord describes a record: fields in declaration order (read back by struct field index)
// and make building the struct from field values.
func TRecord(name string, fields []Field, mk func(vals []any) any) Type {
	return &tdesc{kind: kRecord, name: name, fields: fields, mk: mk}
}

// TEnum describes an enum; a value's case is found by its BeakCase index.
func TEnum(name string, cases []CaseT) Type {
	return &tdesc{kind: kEnum, name: name, cases: cases}
}

// TEntry describes Entry<K,V>.
func TEntry[K, V any](k, v Type) Type {
	return TRecord("Entry", []Field{{"key", k}, {"value", v}}, func(vs []any) any {
		return Entry[K, V]{Key: vs[0].(K), Value: vs[1].(V)}
	})
}

// TRequest and TResponse describe the prelude records.
var (
	TRequest = TRecord("Request", []Field{{"method", TStr}, {"body", TStr}}, func(vs []any) any {
		return Request{Method: vs[0].(string), Body: vs[1].(string)}
	})
	TResponse = TRecord("Response", []Field{{"status", TInt}, {"body", TStr}}, func(vs []any) any {
		return Response{Status: vs[0].(int64), Body: vs[1].(string)}
	})
)

// TLazy defers building a descriptor (recursive and cross-module types).
func TLazy(f func() Type) Type { return &tdesc{kind: kLazy, lazy: f} }

// Refine adds refinement predicates to t.
func Refine(t Type, preds ...Pred) Type { return &tdesc{kind: kRefine, base: t, preds: preds} }

// resolve follows lazy and refinement wrappers, collecting the predicates (outer first).
func resolve(t Type) (*tdesc, []Pred) {
	var preds []Pred
	for i := 0; i < 1000; i++ {
		d := t.desc()
		switch d.kind {
		case kLazy:
			t = d.lazy()
		case kRefine:
			preds = append(preds, d.preds...)
			t = d.base
		default:
			return d, preds
		}
	}
	Fail("E901", "", "type descriptor too deep")
	return nil, nil
}

func typeText(t Type) string {
	d, _ := resolve(t)
	switch d.kind {
	case kInt:
		return "Int"
	case kBig:
		return "Big"
	case kFloat:
		return "Float"
	case kDec:
		return "Dec"
	case kStr:
		return "Str"
	case kBool:
		return "Bool"
	case kUnit:
		return "Unit"
	case kList:
		return "List<" + typeText(d.args[0]) + ">"
	case kMap:
		return "Map<" + typeText(d.args[0]) + "," + typeText(d.args[1]) + ">"
	case kOpt:
		return "Opt<" + typeText(d.args[0]) + ">"
	case kResult:
		return "Result<" + typeText(d.args[0]) + "," + typeText(d.args[1]) + ">"
	}
	return d.name
}

// ---- predicates ----

type predKind int

const (
	pCmp predKind = iota
	pRange
	pLenCmp
	pLenRange
	pRe
)

// Pred is a refinement predicate.
type Pred struct {
	kind   predKind
	op     string
	lo, hi *big.Rat
	re     string
	text   string
}

func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		Fail("E901", "", "bad bound "+s)
	}
	return r
}

// PCmp is `op lo` (>=0).
func PCmp(op, lo, text string) Pred { return Pred{kind: pCmp, op: op, lo: rat(lo), text: text} }

// PRange is lo..hi.
func PRange(lo, hi, text string) Pred {
	return Pred{kind: pRange, lo: rat(lo), hi: rat(hi), text: text}
}

// PLenCmp is `len op lo`.
func PLenCmp(op, lo, text string) Pred { return Pred{kind: pLenCmp, op: op, lo: rat(lo), text: text} }

// PLenRange is `len lo..hi`.
func PLenRange(lo, hi, text string) Pred {
	return Pred{kind: pLenRange, lo: rat(lo), hi: rat(hi), text: text}
}

// PRe is a full match of re in the portable dialect.
func PRe(re, text string) Pred { return Pred{kind: pRe, re: re, text: text} }

func numRat(v any) *big.Rat {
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

func valueLen(v any) int {
	switch c := v.(type) {
	case string:
		return int(LenStr(c))
	case mapLike:
		return c.mapLen()
	}
	if xs, ok := sliceElems(v); ok {
		return len(xs)
	}
	return 0
}

func predHolds(p Pred, v any) bool {
	var x *big.Rat
	switch p.kind {
	case pRe:
		s, ok := v.(string)
		return ok && Matches(s, p.re)
	case pLenCmp, pLenRange:
		x = new(big.Rat).SetInt64(int64(valueLen(v)))
	default:
		x = numRat(v)
		if x == nil {
			if f, ok := v.(float64); ok && math.IsInf(f, 0) {
				if p.kind == pRange {
					return false
				}
				switch p.op {
				case "!=":
					return true
				case ">", ">=":
					return f > 0
				case "<", "<=":
					return f < 0
				}
			}
			return false
		}
	}
	if p.kind == pRange || p.kind == pLenRange {
		return x.Cmp(p.lo) >= 0 && x.Cmp(p.hi) <= 0
	}
	c := x.Cmp(p.lo)
	switch p.op {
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

// refineFails checks v against t's refinements, at the top level and inside; "" when they hold.
func refineFails(v any, t Type, depth int) string {
	if depth > 64 {
		return ""
	}
	d, preds := resolve(t)
	for _, p := range preds {
		if !predHolds(p, v) {
			return Literal(v) + " violates " + p.text
		}
	}
	switch d.kind {
	case kList:
		if xs, ok := sliceElems(v); ok {
			for _, e := range xs {
				if w := refineFails(e, d.args[0], depth+1); w != "" {
					return w
				}
			}
		}
	case kMap:
		if m, ok := v.(mapLike); ok {
			for i := 0; i < m.mapLen(); i++ {
				if w := refineFails(m.mapKey(i), d.args[0], depth+1); w != "" {
					return w
				}
				if w := refineFails(m.mapVal(i), d.args[1], depth+1); w != "" {
					return w
				}
			}
		}
	case kOpt:
		if o, ok := v.(payloader); ok {
			if p := o.beakPayload(); len(p) == 1 {
				return refineFails(p[0], d.args[0], depth+1)
			}
		}
	case kResult:
		if c, ok := v.(Case); ok {
			_, idx := c.BeakCase()
			p := v.(payloader).beakPayload()
			return refineFails(p[0], d.args[idx], depth+1)
		}
	case kRecord:
		_, vals := structFields(v)
		for i, f := range d.fields {
			if i < len(vals) {
				if w := refineFails(vals[i], f.Type, depth+1); w != "" {
					return f.Name + ": " + w
				}
			}
		}
	case kEnum:
		if c, ok := v.(Case); ok {
			_, idx := c.BeakCase()
			if idx >= 0 && idx < len(d.cases) {
				_, vals := structFields(v)
				for i, f := range d.cases[idx].Fields {
					if i < len(vals) {
						if w := refineFails(vals[i], f.Type, depth+1); w != "" {
							return w
						}
					}
				}
			}
		}
	}
	return ""
}

// Check is a runtime refinement check (semantics.md 5): a violation traps E615 at at.
func Check[T any](v T, ty Type, at string) T {
	if w := refineFails(v, ty, 0); w != "" {
		Fail("E615", at, "refinement check failed: "+w)
	}
	return v
}

// Decode decodes a spec input (json.encode's form) into a value of ty; an error is E901.
func Decode[T any](ty Type, text string) T {
	v, err := jsonDecode(text, ty)
	if err != "" {
		Fail("E901", "", "spec input "+strings.TrimPrefix(err, "json: "))
	}
	return v.(T)
}
