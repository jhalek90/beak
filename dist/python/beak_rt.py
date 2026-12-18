"""beak_rt: the runtime library of Beak programs compiled to Python (milestone M4a).

Generated code imports this module as ``rt``. It implements the runtime semantics of
docs/semantics.md exactly as the reference interpreter (internal/interp) does, so every
conformance program gives the same outcome. Standard library only; Python 3.10 or newer.

Representation (the code generator relies on it):

    Int, Big  int          Float  float        Str   str (code points)     Bool  bool
    Unit      None         List   tuple        Map   Map (below)           Dec   Dec (below)
    records   frozen slotted dataclasses deriving Record
    enums     a base class deriving Case; one frozen slotted dataclass per case
    functions Python callables

Records and cases may carry the class attributes ``_beak_name`` (default: the Python class
name), ``_beak_fields`` (Beak field names; default: ``__match_args__``) and ``_beak_index``
(declaration index; needed only to order payload-free enum cases). Opt (Some, None_, NONE),
Result (Ok, Err), Entry, Request and Response are defined here.

``==`` on anything but Int, Big, Str and Bool must go through ``eq`` (Float NaN, Dec scale,
nested values); dataclass ``__eq__`` is not Beak equality.

Where docs/semantics.md and the Go interpreter differ, this module follows the Go code except
where noted:

1. Regex ``\\s`` follows the docs: ``[\\t\\n\\v\\f\\r ]``. Go's RE2 ``\\s`` has no ``\\v``.
2. ``json_decode`` rejects any text after the value, as the docs say. Go's Decoder.More() lets a
   trailing ``]`` or ``}`` through (``json.decode("1]")`` is ``Ok(1)`` there).
3. ``json_decode`` of a Str-keyed map walks the object's keys in ascending order, so the error
   for the first bad member is deterministic. Go walks its map in random order.
4. ``parse_float`` accepts a trailing point (``"5."``) as Go does; the docs say ``digits[.digits]``.
5. Inside a class, a POSIX class after the first item (``[a[:digit:]]``) is accepted as in RE2,
   although the dialect excludes POSIX classes.
6. ``matches`` rejects a pattern with unbalanced parentheses such as ``)(``. Go's compileRe wraps
   the pattern as ``^(?:p)$`` before compiling, so there ``)(`` becomes ``^(?:)(?:)$`` and
   matches "" (a literal pattern is still E223/E2xx at check time; only computed ones differ).

Importing this module lifts Python's limit on int/str conversion digits (3.11+), because Big
values print with all their digits.
"""

from __future__ import annotations

import json
import math
import re
import sys
import threading
from dataclasses import dataclass
from fractions import Fraction

if hasattr(sys, "set_int_max_str_digits"):
    sys.set_int_max_str_digits(0)

INT_MIN = -(1 << 63)
INT_MAX = (1 << 63) - 1
DEC_MAX_DIGITS = 28
_DEC_LIMIT = 10**DEC_MAX_DIGITS
_INF = float("inf")
_NAN = float("nan")

# ---------------------------------------------------------------- traps


class BeakTrap(Exception):
    """A Beak runtime trap: ``code`` (E611...), ``msg``, and the Beak node id or None."""

    def __init__(self, code, msg, node=None):
        super().__init__(code, msg, node)
        self.code = code
        self.msg = msg
        self.node = node

    def __str__(self):
        s = self.code + " " + self.msg
        if self.node:
            s += " at #" + str(self.node)
        return s


def trap(code, msg, node=None):
    """Raise BeakTrap(code, msg, node)."""
    raise BeakTrap(code, msg, node)


# ---------------------------------------------------------------- records and cases


class Record:
    """Base of generated record dataclasses."""

    __slots__ = ()

    def __str__(self):
        return text(self)


class Case:
    """Base of generated enum classes. Payload-free cases order by ``_beak_index``."""

    __slots__ = ()

    def __lt__(self, other):
        return self._beak_index < other._beak_index

    def __le__(self, other):
        return self._beak_index <= other._beak_index

    def __gt__(self, other):
        return self._beak_index > other._beak_index

    def __ge__(self, other):
        return self._beak_index >= other._beak_index

    def __str__(self):
        return text(self)


def _bname(cls):
    return getattr(cls, "_beak_name", None) or cls.__name__


def _bfields(cls):
    f = getattr(cls, "_beak_fields", None)
    return f if f is not None else cls.__match_args__


def case_name(c):
    """The Beak name of an enum case value."""
    return _bname(type(c))


def fields_of(x):
    """The field values of a record or case, in declaration order."""
    return tuple(getattr(x, n) for n in type(x).__match_args__)


class Opt(Case):
    """Beak ``Opt<T>``: ``Some(value)`` or ``NONE``."""

    __slots__ = ()


@dataclass(frozen=True, slots=True)
class Some(Opt):
    value: object
    _beak_index = 0


@dataclass(frozen=True, slots=True)
class None_(Opt):
    _beak_name = "None"
    _beak_index = 1


NONE = None_()


class Result(Case):
    """Beak ``Result<T,E>``: ``Ok(value)`` or ``Err(error)``."""

    __slots__ = ()


@dataclass(frozen=True, slots=True)
class Ok(Result):
    value: object
    _beak_index = 0


@dataclass(frozen=True, slots=True)
class Err(Result):
    error: object
    _beak_index = 1


@dataclass(frozen=True, slots=True)
class Entry(Record):
    key: object
    value: object


@dataclass(frozen=True, slots=True)
class Request(Record):
    method: str
    body: str


@dataclass(frozen=True, slots=True)
class Response(Record):
    status: int
    body: str


# ---------------------------------------------------------------- Dec


class Dec:
    """An immutable decimal ``unscaled * 10**-scale`` (scale >= 0). Equality, hashing and
    order are by value (1.0d == 1.00d); the text form keeps the scale."""

    __slots__ = ("unscaled", "scale")

    def __init__(self, unscaled, scale=0):
        object.__setattr__(self, "unscaled", unscaled)
        object.__setattr__(self, "scale", scale)

    def __setattr__(self, name, value):
        raise AttributeError("Dec is immutable")

    def _cmp(self, o):
        a, b = self.unscaled, o.unscaled
        if self.scale < o.scale:
            a *= 10 ** (o.scale - self.scale)
        elif self.scale > o.scale:
            b *= 10 ** (self.scale - o.scale)
        return (a > b) - (a < b)

    def __eq__(self, o):
        if type(o) is not Dec:
            return NotImplemented
        return self._cmp(o) == 0

    def __lt__(self, o):
        return self._cmp(o) < 0

    def __le__(self, o):
        return self._cmp(o) <= 0

    def __gt__(self, o):
        return self._cmp(o) > 0

    def __ge__(self, o):
        return self._cmp(o) >= 0

    def __hash__(self):
        u, s = self.unscaled, self.scale
        if u == 0:
            return hash((0, 0))
        while s > 0 and u % 10 == 0:
            u //= 10
            s -= 1
        return hash((u, s))

    def __str__(self):
        s = str(abs(self.unscaled))
        if self.scale > 0:
            if len(s) <= self.scale:
                s = "0" * (self.scale - len(s) + 1) + s
            s = s[: len(s) - self.scale] + "." + s[len(s) - self.scale :]
        return "-" + s if self.unscaled < 0 else s

    __repr__ = __str__


_DEC_TOO_BIG = Dec(_DEC_LIMIT, 0)  # stands for a parse result far beyond 28 digits


def _parse_dec(s):
    """Port of interp.parseDec: 12.50, -3, 1e3, 1_000.5, 2.5d; None when malformed. A result
    far beyond 28 digits comes back as _DEC_TOO_BIG; every caller checks the digits."""
    s = s.replace("_", "")
    if s.endswith("d"):
        s = s[:-1]
    exp = 0
    i = min((k for k in (s.find("e"), s.find("E")) if k >= 0), default=-1)
    if i >= 0:
        et = s[i + 1 :]
        if not re.fullmatch(r"[+-]?[0-9]+", et):
            return None
        exp = int(et)
        if exp < INT_MIN or exp > INT_MAX:
            return None
        s = s[:i]
    neg = False
    if s[:1] in ("-", "+"):
        neg = s[0] == "-"
        s = s[1:]
    if s == "":
        return None
    scale = 0
    i = s.find(".")
    if i >= 0:
        scale = len(s) - i - 1
        s = s[:i] + s[i + 1 :]
        if s == "":
            return None
    if not s.isascii() or not s.isdigit():
        return None
    u = int(s)
    scale -= exp
    if scale < 0:
        if u != 0 and -scale > 2 * DEC_MAX_DIGITS:
            return _DEC_TOO_BIG
        u *= 10 ** (-scale)
        scale = 0
    return Dec(-u if neg else u, scale)


def _dec_ok(d):
    return -_DEC_LIMIT < d.unscaled < _DEC_LIMIT


def _dec_check(u, s):
    d = Dec(u, s)
    if not _dec_ok(d):
        trap("E611", "Dec overflow: %s has more than %d significant digits" % (d, DEC_MAX_DIGITS))
    return d


def dec(text):
    """A Dec literal from its spelling ("12.50", "1e3", "1_000.5"); E611 beyond 28 digits."""
    d = _parse_dec(text)
    if d is None:
        trap("E901", "bad Dec literal " + text)
    if not _dec_ok(d):
        trap("E611", "Dec literal %s has more than %d significant digits" % (text, DEC_MAX_DIGITS))
    return d


def dec_add(a, b):
    """a+b with scale max(sa,sb)."""
    if a.scale == b.scale:
        return _dec_check(a.unscaled + b.unscaled, a.scale)
    if a.scale < b.scale:
        return _dec_check(a.unscaled * 10 ** (b.scale - a.scale) + b.unscaled, b.scale)
    return _dec_check(a.unscaled + b.unscaled * 10 ** (a.scale - b.scale), a.scale)


def dec_sub(a, b):
    """a-b with scale max(sa,sb)."""
    return dec_add(a, Dec(-b.unscaled, b.scale))


def dec_mul(a, b):
    """a*b with scale sa+sb."""
    return _dec_check(a.unscaled * b.unscaled, a.scale + b.scale)


def dec_neg(a):
    """-a, same scale."""
    return Dec(-a.unscaled, a.scale)


def dec_abs(a):
    """|a|, same scale."""
    return Dec(abs(a.unscaled), a.scale)


def dec_pow(a, n):
    """a**n (n >= 0) with scale sa*n; E611 beyond 28 digits. n <= 0 gives 1 as in Go."""
    if n <= 0:
        return Dec(1, 0)
    u = a.unscaled
    if u in (0, 1, -1):
        return Dec(u**n if u else 0, a.scale * n)
    r = 1
    for _ in range(n):  # at most ~93 rounds before the digit limit traps
        r *= u
        if not -_DEC_LIMIT < r < _DEC_LIMIT:
            _dec_check(r, a.scale * n)
    return Dec(r, a.scale * n)


def _round_half_even(n, d):
    if d < 0:
        n, d = -n, -d
    q = abs(n) // d
    r = abs(n) - q * d
    if 2 * r > d or (2 * r == d and q & 1):
        q += 1
    return q if n >= 0 else -q


def dec_div(a, b, places):
    """a/b rounded half to even to exactly ``places`` digits after the point; E612 on b==0."""
    if b.unscaled == 0:
        trap("E612", "division by zero: div(%s,%s,%d)" % (a, b, places))
    if places < 0:
        trap("E901", "div: negative places %d" % places)
    num = a.unscaled * 10 ** (places + b.scale)
    den = b.unscaled * 10**a.scale
    return _dec_check(_round_half_even(num, den), places)


# ---------------------------------------------------------------- Int and Big


def _int_overflow(msg):
    trap("E611", "Int overflow: " + msg)


def int_add(a, b):
    """Checked 64-bit a+b."""
    r = a + b
    if INT_MIN <= r <= INT_MAX:
        return r
    _int_overflow("%d+%d" % (a, b))


def int_sub(a, b):
    """Checked 64-bit a-b."""
    r = a - b
    if INT_MIN <= r <= INT_MAX:
        return r
    _int_overflow("%d-%d" % (a, b))


def int_mul(a, b):
    """Checked 64-bit a*b."""
    r = a * b
    if INT_MIN <= r <= INT_MAX:
        return r
    _int_overflow("%d*%d" % (a, b))


def int_neg(a):
    """Checked -a (-(2^63) traps)."""
    if a == INT_MIN:
        _int_overflow("-(%d)" % a)
    return -a


def int_abs(a):
    """Checked |a|."""
    return int_neg(a) if a < 0 else a


def int_pow(a, n):
    """Checked a**n (n >= 0; n <= 0 gives 1 as in Go)."""
    if n <= 0:
        return 1
    if a in (0, 1):
        return a
    if a == -1:
        return -1 if n & 1 else 1
    if n >= 64:
        _int_overflow("pow(%d,%d)" % (a, n))
    r = a**n
    if INT_MIN <= r <= INT_MAX:
        return r
    _int_overflow("pow(%d,%d)" % (a, n))


def _trunc_div(a, b):
    q = abs(a) // abs(b)
    return q if (a < 0) == (b < 0) else -q


def int_div(a, b):
    """a/b truncated toward zero; E612 on b==0, E611 for -(2^63)/-1."""
    if b == 0:
        trap("E612", "division by zero: %d/0" % a)
    if a == INT_MIN and b == -1:
        _int_overflow("%d/-1" % a)
    return _trunc_div(a, b)


def int_rem(a, b):
    """a%b with the sign of the dividend; E612 on b==0; -(2^63)%-1 is 0."""
    if b == 0:
        trap("E612", "division by zero: %d%%0" % a)
    r = abs(a) % abs(b)
    return r if a >= 0 else -r


def big_div(a, b):
    """Big a/b truncated toward zero; E612 on b==0."""
    if b == 0:
        trap("E612", "division by zero: %d / 0" % a)
    return _trunc_div(a, b)


def big_rem(a, b):
    """Big a%b with the sign of the dividend; E612 on b==0."""
    if b == 0:
        trap("E612", "division by zero: %d %% 0" % a)
    r = abs(a) % abs(b)
    return r if a >= 0 else -r


def big_pow(a, n):
    """Big a**n (n <= 0 gives 1 as in Go)."""
    return a**n if n > 0 else 1


# ---------------------------------------------------------------- Float


def float_div(a, b):
    """IEEE a/b: x/0 gives Inf, -Inf or NaN; never raises."""
    if b == 0.0:
        if a != a or a == 0.0:
            return _NAN
        return math.copysign(_INF, a) * math.copysign(1.0, b)
    return a / b


def float_rem(a, b):
    """Go math.Mod (C fmod): sign of the dividend; NaN for x%0 and Inf%y; x%Inf is x."""
    if b == 0.0 or math.isinf(a) or a != a or b != b:
        return _NAN
    if math.isinf(b):
        return a
    return math.fmod(a, b)


def _is_odd_int(y):
    if abs(y) >= 1 << 53:
        return False
    return y == int(y) and int(y) & 1 == 1


def _go_pow(x, y):
    """Port of Go's math.Pow for an integral y (repeated squaring, not correctly rounded)."""
    if y == 0 or x == 1:
        return 1.0
    if y == 1:
        return x
    if x != x:
        return _NAN
    if x == 0:
        odd = math.copysign(1.0, x) < 0 and _is_odd_int(y)
        if y < 0:
            return -_INF if odd else _INF
        return x if odd else 0.0
    if math.isinf(x):
        if x < 0:
            return _go_pow(1 / x, -y)
        return 0.0 if y < 0 else _INF
    yi = abs(y)
    if yi >= 2.0**63:
        if x == -1:
            return 1.0
        if (abs(x) < 1) == (y > 0):
            return 0.0
        return _INF
    a1, ae = 1.0, 0
    x1, xe = math.frexp(x)
    i = int(yi)
    while i != 0:
        if xe < -4096 or 4096 < xe:
            ae += xe
            break
        if i & 1:
            a1 *= x1
            ae += xe
        x1 *= x1
        xe <<= 1
        if x1 < 0.5:
            x1 += x1
            xe -= 1
        i >>= 1
    if y < 0:
        a1 = 1 / a1
        ae = -ae
    try:
        return math.ldexp(a1, ae)
    except OverflowError:
        return math.copysign(_INF, a1)


def float_pow(a, n):
    """Float a**n for an Int n, bit for bit as Go's math.Pow(a, float64(n))."""
    return _go_pow(a, float(n))


def _float_digits(f):
    """Shortest round-trip digits of |f| (finite, nonzero) and the point position p:
    |f| == 0.DIGITS * 10**p."""
    s = repr(abs(f))
    e = 0
    if "e" in s:
        s, es = s.split("e")
        e = int(es)
    ip, _, fp = s.partition(".")
    digits = ip + fp
    point = len(ip) + e
    stripped = digits.lstrip("0")
    point -= len(digits) - len(stripped)
    return stripped.rstrip("0"), point


def fmt_float(f):
    """The Beak text form of a Float (docs/semantics.md section 3)."""
    if f != f:
        return "NaN"
    if f == _INF:
        return "Inf"
    if f == -_INF:
        return "-Inf"
    if f == 0:
        return "-0.0" if math.copysign(1.0, f) < 0 else "0.0"
    digits, point = _float_digits(f)
    sign = "-" if f < 0 else ""
    a = abs(f)
    if 1e-6 <= a < 1e21:
        if point <= 0:
            return sign + "0." + "0" * (-point) + digits
        if point >= len(digits):
            return sign + digits + "0" * (point - len(digits)) + ".0"
        return sign + digits[:point] + "." + digits[point:]
    n = point - 1
    mant = digits[0] + ("." + digits[1:] if len(digits) > 1 else "")
    return sign + mant + ("e+" if n >= 0 else "e-") + str(abs(n))


# ---------------------------------------------------------------- generic numbers and sums


def min2(a, b):
    """min(a,b): a unless b<a (IEEE for Float)."""
    return b if b < a else a


def max2(a, b):
    """max(a,b): a unless a<b (IEEE for Float)."""
    return b if a < b else a


def sum_int(xs):
    """Checked Int sum, left to right (an intermediate overflow traps)."""
    acc = 0
    for x in xs:
        acc = int_add(acc, x)
    return acc


def sum_big(xs):
    """Big sum."""
    acc = 0
    for x in xs:
        acc += x
    return acc


def sum_float(xs):
    """Float sum with plain left-to-right ``+`` (no compensation)."""
    acc = 0.0
    for x in xs:
        acc = acc + x
    return acc


def sum_dec(xs):
    """Dec sum from 0d, each step checked for 28 digits."""
    acc = Dec(0, 0)
    for x in xs:
        acc = dec_add(acc, x)
    return acc


# ---------------------------------------------------------------- conversions and parsing


def to_int(x):
    """int(x) for Float, Dec, Big or Int: truncates toward zero; E617 outside the Int range."""
    t = type(x)
    if t is int:
        if INT_MIN <= x <= INT_MAX:
            return x
        trap("E617", "int(%d): out of the Int range" % x)
    if t is float:
        if x != x or math.isinf(x) or x >= 2.0**63 or x < -(2.0**63):
            trap("E617", "int(%s): out of the Int range" % fmt_float(x))
        return int(x)
    if t is Dec:
        q = _trunc_div(x.unscaled, 10**x.scale)
        if INT_MIN <= q <= INT_MAX:
            return q
        trap("E617", "int(%s): out of the Int range" % x)
    trap("E901", "int of " + literal(x))


def to_float(x):
    """float(x): the nearest double, ties to even."""
    t = type(x)
    if t is float:
        return x
    if t is int:
        try:
            return float(x)
        except OverflowError:
            return _INF if x > 0 else -_INF
    if t is Dec:
        if x.scale == 0:
            return to_float(x.unscaled)
        return x.unscaled / 10**x.scale
    trap("E901", "float of " + literal(x))


def to_dec(x):
    """dec(x): Int/Big at scale 0, Float as its shortest plain decimal; E617 for NaN, Inf or
    more than 28 digits."""
    t = type(x)
    if t is Dec:
        return x
    if t is int:
        d = Dec(x, 0)
    elif t is float:
        if x != x or math.isinf(x):
            trap("E617", "dec(%s): not a finite number" % fmt_float(x))
        if x == 0:
            return Dec(0, 0)
        digits, point = _float_digits(x)
        if point - len(digits) > 2 * DEC_MAX_DIGITS:
            d = _DEC_TOO_BIG
        elif point >= len(digits):
            d = Dec(int(digits) * 10 ** (point - len(digits)), 0)
        else:
            d = Dec(int(digits), len(digits) - point)
        if x < 0:
            d = Dec(-d.unscaled, d.scale)
    else:
        trap("E901", "dec of " + literal(x))
    if not _dec_ok(d):
        trap("E617", "dec(%s): more than %d significant digits" % (literal(x), DEC_MAX_DIGITS))
    return d


def to_big(x):
    """big(x): truncates toward zero; NaN and infinities trap E617."""
    t = type(x)
    if t is int:
        return x
    if t is float:
        if x != x or math.isinf(x):
            trap("E617", "big(%s): not a finite number" % fmt_float(x))
        return int(x)
    if t is Dec:
        return _trunc_div(x.unscaled, 10**x.scale)
    trap("E901", "big of " + literal(x))


_INT_SYNTAX = re.compile(r"[+-]?[0-9]+")
_FLOAT_SYNTAX = re.compile(r"[+-]?([0-9]+(\.[0-9]*)?|\.[0-9]+)([eE][+-]?[0-9]+)?")
_DEC_SYNTAX = re.compile(r"[+-]?[0-9]+(\.[0-9]+)?")


def parse_int(s):
    """Some(n) for exactly [+-]?[0-9]+ within the Int range, else NONE."""
    if not _INT_SYNTAX.fullmatch(s):
        return NONE
    if len(s.lstrip("+-").lstrip("0")) > 19:
        return NONE
    n = int(s)
    return Some(n) if INT_MIN <= n <= INT_MAX else NONE


def parse_float(s):
    """Some(f) for the Float syntax or exactly NaN, Inf, -Inf (too large gives an infinity)."""
    if s == "NaN":
        return Some(_NAN)
    if s == "Inf":
        return Some(_INF)
    if s == "-Inf":
        return Some(-_INF)
    if not _FLOAT_SYNTAX.fullmatch(s):
        return NONE
    return Some(float(s))


def parse_dec(s):
    """Some(d) for exactly [+-]?[0-9]+(.[0-9]+)? with at most 28 digits (scale as written)."""
    if not _DEC_SYNTAX.fullmatch(s):
        return NONE
    d = _parse_dec(s)
    if d is None or not _dec_ok(d):
        return NONE
    return Some(d)


# ---------------------------------------------------------------- equality and order


def eq(a, b):
    """Beak structural equality: Float by IEEE (NaN != NaN, also inside values), Dec by value,
    records and cases by name and fields, lists in order, maps by keys and values."""
    t = type(a)
    if t is str or t is int or t is bool:
        return a == b
    if t is float:
        return type(b) is float and a == b
    if t is tuple:
        if type(b) is not tuple or len(a) != len(b):
            return False
        for x, y in zip(a, b):
            if not eq(x, y):
                return False
        return True
    if t is Dec:
        return type(b) is Dec and a._cmp(b) == 0
    if a is None:
        return b is None
    if t is Map:
        return a == b
    if isinstance(a, (Record, Case)):
        tb = type(b)
        if not isinstance(b, (Record, Case)) or isinstance(a, Record) != isinstance(b, Record):
            return False
        if t is not tb and _bname(t) != _bname(tb):
            return False
        fa, fb = fields_of(a), fields_of(b)
        if len(fa) != len(fb):
            return False
        for x, y in zip(fa, fb):
            if not eq(x, y):
                return False
        return True
    return a is b


def _okey(x):
    """A sort and dict key giving the Beak total order: Float -Inf < ... < Inf < NaN (all NaNs
    one key, -0.0 == 0.0); other ordered values compare natively."""
    if type(x) is float:
        return (1, 0.0) if x != x else (0, x)
    return x


# ---------------------------------------------------------------- Map


class Map:
    """An immutable Beak map; every walk is in ascending key order. Equal keys (1.0d and
    1.00d, -0.0 and 0.0, any NaN) are one key; the first stored key object is kept.
    ``Map()`` is empty; ``Map(dict)`` or ``Map(pairs)`` builds one (a later key replaces the
    value)."""

    __slots__ = ("_d", "_order")

    def __init__(self, pairs=()):
        if isinstance(pairs, dict):
            pairs = pairs.items()
        d = {}
        for k, v in pairs:
            c = _okey(k)
            old = d.get(c)
            d[c] = (k if old is None else old[0], v)
        self._d = d
        self._order = None

    @classmethod
    def _of(cls, d):
        m = cls.__new__(cls)
        m._d = d
        m._order = None
        return m

    def _ord(self):
        o = self._order
        if o is None:
            o = self._order = tuple(sorted(self._d))
        return o

    def __len__(self):
        return len(self._d)

    def __contains__(self, k):
        return _okey(k) in self._d

    def __iter__(self):
        d = self._d
        return (d[c][0] for c in self._ord())

    def keys(self):
        """The keys, ascending."""
        d = self._d
        return tuple(d[c][0] for c in self._ord())

    def values(self):
        """The values in ascending key order."""
        d = self._d
        return tuple(d[c][1] for c in self._ord())

    def items(self):
        """(key, value) pairs in ascending key order."""
        d = self._d
        return tuple(d[c] for c in self._ord())

    def get_opt(self, k):
        """Some(value) or NONE."""
        e = self._d.get(_okey(k))
        return NONE if e is None else Some(e[1])

    def put(self, k, v):
        """A new map with k set to v (an equal stored key keeps its spelling)."""
        c = _okey(k)
        d = dict(self._d)
        old = d.get(c)
        d[c] = (k if old is None else old[0], v)
        return Map._of(d)

    def remove(self, k):
        """A new map without k; the same map when k is missing."""
        c = _okey(k)
        if c not in self._d:
            return self
        d = dict(self._d)
        del d[c]
        return Map._of(d)

    def __eq__(self, o):
        if type(o) is not Map:
            return NotImplemented
        if len(self._d) != len(o._d):
            return False
        for (k1, v1), (k2, v2) in zip(self.items(), o.items()):
            if not eq(k1, k2) or not eq(v1, v2):
                return False
        return True

    __hash__ = None

    def __repr__(self):
        return literal(self)


# ---------------------------------------------------------------- lists


def count(xs, x):
    """The number of elements equal to x."""
    return sum(1 for e in xs if eq(e, x))


def filter_list(xs, f):
    """The elements for which f is true."""
    return tuple(e for e in xs if f(e))


def map_list(xs, f):
    """f applied to every element."""
    return tuple(f(e) for e in xs)


def fold(xs, init, f):
    """f(...f(f(init,x0),x1)...), left to right."""
    acc = init
    for e in xs:
        acc = f(acc, e)
    return acc


def min_list(xs):
    """Some(the first smallest element) in the total order, or NONE."""
    if not xs:
        return NONE
    best = xs[0]
    bk = _okey(best)
    for e in xs[1:]:
        k = _okey(e)
        if k < bk:
            best, bk = e, k
    return Some(best)


def max_list(xs):
    """Some(the first largest element) in the total order, or NONE."""
    if not xs:
        return NONE
    best = xs[0]
    bk = _okey(best)
    for e in xs[1:]:
        k = _okey(e)
        if bk < k:
            best, bk = e, k
    return Some(best)


def sort(xs):
    """Stable ascending sort in the total order (NaN last)."""
    return tuple(sorted(xs, key=_okey))


def sort_by(xs, f):
    """Stable sort by f's key (f called once per element, in order)."""
    keys_ = [_okey(f(e)) for e in xs]
    idx = sorted(range(len(xs)), key=keys_.__getitem__)
    return tuple(xs[i] for i in idx)


def group_by(xs, f):
    """A map from f's key to the elements with that key, in list order."""
    d = {}
    for e in xs:
        k = f(e)
        c = _okey(k)
        g = d.get(c)
        if g is None:
            d[c] = (k, [e])
        else:
            g[1].append(e)
    return Map._of({c: (k, tuple(g)) for c, (k, g) in d.items()})


def distinct(xs):
    """The elements without later duplicates (Beak equality; every NaN is kept)."""
    out = []
    seen = set()
    for e in xs:
        t = type(e)
        if t is int or t is str or t is bool or t is Dec or (t is float and e == e):
            if e in seen:
                continue
            seen.add(e)
            out.append(e)
        elif t is float:
            out.append(e)
        elif not any(eq(o, e) for o in out):
            out.append(e)
    return tuple(out)


def first(xs):
    """Some(xs[0]) or NONE."""
    return Some(xs[0]) if xs else NONE


def last(xs):
    """Some(xs[-1]) or NONE."""
    return Some(xs[-1]) if xs else NONE


def at_list(xs, i):
    """Some(xs[i]) for 0 <= i < len, else NONE."""
    return Some(xs[i]) if 0 <= i < len(xs) else NONE


def _clamp(i, n):
    return 0 if i < 0 else n if i > n else i


def slice_list(xs, a, b):
    """Elements [a,b) after clamping both ends to [0,len]."""
    n = len(xs)
    a, b = _clamp(a, n), _clamp(b, n)
    return xs[a:b] if a < b else ()


def range_(a, b):
    """[a, a+1, ..., b-1]; empty when a >= b."""
    return tuple(range(a, b))


def reverse(xs):
    """The elements in reverse order."""
    return xs[::-1]


def any_(xs, f):
    """True at the first element for which f is true."""
    for e in xs:
        if f(e):
            return True
    return False


def all_(xs, f):
    """False at the first element for which f is false."""
    for e in xs:
        if not f(e):
            return False
    return True


def find_list(xs, f):
    """Some(the first element for which f is true) or NONE."""
    for e in xs:
        if f(e):
            return Some(e)
    return NONE


def flat_map(xs, f):
    """The lists f gives, concatenated in order."""
    out = []
    for e in xs:
        out.extend(f(e))
    return tuple(out)


def join(xs, sep):
    """The strings with sep between them."""
    return sep.join(xs)


def contains(coll, x):
    """``x in coll``: list membership by Beak equality, map key membership, or substring."""
    if type(coll) is tuple:
        for e in coll:
            if eq(e, x):
                return True
        return False
    return x in coll


# ---------------------------------------------------------------- maps


def map_of(pairs):
    """A map from (key, value) pairs or a dict; a later duplicate key replaces the value."""
    return Map(pairs)


def filter_map(m, f):
    """The entries for which f(key, value) is true."""
    d = m._d
    return Map._of({c: d[c] for c in m._ord() if f(d[c][0], d[c][1])})


def map_map(m, f):
    """The same keys with f(key, value) as values (called in key order)."""
    d = m._d
    out = {}
    for c in m._ord():
        k, v = d[c]
        out[c] = (k, f(k, v))
    return Map._of(out)


def get(m, k):
    """Some(m[k]) or NONE."""
    return m.get_opt(k)


def put(m, k, v):
    """m with k set to v."""
    return m.put(k, v)


def remove(m, k):
    """m without k."""
    return m.remove(k)


def keys(m):
    """The keys, ascending."""
    return m.keys()


def values(m):
    """The values in key order."""
    return m.values()


def entries(m):
    """Entry(key, value) records in key order."""
    return tuple(Entry(k, v) for k, v in m.items())


# ---------------------------------------------------------------- Opt and Result


def unwrap_or(o, default):
    """The payload of Some or Ok, else default."""
    t = type(o)
    if t is Some or t is Ok:
        return o.value
    return default


def ok_or(o, err):
    """Ok(value) for Some(value), else Err(err)."""
    return Ok(o.value) if type(o) is Some else Err(err)


# ---------------------------------------------------------------- strings


def str_at(s, i):
    """Some(the code point at i as a string) or NONE."""
    return Some(s[i]) if 0 <= i < len(s) else NONE


def str_slice(s, a, b):
    """Code points [a,b) after clamping; "" when a >= b."""
    n = len(s)
    a, b = _clamp(a, n), _clamp(b, n)
    return s[a:b] if a < b else ""


def str_find(s, part):
    """Some(code-point index of the first occurrence) or NONE; Some(0) for ""."""
    i = s.find(part)
    return NONE if i < 0 else Some(i)


def split(s, sep):
    """Go strings.Split: every occurrence, empty parts kept; sep "" splits into code points."""
    if sep == "":
        return tuple(s)
    return tuple(s.split(sep))


_ASCII_WS = " \t\n\r\v\f"
_LOWER = str.maketrans("ABCDEFGHIJKLMNOPQRSTUVWXYZ", "abcdefghijklmnopqrstuvwxyz")
_UPPER = str.maketrans("abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJKLMNOPQRSTUVWXYZ")


def trim(s):
    """s without ASCII whitespace at both ends."""
    return s.strip(_ASCII_WS)


def lower(s):
    """ASCII A-Z to a-z; every other character kept."""
    return s.lower() if s.isascii() else s.translate(_LOWER)


def upper(s):
    """ASCII a-z to A-Z; every other character kept."""
    return s.upper() if s.isascii() else s.translate(_UPPER)


def starts_with(s, prefix):
    """True when s begins with prefix."""
    return s.startswith(prefix)


def ends_with(s, suffix):
    """True when s ends with suffix."""
    return s.endswith(suffix)


def replace(s, old, new):
    """Every non-overlapping old replaced from the left; old "" gives s unchanged."""
    return s if old == "" else s.replace(old, new)


# ---------------------------------------------------------------- regex (portable dialect)
#
# A pattern is checked against the dialect (types.ReDialectOK), then translated from RE2
# syntax to an equivalent Python pattern by a small parser that follows Go's regexp/syntax
# rules: escapes, octal and \x{...}, ASCII Perl and POSIX classes as explicit ranges, "{" as a
# literal when it is not a repeat, the 1000 repeat limit, no stacked quantifiers,
# non-capturing groups, "$" as end of text. Anything RE2 rejects gives None (never matches).

_MAX_RUNE = 0x10FFFF
_PERL = {
    "d": [(48, 57)],
    "s": [(9, 13), (32, 32)],  # \t \n \v \f \r space: the docs' \s (RE2 has no \v)
    "w": [(48, 57), (65, 90), (95, 95), (97, 122)],
}
_POSIX = {
    "alnum": [(48, 57), (65, 90), (97, 122)],
    "alpha": [(65, 90), (97, 122)],
    "ascii": [(0, 127)],
    "blank": [(9, 9), (32, 32)],
    "cntrl": [(0, 31), (127, 127)],
    "digit": [(48, 57)],
    "graph": [(33, 126)],
    "lower": [(97, 122)],
    "print": [(32, 126)],
    "punct": [(33, 47), (58, 64), (91, 96), (123, 126)],
    "space": [(9, 13), (32, 32)],
    "upper": [(65, 90)],
    "word": [(48, 57), (65, 90), (95, 95), (97, 122)],
    "xdigit": [(48, 57), (65, 70), (97, 102)],
}
_HEX = "0123456789abcdefABCDEF"
_SIMPLE_ESC = {"a": 7, "f": 12, "n": 10, "r": 13, "t": 9, "v": 11}
_RE_CACHE = {}
_RE_LOCK = threading.Lock()


class _ReSyntax(Exception):
    pass


def re_dialect_ok(pat):
    """Port of types.ReDialectOK: no flags or named groups, \\p \\P \\Q \\E \\C \\A \\z, or
    POSIX classes at the start of a class."""
    i, n = 0, len(pat)
    while i < n:
        c = pat[i]
        if c == "\\":
            if i + 1 < n and pat[i + 1] in "pPQECAz":
                return False
            i += 1
        elif c == "(":
            if i + 1 < n and pat[i + 1] == "?" and not (i + 2 < n and pat[i + 2] == ":"):
                return False
        elif c == "[":
            if pat.startswith("[[:", i) or pat.startswith("[^[:", i):
                return False
        i += 1
    return True


def _negate(ranges):
    out, lo = [], 0
    for a, b in sorted(ranges):
        if a > lo:
            out.append((lo, a - 1))
        lo = max(lo, b + 1)
    if lo <= _MAX_RUNE:
        out.append((lo, _MAX_RUNE))
    return out


def _esc(cp):
    if cp < 128 and chr(cp).isalnum():
        return chr(cp)
    if cp < 0x100:
        return "\\x%02x" % cp
    if cp < 0x10000:
        return "\\u%04x" % cp
    return "\\U%08x" % cp


def _class_text(ranges, neg=False):
    body = "".join(_esc(a) if a == b else _esc(a) + "-" + _esc(b) for a, b in ranges)
    return "[" + ("^" if neg else "") + body + "]"


def _parse_escape(p, i):
    """Go parseEscape at p[i] == '\\': (code point, next index); _ReSyntax when invalid."""
    if i + 1 >= len(p):
        raise _ReSyntax("trailing backslash")
    c = p[i + 1]
    j = i + 2
    if ord(c) < 128 and not c.isalnum():
        return ord(c), j
    if c in "1234567" and not (j < len(p) and p[j] in "01234567"):
        raise _ReSyntax("backreference")
    if c in "01234567":
        r = ord(c) - 48
        for _ in range(2):
            if j < len(p) and p[j] in "01234567":
                r = r * 8 + ord(p[j]) - 48
                j += 1
        return r, j
    if c == "x":
        if j < len(p) and p[j] == "{":
            k = p.find("}", j)
            h = p[j + 1 : k] if k > 0 else ""
            if not h or any(ch not in _HEX for ch in h) or int(h, 16) > _MAX_RUNE:
                raise _ReSyntax("bad \\x{}")
            return int(h, 16), k + 1
        h = p[j : j + 2]
        if len(h) == 2 and all(ch in _HEX for ch in h):
            return int(h, 16), j + 2
        raise _ReSyntax("bad \\x")
    if c in _SIMPLE_ESC:
        return _SIMPLE_ESC[c], j
    raise _ReSyntax("invalid escape")


def _class_char(p, j):
    if j >= len(p):
        raise _ReSyntax("missing ]")
    if p[j] == "\\":
        return _parse_escape(p, j)
    return ord(p[j]), j + 1


def _parse_class(p, i):
    """Go parseClass at p[i] == '[': (Python class text, next index)."""
    j = i + 1
    neg = False
    if j < len(p) and p[j] == "^":
        neg = True
        j += 1
    ranges = []
    first_ = True
    while j >= len(p) or p[j] != "]" or first_:
        if j >= len(p):
            raise _ReSyntax("missing ]")
        first_ = False
        if p.startswith("[:", j):
            k = p.find(":]", j + 2)
            if k >= 0:
                name = p[j + 2 : k]
                pneg = name.startswith("^")
                g = _POSIX.get(name[1:] if pneg else name)
                if g is None:
                    raise _ReSyntax("invalid POSIX class")
                ranges.extend(_negate(g) if pneg else g)
                j = k + 2
                continue
        if p[j] == "\\" and j + 1 < len(p) and p[j + 1] in "dDsSwW":
            g = _PERL[p[j + 1].lower()]
            ranges.extend(_negate(g) if p[j + 1].isupper() else g)
            j += 2
            continue
        lo, j = _class_char(p, j)
        hi = lo
        if j + 1 < len(p) and p[j] == "-" and p[j + 1] != "]":
            hi, j = _class_char(p, j + 1)
            if hi < lo:
                raise _ReSyntax("bad range")
        ranges.append((lo, hi))
    return _class_text(sorted(ranges), neg), j + 1


def _parse_repeat(p, i):
    """Go parseRepeat at p[i] == '{': (min, max, next index), or None ('{' is a literal)."""

    def num(j):
        k = j
        while k < len(p) and "0" <= p[k] <= "9":
            k += 1
        if k == j or (k - j >= 2 and p[j] == "0"):
            return None, j
        return (int(p[j:k]) if k - j <= 9 else -1), k

    mn, j = num(i + 1)
    if mn is None or j >= len(p):
        return None
    if p[j] != ",":
        mx = mn
    else:
        j += 1
        if j >= len(p):
            return None
        if p[j] == "}":
            mx = -1
        else:
            mx, j = num(j)
            if mx is None:
                return None
            if mx < 0:
                mn = -1
    if j >= len(p) or p[j] != "}":
        return None
    return mn, mx, j + 1


def _repeat_ok(item, n):
    """Go repeatIsValid: nested counted repeats may not exceed n copies."""
    rep, kids = item
    if rep is not None:
        mn, mx = rep
        m = mx
        if m == 0:
            return True
        if m < 0:
            m = mn
        if m > n:
            return False
        if m > 0:
            n //= m
    for k in kids or ():
        if not _repeat_ok(k, n):
            return False
    return True


def _translate(p):
    """An RE2 pattern (in the dialect) as a Python pattern, or None when RE2 rejects it."""
    out, items, stack = [], [], []
    last_rep = can_rep = False
    i, n = 0, len(p)
    try:
        while i < n:
            c = p[i]
            rep_now = False
            rep = _parse_repeat(p, i) if c == "{" else None
            if c == "(":
                stack.append((out, items))
                out, items = [], []
                i += 3 if p.startswith("(?:", i) else 1
                can_rep = False
            elif c == ")":
                if not stack:
                    return None
                inner, kids = "".join(out), items
                out, items = stack.pop()
                out.append("(?:" + inner + ")")
                items.append([None, kids])
                i += 1
                can_rep = True
            elif c == "|":
                out.append("|")
                i += 1
                can_rep = False
            elif c in "*+?":
                if last_rep or not can_rep:
                    return None
                j = i + 2 if i + 1 < n and p[i + 1] == "?" else i + 1
                out.append(p[i:j])
                i, rep_now = j, True
            elif rep is not None:
                mn, mx, j = rep
                if mn < 0 or mn > 1000 or mx > 1000 or (mx >= 0 and mn > mx):
                    return None
                if last_rep or not can_rep:
                    return None
                lazy = "?" if j < n and p[j] == "?" else ""
                items[-1][0] = (mn, mx)
                if (mn >= 2 or mx >= 2) and not _repeat_ok(items[-1], 1000):
                    return None
                q = "{%d}" % mn if mx == mn else "{%d,}" % mn if mx < 0 else "{%d,%d}" % (mn, mx)
                out.append(q + lazy)
                i, rep_now = j + len(lazy), True
            else:
                if c == "[":
                    atom, i = _parse_class(p, i)
                elif c == "\\" and i + 1 < n and p[i + 1] in "dDsSwW":
                    atom = _class_text(_PERL[p[i + 1].lower()], p[i + 1].isupper())
                    i += 2
                elif c == "\\" and i + 1 < n and p[i + 1] in "bB":
                    atom = "(?:\\" + p[i + 1] + ")"
                    i += 2
                elif c == "\\":
                    cp, i = _parse_escape(p, i)
                    atom = _esc(cp)
                elif c == "^":
                    atom, i = "(?:^)", i + 1
                elif c == "$":
                    atom, i = "(?:\\Z)", i + 1
                elif c == ".":
                    atom, i = ".", i + 1
                else:
                    atom, i = _esc(ord(c)), i + 1
                out.append(atom)
                items.append([None, None])
                can_rep = True
            last_rep = rep_now
    except _ReSyntax:
        return None
    if stack:
        return None
    return "(?:" + "".join(out) + ")"


def _regex(pat):
    with _RE_LOCK:
        if pat in _RE_CACHE:
            return _RE_CACHE[pat]
    rx = None
    if re_dialect_ok(pat):
        py = _translate(pat)
        if py is not None:
            try:
                rx = re.compile(py, re.ASCII)
            except (re.error, RecursionError, OverflowError, ValueError):
                rx = None
    with _RE_LOCK:
        _RE_CACHE[pat] = rx
    return rx


def matches(s, pattern):
    """True when the pattern (portable dialect) matches the whole of s; a pattern outside the
    dialect or one that does not compile never matches."""
    rx = _regex(pattern)
    return rx is not None and rx.fullmatch(s) is not None


# ---------------------------------------------------------------- text form

_QUOTE_RE = re.compile("[\x00-\x1f\x7f\"\\\\{}]")
_QUOTE_MAP = {'"': '\\"', "\\": "\\\\", "\n": "\\n", "\t": "\\t", "\r": "\\r", "\x00": "\\0",
              "{": "{{", "}": "}}"}


def _quote_one(m):
    ch = m.group(0)
    return _QUOTE_MAP.get(ch) or "\\u{%x}" % ord(ch)


def quote(s):
    """A Beak string literal for s."""
    return '"' + _QUOTE_RE.sub(_quote_one, s) + '"'


def _write(x, out):
    t = type(x)
    if t is str:
        out.append(quote(x))
    elif t is bool:
        out.append("true" if x else "false")
    elif t is int:
        out.append(str(x))
    elif t is float:
        out.append(fmt_float(x))
    elif x is None:
        out.append("()")
    elif t is tuple:
        out.append("[")
        for i, e in enumerate(x):
            if i:
                out.append(",")
            _write(e, out)
        out.append("]")
    elif t is Dec:
        out.append(str(x))
    elif t is Map:
        out.append("{")
        for i, (k, v) in enumerate(x.items()):
            if i:
                out.append(",")
            _write(k, out)
            out.append(":")
            _write(v, out)
        out.append("}")
    elif isinstance(x, Record):
        out.append(_bname(t) + "{")
        for i, (name, v) in enumerate(zip(_bfields(t), fields_of(x))):
            if i:
                out.append(",")
            out.append(name + ":")
            _write(v, out)
        out.append("}")
    elif isinstance(x, Case):
        out.append(_bname(t))
        fs = fields_of(x)
        if fs:
            out.append("(")
            for i, v in enumerate(fs):
                if i:
                    out.append(",")
                _write(v, out)
            out.append(")")
    elif callable(x):
        out.append("<fn>")
    else:
        out.append("<?>")


def text(x):
    """The Beak text form (``str(x)``, interpolation): a Str at the top level as is."""
    if type(x) is str:
        return x
    out = []
    _write(x, out)
    return "".join(out)


def literal(x):
    """The text form with a Str quoted (the form inside collections and in messages)."""
    out = []
    _write(x, out)
    return "".join(out)


# ---------------------------------------------------------------- type descriptors


class _Type:
    """A type descriptor built by generated code (T_INT, t_list(...), t_refine(...))."""

    __slots__ = ("kind", "args", "preds", "cls", "thunk", "_info")

    def __init__(self, kind, args=(), preds=(), cls=None, thunk=None):
        self.kind = kind
        self.args = args
        self.preds = preds
        self.cls = cls
        self.thunk = thunk
        self._info = None

    def info(self):
        """Records: [(name, type)]; enums: ({name: (cls, types)}, {cls: types})."""
        if self._info is None:
            v = list(self.thunk())
            if self.kind == "Enum":
                v = ({_bname(c): (c, list(ts)) for c, ts in v}, {c: list(ts) for c, ts in v})
            self._info = v
        return self._info

    def name(self):
        return _bname(self.cls) if self.cls is not None else self.kind


T_INT = _Type("Int")
T_BIG = _Type("Big")
T_FLOAT = _Type("Float")
T_DEC = _Type("Dec")
T_STR = _Type("Str")
T_BOOL = _Type("Bool")
T_UNIT = _Type("Unit")
T_ANY = _Type("Any")  # Fn, Chan, Task parts: checks nothing, cannot be JSON-decoded


def t_list(elem):
    """List<elem>."""
    return _Type("List", (elem,))


def t_map(key, val):
    """Map<key,val>."""
    return _Type("Map", (key, val))


def t_opt(elem):
    """Opt<elem>."""
    return _Type("Opt", (elem,))


def t_result(ok, err):
    """Result<ok,err>."""
    return _Type("Result", (ok, err))


def t_record(cls, fields):
    """A record type; ``fields()`` gives [(beak_field_name, type)] in declaration order."""
    return _Type("Record", cls=cls, thunk=fields)


def t_enum(base_cls, cases):
    """An enum type; ``cases()`` gives [(case_cls, [field types])] in declaration order."""
    return _Type("Enum", cls=base_cls, thunk=cases)


def t_refine(base, preds):
    """base with the refinement predicates added."""
    t = _Type(base.kind, base.args, tuple(base.preds) + tuple(preds), base.cls, base.thunk)
    t._info = base._info
    return t


class _Pred:
    __slots__ = ("kind", "op", "lo", "hi", "pattern", "text")

    def __init__(self, kind, op, lo, hi, pattern, text_):
        self.kind, self.op, self.lo, self.hi = kind, op, lo, hi
        self.pattern, self.text = pattern, text_


def _bound(b):
    if type(b) is int:
        return b
    f = Fraction(b)
    return f.numerator if f.denominator == 1 else f


def p_cmp(op, bound, text_):
    """A comparison predicate (op one of == != < <= > >=; bound an int or "n/d")."""
    return _Pred("cmp", op, _bound(bound), None, None, text_)


def p_range(lo, hi, text_):
    """lo..hi, both ends included."""
    return _Pred("range", None, _bound(lo), _bound(hi), None, text_)


def p_len_cmp(op, n, text_):
    """A comparison on the length (Str code points, list or map entries)."""
    return _Pred("len_cmp", op, _bound(n), None, None, text_)


def p_len_range(lo, hi, text_):
    """A length range."""
    return _Pred("len_range", None, _bound(lo), _bound(hi), None, text_)


def p_re(pattern, text_):
    """A full-match pattern on a Str."""
    return _Pred("re", None, None, None, pattern, text_)


def _cmp_holds(op, x, lo):
    if op == "==":
        return x == lo
    if op == "!=":
        return x != lo
    if op == "<":
        return x < lo
    if op == "<=":
        return x <= lo
    if op == ">":
        return x > lo
    if op == ">=":
        return x >= lo
    return False


def _pred_holds(p, v):
    """Port of interp.predHolds."""
    k = p.kind
    if k == "re":
        return type(v) is str and matches(v, p.pattern)
    if k == "len_cmp" or k == "len_range":
        x = len(v) if type(v) in (str, tuple, Map) else 0
    else:
        t = type(v)
        if t is int:
            x = v
        elif t is float:
            if v != v:
                return False
            if math.isinf(v):
                if k == "range":
                    return False
                op = p.op
                return op == "!=" or (op in (">", ">=") and v > 0) or (op in ("<", "<=") and v < 0)
            x = Fraction(v)
        elif t is Dec:
            x = Fraction(v.unscaled, 10**v.scale)
        else:
            return False
    if k == "range" or k == "len_range":
        return p.lo <= x <= p.hi
    return _cmp_holds(p.op, x, p.lo)


def _case_types(t, v):
    if t.kind == "Opt":
        return t.args if type(v) is Some else ()
    if t.kind == "Result":
        return (t.args[0],) if type(v) is Ok else (t.args[1],)
    return t.info()[1].get(type(v), ())


def _refine_fails(v, t, depth):
    """Port of interp.refineFails: "" when every predicate holds, else the reason."""
    if t is None or depth > 64:
        return ""
    for p in t.preds:
        if not _pred_holds(p, v):
            return literal(v) + " violates " + p.text
    k = t.kind
    if k == "List" and type(v) is tuple:
        for e in v:
            w = _refine_fails(e, t.args[0], depth + 1)
            if w:
                return w
    elif k == "Map" and type(v) is Map:
        for mk, mv in v.items():
            w = _refine_fails(mk, t.args[0], depth + 1) or _refine_fails(mv, t.args[1], depth + 1)
            if w:
                return w
    elif k == "Record" and isinstance(v, Record):
        for (name, ft), fv in zip(t.info(), fields_of(v)):
            w = _refine_fails(fv, ft, depth + 1)
            if w:
                return name + ": " + w
    elif k in ("Opt", "Result", "Enum") and isinstance(v, Case):
        for ft, fv in zip(_case_types(t, v), fields_of(v)):
            w = _refine_fails(fv, ft, depth + 1)
            if w:
                return w
    return ""


def check(v, t, node=None):
    """v when every refinement of t holds (at the top and inside), else trap E615."""
    w = _refine_fails(v, t, 0)
    if w:
        raise BeakTrap("E615", "refinement check failed: " + w, node)
    return v


# ---------------------------------------------------------------- JSON


_JSON_ESC_RE = re.compile("[\x00-\x1f\"\\\\\u2028\u2029\ud800-\udfff]")
_JSON_ESC = {'"': '\\"', "\\": "\\\\", "\n": "\\n", "\r": "\\r", "\t": "\\t", "\b": "\\b",
             "\f": "\\f", "\u2028": "\\u2028", "\u2029": "\\u2029"}


def _json_esc_one(m):
    ch = m.group(0)
    e = _JSON_ESC.get(ch)
    if e:
        return e
    if 0xD800 <= ord(ch) <= 0xDFFF:
        return "\\ufffd"
    return "\\u%04x" % ord(ch)


def _json_str(s):
    return '"' + _JSON_ESC_RE.sub(_json_esc_one, s) + '"'


def _wjson(x, out):
    t = type(x)
    if t is str:
        out.append(_json_str(x))
    elif t is bool:
        out.append("true" if x else "false")
    elif t is int:
        out.append(str(x))
    elif t is float:
        out.append("null" if x != x or math.isinf(x) else fmt_float(x))
    elif t is Dec:
        out.append(str(x))
    elif t is tuple:
        out.append("[")
        for i, e in enumerate(x):
            if i:
                out.append(",")
            _wjson(e, out)
        out.append("]")
    elif t is Map:
        items = x.items()
        if not items or type(items[0][0]) is str:
            out.append("{")
            for i, (k, v) in enumerate(items):
                if i:
                    out.append(",")
                out.append(_json_str(k) + ":")
                _wjson(v, out)
            out.append("}")
        else:
            out.append("[")
            for i, (k, v) in enumerate(items):
                out.append(",[" if i else "[")
                _wjson(k, out)
                out.append(",")
                _wjson(v, out)
                out.append("]")
            out.append("]")
    elif isinstance(x, Record):
        out.append("{")
        for i, (name, v) in enumerate(zip(_bfields(t), fields_of(x))):
            if i:
                out.append(",")
            out.append(_json_str(name) + ":")
            _wjson(v, out)
        out.append("}")
    elif isinstance(x, Opt):
        if t is Some:
            _wjson(x.value, out)
        else:
            out.append("null")
    elif isinstance(x, Result):
        out.append('{"ok":' if t is Ok else '{"err":')
        _wjson(x.value if t is Ok else x.error, out)
        out.append("}")
    elif isinstance(x, Case):
        fs = fields_of(x)
        if not fs:
            out.append(_json_str(_bname(t)))
        else:
            out.append("{" + _json_str(_bname(t)) + ":[")
            for i, v in enumerate(fs):
                if i:
                    out.append(",")
                _wjson(v, out)
            out.append("]}")
    else:
        out.append("null")  # Unit, functions


def json_encode(x):
    """Compact JSON for a value (docs/semantics.md section 10)."""
    out = []
    _wjson(x, out)
    return "".join(out)


_JSON_NUM = re.compile(r"-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?")
_JSON_INT = re.compile(r"-?[0-9]+")
_JSON_WS = " \t\n\r"


class _JNum:
    """A JSON number kept as its exact text."""

    __slots__ = ("text",)

    def __init__(self, text_):
        if not _JSON_NUM.fullmatch(text_):
            raise ValueError("invalid number " + text_)
        self.text = text_


def _no_constant(name):
    raise ValueError("invalid character " + name)


def _fix_surrogates(s):
    """Lone surrogates (from \\ud800 escapes) become U+FFFD, as in Go."""
    if any(0xD800 <= ord(ch) <= 0xDFFF for ch in s):
        return "".join("\ufffd" if 0xD800 <= ord(ch) <= 0xDFFF else ch for ch in s)
    return s


def _pairs(pairs):
    return {_fix_surrogates(k): v for k, v in pairs}


_DECODER = json.JSONDecoder(parse_float=_JNum, parse_int=_JNum, parse_constant=_no_constant,
                            object_pairs_hook=_pairs)


class _JErr(Exception):
    pass


def _got(raw):
    if raw is None:
        return "null"
    t = type(raw)
    if t is _JNum:
        return "a number"
    if t is str:
        return "a string"
    if t is bool:
        return "a boolean"
    if t is list:
        return "an array"
    return "an object"


def _type_err(path, want, raw):
    raise _JErr("json: %s: expected %s, got %s" % (path, want, _got(raw)))


def _go_quote(s):
    """An approximation of Go's strconv.Quote."""
    out = []
    for ch in s:
        o = ord(ch)
        if ch == '"' or ch == "\\":
            out.append("\\" + ch)
        elif ch.isprintable():
            out.append(ch)
        elif o < 0x80:
            out.append("\\x%02x" % o)
        elif o < 0x10000:
            out.append("\\u%04x" % o)
        else:
            out.append("\\U%08x" % o)
    return '"' + "".join(out) + '"'


_NUM_WANT = {"Int": "an Int", "Big": "a Big", "Float": "a Float", "Dec": "a Dec"}


def _from_json(raw, t, path):
    v = _from_json1(raw, t, path)
    for p in t.preds:
        if not _pred_holds(p, v):
            raise _JErr("json: %s: %s violates %s" % (path, literal(v), p.text))
    return v


def _from_json1(raw, t, path):
    k = t.kind
    if k in _NUM_WANT:
        if type(raw) is not _JNum:
            _type_err(path, _NUM_WANT[k], raw)
        s = raw.text
        if k == "Int":
            if _JSON_INT.fullmatch(s) and len(s.lstrip("-").lstrip("0")) <= 19:
                n = int(s)
                if INT_MIN <= n <= INT_MAX:
                    return n
            raise _JErr("json: %s: %s is not an Int" % (path, s))
        if k == "Big":
            if _JSON_INT.fullmatch(s):
                return int(s)
            raise _JErr("json: %s: %s is not an integer" % (path, s))
        if k == "Float":
            f = float(s)
            if math.isinf(f):
                raise _JErr("json: %s: %s is out of the Float range" % (path, s))
            return f
        d = _parse_dec(s)
        if d is None or not _dec_ok(d):
            raise _JErr("json: %s: %s is not a Dec of at most 28 digits" % (path, s))
        return d
    if k == "Str":
        if type(raw) is not str:
            _type_err(path, "a string", raw)
        return _fix_surrogates(raw)
    if k == "Bool":
        if type(raw) is not bool:
            _type_err(path, "a boolean", raw)
        return raw
    if k == "Unit":
        if raw is not None:
            _type_err(path, "null", raw)
        return None
    if k == "List":
        if type(raw) is not list:
            _type_err(path, "an array", raw)
        return tuple(_from_json(e, t.args[0], "%s[%d]" % (path, i)) for i, e in enumerate(raw))
    if k == "Map":
        kt, vt = t.args
        if kt.kind == "Str":
            if type(raw) is not dict:
                _type_err(path, "an object", raw)
            pairs = []
            for key in sorted(raw):
                w = _refine_fails(key, kt, 0)
                if w:
                    raise _JErr("json: %s: key %s" % (path, w))
                pairs.append((key, _from_json(raw[key], vt, path + "." + key)))
            return Map(pairs)
        if type(raw) is not list:
            _type_err(path, "an array of [key,value] pairs", raw)
        pairs = []
        for i, e in enumerate(raw):
            p = "%s[%d]" % (path, i)
            if type(e) is not list or len(e) != 2:
                _type_err(p, "a [key,value] pair", e)
            pairs.append((_from_json(e[0], kt, p + "[0]"), _from_json(e[1], vt, p + "[1]")))
        return Map(pairs)
    if k == "Opt":
        if raw is None:
            return NONE
        return Some(_from_json(raw, t.args[0], path))
    if k == "Result":
        if type(raw) is dict and len(raw) == 1:
            if "ok" in raw:
                return Ok(_from_json(raw["ok"], t.args[0], path + ".ok"))
            if "err" in raw:
                return Err(_from_json(raw["err"], t.args[1], path + ".err"))
        _type_err(path, '{"ok":...} or {"err":...}', raw)
    if k == "Record":
        if type(raw) is not dict:
            _type_err(path, "an object", raw)
        vals = []
        for name, ft in t.info():
            if name not in raw:
                if ft.kind == "Opt":
                    vals.append(NONE)
                    continue
                raise _JErr("json: %s: missing field %s" % (path, name))
            vals.append(_from_json(raw[name], ft, path + "." + name))
        return t.cls(*vals)
    if k == "Enum":
        by_name = t.info()[0]
        if type(raw) is str:
            c = by_name.get(raw)
            if c is None or c[1]:
                raise _JErr("json: %s: %s is not a case of %s" % (path, _go_quote(raw), t.name()))
            return c[0]()
        if type(raw) is not dict or len(raw) != 1:
            _type_err(path, "a case of " + t.name(), raw)
        ((name, x),) = raw.items()
        c = by_name.get(name)
        if c is None or type(x) is not list or len(x) != len(c[1]):
            raise _JErr("json: %s: not a case of %s" % (path, t.name()))
        return c[0](*[_from_json(e, ft, "%s.%s[%d]" % (path, name, i))
                      for i, (e, ft) in enumerate(zip(x, c[1]))])
    raise _JErr("json: %s: cannot decode a value of type %s" % (path, t.name()))


def json_decode(text_, t):
    """Ok(value of type t) or Err("json: ..."); never traps. Refinements are checked."""
    try:
        i = len(text_) - len(text_.lstrip(_JSON_WS))
        raw, end = _DECODER.raw_decode(text_, i)
        if text_[end:].strip(_JSON_WS):
            return Err("json: text after the value")
    except RecursionError:
        return Err("json: nested too deeply")
    except ValueError as e:
        msg = e.msg if isinstance(e, json.JSONDecodeError) else str(e)
        return Err("json: " + msg)
    try:
        return Ok(_from_json(raw, t, "$"))
    except _JErr as e:
        return Err(str(e))
    except RecursionError:
        return Err("json: nested too deeply")


def http_reply(status, value):
    """Response{status, body: json_encode(value)} (pure, not an effect)."""
    return Response(status, json_encode(value))


# ---------------------------------------------------------------- M4b stubs


def _m4b(name):
    def stub(*args, **kwargs):
        raise BeakTrap("E901", name + " needs the M4b runtime (effects and tasks)")

    stub.__name__ = name
    stub.__doc__ = "Not yet implemented: traps E901 (milestone M4b)."
    return stub


spawn = _m4b("spawn")
select = _m4b("select")
chan_iter = _m4b("chan_iter")
install_fake = _m4b("install_fake")
chan = _m4b("chan")
send = _m4b("send")
recv = _m4b("recv")
close = _m4b("close")
wait = _m4b("wait")
db_has = _m4b("db_has")
db_get = _m4b("db_get")
db_insert = _m4b("db_insert")
db_delete = _m4b("db_delete")
clock_now = _m4b("clock_now")
random_int = _m4b("random_int")
env_get = _m4b("env_get")
fs_read = _m4b("fs_read")
fs_write = _m4b("fs_write")
log_info = _m4b("log_info")
http_get = _m4b("http_get")
memdb = _m4b("memdb")
fixed_clock = _m4b("fixed_clock")
seeded = _m4b("seeded")
mem_fs = _m4b("mem_fs")


# ---------------------------------------------------------------- examples


class Tester:
    """The state of one running example: expect results and the first failure code."""

    __slots__ = ("code", "failures")

    def __init__(self):
        self.code = None
        self.failures = []

    def _fail(self, text_, got=None, want=None):
        self.failures.append((text_, got, want))
        if self.code is None:
            self.code = "E601"

    def expect(self, cond, text=None):
        """Record ``expect cond``; text is the Beak source of the line (for messages)."""
        if not cond:
            self._fail(text)

    def expect_eq(self, got, want, text=None):
        """``expect got==want`` with Beak equality; a failure records both literals."""
        if not eq(got, want):
            self._fail(text, literal(got), literal(want))

    def expect_cmp(self, op, got, want, text=None):
        """``expect got OP want`` for == != < <= > >= (IEEE for Float)."""
        if op == "==":
            ok = eq(got, want)
        elif op == "!=":
            ok = not eq(got, want)
        else:
            ok = _cmp_holds(op, got, want)
        if not ok:
            self._fail(text, literal(got), literal(want))

    def report(self):
        """The failures as text lines: ``expect failed: SRC: expected W, got G``."""
        out = []
        for src, got, want in self.failures:
            s = "expect failed: " + (src or "?")
            if got is not None:
                s += ": expected %s, got %s" % (want, got)
            out.append(s)
        return out


def run_example(fn):
    """Run one example fn(t); the outcome: pass, E601 or the first trap code (E901 for any
    other Python error). A failed expect before a trap keeps E601."""
    t = Tester()
    try:
        fn(t)
    except BeakTrap as e:
        return t.code or e.code
    except Exception:  # RecursionError and anything else is an internal error
        return t.code or "E901"
    return t.code or "pass"


def run_examples(file_name, examples):
    """Manifest lines ``file|example|name|outcome`` for [(name, fn)]."""
    return ["%s|example|%s|%s" % (file_name, name, run_example(fn)) for name, fn in examples]


def main_examples(file_name, examples):
    """Print run_examples' lines to stdout (UTF-8, "\\n") and exit 0. Runs on a thread with a
    large stack and recursion limit, so deep Beak recursion works as in the Go interpreter."""
    result = []

    def body():
        result.extend(run_examples(file_name, examples))

    sys.setrecursionlimit(max(sys.getrecursionlimit(), 20000))
    old_size = None
    for mib in (128, 64, 32):
        try:
            old_size = threading.stack_size(mib * 1024 * 1024)
            break
        except (ValueError, RuntimeError):
            continue
    th = threading.Thread(target=body)
    th.start()
    th.join()
    if old_size is not None:
        threading.stack_size(old_size)
    data = "".join(line + "\n" for line in result).encode("utf-8", "replace")
    sys.stdout.flush()
    sys.stdout.buffer.write(data)
    sys.stdout.flush()
    sys.exit(0)
