package beakrt

import (
	"math"
	"math/big"
	"testing"
)

// A record and an enum shaped like generated code.
type pt struct {
	X int64  `beak:"x"`
	Y string `beak:"y"`
}

func (pt) BeakName() string { return "Pt" }

type shape interface {
	Case
	isShape()
}

type circle struct {
	R float64 `beak:"r"`
}
type dot struct{}

func (circle) BeakCase() (string, int) { return "Circle", 0 }
func (circle) isShape()                {}
func (dot) BeakCase() (string, int)    { return "Dot", 1 }
func (dot) isShape()                   {}

func trapCode(f func()) (code string) {
	defer func() {
		if r := recover(); r != nil {
			code = r.(*Trap).Code
		}
	}()
	f()
	return ""
}

func TestText(t *testing.T) {
	m := MapOf(Entry[string, int64]{"b", 2}, Entry[string, int64]{"a", 1}, Entry[string, int64]{"b", 3})
	cases := []struct {
		v    any
		want string
	}{
		{int64(-5), "-5"},
		{3.0, "3.0"},
		{1e21, "1e+21"},
		{1e-7, "1e-7"},
		{math.NaN(), "NaN"},
		{math.Copysign(0, -1), "-0.0"},
		{DecLit("12.50"), "12.50"},
		{DecLit("-0.05"), "-0.05"},
		{"a\"{", "a\"{"},
		{[]string{"a\"{"}, `["a\"{{"]`},
		{m, `{"a":1,"b":3}`},
		{pt{1, "q"}, `Pt{x:1,y:"q"}`},
		{[]shape{circle{1.5}, dot{}}, `[Circle(1.5),Dot]`},
		{Some(int64(1)), "Some(1)"},
		{None[int64](), "None"},
		{Err[int64, string]("e"), `Err("e")`},
		{Unit{}, "()"},
		{big.NewInt(7), "7"},
		{[][]int64{{1}, {}}, "[[1],[]]"},
	}
	for _, c := range cases {
		if got := Text(c.v); got != c.want {
			t.Errorf("Text(%#v) = %s, want %s", c.v, got, c.want)
		}
	}
}

func TestEqCmp(t *testing.T) {
	nan := math.NaN()
	if Eq([]float64{nan}, []float64{nan}) {
		t.Error("NaN list equal")
	}
	if !Eq(DecLit("1.0"), DecLit("1.00")) {
		t.Error("Dec by value")
	}
	if !Eq(pt{1, "a"}, pt{1, "a"}) || Eq(pt{1, "a"}, pt{2, "a"}) {
		t.Error("record eq")
	}
	if !Eq(shape(circle{1}), shape(circle{1})) || Eq(shape(circle{1}), shape(dot{})) {
		t.Error("case eq")
	}
	if Cmp(shape(circle{1}), shape(dot{})) >= 0 || Cmp(nan, 1.0) <= 0 {
		t.Error("order")
	}
	xs := Sort([]float64{nan, 2, -1})
	if xs[0] != -1 || xs[1] != 2 || !math.IsNaN(xs[2]) {
		t.Errorf("sort %v", xs)
	}
}

func TestNumbers(t *testing.T) {
	if c := trapCode(func() { AddInt(math.MaxInt64, 1) }); c != "E611" {
		t.Error(c)
	}
	if c := trapCode(func() { DivInt(math.MinInt64, -1) }); c != "E611" {
		t.Error(c)
	}
	if RemInt(math.MinInt64, -1) != 0 || RemInt(-7, 3) != -1 || DivInt(-7, 2) != -3 {
		t.Error("div/rem")
	}
	if c := trapCode(func() { RemInt(1, 0) }); c != "E612" {
		t.Error(c)
	}
	if Div(DecLit("2.5"), DecLit("1"), 0).String() != "2" || Div(DecLit("3.5"), DecLit("1"), 0).String() != "4" ||
		Div(DecLit("-2.5"), DecLit("1"), 0).String() != "-2" {
		t.Error("half even")
	}
	if DecAdd(DecLit("1.5"), DecLit("2.25")).String() != "3.75" || DecMul(DecLit("1.5"), DecLit("2.0")).String() != "3.00" {
		t.Error("dec arith")
	}
	if c := trapCode(func() { DecMul(DecLit("99999999999999"), DecLit("999999999999999")) }); c != "E611" {
		t.Error(c)
	}
	if DecFloat(0.1).String() != "0.1" || DecFloat(2.50).String() != "2.5" {
		t.Error("dec(Float)")
	}
	if c := trapCode(func() { IntFloat(math.NaN()) }); c != "E617" {
		t.Error(c)
	}
	if !ParseFloat("5.").Ok || ParseInt(" 1").Ok || ParseDec("1.50").Value.String() != "1.50" {
		t.Error("parse")
	}
}

func TestStrings(t *testing.T) {
	s := "héllo€"
	if LenStr(s) != 6 || AtStr(s, 1).Value != "é" || SliceStr(s, 4, 99) != "o€" || FindStr(s, "l").Value != 2 {
		t.Error("code points")
	}
	if Upper("aé") != "Aé" || Trim("\v x \f") != "x" {
		t.Error("ascii")
	}
	if !Matches("abc", "[a-z]+") || Matches("abc1", "[a-z]+") || Matches("a", "(?i)a") || Matches("x", "(") {
		t.Error("regex")
	}
}

func typePt() Type {
	return TRecord("Pt", []Field{{"x", Refine(TInt, PCmp(">=", "0", ">=0"))}, {"y", TStr}}, func(v []any) any {
		return pt{X: v[0].(int64), Y: v[1].(string)}
	})
}

func typeShape() Type {
	return TEnum("Shape", []CaseT{
		{Name: "Circle", Fields: []Field{{"r", TFloat}}, Make: func(v []any) any { return shape(circle{R: v[0].(float64)}) }},
		{Name: "Dot", Make: func(v []any) any { return shape(dot{}) }},
	})
}

func TestJSON(t *testing.T) {
	if got := JsonEncode(MapOf(Entry[int64, bool]{2, true})); got != `[[2,true]]` {
		t.Error(got)
	}
	if got := JsonEncode([]shape{circle{1}, dot{}}); got != `[{"Circle":[1.0]},"Dot"]` {
		t.Error(got)
	}
	if got := JsonEncode(Ok[Opt[int64], string](None[int64]())); got != `{"ok":null}` {
		t.Error(got)
	}
	r := JsonDecode[[]pt](`[{"x":1,"y":"a"}]`, TList[pt](TLazy(typePt)))
	if !r.Ok || r.Value[0] != (pt{1, "a"}) {
		t.Errorf("%+v", r)
	}
	r = JsonDecode[[]pt](`[{"x":-1,"y":"a"}]`, TList[pt](TLazy(typePt)))
	if r.Ok || r.Error != "json: $[0].x: -1 violates >=0" {
		t.Errorf("%+v", r)
	}
	s := JsonDecode[[]shape](`[{"Circle":[2]},"Dot"]`, TList[shape](TLazy(typeShape)))
	if !s.Ok || Text(s.Value) != "[Circle(2.0),Dot]" {
		t.Errorf("%+v", s)
	}
	m := JsonDecode[Map[string, Opt[int64]]](`{"b":null,"a":3}`, TMap[string, Opt[int64]](TStr, TOpt[int64](TInt)))
	if !m.Ok || Text(m.Value) != `{"a":Some(3),"b":None}` {
		t.Errorf("%+v", m)
	}
	if e := JsonDecode[int64](`1 2`, TInt); e.Ok {
		t.Error("trailing")
	}
}

func TestCheck(t *testing.T) {
	ty := TList[pt](TLazy(typePt))
	if c := trapCode(func() { Check([]pt{{-1, ""}}, ty, "1:1") }); c != "E615" {
		t.Error(c)
	}
	if c := trapCode(func() { Check([]pt{{1, ""}}, ty, "1:1") }); c != "" {
		t.Error(c)
	}
	lt := Refine(TStr, PLenRange("1", "3", "len 1..3"))
	if c := trapCode(func() { Check("abcd", lt, "") }); c != "E615" {
		t.Error(c)
	}
	if Decode[int64](TInt, "42") != 42 {
		t.Error("decode")
	}
}

func TestLists(t *testing.T) {
	g := GroupBy([]int64{1, 2, 3, 4}, func(x int64) bool { return x%2 == 0 })
	if Text(g) != "{false:[1,3],true:[2,4]}" {
		t.Error(Text(g))
	}
	if Text(SortBy([]string{"bb", "a", "cc"}, func(s string) int64 { return LenStr(s) })) != `["a","bb","cc"]` {
		t.Error("sort_by")
	}
	if Text(Distinct([]int64{1, 2, 1})) != "[1,2]" || Text(SliceList([]int64{1, 2, 3}, -1, 2)) != "[1,2]" {
		t.Error("lists")
	}
	m := Put(Put(MapOf[Dec, int64](), DecLit("1.0"), 1), DecLit("1.00"), 2)
	if Text(m) != "{1.0:2}" {
		t.Error(Text(m))
	}
}
