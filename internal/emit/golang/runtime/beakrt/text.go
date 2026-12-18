package beakrt

import (
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"
)

// FormatFloat gives the text form of a Float (semantics.md 3): the shortest decimal that reads
// back to the same double; integral values keep ".0"; the exponent form when |x| >= 1e21 or
// |x| < 1e-6; NaN, Inf, -Inf.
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
		s := strconv.FormatFloat(f, 'e', -1, 64)
		mant, exp, _ := strings.Cut(s, "e")
		return mant + "e" + string(exp[0]) + strings.TrimLeft(exp[1:], "0")
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// Text gives the text form of a value (str(x), interpolation): a Str at top level is as is.
func Text(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	var b strings.Builder
	writeText(&b, v)
	return b.String()
}

// Str is the prelude str(x).
func Str(v any) string { return Text(v) }

// Literal gives the text form with a Str quoted (the form inside collections).
func Literal(v any) string {
	var b strings.Builder
	writeText(&b, v)
	return b.String()
}

func writeText(b *strings.Builder, v any) {
	switch x := v.(type) {
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
		return
	case *big.Int:
		b.WriteString(x.String())
		return
	case float64:
		b.WriteString(FormatFloat(x))
		return
	case Dec:
		b.WriteString(x.String())
		return
	case string:
		quote(b, x)
		return
	case bool:
		b.WriteString(strconv.FormatBool(x))
		return
	case Unit:
		b.WriteString("()")
		return
	case nil:
		b.WriteString("<?>")
		return
	}
	if m, ok := v.(mapLike); ok {
		b.WriteByte('{')
		for i := 0; i < m.mapLen(); i++ {
			if i > 0 {
				b.WriteByte(',')
			}
			writeText(b, m.mapKey(i))
			b.WriteByte(':')
			writeText(b, m.mapVal(i))
		}
		b.WriteByte('}')
		return
	}
	if c, ok := v.(Case); ok {
		name, _ := c.BeakCase()
		b.WriteString(name)
		_, fs := structFields(v)
		if len(fs) > 0 {
			b.WriteByte('(')
			for i, f := range fs {
				if i > 0 {
					b.WriteByte(',')
				}
				writeText(b, f)
			}
			b.WriteByte(')')
		}
		return
	}
	if r, ok := v.(Record); ok {
		b.WriteString(r.BeakName())
		b.WriteByte('{')
		names, fs := structFields(v)
		for i, f := range fs {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(names[i])
			b.WriteByte(':')
			writeText(b, f)
		}
		b.WriteByte('}')
		return
	}
	if xs, ok := sliceElems(v); ok {
		b.WriteByte('[')
		for i, e := range xs {
			if i > 0 {
				b.WriteByte(',')
			}
			writeText(b, e)
		}
		b.WriteByte(']')
		return
	}
	switch reflect.ValueOf(v).Kind() {
	case reflect.Func:
		b.WriteString("<fn>")
		return
	}
	if t, ok := v.(interface{ beakOpaque() string }); ok {
		b.WriteString(t.beakOpaque())
		return
	}
	b.WriteString("<?>")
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
