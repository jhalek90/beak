package beakrt

import "sort"

// ---- lists (immutable: every operation gives a new slice) ----

// Concat is a+b on lists.
func Concat[T any](a, b []T) []T {
	out := make([]T, 0, len(a)+len(b))
	return append(append(out, a...), b...)
}

// Contains is x in xs (by Beak equality).
func Contains[T any](xs []T, x T) bool {
	for _, e := range xs {
		if Eq(e, x) {
			return true
		}
	}
	return false
}

// Count counts the elements equal to x.
func Count[T any](xs []T, x T) int64 {
	n := int64(0)
	for _, e := range xs {
		if Eq(e, x) {
			n++
		}
	}
	return n
}

// FilterList keeps the elements f accepts, in order.
func FilterList[T any](xs []T, f func(T) bool) []T {
	out := []T{}
	for _, e := range xs {
		if f(e) {
			out = append(out, e)
		}
	}
	return out
}

// MapList applies f to every element, left to right.
func MapList[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, len(xs))
	for i, e := range xs {
		out[i] = f(e)
	}
	return out
}

// Fold goes left to right.
func Fold[T, A any](xs []T, init A, f func(A, T) A) A {
	acc := init
	for _, e := range xs {
		acc = f(acc, e)
	}
	return acc
}

// MinList gives the first of the smallest elements, None for an empty list.
func MinList[T any](xs []T) Opt[T] {
	if len(xs) == 0 {
		return None[T]()
	}
	best := xs[0]
	for _, e := range xs[1:] {
		if Cmp(e, best) < 0 {
			best = e
		}
	}
	return Some(best)
}

// MaxList gives the first of the largest elements, None for an empty list.
func MaxList[T any](xs []T) Opt[T] {
	if len(xs) == 0 {
		return None[T]()
	}
	best := xs[0]
	for _, e := range xs[1:] {
		if Cmp(best, e) < 0 {
			best = e
		}
	}
	return Some(best)
}

// Sort is a stable ascending sort.
func Sort[T any](xs []T) []T {
	out := append([]T{}, xs...)
	sort.SliceStable(out, func(i, j int) bool { return Cmp(out[i], out[j]) < 0 })
	return out
}

// SortBy is a stable sort by f's key (f runs once per element, in order).
func SortBy[T, K any](xs []T, f func(T) K) []T {
	keys := make([]K, len(xs))
	for i, e := range xs {
		keys[i] = f(e)
	}
	idx := make([]int, len(xs))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return Cmp(keys[idx[i]], keys[idx[j]]) < 0 })
	out := make([]T, len(xs))
	for i, k := range idx {
		out[i] = xs[k]
	}
	return out
}

// GroupBy maps each key to the elements with that key, in list order.
func GroupBy[T, K any](xs []T, f func(T) K) Map[K, []T] {
	m := Map[K, []T]{}
	for _, e := range xs {
		k := f(e)
		i, ok := m.find(k)
		if !ok {
			m = m.put(k, []T{})
			i, _ = m.find(k)
		}
		m.vals[i] = append(append([]T{}, m.vals[i]...), e)
	}
	return m
}

// Distinct keeps the first of equal elements, in order.
func Distinct[T any](xs []T) []T {
	out := []T{}
	for _, e := range xs {
		dup := false
		for _, o := range out {
			if Eq(o, e) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, e)
		}
	}
	return out
}

// First gives the first element.
func First[T any](xs []T) Opt[T] {
	if len(xs) == 0 {
		return None[T]()
	}
	return Some(xs[0])
}

// Last gives the last element.
func Last[T any](xs []T) Opt[T] {
	if len(xs) == 0 {
		return None[T]()
	}
	return Some(xs[len(xs)-1])
}

// AtList gives the element at i, None outside [0,len).
func AtList[T any](xs []T, i int64) Opt[T] {
	if i < 0 || i >= int64(len(xs)) {
		return None[T]()
	}
	return Some(xs[i])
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

// SliceList gives elements [a,b) after clamping both ends.
func SliceList[T any](xs []T, a, b int64) []T {
	n := int64(len(xs))
	a, b = clamp(a, n), clamp(b, n)
	if a >= b {
		return []T{}
	}
	return append([]T{}, xs[a:b]...)
}

// Range is [a,b).
func Range(a, b int64) []int64 {
	out := []int64{}
	for i := a; i < b; i++ {
		out = append(out, i)
	}
	return out
}

// Reverse gives the elements in reverse order.
func Reverse[T any](xs []T) []T {
	out := make([]T, len(xs))
	for i, e := range xs {
		out[len(xs)-1-i] = e
	}
	return out
}

// Any stops at the first element f accepts.
func Any[T any](xs []T, f func(T) bool) bool {
	for _, e := range xs {
		if f(e) {
			return true
		}
	}
	return false
}

// All stops at the first element f rejects.
func All[T any](xs []T, f func(T) bool) bool {
	for _, e := range xs {
		if !f(e) {
			return false
		}
	}
	return true
}

// FindList gives the first element f accepts.
func FindList[T any](xs []T, f func(T) bool) Opt[T] {
	for _, e := range xs {
		if f(e) {
			return Some(e)
		}
	}
	return None[T]()
}

// FlatMap concatenates f's lists in order.
func FlatMap[T, U any](xs []T, f func(T) []U) []U {
	out := []U{}
	for _, e := range xs {
		out = append(out, f(e)...)
	}
	return out
}

// ---- maps ----

// FilterMap keeps the entries f accepts.
func FilterMap[K, V any](m Map[K, V], f func(K, V) bool) Map[K, V] {
	out := Map[K, V]{}
	for i := range m.keys {
		if f(m.keys[i], m.vals[i]) {
			out.keys = append(out.keys, m.keys[i])
			out.vals = append(out.vals, m.vals[i])
		}
	}
	return out
}

// MapMap maps every value (keys kept), in key order.
func MapMap[K, V, U any](m Map[K, V], f func(K, V) U) Map[K, U] {
	out := Map[K, U]{keys: m.keys, vals: make([]U, len(m.keys))}
	for i := range m.keys {
		out.vals[i] = f(m.keys[i], m.vals[i])
	}
	return out
}

// Get gives the value for k.
func Get[K, V any](m Map[K, V], k K) Opt[V] {
	if v, ok := m.Get(k); ok {
		return Some(v)
	}
	return None[V]()
}

// Put adds or replaces k.
func Put[K, V any](m Map[K, V], k K, v V) Map[K, V] { return m.put(k, v) }

// Remove gives the map without k (unchanged when missing).
func Remove[K, V any](m Map[K, V], k K) Map[K, V] { return m.remove(k) }

// Keys gives the keys in ascending order.
func Keys[K, V any](m Map[K, V]) []K { return append([]K{}, m.keys...) }

// Values gives the values in key order.
func Values[K, V any](m Map[K, V]) []V { return append([]V{}, m.vals...) }

// Entries gives the entries in key order.
func Entries[K, V any](m Map[K, V]) []Entry[K, V] {
	out := make([]Entry[K, V], len(m.keys))
	for i := range m.keys {
		out[i] = Entry[K, V]{Key: m.keys[i], Value: m.vals[i]}
	}
	return out
}

// ---- Opt and Result ----

// UnwrapOrOpt gives the Some payload or d.
func UnwrapOrOpt[T any](o Opt[T], d T) T {
	if o.Ok {
		return o.Value
	}
	return d
}

// UnwrapOrResult gives the Ok payload or d.
func UnwrapOrResult[T, E any](r Result[T, E], d T) T {
	if r.Ok {
		return r.Value
	}
	return d
}

// OkOr turns Some(v) into Ok(v) and None into Err(e).
func OkOr[T, E any](o Opt[T], e E) Result[T, E] {
	if o.Ok {
		return Ok[T, E](o.Value)
	}
	return Err[T, E](e)
}
