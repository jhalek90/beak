package interp

import (
	"math"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/jhalek90/beak/internal/ast"
	"github.com/jhalek90/beak/internal/types"
)

// builtin calls a prelude function (internal/types/prelude.txt). Overloads are chosen by the
// argument count and the runtime type of the first argument, as the checker chose them.
func (in *Interp) builtin(name string, a []Value, n ast.Expr, e *env) Value {
	switch name {
	// ---- collections ----
	case "len":
		switch x := a[0].(type) {
		case *List:
			return int64(len(x.Elems))
		case *Map:
			return int64(len(x.Keys))
		case string:
			return int64(runeLen(x))
		}
	case "count":
		c := int64(0)
		for _, el := range a[0].(*List).Elems {
			if Equal(el, a[1]) {
				c++
			}
		}
		return c
	case "filter":
		switch x := a[0].(type) {
		case *List:
			out := &List{}
			for _, el := range x.Elems {
				if in.callValue(a[1], []Value{el}, n, e).(bool) {
					out.Elems = append(out.Elems, el)
				}
			}
			return out
		case *Map:
			out := &Map{}
			for i := range x.Keys {
				if in.callValue(a[1], []Value{x.Keys[i], x.Vals[i]}, n, e).(bool) {
					out.Keys = append(out.Keys, x.Keys[i])
					out.Vals = append(out.Vals, x.Vals[i])
				}
			}
			return out
		}
	case "map":
		switch x := a[0].(type) {
		case *List:
			out := &List{Elems: make([]Value, len(x.Elems))}
			for i, el := range x.Elems {
				out.Elems[i] = in.callValue(a[1], []Value{el}, n, e)
			}
			return out
		case *Map:
			out := &Map{Keys: x.Keys, Vals: make([]Value, len(x.Keys))}
			for i := range x.Keys {
				out.Vals[i] = in.callValue(a[1], []Value{x.Keys[i], x.Vals[i]}, n, e)
			}
			return out
		}
	case "fold":
		acc := a[1]
		for _, el := range a[0].(*List).Elems {
			acc = in.callValue(a[2], []Value{acc, el}, n, e)
		}
		return acc
	case "sum":
		xs := a[0].(*List).Elems
		var acc Value = in.zeroOf(n, e)
		for _, el := range xs {
			acc = in.binop("+", acc, el, n, e)
		}
		return acc
	case "min", "max":
		if len(a) == 2 {
			if (name == "min") == less(a[1], a[0]) {
				return a[1]
			}
			return a[0]
		}
		xs := a[0].(*List).Elems
		if len(xs) == 0 {
			return noneV()
		}
		best := xs[0]
		for _, el := range xs[1:] {
			if (name == "min" && Compare(el, best) < 0) || (name == "max" && Compare(best, el) < 0) {
				best = el
			}
		}
		return someV(best)
	case "sort":
		xs := append([]Value{}, a[0].(*List).Elems...)
		sort.SliceStable(xs, func(i, j int) bool { return Compare(xs[i], xs[j]) < 0 })
		return &List{Elems: xs}
	case "sort_by":
		xs := a[0].(*List).Elems
		keys := make([]Value, len(xs))
		for i, el := range xs {
			keys[i] = in.callValue(a[1], []Value{el}, n, e)
		}
		idx := make([]int, len(xs))
		for i := range idx {
			idx[i] = i
		}
		sort.SliceStable(idx, func(i, j int) bool { return Compare(keys[idx[i]], keys[idx[j]]) < 0 })
		out := &List{Elems: make([]Value, len(xs))}
		for i, k := range idx {
			out.Elems[i] = xs[k]
		}
		return out
	case "group_by":
		xs := a[0].(*List).Elems
		var ks []Value
		groups := map[int]*List{}
		m := &Map{}
		for _, el := range xs {
			k := in.callValue(a[1], []Value{el}, n, e)
			i, ok := m.find(k)
			if !ok {
				m = m.Put(k, &List{})
				i, _ = m.find(k)
			}
			l := m.Vals[i].(*List)
			m.Vals[i] = &List{Elems: append(append([]Value{}, l.Elems...), el)}
		}
		_, _ = ks, groups
		return m
	case "distinct":
		out := &List{}
		for _, el := range a[0].(*List).Elems {
			dup := false
			for _, o := range out.Elems {
				if Equal(o, el) {
					dup = true
					break
				}
			}
			if !dup {
				out.Elems = append(out.Elems, el)
			}
		}
		return out
	case "first", "last":
		xs := a[0].(*List).Elems
		if len(xs) == 0 {
			return noneV()
		}
		if name == "first" {
			return someV(xs[0])
		}
		return someV(xs[len(xs)-1])
	case "at":
		i := a[1].(int64)
		switch x := a[0].(type) {
		case *List:
			if i < 0 || i >= int64(len(x.Elems)) {
				return noneV()
			}
			return someV(x.Elems[i])
		case string:
			if i < 0 || i >= int64(runeLen(x)) {
				return noneV()
			}
			return someV(runeSlice(x, i, i+1))
		}
	case "slice":
		from, to := a[1].(int64), a[2].(int64)
		switch x := a[0].(type) {
		case *List:
			k := int64(len(x.Elems))
			from, to = clamp(from, k), clamp(to, k)
			if from >= to {
				return &List{}
			}
			return &List{Elems: append([]Value{}, x.Elems[from:to]...)}
		case string:
			return runeSlice(x, from, to)
		}
	case "range":
		from, to := a[0].(int64), a[1].(int64)
		out := &List{}
		for i := from; i < to; i++ {
			out.Elems = append(out.Elems, i)
		}
		return out
	case "reverse":
		xs := a[0].(*List).Elems
		out := &List{Elems: make([]Value, len(xs))}
		for i, el := range xs {
			out.Elems[len(xs)-1-i] = el
		}
		return out
	case "any", "all":
		for _, el := range a[0].(*List).Elems {
			b := in.callValue(a[1], []Value{el}, n, e).(bool)
			if name == "any" && b {
				return true
			}
			if name == "all" && !b {
				return false
			}
		}
		return name == "all"
	case "find":
		switch x := a[0].(type) {
		case *List:
			for _, el := range x.Elems {
				if in.callValue(a[1], []Value{el}, n, e).(bool) {
					return someV(el)
				}
			}
			return noneV()
		case string:
			i := strings.Index(x, a[1].(string))
			if i < 0 {
				return noneV()
			}
			return someV(int64(utf8.RuneCountInString(x[:i])))
		}
	case "flat_map":
		out := &List{}
		for _, el := range a[0].(*List).Elems {
			out.Elems = append(out.Elems, in.callValue(a[1], []Value{el}, n, e).(*List).Elems...)
		}
		return out
	case "join":
		xs := a[0].(*List).Elems
		parts := make([]string, len(xs))
		for i, el := range xs {
			parts[i] = el.(string)
		}
		return strings.Join(parts, a[1].(string))
	// ---- maps ----
	case "get":
		if v, ok := a[0].(*Map).Get(a[1]); ok {
			return someV(v)
		}
		return noneV()
	case "put":
		return a[0].(*Map).Put(a[1], a[2])
	case "remove":
		return a[0].(*Map).Remove(a[1])
	case "keys":
		return &List{Elems: append([]Value{}, a[0].(*Map).Keys...)}
	case "values":
		return &List{Elems: append([]Value{}, a[0].(*Map).Vals...)}
	case "entries":
		m := a[0].(*Map)
		out := &List{}
		for i := range m.Keys {
			out.Elems = append(out.Elems, &Record{Decl: entryDecl, Fields: []Value{m.Keys[i], m.Vals[i]}})
		}
		return out
	// ---- Opt and Result ----
	case "unwrap_or":
		c := a[0].(*Case)
		if c.Name() == "Some" || c.Name() == "Ok" {
			return c.Fields[0]
		}
		return a[1]
	case "ok_or":
		c := a[0].(*Case)
		if c.Name() == "Some" {
			return okV(c.Fields[0])
		}
		return errV(a[1])
	// ---- strings ----
	case "split":
		s, sep := a[0].(string), a[1].(string)
		out := &List{}
		for _, p := range strings.Split(s, sep) {
			out.Elems = append(out.Elems, p)
		}
		return out
	case "trim":
		return strings.Trim(a[0].(string), asciiSpace)
	case "lower":
		return mapASCII(a[0].(string), 'A', 'Z', 'a'-'A')
	case "upper":
		return mapASCII(a[0].(string), 'a', 'z', 'A'-'a')
	case "starts_with":
		return strings.HasPrefix(a[0].(string), a[1].(string))
	case "ends_with":
		return strings.HasSuffix(a[0].(string), a[1].(string))
	case "replace":
		if a[1].(string) == "" {
			return a[0]
		}
		return strings.ReplaceAll(a[0].(string), a[1].(string), a[2].(string))
	case "matches":
		re := compileRe(a[1].(string))
		return re != nil && re.MatchString(a[0].(string))
	case "str":
		return Text(a[0])
	// ---- numbers ----
	case "abs":
		switch x := a[0].(type) {
		case int64:
			if x < 0 {
				return in.neg(x, n, e)
			}
			return x
		case *big.Int:
			return new(big.Int).Abs(x)
		case float64:
			return math.Abs(x)
		case Dec:
			return Dec{Unscaled: new(big.Int).Abs(x.Unscaled), Scale: x.Scale}
		}
	case "pow":
		return in.pow(a[0], a[1].(int64), n, e)
	case "div":
		return in.decDiv(a[0].(Dec), a[1].(Dec), a[2].(int64), n, e)
	case "int":
		return in.toInt(a[0], n, e)
	case "float":
		switch x := a[0].(type) {
		case int64:
			return float64(x)
		case *big.Int:
			f, _ := new(big.Float).SetInt(x).Float64()
			return f
		case Dec:
			f, _ := decRat(x).Float64()
			return f
		case float64:
			return x
		}
	case "dec":
		return in.toDec(a[0], n, e)
	case "big":
		switch x := a[0].(type) {
		case int64:
			return big.NewInt(x)
		case *big.Int:
			return x
		case Dec:
			return new(big.Int).Quo(x.Unscaled, pow10(x.Scale))
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) {
				in.fail("E617", n, e, "big(%s): not a finite number", FormatFloat(x))
			}
			i, _ := big.NewFloat(math.Trunc(x)).Int(nil)
			return i
		}
	case "parse_int":
		s := a[0].(string)
		if !intSyntax.MatchString(s) {
			return noneV()
		}
		i, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return noneV()
		}
		return someV(i)
	case "parse_float":
		s := a[0].(string)
		switch s {
		case "NaN":
			return someV(math.NaN())
		case "Inf":
			return someV(math.Inf(1))
		case "-Inf":
			return someV(math.Inf(-1))
		}
		if !floatSyntax.MatchString(s) {
			return noneV()
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil && !math.IsInf(f, 0) {
			return noneV()
		}
		return someV(f)
	case "parse_dec":
		s := a[0].(string)
		if !decSyntax.MatchString(s) {
			return noneV()
		}
		d, ok := parseDec(s)
		if !ok || decDigits(d.Unscaled) > DecMaxDigits {
			return noneV()
		}
		return someV(d)
	// ---- modules ----
	case "json.encode":
		return jsonEncode(a[0])
	case "json.decode":
		t := in.typeOf(n, e)
		if t == nil || t.Kind != types.KNamed || len(t.Args) < 1 {
			in.fail("E901", n, e, "json.decode: result type unknown")
		}
		v, err := jsonDecode(a[0].(string), types.Resolved(t.Args[0]))
		if err != "" {
			return errV(err)
		}
		return okV(v)
	case "http.reply":
		return &Record{Decl: respDecl, Fields: []Value{a[0], jsonEncode(a[1])}}
	case "http.get":
		return errV("http: no network in beak test (" + a[0].(string) + ")")
	case "db.has":
		t := in.fakes.tables[a[0].(string)]
		_, ok := t[a[1].(string)]
		return okV(ok)
	case "db.get":
		t := in.fakes.tables[a[0].(string)]
		v, ok := t[a[1].(string)]
		if !ok {
			return okV(noneV())
		}
		if v == nil {
			return errV("db: key " + a[1].(string) + " in " + a[0].(string) + " holds no value (it was only listed in memdb)")
		}
		return okV(someV(v))
	case "db.insert":
		tn := a[0].(string)
		if in.fakes.tables[tn] == nil {
			in.fakes.tables[tn] = map[string]Value{}
		}
		in.fakes.tables[tn][a[1].(string)] = a[2]
		return okV(Unit{})
	case "db.delete":
		delete(in.fakes.tables[a[0].(string)], a[1].(string))
		return okV(Unit{})
	case "clock.now":
		return in.fakes.now
	case "random.int":
		from, to := a[0].(int64), a[1].(int64)
		if to <= from {
			return from
		}
		return in.fakes.rng.between(from, to)
	case "env.get":
		if v, ok := in.fakes.env[a[0].(string)]; ok {
			return someV(v)
		}
		return noneV()
	case "fs.read":
		if v, ok := in.fakes.files[a[0].(string)]; ok {
			return okV(v)
		}
		return errV("fs: no such file: " + a[0].(string))
	case "fs.write":
		in.fakes.files[a[0].(string)] = a[1].(string)
		return okV(Unit{})
	case "log.info":
		in.fakes.log = append(in.fakes.log, a[0].(string))
		return Unit{}
	// ---- tasks ----
	case "chan":
		return in.newChan(a[0].(int64))
	case "send":
		in.send(a[0].(*Chan), a[1], n, e)
		return Unit{}
	case "recv":
		return in.recv(a[0].(*Chan), n, e)
	case "close":
		in.closeChan(a[0].(*Chan), n, e)
		return Unit{}
	case "wait":
		return in.wait(a[0].(*Task), n, e)
	// ---- fakes ----
	case "memdb":
		m := a[0].(*Map)
		k := &fake{effect: "db", tables: map[string]map[string]Value{}}
		for i := range m.Keys {
			t := map[string]Value{}
			for _, key := range m.Vals[i].(*List).Elems {
				t[key.(string)] = nil
			}
			k.tables[m.Keys[i].(string)] = t
		}
		return fakeValue(k)
	case "fixed_clock":
		return fakeValue(&fake{effect: "clock", now: a[0].(int64)})
	case "seeded":
		return fakeValue(&fake{effect: "random", seed: a[0].(int64)})
	case "mem_fs":
		m := a[0].(*Map)
		k := &fake{effect: "fs", files: map[string]string{}}
		for i := range m.Keys {
			k.files[m.Keys[i].(string)] = m.Vals[i].(string)
		}
		return fakeValue(k)
	}
	in.fail("E901", n, e, "prelude function %s cannot run on these arguments", name)
	return nil
}

var (
	intSyntax   = regexp.MustCompile(`^[+-]?[0-9]+$`)
	floatSyntax = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
	decSyntax   = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)
	reCache     = map[string]*regexp.Regexp{}
	reMu        sync.Mutex
)

// zeroOf gives the zero of the number type a call returns (sum of an empty list).
func (in *Interp) zeroOf(n ast.Expr, e *env) Value {
	t := in.typeOf(n, e)
	if t != nil {
		switch t.Kind {
		case types.KBig:
			return new(big.Int)
		case types.KFloat:
			return 0.0
		case types.KDec:
			return Dec{Unscaled: new(big.Int)}
		}
	}
	return int64(0)
}

func (in *Interp) pow(x Value, k int64, n ast.Node, e *env) Value {
	switch b := x.(type) {
	case int64:
		r := int64(1)
		for i := int64(0); i < k; i++ {
			var ok bool
			r, ok = mulInt(r, b)
			if !ok {
				in.fail("E611", n, e, "Int overflow: pow(%d,%d)", b, k)
			}
			if r == 0 || r == 1 && b == 1 {
				break
			}
		}
		return r
	case *big.Int:
		return new(big.Int).Exp(b, big.NewInt(k), nil)
	case float64:
		return math.Pow(b, float64(k))
	case Dec:
		r := Dec{Unscaled: big.NewInt(1)}
		for i := int64(0); i < k; i++ {
			r = in.decCheck(Dec{Unscaled: new(big.Int).Mul(r.Unscaled, b.Unscaled), Scale: r.Scale + b.Scale}, n, e)
		}
		return r
	}
	in.fail("E901", n, e, "pow on %s", Literal(x))
	return nil
}

// decDiv is div(a,b,places): a/b rounded half to even to places digits after the point.
func (in *Interp) decDiv(a, b Dec, places int64, n ast.Node, e *env) Value {
	if b.Unscaled.Sign() == 0 {
		in.fail("E612", n, e, "division by zero: div(%s,%s,%d)", a, b, places)
	}
	// a/b = (ua/10^sa) / (ub/10^sb); scaled by 10^places: ua*10^(places+sb) / (ub*10^sa)
	num := new(big.Int).Mul(a.Unscaled, pow10(int(places)+b.Scale))
	den := new(big.Int).Mul(b.Unscaled, pow10(a.Scale))
	return in.decCheck(Dec{Unscaled: roundHalfEven(num, den), Scale: int(places)}, n, e)
}

func (in *Interp) toInt(x Value, n ast.Node, e *env) Value {
	switch v := x.(type) {
	case int64:
		return v
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v >= twoTo63 || v < -twoTo63 {
			in.fail("E617", n, e, "int(%s): out of the Int range", FormatFloat(v))
		}
		return int64(v)
	case Dec:
		q := new(big.Int).Quo(v.Unscaled, pow10(v.Scale))
		if !q.IsInt64() {
			in.fail("E617", n, e, "int(%s): out of the Int range", v)
		}
		return q.Int64()
	case *big.Int:
		if !v.IsInt64() {
			in.fail("E617", n, e, "int(%s): out of the Int range", v)
		}
		return v.Int64()
	}
	in.fail("E901", n, e, "int of %s", Literal(x))
	return nil
}

func (in *Interp) toDec(x Value, n ast.Node, e *env) Value {
	var d Dec
	switch v := x.(type) {
	case int64:
		d = Dec{Unscaled: big.NewInt(v)}
	case *big.Int:
		d = Dec{Unscaled: new(big.Int).Set(v)}
	case Dec:
		return v
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			in.fail("E617", n, e, "dec(%s): not a finite number", FormatFloat(v))
		}
		// the shortest decimal that reads back to the same double, as in the text form
		d, _ = parseDec(strconv.FormatFloat(v, 'f', -1, 64))
	}
	if decDigits(d.Unscaled) > DecMaxDigits {
		in.fail("E617", n, e, "dec(%s): more than %d significant digits", Literal(x), DecMaxDigits)
	}
	return d
}

// compileRe compiles a pattern for a full match in the Beak regex dialect (docs/semantics.md
// section 9); a pattern outside the dialect gives nil.
func compileRe(pat string) *regexp.Regexp {
	reMu.Lock()
	defer reMu.Unlock()
	if re, ok := reCache[pat]; ok {
		return re
	}
	var re *regexp.Regexp
	if reDialectOK(pat) {
		re, _ = regexp.Compile(`^(?:` + pat + `)$`)
	}
	reCache[pat] = re
	return re
}

// reDialectOK rejects the RE2 features that not every target regex engine has in the same form:
// flags and named groups ((?...) other than (?:), Unicode classes (\p \P), \Q...\E, \C, \A, \z,
// and POSIX classes ([[:alpha:]]).
func reDialectOK(pat string) bool {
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

// twoTo63 is 2^63, the first Float above the Int range.
var twoTo63 = math.Ldexp(1, 63)

// asciiSpace is what trim removes: ASCII whitespace only, so every target agrees.
const asciiSpace = " \t\n\r\v\f"

// mapASCII shifts the letters lo..hi by d and keeps every other character (lower and upper
// change ASCII letters only; docs/semantics.md section 4).
func mapASCII(s string, lo, hi rune, d rune) string {
	var b strings.Builder
	for _, r := range s {
		if r >= lo && r <= hi {
			r += d
		}
		b.WriteRune(r)
	}
	return b.String()
}
