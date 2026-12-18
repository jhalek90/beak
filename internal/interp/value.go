// Package interp is the Beak reference interpreter (milestone M3, docs/semantics.md). It runs a
// type-checked program directly from its syntax tree and the checker's types: examples, specs
// (with generators and shrinking) and single calls, with deterministic fakes for every effect.
// Its behavior defines the runtime semantics that every emitter must match
// (testdata/conformance, docs/conformance.md).
package interp

import (
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jhalek90/beak/internal/types"
)

// Value is a runtime value. Its dynamic type is one of: int64 (Int), *big.Int (Big), float64
// (Float), Dec, string (Str), bool (Bool), Unit, *List, *Map, *Record, *Case, *Func, *Chan, *Task.
type Value interface{}

// Unit is the value ().
type Unit struct{}

// List is an immutable list.
type List struct{ Elems []Value }

// Map is an immutable map; Keys are kept in ascending key order (spec.md 7.4).
type Map struct {
	Keys []Value
	Vals []Value
}

// Record is a record value; Fields follow the declaration order of Decl.Fields.
type Record struct {
	Decl   *types.TypeDecl
	Fields []Value
	fake   *fake // the state of a Fake record built by memdb(...) and friends
}

// Case is an enum value.
type Case struct {
	Decl   *types.TypeDecl
	Index  int
	Fields []Value
}

// Name gives the case name.
func (c *Case) Name() string { return c.Decl.Cases[c.Index].Name }

// Dec is a decimal: Unscaled * 10^-Scale (spec.md 7.1).
type Dec struct {
	Unscaled *big.Int
	Scale    int
}

// DecMaxDigits is the most significant digits a Dec may hold; more traps (E611).
const DecMaxDigits = 28

func someV(v Value) *Case { return &Case{Decl: optDecl, Index: 0, Fields: []Value{v}} }
func noneV() *Case        { return &Case{Decl: optDecl, Index: 1} }
func okV(v Value) *Case   { return &Case{Decl: resultDecl, Index: 0, Fields: []Value{v}} }
func errV(v Value) *Case  { return &Case{Decl: resultDecl, Index: 1, Fields: []Value{v}} }

func isCase(v Value, name string) bool {
	c, ok := v.(*Case)
	return ok && c.Name() == name
}

// ---- equality and order ----

// Equal is structural equality (spec.md 7.5). Float follows IEEE-754 (NaN != NaN).
func Equal(a, b Value) bool {
	switch x := a.(type) {
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	case *big.Int:
		y, ok := b.(*big.Int)
		return ok && x.Cmp(y) == 0
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case Dec:
		y, ok := b.(Dec)
		return ok && decCmp(x, y) == 0
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case Unit:
		_, ok := b.(Unit)
		return ok
	case *List:
		y, ok := b.(*List)
		if !ok || len(x.Elems) != len(y.Elems) {
			return false
		}
		for i := range x.Elems {
			if !Equal(x.Elems[i], y.Elems[i]) {
				return false
			}
		}
		return true
	case *Map:
		y, ok := b.(*Map)
		if !ok || len(x.Keys) != len(y.Keys) {
			return false
		}
		for i := range x.Keys {
			if !Equal(x.Keys[i], y.Keys[i]) || !Equal(x.Vals[i], y.Vals[i]) {
				return false
			}
		}
		return true
	case *Record:
		y, ok := b.(*Record)
		if !ok || x.Decl.Name != y.Decl.Name || len(x.Fields) != len(y.Fields) {
			return false
		}
		for i := range x.Fields {
			if !Equal(x.Fields[i], y.Fields[i]) {
				return false
			}
		}
		return true
	case *Case:
		y, ok := b.(*Case)
		if !ok || x.Name() != y.Name() || len(x.Fields) != len(y.Fields) {
			return false
		}
		for i := range x.Fields {
			if !Equal(x.Fields[i], y.Fields[i]) {
				return false
			}
		}
		return true
	}
	return a == b
}

// Compare orders two values of one ordered type (numbers, Str by code point, Bool with false
// first, payload-free enums by declaration). Map keys use it.
func Compare(a, b Value) int {
	switch x := a.(type) {
	case int64:
		y := b.(int64)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	case *big.Int:
		return x.Cmp(b.(*big.Int))
	case float64:
		y := b.(float64)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		case x == y:
			return 0
		}
		// NaN: order NaN after every number so sorting is total
		if math.IsNaN(x) && math.IsNaN(y) {
			return 0
		}
		if math.IsNaN(x) {
			return 1
		}
		return -1
	case Dec:
		return decCmp(x, b.(Dec))
	case string:
		return strings.Compare(x, b.(string)) // byte order of UTF-8 = code point order
	case bool:
		y := b.(bool)
		switch {
		case x == y:
			return 0
		case !x:
			return -1
		}
		return 1
	case *Case:
		y := b.(*Case)
		return x.Index - y.Index
	}
	return 0
}

// ---- maps ----

func (m *Map) find(k Value) (int, bool) {
	i := sort.Search(len(m.Keys), func(i int) bool { return Compare(m.Keys[i], k) >= 0 })
	return i, i < len(m.Keys) && Compare(m.Keys[i], k) == 0
}

// Get gives the value for k.
func (m *Map) Get(k Value) (Value, bool) {
	i, ok := m.find(k)
	if !ok {
		return nil, false
	}
	return m.Vals[i], true
}

// Put gives a new map with k set to v.
func (m *Map) Put(k, v Value) *Map {
	i, ok := m.find(k)
	n := &Map{Keys: make([]Value, 0, len(m.Keys)+1), Vals: make([]Value, 0, len(m.Keys)+1)}
	n.Keys = append(n.Keys, m.Keys[:i]...)
	n.Vals = append(n.Vals, m.Vals[:i]...)
	if ok {
		k = m.Keys[i] // an equal key (1.0d for 1.00d) keeps the stored spelling
		i++
	}
	n.Keys = append(n.Keys, k)
	n.Vals = append(n.Vals, v)
	n.Keys = append(n.Keys, m.Keys[i:]...)
	n.Vals = append(n.Vals, m.Vals[i:]...)
	return n
}

// Remove gives a new map without k.
func (m *Map) Remove(k Value) *Map {
	i, ok := m.find(k)
	if !ok {
		return m
	}
	n := &Map{Keys: append(append([]Value{}, m.Keys[:i]...), m.Keys[i+1:]...),
		Vals: append(append([]Value{}, m.Vals[:i]...), m.Vals[i+1:]...)}
	return n
}

// mapFrom builds a map from entries in any order; a later key replaces an earlier one.
func mapFrom(keys, vals []Value) *Map {
	idx := make([]int, len(keys))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return Compare(keys[idx[a]], keys[idx[b]]) < 0 })
	m := &Map{}
	for _, i := range idx {
		if n := len(m.Keys); n > 0 && Compare(m.Keys[n-1], keys[i]) == 0 {
			m.Vals[n-1] = vals[i]
			continue
		}
		m.Keys = append(m.Keys, keys[i])
		m.Vals = append(m.Vals, vals[i])
	}
	return m
}

// ---- Dec ----

var bigTen = big.NewInt(10)

func pow10(n int) *big.Int { return new(big.Int).Exp(bigTen, big.NewInt(int64(n)), nil) }

func decAlign(a, b Dec) (*big.Int, *big.Int, int) {
	switch {
	case a.Scale == b.Scale:
		return a.Unscaled, b.Unscaled, a.Scale
	case a.Scale < b.Scale:
		return new(big.Int).Mul(a.Unscaled, pow10(b.Scale-a.Scale)), b.Unscaled, b.Scale
	}
	return a.Unscaled, new(big.Int).Mul(b.Unscaled, pow10(a.Scale-b.Scale)), a.Scale
}

func decCmp(a, b Dec) int {
	x, y, _ := decAlign(a, b)
	return x.Cmp(y)
}

// decDigits counts the significant digits of the unscaled value.
func decDigits(u *big.Int) int {
	if u.Sign() == 0 {
		return 1
	}
	return len(new(big.Int).Abs(u).String())
}

// parseDec reads 12.50 or -3 or 1e3 (the exponent sets the scale to max(0, -exp + fraction)).
func parseDec(s string) (Dec, bool) {
	s = strings.ReplaceAll(s, "_", "")
	s = strings.TrimSuffix(s, "d")
	exp := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return Dec{}, false
		}
		exp = e
		s = s[:i]
	}
	neg := false
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		neg = s[0] == '-'
		s = s[1:]
	}
	if s == "" {
		return Dec{}, false
	}
	scale := 0
	if i := strings.IndexByte(s, '.'); i >= 0 {
		scale = len(s) - i - 1
		s = s[:i] + s[i+1:]
		if s == "" {
			return Dec{}, false
		}
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return Dec{}, false
		}
	}
	u, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return Dec{}, false
	}
	scale -= exp
	if scale < 0 {
		u.Mul(u, pow10(-scale))
		scale = 0
	}
	if neg {
		u.Neg(u)
	}
	return Dec{Unscaled: u, Scale: scale}, true
}

func (d Dec) String() string {
	s := new(big.Int).Abs(d.Unscaled).String()
	neg := d.Unscaled.Sign() < 0
	if d.Scale > 0 {
		if len(s) <= d.Scale {
			s = strings.Repeat("0", d.Scale-len(s)+1) + s
		}
		s = s[:len(s)-d.Scale] + "." + s[len(s)-d.Scale:]
	}
	if neg {
		s = "-" + s
	}
	return s
}

// decRat gives the exact value as a rational.
func decRat(d Dec) *big.Rat {
	return new(big.Rat).SetFrac(d.Unscaled, pow10(d.Scale))
}

// roundHalfEven divides n by d (d > 0 after sign handling) and rounds half to even.
func roundHalfEven(n, d *big.Int) *big.Int {
	if d.Sign() < 0 {
		n, d = new(big.Int).Neg(n), new(big.Int).Neg(d)
	}
	q, r := new(big.Int).QuoRem(n, d, new(big.Int))
	if r.Sign() == 0 {
		return q
	}
	twice := new(big.Int).Abs(r)
	twice.Lsh(twice, 1)
	c := twice.Cmp(d)
	if c > 0 || (c == 0 && q.Bit(0) == 1) {
		if n.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q
}

// ---- Float text ----

// FormatFloat gives the text form of a Float (spec.md 7.5): the shortest decimal that reads back
// to the same double; integral values keep ".0"; exponent form when |x| >= 1e21 or |x| < 1e-6;
// NaN, Inf, -Inf.
func FormatFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Inf"
	case math.IsInf(f, -1):
		return "-Inf"
	case f == 0:
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	a := math.Abs(f)
	if a >= 1e21 || a < 1e-6 {
		s := strconv.FormatFloat(f, 'e', -1, 64) // 1.5e+21, 1e-07
		mant, exp, _ := strings.Cut(s, "e")
		sign := exp[0]
		digits := strings.TrimLeft(exp[1:], "0")
		return mant + "e" + string(sign) + digits
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.ContainsAny(s, ".") {
		s += ".0"
	}
	return s
}

// ---- text form ----

// Text gives the text form of a value (spec.md 7.5): a Str at top level is as is.
func Text(v Value) string {
	if s, ok := v.(string); ok {
		return s
	}
	var b strings.Builder
	writeText(&b, v)
	return b.String()
}

// Literal gives the text form with a Str quoted (the form inside collections).
func Literal(v Value) string {
	var b strings.Builder
	writeText(&b, v)
	return b.String()
}

func writeText(b *strings.Builder, v Value) {
	switch x := v.(type) {
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case *big.Int:
		b.WriteString(x.String())
	case float64:
		b.WriteString(FormatFloat(x))
	case Dec:
		b.WriteString(x.String())
	case string:
		quote(b, x)
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case Unit:
		b.WriteString("()")
	case *List:
		b.WriteByte('[')
		for i, e := range x.Elems {
			if i > 0 {
				b.WriteByte(',')
			}
			writeText(b, e)
		}
		b.WriteByte(']')
	case *Map:
		b.WriteByte('{')
		for i := range x.Keys {
			if i > 0 {
				b.WriteByte(',')
			}
			writeText(b, x.Keys[i])
			b.WriteByte(':')
			writeText(b, x.Vals[i])
		}
		b.WriteByte('}')
	case *Record:
		b.WriteString(x.Decl.Name)
		b.WriteByte('{')
		for i, f := range x.Decl.Fields {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(f.Name)
			b.WriteByte(':')
			writeText(b, x.Fields[i])
		}
		b.WriteByte('}')
	case *Case:
		b.WriteString(x.Name())
		if len(x.Fields) > 0 {
			b.WriteByte('(')
			for i, f := range x.Fields {
				if i > 0 {
					b.WriteByte(',')
				}
				writeText(b, f)
			}
			b.WriteByte(')')
		}
	case *Func:
		b.WriteString("<fn>")
	case *Chan:
		b.WriteString("<chan>")
	case *Task:
		b.WriteString("<task>")
	default:
		b.WriteString("<?>")
	}
}

// quote writes a Beak string literal: escapes for " \ newline tab CR NUL and other control
// characters, and {{ }} for braces.
func quote(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		case 0:
			b.WriteString(`\0`)
		case '{':
			b.WriteString("{{")
		case '}':
			b.WriteString("}}")
		default:
			if r < 0x20 || r == 0x7f {
				b.WriteString(`\u{` + strconv.FormatInt(int64(r), 16) + `}`)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}

// ---- strings ----

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// runeSlice gives code points [from,to) of s, clamped to [0,len].
func runeSlice(s string, from, to int64) string {
	n := int64(runeLen(s))
	from, to = clamp(from, n), clamp(to, n)
	if from >= to {
		return ""
	}
	i := int64(0)
	start, end := len(s), len(s)
	for off := range s {
		if i == from {
			start = off
		}
		if i == to {
			end = off
			break
		}
		i++
	}
	return s[start:end]
}

func clamp(i, n int64) int64 {
	if i < 0 {
		return 0
	}
	if i > n {
		return n
	}
	return i
}
