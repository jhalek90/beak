package beakrt

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Dec is Beak's decimal: u * 10^-scale with at most 28 significant digits (semantics.md 2).
// It is a value type; its big.Int is never changed after construction. The zero Dec is 0.
type Dec struct {
	u     *big.Int
	scale int
}

// DecMaxDigits is the most significant digits a Dec may hold; more traps E611.
const DecMaxDigits = 28

var bigTen = big.NewInt(10)

func pow10(n int) *big.Int { return new(big.Int).Exp(bigTen, big.NewInt(int64(n)), nil) }

func (d Dec) unscaled() *big.Int {
	if d.u == nil {
		return new(big.Int)
	}
	return d.u
}

// Unscaled gives the unscaled integer and Scale the scale (for tests and tools).
func (d Dec) Unscaled() *big.Int { return new(big.Int).Set(d.unscaled()) }

// Scale gives the number of digits after the point.
func (d Dec) Scale() int { return d.scale }

func mkDec(u *big.Int, scale int) Dec { return Dec{u: u, scale: scale} }

func decAlign(a, b Dec) (*big.Int, *big.Int, int) {
	au, bu := a.unscaled(), b.unscaled()
	switch {
	case a.scale == b.scale:
		return au, bu, a.scale
	case a.scale < b.scale:
		return new(big.Int).Mul(au, pow10(b.scale-a.scale)), bu, b.scale
	}
	return au, new(big.Int).Mul(bu, pow10(a.scale-b.scale)), a.scale
}

func decCmp(a, b Dec) int {
	x, y, _ := decAlign(a, b)
	return x.Cmp(y)
}

func decDigits(u *big.Int) int {
	if u.Sign() == 0 {
		return 1
	}
	return len(new(big.Int).Abs(u).String())
}

// parseDec reads 12.50, -3 or 1e3 (the exponent sets the scale to max(0, fraction-exp)).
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
	return Dec{u: u, scale: scale}, true
}

// String gives the text form: u with the point inserted scale digits from the right.
func (d Dec) String() string {
	u := d.unscaled()
	s := new(big.Int).Abs(u).String()
	if d.scale > 0 {
		if len(s) <= d.scale {
			s = strings.Repeat("0", d.scale-len(s)+1) + s
		}
		s = s[:len(s)-d.scale] + "." + s[len(s)-d.scale:]
	}
	if u.Sign() < 0 {
		s = "-" + s
	}
	return s
}

func decRat(d Dec) *big.Rat { return new(big.Rat).SetFrac(d.unscaled(), pow10(d.scale)) }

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

func decCheck(d Dec) Dec {
	if decDigits(d.unscaled()) > DecMaxDigits {
		Fail("E611", "", "Dec overflow: "+d.String()+" has more than 28 significant digits")
	}
	return d
}

// DecLit gives the Dec of a canonical literal ("12.50", "-3"); more than 28 digits traps E611.
func DecLit(s string) Dec {
	d, ok := parseDec(s)
	if !ok {
		Fail("E901", "", "bad Dec literal "+s)
	}
	return decCheck(d)
}

// BigLit gives the Big of a decimal literal.
func BigLit(s string) *big.Int {
	b, ok := new(big.Int).SetString(strings.ReplaceAll(s, "_", ""), 10)
	if !ok {
		Fail("E901", "", "bad Big literal "+s)
	}
	return b
}

// DecAdd is a+b (scale max(sa,sb)); E611 beyond 28 digits.
func DecAdd(a, b Dec) Dec {
	p, q, s := decAlign(a, b)
	return decCheck(mkDec(new(big.Int).Add(p, q), s))
}

// DecSub is a-b.
func DecSub(a, b Dec) Dec {
	p, q, s := decAlign(a, b)
	return decCheck(mkDec(new(big.Int).Sub(p, q), s))
}

// DecMul is a*b (scale sa+sb).
func DecMul(a, b Dec) Dec {
	return decCheck(mkDec(new(big.Int).Mul(a.unscaled(), b.unscaled()), a.scale+b.scale))
}

// DecNeg is -a.
func DecNeg(a Dec) Dec { return mkDec(new(big.Int).Neg(a.unscaled()), a.scale) }

// AbsDec is abs(a).
func AbsDec(a Dec) Dec { return mkDec(new(big.Int).Abs(a.unscaled()), a.scale) }

// PowDec is pow(x,n): repeated multiplication, E611 beyond 28 digits.
func PowDec(x Dec, n int64) Dec {
	r := mkDec(big.NewInt(1), 0)
	for i := int64(0); i < n; i++ {
		r = decCheck(mkDec(new(big.Int).Mul(r.unscaled(), x.unscaled()), r.scale+x.scale))
	}
	return r
}

// Div is div(a,b,places): a/b rounded half to even to places digits; b==0 traps E612.
func Div(a, b Dec, places int64) Dec {
	if b.unscaled().Sign() == 0 {
		Fail("E612", "", "division by zero: div("+a.String()+","+b.String()+","+strconv.FormatInt(places, 10)+")")
	}
	num := new(big.Int).Mul(a.unscaled(), pow10(int(places)+b.scale))
	den := new(big.Int).Mul(b.unscaled(), pow10(a.scale))
	return decCheck(mkDec(roundHalfEven(num, den), int(places)))
}

// SumDec sums a list of Dec (0d for an empty list).
func SumDec(xs []Dec) Dec {
	acc := mkDec(new(big.Int), 0)
	for _, x := range xs {
		acc = DecAdd(acc, x)
	}
	return acc
}

// ---- conversions to and from Dec ----

// IntDec is int(Dec): truncates toward zero; E617 outside the Int range.
func IntDec(d Dec) int64 {
	q := new(big.Int).Quo(d.unscaled(), pow10(d.scale))
	if !q.IsInt64() {
		Fail("E617", "", "int("+d.String()+"): out of the Int range")
	}
	return q.Int64()
}

// FloatDec is float(Dec): the nearest double.
func FloatDec(d Dec) float64 {
	f, _ := decRat(d).Float64()
	return f
}

// BigDec is big(Dec): truncates toward zero.
func BigDec(d Dec) *big.Int { return new(big.Int).Quo(d.unscaled(), pow10(d.scale)) }

// DecDec is dec(Dec).
func DecDec(d Dec) Dec { return d }

// DecInt is dec(Int).
func DecInt(i int64) Dec { return mkDec(big.NewInt(i), 0) }

// DecBig is dec(Big): E617 beyond 28 digits.
func DecBig(b *big.Int) Dec {
	d := mkDec(new(big.Int).Set(b), 0)
	if decDigits(d.u) > DecMaxDigits {
		Fail("E617", "", "dec("+b.String()+"): more than 28 significant digits")
	}
	return d
}

// DecFloat is dec(Float): the shortest decimal that reads back; E617 for NaN, infinities or
// more than 28 digits.
func DecFloat(f float64) Dec {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		Fail("E617", "", "dec("+FormatFloat(f)+"): not a finite number")
	}
	d, _ := parseDec(strconv.FormatFloat(f, 'f', -1, 64))
	if decDigits(d.unscaled()) > DecMaxDigits {
		Fail("E617", "", "dec("+FormatFloat(f)+"): more than 28 significant digits")
	}
	return d
}

// ParseDec is parse_dec: [+-]?[0-9]+(\.[0-9]+)? with at most 28 digits, keeping the scale.
func ParseDec(s string) Opt[Dec] {
	if !decSyntax.MatchString(s) {
		return None[Dec]()
	}
	d, ok := parseDec(s)
	if !ok || decDigits(d.unscaled()) > DecMaxDigits {
		return None[Dec]()
	}
	return Some(d)
}
