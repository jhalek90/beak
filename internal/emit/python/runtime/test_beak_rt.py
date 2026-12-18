"""Tests for beak_rt (run: python -m unittest test_beak_rt from this folder).

Expected values come from docs/semantics.md and the Go reference interpreter
(internal/interp); the float vectors at the end were produced by Go's strconv and math.
"""

from __future__ import annotations

import io
import math
import struct
import sys
import unittest
from dataclasses import dataclass

import beak_rt as rt
from beak_rt import NONE, BeakTrap, Dec, Err, Map, Ok, Some

NAN = float("nan")
INF = float("inf")


def f64(b):
    return struct.unpack("<d", struct.pack("<Q", b))[0]


def bits(f):
    return struct.unpack("<Q", struct.pack("<d", f))[0]


def D(s):
    return rt.dec(s)


# ---- the shapes generated code uses ----


@dataclass(frozen=True, slots=True)
class Line(rt.Record):
    item: str
    qty: int


@dataclass(frozen=True, slots=True)
class Span(rt.Record):
    from_: int
    to: int
    _beak_fields = ("from", "to")


@dataclass(frozen=True, slots=True)
class Reading(rt.Record):
    sensor: str
    value: float
    note: object  # Opt<Str>


class Color(rt.Case):
    __slots__ = ()


@dataclass(frozen=True, slots=True)
class Red(Color):
    _beak_index = 0


@dataclass(frozen=True, slots=True)
class Green(Color):
    _beak_index = 1


@dataclass(frozen=True, slots=True)
class Blue(Color):
    _beak_index = 2


class Shape(rt.Case):
    __slots__ = ()


@dataclass(frozen=True, slots=True)
class Circle(Shape):
    r: float


@dataclass(frozen=True, slots=True)
class Rect(Shape):
    w: int
    h: int


@dataclass(frozen=True, slots=True)
class Dot(Shape):
    pass


@dataclass(frozen=True, slots=True)
class Empty_(Shape):  # a case whose Python name differs from its Beak name
    _beak_name = "Empty"


T_POS = rt.t_refine(rt.T_INT, [rt.p_cmp(">", 0, ">0")])
T_LINE = rt.t_record(Line, lambda: [("item", rt.t_refine(rt.T_STR, [rt.p_len_cmp(">=", 1, "len>=1")])),
                                    ("qty", T_POS)])
T_SHAPE = rt.t_enum(Shape, lambda: [(Circle, [rt.T_FLOAT]), (Rect, [T_POS, T_POS]), (Dot, []),
                                    (Empty_, [])])
T_COLOR = rt.t_enum(Color, lambda: [(Red, []), (Green, []), (Blue, [])])
T_READING = rt.t_record(Reading, lambda: [("sensor", rt.T_STR), ("value", rt.T_FLOAT),
                                          ("note", rt.t_opt(rt.T_STR))])


def trap_of(f, *a):
    try:
        f(*a)
    except BeakTrap as e:
        return e
    raise AssertionError("no trap")


class TestInt(unittest.TestCase):
    def test_overflow_edges(self):
        self.assertEqual(rt.int_add(rt.INT_MAX - 1, 1), rt.INT_MAX)
        self.assertEqual(rt.int_sub(rt.INT_MIN + 1, 1), rt.INT_MIN)
        self.assertEqual(rt.int_mul(-(1 << 31), 1 << 32), rt.INT_MIN)
        for f, a, b in [(rt.int_add, rt.INT_MAX, 1), (rt.int_sub, rt.INT_MIN, 1),
                        (rt.int_mul, 1 << 32, 1 << 31), (rt.int_mul, rt.INT_MIN, -1)]:
            self.assertEqual(trap_of(f, a, b).code, "E611")
        self.assertEqual(str(trap_of(rt.int_neg, rt.INT_MIN)), "E611 Int overflow: -(-9223372036854775808)")
        self.assertEqual(trap_of(rt.int_abs, rt.INT_MIN).code, "E611")
        self.assertEqual(rt.int_abs(-5), 5)

    def test_messages(self):
        self.assertEqual(trap_of(rt.int_add, rt.INT_MAX, 2).msg, "Int overflow: 9223372036854775807+2")
        self.assertEqual(trap_of(rt.int_sub, rt.INT_MIN, 1).msg, "Int overflow: -9223372036854775808-1")
        e = trap_of(rt.int_div, 7, 0)
        self.assertEqual((e.code, e.msg), ("E612", "division by zero: 7/0"))
        self.assertEqual(trap_of(rt.int_rem, 7, 0).msg, "division by zero: 7%0")

    def test_div_rem(self):
        self.assertEqual(rt.int_div(-7, 2), -3)
        self.assertEqual(rt.int_div(7, -2), -3)
        self.assertEqual(rt.int_div(-7, -2), 3)
        self.assertEqual(rt.int_rem(-7, 3), -1)
        self.assertEqual(rt.int_rem(7, -3), 1)
        self.assertEqual(rt.int_rem(-7, -3), -1)
        self.assertEqual(rt.int_rem(rt.INT_MIN, -1), 0)
        self.assertEqual(rt.int_div(rt.INT_MIN, 1), rt.INT_MIN)
        e = trap_of(rt.int_div, rt.INT_MIN, -1)
        self.assertEqual((e.code, e.msg), ("E611", "Int overflow: -9223372036854775808/-1"))

    def test_pow(self):
        self.assertEqual(rt.int_pow(2, 62), 1 << 62)
        self.assertEqual(rt.int_pow(-2, 63), rt.INT_MIN)
        self.assertEqual(rt.int_pow(0, 0), 1)
        self.assertEqual(rt.int_pow(-1, 10**15 + 1), -1)
        self.assertEqual(rt.int_pow(5, -1), 1)
        for a, n in [(2, 63), (-2, 64), (10, 19), (3, 1000)]:
            self.assertEqual(trap_of(rt.int_pow, a, n).code, "E611")
        self.assertEqual(trap_of(rt.int_pow, 2, 63).msg, "Int overflow: pow(2,63)")

    def test_big(self):
        self.assertEqual(rt.big_div(-(10**30) - 1, 10**15), -(10**15))
        self.assertEqual(rt.big_rem(-7, 3), -1)
        self.assertEqual(rt.big_rem(7, -3), 1)
        self.assertEqual(rt.big_pow(2, 100), 1 << 100)
        e = trap_of(rt.big_div, 5, 0)
        self.assertEqual((e.code, e.msg), ("E612", "division by zero: 5 / 0"))
        self.assertEqual(trap_of(rt.big_rem, 5, 0).code, "E612")
        self.assertEqual(rt.text(10**5000)[:3], "100")
        self.assertEqual(len(rt.text(10**5000)), 5001)

    def test_sum(self):
        self.assertEqual(rt.sum_int(()), 0)
        self.assertEqual(rt.sum_int((1, 2, 3)), 6)
        self.assertEqual(trap_of(rt.sum_int, (rt.INT_MAX, 1, -1)).code, "E611")
        self.assertEqual(rt.sum_big((10**20, 10**20)), 2 * 10**20)
        self.assertEqual(bits(rt.sum_float(())), bits(0.0))
        self.assertEqual(rt.sum_float((1e100, 1.0, -1e100)), 0.0)  # no compensation
        self.assertEqual(rt.sum_float((0.1,) * 10), 0.9999999999999999)
        s = rt.sum_dec((D("1.5"), D("2.25")))
        self.assertEqual((s.unscaled, s.scale), (375, 2))
        self.assertEqual(str(rt.sum_dec(())), "0")

    def test_min_max(self):
        self.assertEqual(rt.min2(3, 2), 2)
        self.assertEqual(rt.max2(3, 2), 3)
        self.assertTrue(math.isnan(rt.min2(NAN, 1.0)))  # a unless b<a
        self.assertEqual(rt.min2(1.0, NAN), 1.0)
        a, b = D("1.0"), D("1.00")
        self.assertIs(rt.min2(a, b), a)
        self.assertIs(rt.max2(a, b), a)
        self.assertEqual(rt.min2("b", "a"), "a")
        self.assertEqual(rt.max2(Red(), Blue()), Blue())
        self.assertIs(rt.max2(False, True), True)


class TestFloat(unittest.TestCase):
    def test_text_specials(self):
        cases = [(NAN, "NaN"), (INF, "Inf"), (-INF, "-Inf"), (0.0, "0.0"), (-0.0, "-0.0"),
                 (3.0, "3.0"), (1e20, "100000000000000000000.0"), (1e21, "1e+21"),
                 (1.5e300, "1.5e+300"), (1e-7, "1e-7"), (1.25e-7, "1.25e-7"), (1e-6, "0.000001"),
                 (0.1, "0.1"), (-2.5, "-2.5"), (5e-324, "5e-324"), (123456.789, "123456.789")]
        for f, want in cases:
            self.assertEqual(rt.fmt_float(f), want, f)
            self.assertEqual(rt.text(f), want)

    def test_text_vectors(self):
        for b, want in FLOAT_TEXT:
            self.assertEqual(rt.fmt_float(f64(b)), want, hex(b))

    def test_div(self):
        self.assertEqual(rt.float_div(1.0, 0.0), INF)
        self.assertEqual(rt.float_div(-1.0, 0.0), -INF)
        self.assertEqual(rt.float_div(1.0, -0.0), -INF)
        self.assertTrue(math.isnan(rt.float_div(0.0, 0.0)))
        self.assertTrue(math.isnan(rt.float_div(NAN, 0.0)))
        self.assertEqual(rt.float_div(1.0, 4.0), 0.25)

    def test_rem(self):
        self.assertEqual(rt.float_rem(-7.5, 2.0), -1.5)
        self.assertEqual(rt.float_rem(7.5, -2.0), 1.5)
        self.assertTrue(math.isnan(rt.float_rem(1.0, 0.0)))
        self.assertTrue(math.isnan(rt.float_rem(INF, 2.0)))
        self.assertTrue(math.isnan(rt.float_rem(1.0, NAN)))
        self.assertEqual(rt.float_rem(3.0, INF), 3.0)
        self.assertEqual(bits(rt.float_rem(-0.0, 2.0)), bits(-0.0))
        for a, b, want in FLOAT_REM:
            self.assertEqual(bits(rt.float_rem(f64(a), f64(b))), want)

    def test_pow_go(self):
        self.assertEqual(rt.float_pow(1.1, 10), 2.593742460100002)  # Go, not 2.5937424601000023
        self.assertEqual(rt.float_pow(2.0, -1075), 0.0)
        self.assertEqual(rt.float_pow(10.0, 400), INF)
        self.assertEqual(rt.float_pow(-10.0, 401), -INF)
        self.assertEqual(rt.float_pow(-0.0, -3), -INF)
        self.assertEqual(rt.float_pow(0.0, -2), INF)
        self.assertEqual(rt.float_pow(-INF, 3), -INF)
        self.assertEqual(bits(rt.float_pow(-INF, -3)), bits(-0.0))
        self.assertTrue(math.isnan(rt.float_pow(NAN, 2)))
        self.assertEqual(rt.float_pow(NAN, 0), 1.0)
        self.assertEqual(rt.float_pow(-1.0, rt.INT_MAX), 1.0)  # float64(MaxInt64) is even
        for b, e, want in FLOAT_POW:
            got = rt.float_pow(f64(b), e)
            self.assertEqual(bits(got), want, (f64(b), e, got, f64(want)))


class TestDec(unittest.TestCase):
    def test_literals_and_text(self):
        for s, u, sc, txt in [("12.50", 1250, 2, "12.50"), ("1e3", 1000, 0, "1000"),
                              ("1_000.5", 10005, 1, "1000.5"), ("0.05", 5, 2, "0.05"),
                              ("-1.50", -150, 2, "-1.50"), ("12", 12, 0, "12"),
                              ("2.5e-3", 25, 4, "0.0025"), ("7d", 7, 0, "7"), ("-0.00", 0, 2, "0.00")]:
            d = D(s)
            self.assertEqual((d.unscaled, d.scale, str(d)), (u, sc, txt), s)
        self.assertEqual(rt.literal(D("1.50")), "1.50")
        self.assertEqual(repr(D("1.50")), "1.50")
        self.assertEqual(trap_of(D, "1" * 29).code, "E611")
        self.assertEqual(trap_of(D, "1e40").code, "E611")
        D("9" * 28)
        with self.assertRaises(AttributeError):
            D("1").scale = 3

    def test_equality_hash_order(self):
        self.assertEqual(D("1.0"), D("1.00"))
        self.assertEqual(hash(D("1.0")), hash(D("1")))
        self.assertTrue(rt.eq(D("1.0"), D("1.00")))
        self.assertLess(D("0.99"), D("1"))
        self.assertGreater(D("-0.5"), D("-1"))
        self.assertLessEqual(D("1.0"), D("1"))
        self.assertEqual(hash(D("0.000")), hash(D("0")))
        self.assertEqual(len({D("2.50"), D("2.5"), D("2.500")}), 1)

    def test_scale_rules(self):
        self.assertEqual(str(rt.dec_add(D("1.5"), D("2.25"))), "3.75")
        self.assertEqual(str(rt.dec_add(D("2.25"), D("1.5"))), "3.75")
        self.assertEqual(str(rt.dec_sub(D("1.50"), D("1"))), "0.50")
        self.assertEqual(str(rt.dec_mul(D("1.5"), D("2.25"))), "3.375")
        self.assertEqual(str(rt.dec_mul(D("0.10"), D("0.10"))), "0.0100")
        self.assertEqual(str(rt.dec_neg(D("1.50"))), "-1.50")
        self.assertEqual(str(rt.dec_abs(D("-1.50"))), "1.50")
        self.assertEqual(str(rt.dec_pow(D("1.5"), 2)), "2.25")
        self.assertEqual(str(rt.dec_pow(D("0.0"), 3)), "0.000")
        self.assertEqual(str(rt.dec_pow(D("-1.0"), 3)), "-1.000")
        self.assertEqual(str(rt.dec_pow(D("7"), 0)), "1")

    def test_overflow(self):
        big = D("9" * 28)
        e = trap_of(rt.dec_add, big, D("1"))
        self.assertEqual(e.code, "E611")
        self.assertEqual(e.msg, "Dec overflow: 1" + "0" * 28 + " has more than 28 significant digits")
        self.assertEqual(trap_of(rt.dec_mul, D("1" * 15), D("1" * 15)).code, "E611")
        self.assertEqual(trap_of(rt.dec_pow, D("10"), 28).code, "E611")
        self.assertEqual(str(rt.dec_pow(D("10"), 27)), "1" + "0" * 27)
        self.assertEqual(str(rt.dec_add(D("0." + "9" * 27), D("0.1"))), "1.0" + "9" * 26)

    def test_div(self):
        cases = [("2.5", "1", 0, "2"), ("3.5", "1", 0, "4"), ("-2.5", "1", 0, "-2"),
                 ("-3.5", "1", 0, "-4"), ("1", "3", 4, "0.3333"), ("2", "3", 2, "0.67"),
                 ("10", "4", 1, "2.5"), ("1.00", "8", 3, "0.125"), ("1", "-8", 2, "-0.12"),
                 ("-1", "-8", 2, "0.12"), ("0.5", "0.25", 0, "2"), ("7", "2", 3, "3.500"),
                 ("0.125", "1", 2, "0.12"), ("0.135", "1", 2, "0.14")]
        for a, b, p, want in cases:
            self.assertEqual(str(rt.dec_div(D(a), D(b), p)), want, (a, b, p))
        e = trap_of(rt.dec_div, D("1"), D("0.00"), 2)
        self.assertEqual((e.code, e.msg), ("E612", "division by zero: div(1,0.00,2)"))
        self.assertEqual(trap_of(rt.dec_div, D("1"), D("3"), 30).code, "E611")


class TestConversions(unittest.TestCase):
    def test_to_int(self):
        self.assertEqual(rt.to_int(-2.9), -2)
        self.assertEqual(rt.to_int(2.9), 2)
        self.assertEqual(rt.to_int(D("-7.99")), -7)
        self.assertEqual(rt.to_int(2**63 - 1), 2**63 - 1)
        self.assertEqual(rt.to_int(-(2.0**63)), rt.INT_MIN)
        for x in [NAN, INF, -INF, 2.0**63, 2**63, D("9223372036854775808")]:
            self.assertEqual(trap_of(rt.to_int, x).code, "E617", x)
        self.assertEqual(trap_of(rt.to_int, 1e19).msg, "int(10000000000000000000.0): out of the Int range")
        self.assertEqual(trap_of(rt.to_int, 2**64).msg, "int(18446744073709551616): out of the Int range")

    def test_to_float(self):
        self.assertEqual(rt.to_float(3), 3.0)
        self.assertEqual(rt.to_float(2**53 + 1), 9007199254740992.0)  # ties to even
        self.assertEqual(rt.to_float(2**53 + 3), 9007199254740996.0)
        self.assertEqual(rt.to_float(D("0.1")), 0.1)
        self.assertEqual(rt.to_float(D("12.50")), 12.5)
        self.assertEqual(rt.to_float(D("-0.30")), -0.3)
        self.assertEqual(rt.to_float(10**400), INF)
        self.assertEqual(rt.to_float(-(10**400)), -INF)

    def test_to_dec(self):
        for x, want in [(0.1, "0.1"), (2.50, "2.5"), (1e20, "100000000000000000000"),
                        (1e-7, "0.0000001"), (-0.0, "0"), (3, "3"), (-1.5, "-1.5"),
                        (123.456, "123.456"), (D("1.50"), "1.50")]:
            self.assertEqual(str(rt.to_dec(x)), want, x)
        for x in [NAN, INF, 1e30, 10**28, 1.2345678901234567e+30]:
            self.assertEqual(trap_of(rt.to_dec, x).code, "E617", x)
        self.assertEqual(str(rt.to_dec(1e-30)), "0." + "0" * 29 + "1")  # one digit, scale 30
        self.assertEqual(rt.to_dec(5e-324).scale, 324)
        self.assertEqual(trap_of(rt.to_dec, NAN).msg, "dec(NaN): not a finite number")
        self.assertEqual(trap_of(rt.to_dec, 1e30).msg, "dec(1e+30): more than 28 significant digits")

    def test_to_big(self):
        self.assertEqual(rt.to_big(-2.5), -2)
        self.assertEqual(rt.to_big(1e30), int(1e30))
        self.assertEqual(rt.to_big(D("-7.9")), -7)
        self.assertEqual(rt.to_big(5), 5)
        self.assertEqual(trap_of(rt.to_big, NAN).msg, "big(NaN): not a finite number")

    def test_parse(self):
        self.assertEqual(rt.parse_int("+42"), Some(42))
        self.assertEqual(rt.parse_int("-0"), Some(0))
        self.assertEqual(rt.parse_int("9223372036854775807"), Some(rt.INT_MAX))
        self.assertEqual(rt.parse_int("-9223372036854775808"), Some(rt.INT_MIN))
        for s in ["9223372036854775808", "", " 1", "1_000", "0x1F", "1.0", "\u0661", "1\n", "+-1"]:
            self.assertEqual(rt.parse_int(s), NONE, s)
        self.assertEqual(rt.parse_int("0000000000000000000000001"), Some(1))
        self.assertEqual(rt.parse_float("1.5e3"), Some(1500.0))
        self.assertEqual(rt.parse_float(".5"), Some(0.5))
        self.assertEqual(rt.parse_float("5."), Some(5.0))
        self.assertEqual(rt.parse_float("1e400"), Some(INF))
        self.assertEqual(rt.parse_float("-1e400"), Some(-INF))
        self.assertEqual(rt.parse_float("1e-400"), Some(0.0))
        self.assertEqual(rt.parse_float("Inf"), Some(INF))
        self.assertTrue(math.isnan(rt.parse_float("NaN").value))
        for s in ["nan", "inf", "Infinity", "+Inf", "", ".", "e5", "1e", " 1", "1_0", "\u0661"]:
            self.assertEqual(rt.parse_float(s), NONE, s)
        d = rt.parse_dec("12.50").value
        self.assertEqual((d.unscaled, d.scale), (1250, 2))
        self.assertEqual(rt.parse_dec("9" * 28), Some(D("9" * 28)))
        for s in ["9" * 29, "1e3", "1.", ".5", "1_0", "", "+", "1.2.3"]:
            self.assertEqual(rt.parse_dec(s), NONE, s)
        self.assertEqual(str(rt.parse_dec("-0.10").value), "-0.10")
        self.assertEqual(str(rt.parse_dec("0000.50").value), "0.50")


class TestMap(unittest.TestCase):
    def test_order(self):
        m = Map([(3, "c"), (1, "a"), (2, "b")])
        self.assertEqual(m.keys(), (1, 2, 3))
        self.assertEqual(m.values(), ("a", "b", "c"))
        self.assertEqual(list(m), [1, 2, 3])
        self.assertEqual(rt.literal(m), '{1:"a",2:"b",3:"c"}')
        self.assertEqual(rt.text(Map()), "{}")
        s = Map({"b": 1, "a": 2, "é": 3, "Z": 4, "😀": 5, "\uffff": 6})
        self.assertEqual(s.keys(), ("Z", "a", "b", "é", "\uffff", "😀"))
        self.assertEqual(Map({True: 1, False: 2}).keys(), (False, True))
        c = Map([(Blue(), 1), (Red(), 2), (Green(), 3)])
        self.assertEqual(rt.literal(c), "{Red:2,Green:3,Blue:1}")
        self.assertEqual(Map({-1: 0, 10**20: 1, -(10**20): 2}).keys(), (-(10**20), -1, 10**20))

    def test_float_keys(self):
        m = Map([(NAN, 1), (INF, 2), (-INF, 3), (0.0, 4), (float("nan"), 5), (-0.0, 6)])
        self.assertEqual(len(m), 4)
        self.assertEqual(rt.literal(m), "{-Inf:3,0.0:6,Inf:2,NaN:5}")
        self.assertIn(float("nan"), m)
        self.assertEqual(m.get_opt(-0.0), Some(6))
        self.assertEqual(len(Map({NAN: 1, float("nan"): 2})), 1)
        self.assertFalse(rt.eq(m, m))  # a NaN key is never equal (Go Equal)

    def test_dec_keys_keep_first(self):
        m = Map([(D("1.0"), "x"), (D("1.00"), "y")])
        self.assertEqual(rt.literal(m), '{1.0:"y"}')
        m2 = m.put(D("1"), "z")
        self.assertEqual(rt.literal(m2), '{1.0:"z"}')
        self.assertEqual(rt.literal(m), '{1.0:"y"}')
        self.assertEqual(rt.get(m2, D("1.000")), Some("z"))
        self.assertEqual(rt.keys(Map({D("2.50"): 1, D("2.5"): 2})), (D("2.50"),))
        self.assertEqual(rt.literal(Map({D("2.50"): 1, D("2.5"): 2})), "{2.50:2}")

    def test_ops(self):
        m = rt.map_of([("a", 1), ("b", 2), ("a", 3)])
        self.assertEqual(rt.literal(m), '{"a":3,"b":2}')
        self.assertEqual(rt.literal(rt.map_of({"x": 1})), '{"x":1}')
        self.assertEqual(rt.get(m, "c"), NONE)
        self.assertEqual(rt.get(m, "a"), Some(3))
        self.assertIs(rt.remove(m, "zz"), m)
        self.assertEqual(rt.keys(rt.remove(m, "a")), ("b",))
        self.assertEqual(len(m), 2)
        self.assertEqual(rt.literal(rt.put(m, "c", 0)), '{"a":3,"b":2,"c":0}')
        self.assertEqual(rt.literal(rt.filter_map(m, lambda k, v: v > 2)), '{"a":3}')
        self.assertEqual(rt.literal(rt.map_map(m, lambda k, v: k + str(v))), '{"a":"a3","b":"b2"}')
        self.assertEqual(rt.literal(rt.entries(m)), '[Entry{key:"a",value:3},Entry{key:"b",value:2}]')
        self.assertEqual(rt.values(m), (3, 2))
        self.assertTrue(rt.contains(m, "a"))
        self.assertFalse(rt.contains(m, "z"))
        self.assertTrue(rt.eq(m, Map({"b": 2, "a": 3})))
        self.assertFalse(rt.eq(m, Map({"b": 2, "a": 4})))
        self.assertFalse(rt.eq(m, Map({"b": 2})))
        self.assertFalse(rt.eq(Map({1.0: NAN}), Map({1.0: NAN})))
        self.assertTrue(rt.eq(Map({1: D("1.0")}), Map({1: D("1")})))
        g = rt.group_by((1, 2, 3, 4, 5), lambda x: x % 2)
        self.assertEqual(rt.literal(g), "{0:[2,4],1:[1,3,5]}")
        g = rt.group_by((D("1.0"), D("1.00"), D("2")), lambda x: x)
        self.assertEqual(rt.literal(g), "{1.0:[1.0,1.00],2:[2]}")


class TestLists(unittest.TestCase):
    def test_basics(self):
        xs = (3, 1, 2)
        self.assertEqual(rt.count((1, 2, 1), 1), 2)
        self.assertEqual(rt.count((NAN, NAN), NAN), 0)
        self.assertEqual(rt.filter_list(xs, lambda x: x > 1), (3, 2))
        self.assertEqual(rt.map_list(xs, lambda x: x * 2), (6, 2, 4))
        self.assertEqual(rt.fold(xs, "", lambda a, x: a + str(x)), "312")
        self.assertEqual(rt.first(()), NONE)
        self.assertEqual(rt.first(xs), Some(3))
        self.assertEqual(rt.last(xs), Some(2))
        self.assertEqual(rt.at_list(xs, 3), NONE)
        self.assertEqual(rt.at_list(xs, -1), NONE)
        self.assertEqual(rt.at_list(xs, 0), Some(3))
        self.assertEqual(rt.slice_list(xs, -5, 2), (3, 1))
        self.assertEqual(rt.slice_list(xs, 2, 1), ())
        self.assertEqual(rt.slice_list(xs, 1, 99), (1, 2))
        self.assertEqual(rt.range_(2, 5), (2, 3, 4))
        self.assertEqual(rt.range_(5, 2), ())
        self.assertEqual(rt.reverse(xs), (2, 1, 3))
        self.assertEqual(rt.find_list(xs, lambda x: x < 3), Some(1))
        self.assertEqual(rt.find_list(xs, lambda x: x > 9), NONE)
        self.assertEqual(rt.flat_map((1, 2), lambda x: (x, x)), (1, 1, 2, 2))
        self.assertEqual(rt.join(("a", "b", "c"), "-"), "a-b-c")
        self.assertEqual(rt.join((), "-"), "")
        self.assertTrue(rt.contains(((1, 2), (3,)), (3,)))
        self.assertFalse(rt.contains((NAN,), NAN))
        self.assertTrue(rt.contains((D("1.0"),), D("1")))

    def test_any_all_stop_early(self):
        seen = []

        def f(x):
            seen.append(x)
            return x == 2

        self.assertTrue(rt.any_((1, 2, 3), f))
        self.assertEqual(seen, [1, 2])
        seen.clear()
        self.assertFalse(rt.all_((2, 1, 2), f))
        self.assertEqual(seen, [2, 1])
        self.assertTrue(rt.all_((), f))
        self.assertFalse(rt.any_((), f))

    def test_sort_total_order(self):
        out = rt.sort((3.0, NAN, -INF, 1.0, INF, -0.0, 0.0))
        self.assertEqual(rt.literal(out), "[-Inf,-0.0,0.0,1.0,3.0,Inf,NaN]")
        self.assertEqual(rt.literal(rt.sort((0.0, -0.0))), "[0.0,-0.0]")  # stable
        self.assertEqual(rt.sort(("b", "B", "a", "é", "😀", "\uffff")), ("B", "a", "b", "é", "\uffff", "😀"))
        self.assertEqual(rt.literal(rt.sort((D("1.00"), D("0.5"), D("1.0")))), "[0.5,1.00,1.0]")
        self.assertEqual(rt.sort((Blue(), Red())), (Red(), Blue()))
        self.assertEqual(rt.sort((True, False)), (False, True))
        lines = (Line("b", 2), Line("a", 2), Line("c", 1))
        self.assertEqual([x.item for x in rt.sort_by(lines, lambda l: l.qty)], ["c", "b", "a"])
        self.assertEqual(rt.sort_by((1.0, 2.0, 3.0), lambda x: NAN if x == 1.0 else -x), (3.0, 2.0, 1.0))

    def test_min_max_list(self):
        self.assertEqual(rt.min_list(()), NONE)
        self.assertEqual(rt.max_list(()), NONE)
        self.assertEqual(rt.literal(rt.max_list((1.0, NAN, 2.0))), "Some(NaN)")
        self.assertEqual(rt.literal(rt.min_list((NAN, 2.0, 1.0))), "Some(1.0)")
        a, b = D("1.0"), D("1.00")
        self.assertIs(rt.min_list((a, b)).value, a)
        self.assertIs(rt.max_list((a, b)).value, a)
        self.assertEqual(rt.literal(rt.min_list((0.0, -0.0))), "Some(0.0)")
        self.assertEqual(rt.max_list((Green(), Blue(), Red())), Some(Blue()))

    def test_distinct(self):
        self.assertEqual(rt.distinct((1, 2, 1, 3, 2)), (1, 2, 3))
        self.assertEqual(rt.literal(rt.distinct((NAN, NAN, 1.0, 1.0))), "[NaN,NaN,1.0]")
        self.assertEqual(rt.literal(rt.distinct((0.0, -0.0))), "[0.0]")
        self.assertEqual(rt.literal(rt.distinct((D("1.0"), D("1.00")))), "[1.0]")
        self.assertEqual(rt.distinct((Line("a", 1), Line("a", 1), Line("b", 1))),
                         (Line("a", 1), Line("b", 1)))
        self.assertEqual(rt.distinct(((1,), (1,), ())), ((1,), ()))


class TestStrings(unittest.TestCase):
    def test_code_points(self):
        s = "aé€😀b"
        self.assertEqual(rt.str_at(s, 3), Some("😀"))
        self.assertEqual(rt.str_at(s, 5), NONE)
        self.assertEqual(rt.str_at(s, -1), NONE)
        self.assertEqual(rt.str_slice(s, 1, 3), "é€")
        self.assertEqual(rt.str_slice(s, -3, 99), s)
        self.assertEqual(rt.str_slice(s, 3, 1), "")
        self.assertEqual(rt.str_find(s, "😀b"), Some(3))
        self.assertEqual(rt.str_find(s, ""), Some(0))
        self.assertEqual(rt.str_find(s, "z"), NONE)

    def test_split(self):
        self.assertEqual(rt.split("a,b,,c", ","), ("a", "b", "", "c"))
        self.assertEqual(rt.split("", ","), ("",))
        self.assertEqual(rt.split("", ""), ())
        self.assertEqual(rt.split("aé", ""), ("a", "é"))
        self.assertEqual(rt.split(",", ","), ("", ""))
        self.assertEqual(rt.split("abab", "ab"), ("", "", ""))
        self.assertEqual(rt.split("a b", " "), ("a", "b"))

    def test_case_trim_replace(self):
        self.assertEqual(rt.lower("ÀBCdé"), "Àbcdé")
        self.assertEqual(rt.upper("straße é"), "STRAßE é")
        self.assertEqual(rt.upper("ǆ"), "ǆ")
        self.assertEqual(rt.lower("KELVIN"), "kelvin")
        self.assertEqual(rt.lower("\u212a"), "\u212a")  # Kelvin sign stays
        self.assertEqual(rt.trim("\t\v\f\r\n x \u00a0\u2003"), "x \u00a0\u2003")
        self.assertEqual(rt.trim("\x1c x"), "\x1c x")
        self.assertEqual(rt.replace("aaa", "aa", "b"), "ba")
        self.assertEqual(rt.replace("abc", "", "x"), "abc")
        self.assertTrue(rt.starts_with("order-1", "order"))
        self.assertTrue(rt.ends_with("order-1", "-1"))
        self.assertTrue(rt.contains("shipment", "pm"))
        self.assertTrue(rt.contains("shipment", ""))


class TestRegex(unittest.TestCase):
    def test_full_match(self):
        yes = [("abc", "abc"), ("a1", r"[a-z]\d"), ("", "a*"), ("ab", "a|ab"), ("ab", "(a|ab)"),
               ("2024-01-31", r"\d{4}-\d{2}-\d{2}"), ("x_9", r"\w+"), ("a\vb", r"a\sb"),
               ("A.B", r"A\.B"), ("{a}", r"\{a\}"), ("a{,5}", "a{,5}"), ("a{01}", "a{01}"),
               ("-", r"[\d-z]"), ("\n", "[^a]"), ("\n", r"\12"), ("AB", r"\x{41}\x42"),
               ("a", "^*a"), ("a", "a$*"), ("ab", "(?:a)(b)"), ("-", "[a-b-c]"), ("]", "[]a]"),
               ("5", "[a[:digit:]]"), ("aaa", "a{2,}"), ("aa", "a{1,3}?"), ("\x00", r"\0"),
               ("é", "."), ("x", r"\b\w\b"), ("a b", r"a\Sb|a\sb"), ("\t", r"\t"), ("$", r"\$"),
               ("a{", "a{"), ("a{1", "a{1"), ("x}", "x}"), ("é", "[^a]"), ("Z", r"[\D]"),
               ("#", "#"), (" ", " "), ("ab", "a(?:)b"), ("ORD-7", r"[A-Z]{3}-[0-9]+")]
        for s, p in yes:
            self.assertTrue(rt.matches(s, p), (s, p))
        no = [("abcd", "abc"), ("xabc", "abc"), ("a\n", "a$"), ("a\n", "a"), ("\n", "."),
              ("é", r"\w"), ("\u0663", r"\d"), ("\u00a0", r"\s"), ("\u2003", r"\s"), ("a", "a{,5}"),
              ("a", "a{01}"), ("[", "[a[:digit:]]"), ("x", "[[:alpha:]]"), ("a", "[^a]"),
              ("A", "[a-z]"), ("ab", "a|b"), ("\n", r"[\S]")]
        for s, p in no:
            self.assertFalse(rt.matches(s, p), (s, p))

    def test_rejected_patterns(self):
        for p in [r"(a)\1", r"\8", "(?i)a", "(?P<n>a)", r"\pL", r"\Aa", r"a\z", r"\Qa\E", "[[:alpha:]]",
                  "a**", "a*+", "a{2}*", "a{1001}", "(a{500}){500}", "a{3,2}", "(", ")", "[a",
                  "*a", "a|*", r"[\b]", r"\é", r"\Z", "a\\", r"\x{110000}", r"\xZZ", r"[z-a]",
                  "[a[:nope:]]", r"\e", r"(?=a)", r"(?!a)", r"\u0041", "a??*", "(*)", "a{99999999999}"]:
            self.assertFalse(rt.matches("a", p), p)
            self.assertFalse(rt.matches("", p), p)
        self.assertTrue(rt.matches("a" * 1000, "a{1000}"))
        self.assertTrue(rt.matches("a" * 10, "(a{2}){5}"))
        self.assertTrue(rt.matches("a" * 1000, "((a{10}){10}){10}"))

    def test_dialect(self):
        self.assertTrue(rt.re_dialect_ok(r"(?:a)\d[a-z]"))
        self.assertFalse(rt.re_dialect_ok("(?i)a"))
        self.assertFalse(rt.re_dialect_ok("[^[:alpha:]]"))
        self.assertTrue(rt.re_dialect_ok(r"\\p"))
        self.assertFalse(rt.re_dialect_ok("(?"))


class TestEqualityAndText(unittest.TestCase):
    def test_eq(self):
        self.assertTrue(rt.eq((1, "a"), (1, "a")))
        self.assertFalse(rt.eq((1.0, NAN), (1.0, NAN)))
        x = (NAN,)
        self.assertFalse(rt.eq(x, x))
        self.assertFalse(rt.eq(Some(NAN), Some(NAN)))
        self.assertTrue(rt.eq(Some(D("1.0")), Some(D("1"))))
        self.assertTrue(rt.eq(Line("a", 1), Line("a", 1)))
        self.assertFalse(rt.eq(Line("a", 1), Line("a", 2)))
        self.assertFalse(rt.eq(Reading("s", NAN, NONE), Reading("s", NAN, NONE)))
        self.assertFalse(rt.eq(Circle(1.0), Rect(1, 1)))
        self.assertTrue(rt.eq(Dot(), Dot()))
        self.assertTrue(rt.eq(None, None))
        self.assertTrue(rt.eq(0.0, -0.0))
        self.assertTrue(rt.eq(NONE, rt.None_()))
        self.assertFalse(rt.eq(Ok(1), Err(1)))
        self.assertFalse(rt.eq(Ok(1), Some(1)))

    def test_text(self):
        self.assertEqual(rt.text("a\"b"), 'a"b')
        self.assertEqual(rt.literal("a\"b\\\n\t\r\x00{x}\x01\x7f\x1bé"),
                         '"a\\"b\\\\\\n\\t\\r\\0{{x}}\\u{1}\\u{7f}\\u{1b}é"')
        self.assertEqual(rt.text(("a", 1, True, None, 2.0, D("1.50"))), '["a",1,true,(),2.0,1.50]')
        self.assertEqual(rt.text(()), "[]")
        self.assertEqual(rt.text(None), "()")
        self.assertEqual(rt.text(Line("pen", 2)), 'Line{item:"pen",qty:2}')
        self.assertEqual(rt.text(Span(1, 2)), "Span{from:1,to:2}")
        self.assertEqual(rt.text(Rect(2, 3)), "Rect(2,3)")
        self.assertEqual(rt.text(Dot()), "Dot")
        self.assertEqual(rt.text(Empty_()), "Empty")
        self.assertEqual(rt.case_name(Empty_()), "Empty")
        self.assertEqual(rt.case_name(Rect(1, 1)), "Rect")
        self.assertEqual(rt.text(Some("x")), 'Some("x")')
        self.assertEqual(rt.text(NONE), "None")
        self.assertEqual(rt.text(Ok(())), "Ok([])")
        self.assertEqual(rt.text(Err("bad")), 'Err("bad")')
        self.assertEqual(rt.text(lambda: 1), "<fn>")
        self.assertEqual(rt.text(-(2**70)), "-1180591620717411303424")
        self.assertEqual(rt.text(False), "false")
        self.assertEqual(str(Line("a", 1)), 'Line{item:"a",qty:1}')
        self.assertEqual(str(Some(1)), "Some(1)")
        self.assertEqual(repr(Map({"k": (1,)})), '{"k":[1]}')
        self.assertEqual(rt.text(Map({"k": (Some("v"),)})), '{"k":[Some("v")]}')
        self.assertEqual(rt.quote("}"), '"}}"')


class TestRefinements(unittest.TestCase):
    def trap_msg(self, v, t):
        with self.assertRaises(BeakTrap) as cm:
            rt.check(v, t, "n12")
        self.assertEqual(cm.exception.code, "E615")
        self.assertEqual(cm.exception.node, "n12")
        return cm.exception.msg

    def test_numbers(self):
        self.assertEqual(rt.check(5, T_POS), 5)
        self.assertEqual(self.trap_msg(0, T_POS), "refinement check failed: 0 violates >0")
        half = rt.t_refine(rt.T_FLOAT, [rt.p_cmp(">=", "1/2", ">=0.5")])
        rt.check(0.5, half)
        self.assertEqual(self.trap_msg(0.49999999999999994, half),
                         "refinement check failed: 0.49999999999999994 violates >=0.5")
        self.trap_msg(NAN, half)
        rt.check(INF, half)
        self.trap_msg(-INF, half)
        ne = rt.t_refine(rt.T_FLOAT, [rt.p_cmp("!=", 0, "!=0")])
        rt.check(INF, ne)
        self.trap_msg(NAN, ne)
        self.trap_msg(INF, rt.t_refine(rt.T_FLOAT, [rt.p_cmp("==", 1, "==1")]))
        rng = rt.t_refine(rt.T_DEC, [rt.p_range("-5/4", 10, "-1.25..10")])
        rt.check(D("-1.25"), rng)
        rt.check(D("10.000"), rng)
        self.assertEqual(self.trap_msg(D("10.01"), rng), "refinement check failed: 10.01 violates -1.25..10")
        self.trap_msg(INF, rt.t_refine(rt.T_FLOAT, [rt.p_range(0, 1, "0..1")]))
        rt.check(10**30, rt.t_refine(rt.T_BIG, [rt.p_cmp(">", 10**29, ">10^29")]))
        # 0.1 as a double is slightly above 1/10
        self.trap_msg(0.1, rt.t_refine(rt.T_FLOAT, [rt.p_cmp("<=", "1/10", "<=0.1")]))
        rt.check(D("0.1"), rt.t_refine(rt.T_DEC, [rt.p_cmp("<=", "1/10", "<=0.1")]))
        two = rt.t_refine(T_POS, [rt.p_cmp("<", 10, "<10")])
        self.assertEqual(self.trap_msg(10, two), "refinement check failed: 10 violates <10")
        self.assertEqual(self.trap_msg(-1, two), "refinement check failed: -1 violates >0")

    def test_len_and_re(self):
        t = rt.t_refine(rt.T_STR, [rt.p_len_range(1, 3, "len 1..3"), rt.p_re(r"[a-z]+", 're r"[a-z]+"')])
        rt.check("abc", t)
        self.assertEqual(self.trap_msg("", t), 'refinement check failed: "" violates len 1..3')
        self.assertEqual(self.trap_msg("aB", t), 'refinement check failed: "aB" violates re r"[a-z]+"')
        rt.check("é€😀", rt.t_refine(rt.T_STR, [rt.p_len_cmp("==", 3, "len==3")]))
        rt.check((1, 2), rt.t_refine(rt.t_list(rt.T_INT), [rt.p_len_cmp("<", 3, "len<3")]))
        self.trap_msg(Map({1: 1}), rt.t_refine(rt.t_map(rt.T_INT, rt.T_INT), [rt.p_len_cmp(">=", 2, "len>=2")]))

    def test_nested(self):
        self.assertEqual(self.trap_msg((1, 0), rt.t_list(T_POS)), "refinement check failed: 0 violates >0")
        self.assertEqual(self.trap_msg(Line("", 1), T_LINE),
                         'refinement check failed: item: "" violates len>=1')
        self.assertEqual(self.trap_msg((Line("a", 1), Line("b", -2)), rt.t_list(T_LINE)),
                         "refinement check failed: qty: -2 violates >0")
        self.trap_msg(Map({"a": 0}), rt.t_map(rt.T_STR, T_POS))
        self.trap_msg(Map({-1: 1}), rt.t_map(T_POS, rt.T_INT))
        self.assertEqual(self.trap_msg(Rect(1, 0), T_SHAPE), "refinement check failed: 0 violates >0")
        rt.check(Circle(-1.0), T_SHAPE)
        rt.check(Dot(), T_SHAPE)
        self.trap_msg(Some(0), rt.t_opt(T_POS))
        rt.check(NONE, rt.t_opt(T_POS))
        self.trap_msg(Err(0), rt.t_result(rt.T_STR, T_POS))
        rt.check(Ok("x"), rt.t_result(rt.T_STR, T_POS))
        rt.check(lambda x: x, rt.T_ANY)
        rt.check((lambda x: x,), rt.t_list(rt.T_ANY))


class TestJson(unittest.TestCase):
    def test_encode(self):
        e = rt.json_encode
        self.assertEqual(e((1, -2, 10**30)), "[1,-2,1000000000000000000000000000000]")
        self.assertEqual(e((1.0, 1e21, NAN, INF, -0.0, 0.5)), "[1.0,1e+21,null,null,-0.0,0.5]")
        self.assertEqual(e(D("12.50")), "12.50")
        self.assertEqual(e(None), "null")
        self.assertEqual(e((True, False)), "[true,false]")
        self.assertEqual(e("a\b\f\n\r\t\x01\x1f\x7f\"\\<>&\u2028\u2029é€"),
                         '"a\\b\\f\\n\\r\\t\\u0001\\u001f\x7f\\"\\\\<>&\\u2028\\u2029é€"')
        self.assertEqual(e("\ud800"), '"\\ufffd"')
        self.assertEqual(e(Map({"b": 1, "a": (2,)})), '{"a":[2],"b":1}')
        self.assertEqual(e(Map()), "{}")
        self.assertEqual(e(Map({2: "x", 1: "y"})), '[[1,"y"],[2,"x"]]')
        self.assertEqual(e(Line("pen", 2)), '{"item":"pen","qty":2}')
        self.assertEqual(e(Span(1, 2)), '{"from":1,"to":2}')
        self.assertEqual(e((Some(1), NONE)), "[1,null]")
        self.assertEqual(e((Ok(1), Err("no"))), '[{"ok":1},{"err":"no"}]')
        self.assertEqual(e((Dot(), Rect(1, 2), Empty_())), '["Dot",{"Rect":[1,2]},"Empty"]')
        self.assertEqual(e(Red()), '"Red"')
        self.assertEqual(e(lambda: 1), "null")

    def test_http_reply(self):
        r = rt.http_reply(200, Line("pen", 2))
        self.assertIsInstance(r, rt.Response)
        self.assertEqual(rt.text(r), 'Response{status:200,body:"{{\\"item\\":\\"pen\\",\\"qty\\":2}}"}')
        self.assertEqual(rt.text(rt.Request("GET", "")), 'Request{method:"GET",body:""}')

    def dec_ok(self, text, t):
        r = rt.json_decode(text, t)
        self.assertIsInstance(r, Ok, (text, r))
        return r.value

    def dec_err(self, text, t):
        r = rt.json_decode(text, t)
        self.assertIsInstance(r, Err, (text, r))
        return r.error

    def test_decode_scalars(self):
        self.assertEqual(self.dec_ok(" 42 ", rt.T_INT), 42)
        self.assertEqual(self.dec_ok("\n\t-0\r", rt.T_INT), 0)
        self.assertEqual(self.dec_ok("123456789012345678901234567890", rt.T_BIG), 123456789012345678901234567890)
        self.assertEqual(self.dec_ok("1e2", rt.T_FLOAT), 100.0)
        self.assertEqual(self.dec_ok("1e-400", rt.T_FLOAT), 0.0)
        d = self.dec_ok("12.50", rt.T_DEC)
        self.assertEqual((d.unscaled, d.scale), (1250, 2))
        self.assertEqual(str(self.dec_ok("1.5E3", rt.T_DEC)), "1500")
        self.assertEqual(str(self.dec_ok("25e-3", rt.T_DEC)), "0.025")
        self.assertEqual(self.dec_ok('"a\\u00e9\\ud83d\\ude00"', rt.T_STR), "aé😀")
        self.assertEqual(self.dec_ok('"\\ud800x"', rt.T_STR), "\ufffdx")
        self.assertIs(self.dec_ok("true", rt.T_BOOL), True)
        self.assertIsNone(self.dec_ok("null", rt.T_UNIT))
        self.assertEqual(self.dec_err("1.5", rt.T_INT), "json: $: 1.5 is not an Int")
        self.assertEqual(self.dec_err("1e2", rt.T_INT), "json: $: 1e2 is not an Int")
        self.assertEqual(self.dec_err("9223372036854775808", rt.T_INT), "json: $: 9223372036854775808 is not an Int")
        self.assertEqual(self.dec_err("1.0", rt.T_BIG), "json: $: 1.0 is not an integer")
        self.assertEqual(self.dec_err("1e400", rt.T_FLOAT), "json: $: 1e400 is out of the Float range")
        self.assertEqual(self.dec_err("1" * 29, rt.T_DEC), "json: $: %s is not a Dec of at most 28 digits" % ("1" * 29))
        self.assertEqual(self.dec_err("1e99999999", rt.T_DEC), "json: $: 1e99999999 is not a Dec of at most 28 digits")
        self.assertEqual(self.dec_err('"1"', rt.T_INT), "json: $: expected an Int, got a string")
        self.assertEqual(self.dec_err("null", rt.T_STR), "json: $: expected a string, got null")
        self.assertEqual(self.dec_err("1", rt.T_BOOL), "json: $: expected a boolean, got a number")
        self.assertEqual(self.dec_err("[]", rt.T_UNIT), "json: $: expected null, got an array")
        self.assertEqual(self.dec_err("{}", rt.T_FLOAT), "json: $: expected a Float, got an object")
        self.assertEqual(self.dec_err("true", rt.T_DEC), "json: $: expected a Dec, got a boolean")
        self.assertEqual(self.dec_err("0", rt.t_refine(rt.T_INT, [rt.p_cmp(">", 0, ">0")])),
                         "json: $: 0 violates >0")

    def test_decode_syntax(self):
        for text in ["", "NaN", "Infinity", "-Infinity", "{'a':1}", "1 2", "1]", "01", "1}",
                     "\ufeff1", '"\x01"', "tru", "+1", ".5", "1.", "-", "\u00a01", "1 x"]:
            self.assertTrue(self.dec_err(text, rt.T_INT).startswith("json: "), text)
        for text in ["[1,]", "[1", "[01]", "[1.5e]"]:
            self.assertTrue(self.dec_err(text, rt.t_list(rt.T_FLOAT)).startswith("json: "), text)
        self.assertEqual(self.dec_err("1 x", rt.T_INT), "json: text after the value")
        deep = "[" * 100000 + "]" * 100000
        self.assertTrue(self.dec_err(deep, rt.t_list(rt.T_INT)).startswith("json: "))

    def test_decode_collections(self):
        self.assertEqual(self.dec_ok("[1,2]", rt.t_list(rt.T_INT)), (1, 2))
        self.assertEqual(self.dec_ok("[]", rt.t_list(rt.T_INT)), ())
        m = self.dec_ok('{"b":1,"a":2,"b":3}', rt.t_map(rt.T_STR, rt.T_INT))
        self.assertEqual(rt.literal(m), '{"a":2,"b":3}')
        m = self.dec_ok('[[2,"x"],[1,"y"],[2.0,"z"]]', rt.t_map(rt.T_FLOAT, rt.T_STR))
        self.assertEqual(rt.literal(m), '{1.0:"y",2.0:"z"}')
        m = self.dec_ok('[[1.0,"x"],[1.00,"y"]]', rt.t_map(rt.T_DEC, rt.T_STR))
        self.assertEqual(rt.literal(m), '{1.0:"y"}')
        self.assertEqual(self.dec_err('[1,"x"]', rt.t_list(rt.T_INT)), "json: $[1]: expected an Int, got a string")
        self.assertEqual(self.dec_err("[[1]]", rt.t_map(rt.T_INT, rt.T_INT)),
                         "json: $[0]: expected a [key,value] pair, got an array")
        self.assertEqual(self.dec_err('[[1,"x"]]', rt.t_map(rt.T_INT, rt.T_INT)),
                         "json: $[0][1]: expected an Int, got a string")
        self.assertEqual(self.dec_err("{}", rt.t_map(rt.T_INT, rt.T_INT)),
                         "json: $: expected an array of [key,value] pairs, got an object")
        self.assertEqual(self.dec_err('{"a":"x"}', rt.t_map(rt.T_STR, rt.T_INT)),
                         "json: $.a: expected an Int, got a string")
        kt = rt.t_refine(rt.T_STR, [rt.p_len_cmp(">=", 2, "len>=2")])
        self.assertEqual(self.dec_err('{"ab":1,"c":2}', rt.t_map(kt, rt.T_INT)),
                         'json: $: key "c" violates len>=2')
        self.assertEqual(self.dec_ok("null", rt.t_opt(rt.T_INT)), NONE)
        self.assertEqual(self.dec_ok("3", rt.t_opt(rt.T_INT)), Some(3))
        self.assertEqual(self.dec_ok('{"ok":1}', rt.t_result(rt.T_INT, rt.T_STR)), Ok(1))
        self.assertEqual(self.dec_ok('{"err":"x"}', rt.t_result(rt.T_INT, rt.T_STR)), Err("x"))
        self.assertEqual(self.dec_err('{"ok":1,"err":"x"}', rt.t_result(rt.T_INT, rt.T_STR)),
                         'json: $: expected {"ok":...} or {"err":...}, got an object')
        self.assertEqual(self.dec_err('{"ok":"x"}', rt.t_result(rt.T_INT, rt.T_STR)),
                         "json: $.ok: expected an Int, got a string")

    def test_decode_records_and_enums(self):
        line = self.dec_ok('{"qty":2,"item":"pen","extra":[1]}', T_LINE)
        self.assertEqual(line, Line("pen", 2))
        self.assertEqual(self.dec_err('{"item":"pen"}', T_LINE), "json: $: missing field qty")
        self.assertEqual(self.dec_err('{"item":"pen","qty":0}', T_LINE), "json: $.qty: 0 violates >0")
        self.assertEqual(self.dec_err('[{"item":"","qty":1}]', rt.t_list(T_LINE)),
                         'json: $[0].item: "" violates len>=1')
        self.assertEqual(self.dec_err("[]", T_LINE), "json: $: expected an object, got an array")
        r = self.dec_ok('{"sensor":"s-1","value":1.5}', T_READING)
        self.assertEqual(r.note, NONE)
        r = self.dec_ok('{"sensor":"s-1","value":1.5,"note":"ok"}', T_READING)
        self.assertEqual(r.note, Some("ok"))
        span = rt.t_record(Span, lambda: [("from", rt.T_INT), ("to", rt.T_INT)])
        self.assertEqual(self.dec_ok('{"from":1,"to":2}', span), Span(1, 2))
        self.assertEqual(self.dec_ok('"Dot"', T_SHAPE), Dot())
        self.assertEqual(self.dec_ok('"Empty"', T_SHAPE), Empty_())
        self.assertEqual(self.dec_ok('{"Rect":[1,2]}', T_SHAPE), Rect(1, 2))
        self.assertEqual(self.dec_ok('{"Dot":[]}', T_SHAPE), Dot())
        self.assertEqual(self.dec_err('"Rect"', T_SHAPE), 'json: $: "Rect" is not a case of Shape')
        self.assertEqual(self.dec_err('"Hex"', T_SHAPE), 'json: $: "Hex" is not a case of Shape')
        self.assertEqual(self.dec_err('{"Rect":[1]}', T_SHAPE), "json: $: not a case of Shape")
        self.assertEqual(self.dec_err('{"Rect":[1,0]}', T_SHAPE), "json: $.Rect[1]: 0 violates >0")
        self.assertEqual(self.dec_err("1", T_SHAPE), "json: $: expected a case of Shape, got a number")
        self.assertEqual(self.dec_ok('"Green"', T_COLOR), Green())
        self.assertTrue(self.dec_err("1", rt.T_ANY).startswith("json: $: cannot decode"))

    def test_round_trip(self):
        v = (Circle(0.1), Rect(3, 4), Dot())
        self.assertTrue(rt.eq(self.dec_ok(rt.json_encode(v), rt.t_list(T_SHAPE)), v))
        m = Map({D("1.50"): (1, 2), D("-3"): ()})
        back = self.dec_ok(rt.json_encode(m), rt.t_map(rt.T_DEC, rt.t_list(rt.T_INT)))
        self.assertEqual(rt.literal(back), "{-3:[],1.50:[1,2]}")
        s = "line\n\"q\" \\ \u2028 é 😀 \x00"
        self.assertEqual(self.dec_ok(rt.json_encode(s), rt.T_STR), s)


class TestOptResult(unittest.TestCase):
    def test_helpers(self):
        self.assertEqual(rt.unwrap_or(Some(1), 0), 1)
        self.assertEqual(rt.unwrap_or(NONE, 0), 0)
        self.assertEqual(rt.unwrap_or(Ok(1), 0), 1)
        self.assertEqual(rt.unwrap_or(Err("x"), 0), 0)
        self.assertEqual(rt.ok_or(Some(1), "e"), Ok(1))
        self.assertEqual(rt.ok_or(NONE, "e"), Err("e"))
        self.assertEqual(rt.case_name(NONE), "None")
        self.assertEqual(rt.case_name(Some(1)), "Some")
        self.assertIsInstance(NONE, rt.Opt)
        self.assertIsInstance(Err(1), rt.Result)
        self.assertFalse(hasattr(rt.Record, "_beak_name"))
        self.assertFalse(hasattr(rt.Case, "_beak_name"))


class TestTraps(unittest.TestCase):
    def test_trap_text(self):
        self.assertEqual(str(BeakTrap("E611", "Int overflow: 1+2")), "E611 Int overflow: 1+2")
        self.assertEqual(str(BeakTrap("E615", "x", "a1b2")), "E615 x at #a1b2")
        e = trap_of(rt.trap, "E613", "req failed", "n1")
        self.assertEqual((e.code, e.node), ("E613", "n1"))


class TestEffects(unittest.TestCase):
    def test_splitmix_seed0(self):
        r = rt.SplitMix64(0)
        self.assertEqual([r.next() for _ in range(3)],
                         [0xE220A8397B1DCDAF, 0x6E789E6AA1B965F4, 0x06C45D188009454F])

    def test_fakes(self):
        fx = rt.Effects.fakes()
        old = rt.install(fx)
        try:
            self.assertEqual(rt.clock_now(), 0)
            self.assertEqual(rt.env_get("HOME"), rt.NONE)
            self.assertEqual(rt.fs_read("a"), Err("fs: no such file: a"))
            self.assertEqual(rt.fs_write("a", "x"), Ok(None))
            self.assertEqual(rt.fs_read("a"), Ok("x"))
            self.assertEqual(rt.http_get("u"), Err("http: no network in beak test (u)"))
            rt.log_info("hi")
            self.assertEqual(fx.log.lines, ["hi"])
            self.assertEqual(rt.db_get("t", "k"), Ok(rt.NONE))
            self.assertEqual(rt.db_insert("t", "k", 5), Ok(None))
            self.assertEqual(rt.db_get("t", "k"), Ok(Some(5)))
            self.assertEqual(rt.db_has("t", "k"), Ok(True))
            self.assertEqual(rt.db_delete("t", "k"), Ok(None))
            self.assertEqual(rt.db_has("t", "k"), Ok(False))
            self.assertEqual(rt.random_int(5, 5), 5)
            rt.install_fake("db", rt.memdb(Map({"t": ("k",)})))
            self.assertIsInstance(rt.db_get("t", "k"), Err)
            rt.install_fake("clock", rt.fixed_clock(100))
            self.assertEqual(rt.clock_now(), 100)
            self.assertEqual(rt.text(rt.fixed_clock(1)), 'Fake{effect:"clock"}')
            rt.install_fake("random", rt.seeded(0))
            a = rt.random_int(0, 1000)
            rt.install_fake("random", rt.seeded(0))
            self.assertEqual(rt.random_int(0, 1000), a)
            self.assertEqual(a, 0xE220A8397B1DCDAF % 1000)
        finally:
            rt.install(old)


class TestRealEffects(unittest.TestCase):
    def test_real_bindings(self):
        import os
        import tempfile

        fx = rt.Effects.real(seed=0)
        old = rt.install(fx)
        try:
            with tempfile.TemporaryDirectory() as d:
                p = os.path.join(d, "a.txt")
                self.assertEqual(rt.fs_write(p, "h\u00e9"), Ok(None))
                self.assertEqual(rt.fs_read(p), Ok("h\u00e9"))
                self.assertIsInstance(rt.fs_read(os.path.join(d, "missing")), Err)
            os.environ["BEAK_RT_TEST_VAR"] = "x"
            self.assertEqual(rt.env_get("BEAK_RT_TEST_VAR"), Some("x"))
            self.assertGreater(rt.clock_now(), 1_600_000_000_000)
            self.assertEqual(rt.random_int(0, 1000), 0xE220A8397B1DCDAF % 1000)
            self.assertEqual(rt.db_insert("t", "k", 1), Ok(None))
            self.assertEqual(rt.db_get("t", "k"), Ok(Some(1)))
            self.assertIsInstance(rt.http_get("not a url"), Err)
        finally:
            rt.install(old)


class TestTasks(unittest.TestCase):
    def outcome(self, fn):
        box = []
        err = rt._on_big_stack(lambda: box.append(rt.example_outcome(fn)))
        if err:
            raise err
        return box[0].code

    def test_fifo_and_wait(self):
        def producer(ch, n):
            for i in range(n):
                rt.send(ch, i)
            rt.close(ch)
            return n

        def ex(t):
            ch = rt.chan(0)
            task = rt.spawn(producer, ch, 3)
            got = tuple(rt.chan_iter(ch))
            t.expect_eq(got, (0, 1, 2))
            t.expect_eq(rt.wait(task), 3)

        self.assertEqual(self.outcome(ex), "pass")

    def test_deadlock_and_closed(self):
        def dead(t):
            rt.recv(rt.chan(0))

        def twice(t):
            ch = rt.chan(1)
            rt.close(ch)
            rt.close(ch)

        def in_task(t):
            def boom():
                rt.trap("E612", "division by zero")

            rt.spawn(boom)

        self.assertEqual(self.outcome(dead), "E604")
        self.assertEqual(self.outcome(twice), "E616")
        self.assertEqual(self.outcome(in_task), "E612")

    def test_schedule_dependent(self):
        def worker(ch, i):
            rt.send(ch, i)

        def ex(t):
            ch = rt.chan(10)
            for i in range(4):
                rt.spawn(worker, ch, i)
            first = rt.recv(ch)
            t.expect_eq(first, Some(0))

        self.assertEqual(self.outcome(ex), "E606")

    def test_select(self):
        def ex(t):
            a, b = rt.chan(1), rt.chan(1)
            rt.send(b, 2)
            rt.send(a, 1)
            arm, got = rt.select((a, b), False)
            t.expect_eq((arm, got), (0, Some(1)))
            arm, got = rt.select((a,), True)
            t.expect_eq(arm, -1)

        self.assertEqual(self.outcome(ex), "pass")


class _Out:
    def __init__(self):
        self.buffer = io.BytesIO()

    def flush(self):
        pass


def run_main(name, examples):
    out, old, old_limit = _Out(), sys.stdout, sys.getrecursionlimit()
    sys.stdout = out
    try:
        rt.main_examples(name, examples)
    except SystemExit as e:
        code = e.code
    finally:
        sys.stdout = old
        sys.setrecursionlimit(old_limit)
    return code, out.buffer.getvalue()


class TestExamples(unittest.TestCase):
    def test_outcomes(self):
        def passes(t: rt.Tester) -> None:
            t.expect(True, "expect true")
            t.expect_eq((1, 2), (1, 2), "expect [1,2]==[1,2]")
            t.expect_cmp("<", 1, 2)

        def fails(t):
            t.expect_eq(1, 2)
            t.expect(False)

        def fail_then_trap(t):
            t.expect(False)
            rt.int_div(1, 0)

        def traps(t):
            t.expect(True)
            rt.int_add(rt.INT_MAX, 1)
            t.expect(False)

        def internal(t):
            raise KeyError("x")

        def deep(t):
            def f(n):
                return 0 if n == 0 else 1 + f(n - 1)

            f(10**7)

        def nan_cmp(t):
            t.expect_cmp(">=", NAN, NAN)

        lines = rt.run_examples("demo.beak", [("ok", passes), ("bad", fails), ("both", fail_then_trap),
                                              ("trap", traps), ("bug", internal), ("deep", deep),
                                              ("nan", nan_cmp)])
        self.assertEqual(lines, ["demo.beak|example|ok|pass", "demo.beak|example|bad|E601",
                                 "demo.beak|example|both|E601", "demo.beak|example|trap|E611",
                                 "demo.beak|example|bug|E901", "demo.beak|example|deep|E901",
                                 "demo.beak|example|nan|E601"])

    def test_tester_report(self):
        t = rt.Tester()
        t.expect_eq("a", "b", 'expect x=="b"')
        t.expect(False, "expect ok")
        self.assertEqual(t.code, "E601")
        self.assertEqual(t.report(), ['expect failed: expect x=="b": expected "b", got "a"',
                                      "expect failed: expect ok"])

    def test_main(self):
        def ex(t):
            t.expect_eq(rt.text(1.0), "1.0")

        code, data = run_main("m.beak", [("é one", ex), ("two", lambda t: t.expect(False))])
        self.assertEqual(code, 0)
        self.assertEqual(data, "m.beak|example|é one|pass\nm.beak|example|two|E601\n".encode("utf-8"))

    def test_deep_recursion_in_main(self):
        def ex(t):
            def f(n):
                return 0 if n == 0 else 1 + f(n - 1)

            t.expect_eq(f(5000), 5000)

        self.assertEqual(run_main("r.beak", [("deep", ex)]), (0, b"r.beak|example|deep|pass\n"))


# ---- vectors from Go (interp.FormatFloat, math.Pow, math.Mod); bits are IEEE-754 binary64 ----

FLOAT_TEXT = [
    (0x444b1ae4d6e2ef50, "1e+21"),
    (0xc44b1ae4d6e2ef50, "-1e+21"),
    (0x4415af1d78b58c40, "100000000000000000000.0"),
    (0xc415af1d78b58c40, "-100000000000000000000.0"),
    (0x3eb0c6f7a0b5ed8d, "0.000001"),
    (0xbeb0c6f7a0b5ed8d, "-0.000001"),
    (0x3e7ad7f29abcaf48, "1e-7"),
    (0xbe7ad7f29abcaf48, "-1e-7"),
    (0x444b1ae4d6e2ef4f, "999999999999999900000.0"),
    (0xc44b1ae4d6e2ef4f, "-999999999999999900000.0"),
    (0x405edd2f1a9fbe77, "123.456"),
    (0xc05edd2f1a9fbe77, "-123.456"),
    (0x3fb999999999999a, "0.1"),
    (0xbfb999999999999a, "-0.1"),
    (0x3fd5555555555555, "0.3333333333333333"),
    (0xbfd5555555555555, "-0.3333333333333333"),
    (0x0000000000000001, "5e-324"),
    (0x8000000000000001, "-5e-324"),
    (0x7fefffffffffffff, "1.7976931348623157e+308"),
    (0xffefffffffffffff, "-1.7976931348623157e+308"),
    (0x7e41eb2d66005835, "1.5e+300"),
    (0xfe41eb2d66005835, "-1.5e+300"),
    (0x3e80c6f7a0b5ed8d, "1.25e-7"),
    (0xbe80c6f7a0b5ed8d, "-1.25e-7"),
    (0x4059000000000000, "100.0"),
    (0xc059000000000000, "-100.0"),
    (0x4004000000000000, "2.5"),
    (0xc004000000000000, "-2.5"),
    (0x3eb4b3fd5942cd96, "0.000001234"),
    (0xbeb4b3fd5942cd96, "-0.000001234"),
    (0x43e56a95319d63e1, "12345678901234567000.0"),
    (0xc3e56a95319d63e1, "-12345678901234567000.0"),
    (0x759e421e454dfff3, "3.634632067643165e+258"),
    (0x3b3bfccccd06293d, "2.3150717404875206e-23"),
    (0x40955ed3fd8544ce, "1367.7070217917676"),
    (0x12b53cf4ccbf74d1, "1.5041080291381126e-218"),
    (0x3b1120f72fc3079d, "3.542146980777076e-24"),
    (0x40952c1d28bcad3d, "1355.0284757118927"),
    (0x3abac37cbdec6671, "8.647792723664556e-26"),
    (0x3ed0506a99942698, "0.0000038895908798325805"),
    (0x4092a88dd67c8a61, "1194.1385135135135"),
    (0x970addd8077b5a61, "-1.1231692494820505e-197"),
    (0x3d3394f7d4eab650, "6.95689074764918e-14"),
    (0x40782b7900d2ba08, "386.7170418006431"),
    (0x78dd001c53302c5f, "1.5688468207826527e+274"),
    (0x43912a6345e0b101, "309227549860053060.0"),
    (0x4095e67a66ff40ef, "1401.6195335276968"),
    (0xdb9e905d11e3d929, "-2.1694375702597584e+133"),
    (0x3ae04b0e79234eee, "4.211690796354949e-25"),
    (0x408183ce8560ce85, "560.4758403361344"),
    (0xf89f6ef48cd59bf4, "-1.062790615881931e+273"),
    (0x3b7a4766b6a6b6d6, "3.4779849161263326e-22"),
    (0x409be21dc47711dc, "1784.5290697674418"),
    (0xbacfa2856c05d590, "-2.0443541595676658e-25"),
    (0x3b936207fe9e4853, "1.0261240078606618e-21"),
    (0x408cabb350120b47, "917.4625550660793"),
    (0xe4409ebc431e70cb, "-8.221292300268809e+174"),
    (0x3dd7556addea1ae6, "8.488736751596281e-11"),
    (0x40846930217b7748, "653.1485013623978"),
    (0x0c4d6d98fe36afcc, "2.055114666540428e-249"),
    (0x3dbe2731bd4ab140, "2.7424087159790907e-11"),
    (0x404ac00000000000, "53.5"),
    (0xc1f39222b578de58, "-5253507927.554283"),
    (0x41599b0f01c5878b, "6712380.027681242"),
    (0x408364118de5ab27, "620.5085714285714"),
    (0x6d659ee2b81940fb, "9.540157626535132e+218"),
    (0x3c2620de5db0e43a, "5.9979129506998385e-19"),
    (0x40900458469ee584, "1025.0862068965516"),
    (0x7565eb81e75addf8, "3.291288008912802e+257"),
    (0x4386156b9dc7be4c, "198912046093814140.0"),
    (0x408e793669411d6f, "975.1515679442508"),
    (0xb0259d78471b2fcf, "-9.333589490145112e-77"),
    (0x4471f104dd20b141, "5.295390375177478e+21"),
    (0x408db4b8a7de6d1d, "950.5901639344262"),
    (0x8f71835b1406a272, "-2.7540170220790293e-234"),
    (0x3c925d2eb7f9c915, "6.371290342569094e-17"),
    (0x40954689ed311c36, "1361.634693877551"),
    (0xf1570ec70fe4c40c, "-9.384109053447327e+237"),
    (0x4084e9564a4a32fb, "669.1671338841255"),
    (0x408ea77d3b51fe6b, "980.9361483007209"),
    (0x7569b9734c000315, "3.862529651659107e+257"),
    (0x3fa9bec63004e82c, "0.05028361641093712"),
    (0x406fe5e50d79435e, "255.18421052631578"),
    (0x9dffa75daae4dcf9, "-3.435483442268191e-164"),
    (0x3d3a8d7e7439279d, "9.433417881463428e-14"),
    (0x4069c10a9a8245ae, "206.03254437869822"),
    (0x7a7864ea0bb2d68a, "8.856099193925864e+281"),
    (0x4411e0a1d6a28799, "82445275945589160000.0"),
    (0x40a6681b8b577e61, "2868.0537974683543"),
    (0x15b33593e3edcbb3, "3.829254342958416e-204"),
    (0x3b90412db59b6f6d, "8.605115559699825e-22"),
    (0x40807c083126e979, "527.504"),
]
FLOAT_POW = [
    (0x3ff199999999999a, 0, 0x3ff0000000000000),
    (0x3ff199999999999a, 1, 0x3ff199999999999a),
    (0x3ff199999999999a, 2, 0x3ff35c28f5c28f5d),
    (0x3ff199999999999a, 3, 0x3ff54bc6a7ef9db4),
    (0x3ff199999999999a, 7, 0x3fff2df1fb5a7ed7),
    (0x3ff199999999999a, 10, 0x4004bffc0c03023d),
    (0x3ff199999999999a, 23, 0x4021e89a54149c8c),
    (0x3ff199999999999a, 40, 0x4046a12f49554fa2),
    (0x3ff199999999999a, 100, 0x40caea4e6126bb8c),
    (0x3ff199999999999a, 1023, 0x48b96376835cb93e),
    (0x3ff199999999999a, -1, 0x3fed1745d1745d17),
    (0x3ff199999999999a, -3, 0x3fe80ac5565befd6),
    (0x3ff199999999999a, -10, 0x3fd8acbdc2d2b1c5),
    (0x3ff199999999999a, -1074, 0x36b3fd78bebd1ef3),
    (0x3ff199999999999a, -1075, 0x36b22c3f390904dd),
    (0x3ff199999999999a, 1000000, 0x7ff0000000000000),
    (0x4008000000000000, 0, 0x3ff0000000000000),
    (0x4008000000000000, 1, 0x4008000000000000),
    (0x4008000000000000, 2, 0x4022000000000000),
    (0x4008000000000000, 3, 0x403b000000000000),
    (0x4008000000000000, 7, 0x40a1160000000000),
    (0x4008000000000000, 10, 0x40ecd52000000000),
    (0x4008000000000000, 23, 0x4235eb5ee84b0000),
    (0x4008000000000000, 40, 0x43e517168a4523fd),
    (0x4008000000000000, 100, 0x49d69194f299cddb),
    (0x4008000000000000, 1023, 0x7ff0000000000000),
    (0x4008000000000000, -1, 0x3fd5555555555555),
    (0x4008000000000000, -3, 0x3fa2f684bda12f68),
    (0x4008000000000000, -10, 0x3ef1c1fa5f678884),
    (0x4008000000000000, -1074, 0x0000000000000000),
    (0x4008000000000000, -1075, 0x0000000000000000),
    (0x4008000000000000, 1000000, 0x7ff0000000000000),
    (0x3fb999999999999a, 0, 0x3ff0000000000000),
    (0x3fb999999999999a, 1, 0x3fb999999999999a),
    (0x3fb999999999999a, 2, 0x3f847ae147ae147c),
    (0x3fb999999999999a, 3, 0x3f50624dd2f1a9fd),
    (0x3fb999999999999a, 7, 0x3e7ad7f29abcaf4e),
    (0x3fb999999999999a, 10, 0x3ddb7cdfd9d7bdc3),
    (0x3fb999999999999a, 23, 0x3b282db34012b262),
    (0x3fb999999999999a, 40, 0x37a16c26277757b2),
    (0x3fb999999999999a, 100, 0x2b2bff2ee48e0585),
    (0x3fb999999999999a, 1023, 0x0000000000000000),
    (0x3fb999999999999a, -1, 0x4024000000000000),
    (0x3fb999999999999a, -3, 0x408f3ffffffffffe),
    (0x3fb999999999999a, -10, 0x4202a05f1ffffffa),
    (0x3fb999999999999a, -1074, 0x7ff0000000000000),
    (0x3fb999999999999a, -1075, 0x7ff0000000000000),
    (0x3fb999999999999a, 1000000, 0x0000000000000000),
    (0x401c000000000000, 0, 0x3ff0000000000000),
    (0x401c000000000000, 1, 0x401c000000000000),
    (0x401c000000000000, 2, 0x4048800000000000),
    (0x401c000000000000, 3, 0x4075700000000000),
    (0x401c000000000000, 7, 0x412921ee00000000),
    (0x401c000000000000, 10, 0x41b0d63af1000000),
    (0x401c000000000000, 23, 0x43f7bd152b330f0a),
    (0x401c000000000000, 40, 0x46f39e862f1509bb),
    (0x401c000000000000, 100, 0x517aa3b2c5319d5f),
    (0x401c000000000000, 1023, 0x7ff0000000000000),
    (0x401c000000000000, -1, 0x3fc2492492492492),
    (0x401c000000000000, -3, 0x3f67e225515a4f1d),
    (0x401c000000000000, -10, 0x3e2e68d5ce46eb41),
    (0x401c000000000000, -1074, 0x0000000000000000),
    (0x401c000000000000, -1075, 0x0000000000000000),
    (0x401c000000000000, 1000000, 0x7ff0000000000000),
    (0x3ff8000000000000, 0, 0x3ff0000000000000),
    (0x3ff8000000000000, 1, 0x3ff8000000000000),
    (0x3ff8000000000000, 2, 0x4002000000000000),
    (0x3ff8000000000000, 3, 0x400b000000000000),
    (0x3ff8000000000000, 7, 0x4031160000000000),
    (0x3ff8000000000000, 10, 0x404cd52000000000),
    (0x3ff8000000000000, 23, 0x40c5eb5ee84b0000),
    (0x3ff8000000000000, 40, 0x416517168a4523fd),
    (0x3ff8000000000000, 100, 0x43969194f299cddb),
    (0x3ff8000000000000, 1023, 0x65555b657431b504),
    (0x3ff8000000000000, -1, 0x3fe5555555555555),
    (0x3ff8000000000000, -3, 0x3fd2f684bda12f68),
    (0x3ff8000000000000, -10, 0x3f91c1fa5f678884),
    (0x3ff8000000000000, -1074, 0x18aae9eed50a1cf5),
    (0x3ff8000000000000, -1075, 0x18a1f149e35c134e),
    (0x3ff8000000000000, 1000000, 0x7ff0000000000000),
    (0x405edd2f1a9fbe77, 0, 0x3ff0000000000000),
    (0x405edd2f1a9fbe77, 1, 0x405edd2f1a9fbe77),
    (0x405edd2f1a9fbe77, 2, 0x40cdc4b124d099e1),
    (0x405edd2f1a9fbe77, 3, 0x413cb6284b926969),
    (0x405edd2f1a9fbe77, 7, 0x42f8d8b5a7ac60be),
    (0x405edd2f1a9fbe77, 10, 0x44464b0ec57122fa),
    (0x405edd2f1a9fbe77, 23, 0x49ebdea08504da4e),
    (0x405edd2f1a9fbe77, 40, 0x514e269cb0808e00),
    (0x405edd2f1a9fbe77, 100, 0x6b5b9352f6de44f0),
    (0x405edd2f1a9fbe77, 1023, 0x7ff0000000000000),
    (0x405edd2f1a9fbe77, -1, 0x3f8096c28e0043f3),
    (0x405edd2f1a9fbe77, -3, 0x3ea1d5218e6c760e),
    (0x405edd2f1a9fbe77, -10, 0x3b96f7766974ee5e),
    (0x405edd2f1a9fbe77, -1074, 0x0000000000000000),
    (0x405edd2f1a9fbe77, -1075, 0x0000000000000000),
    (0x405edd2f1a9fbe77, 1000000, 0x7ff0000000000000),
    (0xc004000000000000, 0, 0x3ff0000000000000),
    (0xc004000000000000, 1, 0xc004000000000000),
    (0xc004000000000000, 2, 0x4019000000000000),
    (0xc004000000000000, 3, 0xc02f400000000000),
    (0xc004000000000000, 7, 0xc08312d000000000),
    (0xc004000000000000, 10, 0x40c2a05f20000000),
    (0xc004000000000000, 23, 0xc1d52d02c7e14af6),
    (0xc004000000000000, 40, 0x433d6329f1c35ca5),
    (0xc004000000000000, 100, 0x483249ad2594c37e),
    (0xc004000000000000, 1023, 0xfff0000000000000),
    (0xc004000000000000, -1, 0xbfd999999999999a),
    (0xc004000000000000, -3, 0xbfb0624dd2f1a9fc),
    (0xc004000000000000, -10, 0x3f1b7cdfd9d7bdbb),
    (0xc004000000000000, -1074, 0x0000000000000000),
    (0xc004000000000000, -1075, 0x8000000000000000),
    (0xc004000000000000, 1000000, 0x7ff0000000000000),
    (0x3fefae147ae147ae, 0, 0x3ff0000000000000),
    (0x3fefae147ae147ae, 1, 0x3fefae147ae147ae),
    (0x3fefae147ae147ae, 2, 0x3fef5cfaacd9e83e),
    (0x3fefae147ae147ae, 3, 0x3fef0cb07d0aed99),
    (0x3fefae147ae147ae, 7, 0x3fedd37ab55fda2f),
    (0x3fefae147ae147ae, 10, 0x3fecf0b2ad680bbe),
    (0x3fefae147ae147ae, 23, 0x3fe96549c83c6a3a),
    (0x3fefae147ae147ae, 40, 0x3fe56837762023e9),
    (0x3fefae147ae147ae, 100, 0x3fd76d12e9c2ff40),
    (0x3fefae147ae147ae, 1023, 0x3f01f679f15ca55b),
    (0x3fefae147ae147ae, -1, 0x3ff0295fad40a57f),
    (0x3fefae147ae147ae, -3, 0x3ff07d6112251211),
    (0x3fefae147ae147ae, -10, 0x3ff1b10f2ad6669a),
    (0x3fefae147ae147ae, -1074, 0x40e7cb507bdab0b9),
    (0x3fefae147ae147ae, -1075, 0x40e808d7c2ec6a1b),
    (0x3fefae147ae147ae, 1000000, 0x0000000000000000),
    (0x3ff000001ad7f29b, 0, 0x3ff0000000000000),
    (0x3ff000001ad7f29b, 1, 0x3ff000001ad7f29b),
    (0x3ff000001ad7f29b, 2, 0x3ff0000035afe563),
    (0x3ff000001ad7f29b, 3, 0x3ff000005087d858),
    (0x3ff000001ad7f29b, 7, 0x3ff00000bbe7a5ee),
    (0x3ff000001ad7f29b, 10, 0x3ff000010c6f81f9),
    (0x3ff000001ad7f29b, 23, 0x3ff000026966f86e),
    (0x3ff000001ad7f29b, 40, 0x3ff0000431be716f),
    (0x3ff000001ad7f29b, 100, 0x3ff0000a7c5e2b5a),
    (0x3ff000001ad7f29b, 1023, 0x3ff0006b4659b81a),
    (0x3ff000001ad7f29b, -1, 0x3fefffffca501b24),
    (0x3ff000001ad7f29b, -3, 0x3fefffff5ef0527b),
    (0x3ff000001ad7f29b, -10, 0x3feffffde7211f3d),
    (0x3ff000001ad7f29b, -1074, 0x3fefff1ec729c2f5),
    (0x3ff000001ad7f29b, -1075, 0x3fefff1e917b57f6),
    (0x3ff000001ad7f29b, 1000000, 0x3ff1aec7b1e247a3),
    (0x4000000000000000, 0, 0x3ff0000000000000),
    (0x4000000000000000, 1, 0x4000000000000000),
    (0x4000000000000000, 2, 0x4010000000000000),
    (0x4000000000000000, 3, 0x4020000000000000),
    (0x4000000000000000, 7, 0x4060000000000000),
    (0x4000000000000000, 10, 0x4090000000000000),
    (0x4000000000000000, 23, 0x4160000000000000),
    (0x4000000000000000, 40, 0x4270000000000000),
    (0x4000000000000000, 100, 0x4630000000000000),
    (0x4000000000000000, 1023, 0x7fe0000000000000),
    (0x4000000000000000, -1, 0x3fe0000000000000),
    (0x4000000000000000, -3, 0x3fc0000000000000),
    (0x4000000000000000, -10, 0x3f50000000000000),
    (0x4000000000000000, -1074, 0x0000000000000001),
    (0x4000000000000000, -1075, 0x0000000000000000),
    (0x4000000000000000, 1000000, 0x7ff0000000000000),
    (0x4024000000000000, 0, 0x3ff0000000000000),
    (0x4024000000000000, 1, 0x4024000000000000),
    (0x4024000000000000, 2, 0x4059000000000000),
    (0x4024000000000000, 3, 0x408f400000000000),
    (0x4024000000000000, 7, 0x416312d000000000),
    (0x4024000000000000, 10, 0x4202a05f20000000),
    (0x4024000000000000, 23, 0x44b52d02c7e14af6),
    (0x4024000000000000, 40, 0x483d6329f1c35ca5),
    (0x4024000000000000, 100, 0x54b249ad2594c37e),
    (0x4024000000000000, 1023, 0x7ff0000000000000),
    (0x4024000000000000, -1, 0x3fb999999999999a),
    (0x4024000000000000, -3, 0x3f50624dd2f1a9fc),
    (0x4024000000000000, -10, 0x3ddb7cdfd9d7bdbb),
    (0x4024000000000000, -1074, 0x0000000000000000),
    (0x4024000000000000, -1075, 0x0000000000000000),
    (0x4024000000000000, 1000000, 0x7ff0000000000000),
    (0xbfe0000000000000, 0, 0x3ff0000000000000),
    (0xbfe0000000000000, 1, 0xbfe0000000000000),
    (0xbfe0000000000000, 2, 0x3fd0000000000000),
    (0xbfe0000000000000, 3, 0xbfc0000000000000),
    (0xbfe0000000000000, 7, 0xbf80000000000000),
    (0xbfe0000000000000, 10, 0x3f50000000000000),
    (0xbfe0000000000000, 23, 0xbe80000000000000),
    (0xbfe0000000000000, 40, 0x3d70000000000000),
    (0xbfe0000000000000, 100, 0x39b0000000000000),
    (0xbfe0000000000000, 1023, 0x8008000000000000),
    (0xbfe0000000000000, -1, 0xc000000000000000),
    (0xbfe0000000000000, -3, 0xc020000000000000),
    (0xbfe0000000000000, -10, 0x4090000000000000),
    (0xbfe0000000000000, -1074, 0x7ff0000000000000),
    (0xbfe0000000000000, -1075, 0xfff0000000000000),
    (0xbfe0000000000000, 1000000, 0x0000000000000000),
    (0x3ee4f8b588e368f1, 0, 0x3ff0000000000000),
    (0x3ee4f8b588e368f1, 1, 0x3ee4f8b588e368f1),
    (0x3ee4f8b588e368f1, 2, 0x3ddb7cdfd9d7bdbc),
    (0x3ee4f8b588e368f1, 3, 0x3cd203af9ee75617),
    (0x3ee4f8b588e368f1, 7, 0x38aa95a5b7f87a14),
    (0x3ee4f8b588e368f1, 10, 0x358dee7a4ad4b827),
    (0x3ee4f8b588e368f1, 23, 0x280f8587e7083e42),
    (0x3ee4f8b588e368f1, 40, 0x16687e92154ef7c6),
    (0x3ee4f8b588e368f1, 100, 0x0000000000000000),
    (0x3ee4f8b588e368f1, 1023, 0x0000000000000000),
    (0x3ee4f8b588e368f1, -1, 0x40f869ffffffffff),
    (0x3ee4f8b588e368f1, -3, 0x430c6bf52633fffe),
    (0x3ee4f8b588e368f1, -10, 0x4a511b0ec57e6495),
    (0x3ee4f8b588e368f1, -1074, 0x7ff0000000000000),
    (0x3ee4f8b588e368f1, -1075, 0x7ff0000000000000),
    (0x3ee4f8b588e368f1, 1000000, 0x0000000000000000),
    (0x4023c0ca4588f633, 0, 0x3ff0000000000000),
    (0x4023c0ca4588f633, 1, 0x4023c0ca4588f633),
    (0x4023c0ca4588f633, 2, 0x405862f365a73cbe),
    (0x4023c0ca4588f633, 3, 0x408e1b58bcb6cc54),
    (0x4023c0ca4588f633, 7, 0x41617c26e8a2c2f1),
    (0x4023c0ca4588f633, 10, 0x42007355b7752630),
    (0x4023c0ca4588f633, 23, 0x44afd380d1f2d44c),
    (0x4023c0ca4588f633, 40, 0x4831e131763f5f2f),
    (0x4023c0ca4588f633, 100, 0x54951f05cdee7091),
    (0x4023c0ca4588f633, 1023, 0x7ff0000000000000),
    (0x4023c0ca4588f633, -1, 0x3fb9eb851eb6edae),
    (0x4023c0ca4588f633, -3, 0x3f5101908e555fc8),
    (0x4023c0ca4588f633, -10, 0x3ddf1fa5cb5bba62),
    (0x4023c0ca4588f633, -1074, 0x0000000000000000),
    (0x4023c0ca4588f633, -1075, 0x0000000000000000),
    (0x4023c0ca4588f633, 1000000, 0x7ff0000000000000),
]
FLOAT_REM = [
    (0x4291587047d3bdad, 0x407ba09dd8f874cc, 0x40772bf904e5d000),
    (0x41e363b2777531a1, 0x3f74c8aec45a1980, 0x3f73d6807b545c00),
    (0x3f675b17aadb490d, 0xbffd0ab088f59552, 0x3f675b17aadb490d),
    (0xc0b11da3a20645d0, 0xc00d61c1759d124f, 0xbfb1d0632685bb20),
    (0xc18648b2f02d8c0b, 0xbfb5c42f2d9b0b20, 0xbf7905addfa18200),
    (0x40e400a4e1e602f0, 0x3f73399864da7792, 0x3f62ee9850332670),
    (0x414dd7f593abb988, 0x411dd0a3ccc95ebe, 0x40ad471b896b2800),
    (0x4032466452e20403, 0xc03a93a5b8def5c3, 0x4032466452e20403),
    (0x4018cf73817440b9, 0xbf6f1feb738c3467, 0x3f601f0b0437b760),
    (0xc24f544321368adc, 0xbf4f4751b9cb660a, 0xbf31e6b375b39118),
    (0x3f65fbd56c64d880, 0xbfcaa2c2e8e0fbf2, 0x3f65fbd56c64d880),
    (0xbffbb8230342a16d, 0x3fd84f1a7e2456ea, 0xbfcb484428f25418),
    (0x400e521a4c271b8a, 0xbffb762f53815b80, 0x3fd6df57c52e0050),
    (0xbee7f57148d100be, 0xc08b4b5435b5b0be, 0xbee7f57148d100be),
    (0x3fdfbe40294142a6, 0x3f6bae2269f09ab6, 0x3f65d07435691734),
    (0xc27fd9675a9cfbbe, 0x3f3957723e4fa417, 0xbf139a4abd324d1c),
    (0x3f443eabd8f8a7cd, 0xc03a7566feaf9e68, 0x3f443eabd8f8a7cd),
    (0xc013110708b664e1, 0xc05be88ec3ccb3c6, 0xc013110708b664e1),
    (0x41e21af223df9daa, 0xc09179fb0856a027, 0x4082165a3a587306),
    (0xbf381fd1ced40029, 0xbf033953dae61667, 0xbeb828fd34642840),
]


if __name__ == "__main__":
    unittest.main()
