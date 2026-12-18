package beakrt

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
)

// ---- Int: checked 64-bit arithmetic (semantics.md 2) ----

func i64(x int64) string { return strconv.FormatInt(x, 10) }

// AddInt is a+b; E611 on overflow.
func AddInt(a, b int64) int64 {
	r := a + b
	if (a > 0 && b > 0 && r < 0) || (a < 0 && b < 0 && r >= 0) {
		Fail("E611", "", "Int overflow: "+i64(a)+"+"+i64(b))
	}
	return r
}

// SubInt is a-b; E611 on overflow.
func SubInt(a, b int64) int64 {
	r := a - b
	if (a >= 0 && b < 0 && r < 0) || (a < 0 && b > 0 && r >= 0) {
		Fail("E611", "", "Int overflow: "+i64(a)+"-"+i64(b))
	}
	return r
}

func mulInt(x, y int64) (int64, bool) {
	if x == 0 || y == 0 {
		return 0, true
	}
	r := x * y
	if r/y != x || (x == -1 && y == math.MinInt64) || (y == -1 && x == math.MinInt64) {
		return 0, false
	}
	return r, true
}

// MulInt is a*b; E611 on overflow.
func MulInt(a, b int64) int64 {
	r, ok := mulInt(a, b)
	if !ok {
		Fail("E611", "", "Int overflow: "+i64(a)+"*"+i64(b))
	}
	return r
}

// DivInt is a/b truncated toward zero; E612 by zero, E611 for -2^63/-1.
func DivInt(a, b int64) int64 {
	if b == 0 {
		Fail("E612", "", "division by zero: "+i64(a)+"/0")
	}
	if a == math.MinInt64 && b == -1 {
		Fail("E611", "", "Int overflow: "+i64(a)+"/-1")
	}
	return a / b
}

// RemInt is a%b with the dividend's sign; E612 by zero.
func RemInt(a, b int64) int64 {
	if b == 0 {
		Fail("E612", "", "division by zero: "+i64(a)+"%0")
	}
	if a == math.MinInt64 && b == -1 {
		return 0
	}
	return a % b
}

// NegInt is -a; E611 for -2^63.
func NegInt(a int64) int64 {
	if a == math.MinInt64 {
		Fail("E611", "", "Int overflow: -("+i64(a)+")")
	}
	return -a
}

// AbsInt is abs(a); E611 for -2^63.
func AbsInt(a int64) int64 {
	if a < 0 {
		return NegInt(a)
	}
	return a
}

// PowInt is pow(x,n); E611 on overflow.
func PowInt(x, n int64) int64 {
	r := int64(1)
	for i := int64(0); i < n; i++ {
		var ok bool
		r, ok = mulInt(r, x)
		if !ok {
			Fail("E611", "", "Int overflow: pow("+i64(x)+","+i64(n)+")")
		}
		if r == 0 || r == 1 && x == 1 {
			break
		}
	}
	return r
}

// SumInt sums a list of Int; E611 on overflow.
func SumInt(xs []int64) int64 {
	acc := int64(0)
	for _, x := range xs {
		acc = AddInt(acc, x)
	}
	return acc
}

// ---- Big ----

// BigAdd is a+b.
func BigAdd(a, b *big.Int) *big.Int { return new(big.Int).Add(a, b) }

// BigSub is a-b.
func BigSub(a, b *big.Int) *big.Int { return new(big.Int).Sub(a, b) }

// BigMul is a*b.
func BigMul(a, b *big.Int) *big.Int { return new(big.Int).Mul(a, b) }

// BigDiv is a/b truncated toward zero; E612 by zero.
func BigDiv(a, b *big.Int) *big.Int {
	if b.Sign() == 0 {
		Fail("E612", "", "division by zero: "+a.String()+" / 0")
	}
	return new(big.Int).Quo(a, b)
}

// BigRem is a%b with the dividend's sign; E612 by zero.
func BigRem(a, b *big.Int) *big.Int {
	if b.Sign() == 0 {
		Fail("E612", "", "division by zero: "+a.String()+" % 0")
	}
	return new(big.Int).Rem(a, b)
}

// BigNeg is -a.
func BigNeg(a *big.Int) *big.Int { return new(big.Int).Neg(a) }

// AbsBig is abs(a).
func AbsBig(a *big.Int) *big.Int { return new(big.Int).Abs(a) }

// PowBig is pow(x,n).
func PowBig(x *big.Int, n int64) *big.Int { return new(big.Int).Exp(x, big.NewInt(n), nil) }

// SumBig sums a list of Big.
func SumBig(xs []*big.Int) *big.Int {
	acc := new(big.Int)
	for _, x := range xs {
		acc = new(big.Int).Add(acc, x)
	}
	return acc
}

// ---- Float (IEEE; nothing traps) ----

// FloatAdd is a+b.
func FloatAdd(a, b float64) float64 { return a + b }

// FloatSub is a-b.
func FloatSub(a, b float64) float64 { return a - b }

// FloatMul is a*b.
func FloatMul(a, b float64) float64 { return a * b }

// FloatDiv is a/b (Inf, -Inf or NaN by zero).
func FloatDiv(a, b float64) float64 { return a / b }

// FloatRem is the IEEE fmod.
func FloatRem(a, b float64) float64 { return math.Mod(a, b) }

// FloatNeg is -a.
func FloatNeg(a float64) float64 { return -a }

// AbsFloat is abs(a).
func AbsFloat(a float64) float64 { return math.Abs(a) }

// PowFloat is pow(x,n) (Go's math.Pow, as the interpreter).
func PowFloat(x float64, n int64) float64 { return math.Pow(x, float64(n)) }

// SumFloat sums left to right.
func SumFloat(xs []float64) float64 {
	acc := 0.0
	for _, x := range xs {
		acc += x
	}
	return acc
}

// ---- conversions (E617 = out of range) ----

var twoTo63 = math.Ldexp(1, 63)

// IntInt is int(Int).
func IntInt(x int64) int64 { return x }

// IntFloat is int(Float): truncates; NaN, infinities and out-of-range values trap E617.
func IntFloat(v float64) int64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v >= twoTo63 || v < -twoTo63 {
		Fail("E617", "", "int("+FormatFloat(v)+"): out of the Int range")
	}
	return int64(v)
}

// IntBig is int(Big); E617 outside the Int range.
func IntBig(v *big.Int) int64 {
	if !v.IsInt64() {
		Fail("E617", "", "int("+v.String()+"): out of the Int range")
	}
	return v.Int64()
}

// FloatInt is float(Int).
func FloatInt(x int64) float64 { return float64(x) }

// FloatFloat is float(Float).
func FloatFloat(x float64) float64 { return x }

// FloatBig is float(Big): the nearest double.
func FloatBig(x *big.Int) float64 {
	f, _ := new(big.Float).SetInt(x).Float64()
	return f
}

// BigInt is big(Int).
func BigInt(x int64) *big.Int { return big.NewInt(x) }

// BigBig is big(Big).
func BigBig(x *big.Int) *big.Int { return x }

// BigFloat is big(Float): truncates; NaN and infinities trap E617.
func BigFloat(x float64) *big.Int {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		Fail("E617", "", "big("+FormatFloat(x)+"): not a finite number")
	}
	i, _ := big.NewFloat(math.Trunc(x)).Int(nil)
	return i
}

// ---- parsing ----

var (
	intSyntax   = regexp.MustCompile(`^[+-]?[0-9]+$`)
	floatSyntax = regexp.MustCompile(`^[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?$`)
	decSyntax   = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)
)

// ParseInt is parse_int.
func ParseInt(s string) Opt[int64] {
	if !intSyntax.MatchString(s) {
		return None[int64]()
	}
	i, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return None[int64]()
	}
	return Some(i)
}

// ParseFloat is parse_float (NaN, Inf, -Inf exactly; a too large value gives an infinity).
func ParseFloat(s string) Opt[float64] {
	switch s {
	case "NaN":
		return Some(math.NaN())
	case "Inf":
		return Some(math.Inf(1))
	case "-Inf":
		return Some(math.Inf(-1))
	}
	if !floatSyntax.MatchString(s) {
		return None[float64]()
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil && !math.IsInf(f, 0) {
		return None[float64]()
	}
	return Some(f)
}

// ---- generic min/max over two values ----

// Min2 is min(a,b): a unless b<a.
func Min2[T any](a, b T) T {
	if less(b, a) {
		return b
	}
	return a
}

// Max2 is max(a,b): a unless a<b.
func Max2[T any](a, b T) T {
	if less(a, b) {
		return b
	}
	return a
}
