package beakrt

import (
	"math"
	"math/big"
	"reflect"
	"sort"
	"strings"
)

// ---- Map ----

// Map is Beak's immutable Map<K,V>: keys kept in ascending key order (spec.md 7.4). The zero
// Map is the empty map. Operations give new maps and never change the receiver.
type Map[K, V any] struct {
	keys []K
	vals []V
}

// mapLike lets the reflect-free walkers (Eq, Text, JSON) see any Map[K,V].
type mapLike interface {
	mapLen() int
	mapKey(i int) any
	mapVal(i int) any
}

func (m Map[K, V]) mapLen() int      { return len(m.keys) }
func (m Map[K, V]) mapKey(i int) any { return m.keys[i] }
func (m Map[K, V]) mapVal(i int) any { return m.vals[i] }
func (m Map[K, V]) Len() int         { return len(m.keys) }
func (m Map[K, V]) Key(i int) K      { return m.keys[i] }
func (m Map[K, V]) Val(i int) V      { return m.vals[i] }
func (m Map[K, V]) find(k K) (int, bool) {
	i := sort.Search(len(m.keys), func(i int) bool { return Cmp(m.keys[i], k) >= 0 })
	return i, i < len(m.keys) && Cmp(m.keys[i], k) == 0
}

// Has reports whether k is a key.
func (m Map[K, V]) Has(k K) bool {
	_, ok := m.find(k)
	return ok
}

// Get gives the value for k.
func (m Map[K, V]) Get(k K) (V, bool) {
	i, ok := m.find(k)
	if !ok {
		var z V
		return z, false
	}
	return m.vals[i], true
}

// put gives a new map with k set to v; an equal key keeps the stored spelling.
func (m Map[K, V]) put(k K, v V) Map[K, V] {
	i, ok := m.find(k)
	n := Map[K, V]{keys: make([]K, 0, len(m.keys)+1), vals: make([]V, 0, len(m.keys)+1)}
	n.keys = append(n.keys, m.keys[:i]...)
	n.vals = append(n.vals, m.vals[:i]...)
	if ok {
		k = m.keys[i]
		i++
	}
	n.keys = append(n.keys, k)
	n.vals = append(n.vals, v)
	n.keys = append(n.keys, m.keys[i:]...)
	n.vals = append(n.vals, m.vals[i:]...)
	return n
}

func (m Map[K, V]) remove(k K) Map[K, V] {
	i, ok := m.find(k)
	if !ok {
		return m
	}
	return Map[K, V]{keys: append(append([]K{}, m.keys[:i]...), m.keys[i+1:]...),
		vals: append(append([]V{}, m.vals[:i]...), m.vals[i+1:]...)}
}

// MapOf builds a map from entries in source order: a later equal key replaces the value and
// keeps the first key.
func MapOf[K, V any](es ...Entry[K, V]) Map[K, V] {
	idx := make([]int, len(es))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return Cmp(es[idx[a]].Key, es[idx[b]].Key) < 0 })
	m := Map[K, V]{}
	for _, i := range idx {
		if n := len(m.keys); n > 0 && Cmp(m.keys[n-1], es[i].Key) == 0 {
			m.vals[n-1] = es[i].Value
			continue
		}
		m.keys = append(m.keys, es[i].Key)
		m.vals = append(m.vals, es[i].Value)
	}
	return m
}

// ---- Opt and Result payloads ----

// payloader gives the payload of Opt and Result values (as a generated case struct's fields).
type payloader interface {
	beakPayload() []any
}

func (o Opt[T]) beakPayload() []any {
	if o.Ok {
		return []any{o.Value}
	}
	return nil
}

func (r Result[T, E]) beakPayload() []any {
	if r.Ok {
		return []any{r.Value}
	}
	return []any{r.Error}
}

// ---- reflection helpers ----

// structFields gives the Beak field names and values of a record or case struct, in
// declaration order (unexported fields are skipped).
func structFields(v any) ([]string, []any) {
	if p, ok := v.(payloader); ok {
		vals := p.beakPayload()
		names := make([]string, len(vals))
		return names, vals
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return nil, nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, nil
	}
	rt := rv.Type()
	var names []string
	var vals []any
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if f.PkgPath != "" {
			continue
		}
		name := f.Tag.Get("beak")
		if name == "" {
			name = f.Name
		}
		names = append(names, name)
		vals = append(vals, rv.Field(i).Interface())
	}
	return names, vals
}

// sliceElems gives the elements of a Go slice value (a Beak List), ok false for anything else.
func sliceElems(v any) ([]any, bool) {
	switch x := v.(type) {
	case []int64:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out, true
	case []string:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out, true
	case []any:
		return x, true
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice {
		return nil, false
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}
	return out, true
}

// ---- equality and order ----

// Eq is Beak's structural equality (semantics.md 4): Float by IEEE (NaN != NaN, also inside
// collections), Dec by value, records by type name and fields, cases by name and payload.
func Eq(a, b any) bool {
	switch x := a.(type) {
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case *big.Int:
		y, ok := b.(*big.Int)
		return ok && x.Cmp(y) == 0
	case Dec:
		y, ok := b.(Dec)
		return ok && decCmp(x, y) == 0
	case Unit:
		_, ok := b.(Unit)
		return ok
	case nil:
		return b == nil
	}
	if x, ok := a.(mapLike); ok {
		y, ok := b.(mapLike)
		if !ok || x.mapLen() != y.mapLen() {
			return false
		}
		for i := 0; i < x.mapLen(); i++ {
			if !Eq(x.mapKey(i), y.mapKey(i)) || !Eq(x.mapVal(i), y.mapVal(i)) {
				return false
			}
		}
		return true
	}
	if x, ok := a.(Case); ok {
		y, ok := b.(Case)
		if !ok {
			return false
		}
		nx, _ := x.BeakCase()
		ny, _ := y.BeakCase()
		if nx != ny {
			return false
		}
		return eqAll(a, b)
	}
	if x, ok := a.(Record); ok {
		y, ok := b.(Record)
		if !ok || x.BeakName() != y.BeakName() {
			return false
		}
		return eqAll(a, b)
	}
	if xs, ok := sliceElems(a); ok {
		ys, ok := sliceElems(b)
		if !ok || len(xs) != len(ys) {
			return false
		}
		for i := range xs {
			if !Eq(xs[i], ys[i]) {
				return false
			}
		}
		return true
	}
	ra, rb := reflect.ValueOf(a), reflect.ValueOf(b)
	if ra.Kind() == reflect.Struct && rb.Kind() == reflect.Struct && ra.Type() == rb.Type() {
		return eqAll(a, b)
	}
	if ra.Comparable() && rb.Comparable() {
		return a == b
	}
	return false
}

func eqAll(a, b any) bool {
	_, xs := structFields(a)
	_, ys := structFields(b)
	if len(xs) != len(ys) {
		return false
	}
	for i := range xs {
		if !Eq(xs[i], ys[i]) {
			return false
		}
	}
	return true
}

// Cmp is the total order of ordered values (numbers, Str by code point, Bool false first,
// payload-free cases by declaration; Float with NaN after every number, all NaNs equal). Map keys,
// sort and min/max over lists use it.
func Cmp(a, b any) int {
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
		if math.IsNaN(x) && math.IsNaN(y) {
			return 0
		}
		if math.IsNaN(x) {
			return 1
		}
		return -1
	case string:
		return strings.Compare(x, b.(string))
	case bool:
		y := b.(bool)
		switch {
		case x == y:
			return 0
		case !x:
			return -1
		}
		return 1
	case *big.Int:
		return x.Cmp(b.(*big.Int))
	case Dec:
		return decCmp(x, b.(Dec))
	case Unit:
		return 0
	}
	if x, ok := a.(Case); ok {
		if y, ok := b.(Case); ok {
			_, i := x.BeakCase()
			_, j := y.BeakCase()
			if i != j {
				if i < j {
					return -1
				}
				return 1
			}
			_, xs := structFields(a)
			_, ys := structFields(b)
			return cmpSeq(xs, ys)
		}
	}
	if xs, ok := sliceElems(a); ok {
		ys, _ := sliceElems(b)
		return cmpSeq(xs, ys)
	}
	if _, ok := a.(Record); ok {
		_, xs := structFields(a)
		_, ys := structFields(b)
		return cmpSeq(xs, ys)
	}
	return 0
}

func cmpSeq(xs, ys []any) int {
	for i := 0; i < len(xs) && i < len(ys); i++ {
		if c := Cmp(xs[i], ys[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(xs) < len(ys):
		return -1
	case len(xs) > len(ys):
		return 1
	}
	return 0
}

// less is the `<` of Beak: IEEE for Float, else Cmp.
func less(a, b any) bool {
	if f, ok := a.(float64); ok {
		return f < b.(float64)
	}
	return Cmp(a, b) < 0
}
