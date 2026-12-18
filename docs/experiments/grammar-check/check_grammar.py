#!/usr/bin/env python3
"""TEMPORARY throwaway checker for docs/grammar.md v0.2.

This is NOT the Beak toolchain. The real lexer and parser will be written in Go
(cmd/beak, internal/). This script exists only to check, independently, that

  1. the grammar in docs/grammar.md can be implemented as a hand-written
     recursive-descent parser with the lookahead listed in its section 6, and
  2. the example programs in examples/*.beak conform to that grammar.

It does lexing and parsing only: no type checking, no name resolution, no effect
checking, no id handling. It stops at the first error in each file. Three cheap
placement rules that are not types are also checked: `result` only inside `ens`
(E403), tables only in `given`/`expect` lines (E216) and one pattern per match
scrutinee. Delete this file once the Go parser exists.

Usage:
  python check_grammar.py FILE...        check files; exit 0 if all pass
  python check_grammar.py --tokens FILE  dump the token stream (and notes)
  python check_grammar.py --self-test    run built-in negative/positive snippets

Python 3.10, standard library only.
"""

import re
import sys

# ---------------------------------------------------------------------------
# Errors and tokens
# ---------------------------------------------------------------------------


class CheckError(Exception):
    def __init__(self, code, line, col, msg):
        super().__init__(msg)
        self.code, self.line, self.col, self.msg = code, line, col, msg


class Tok:
    __slots__ = ("kind", "text", "line", "col", "parts", "value")

    def __init__(self, kind, text, line, col, parts=None, value=None):
        self.kind, self.text, self.line, self.col = kind, text, line, col
        self.parts, self.value = parts, value

    def __repr__(self):
        return f"Tok({self.kind},{self.text!r},{self.line}:{self.col})"


# grammar.md 2.2 (the text there says 37; the list has 35, see the report)
KEYWORDS = frozenset(
    """module intent needs use type enum fn req ens result
    let var if then else match for in while break continue return
    and or not is true false
    spawn select
    example spec given expect forall""".split()
)
# grammar.md 2.4, longest match first
OPS2 = ("|>", "->", "=>", "==", "!=", "<=", ">=", "..", "!{")
OPS1 = set("+-*/%<>=|.,:?()[]{}")
OPENERS = {"(": ")", "[": "]", "{": "}", "!{": "}"}
CLOSERS = set(")]}")
CMP_OPS = ("==", "!=", "<", "<=", ">", ">=")
NUM_KINDS = ("INT", "BIG", "FLOAT", "DEC")
INT_MAX = 2**63 - 1
DEC_DIGITS = "0123456789"
HEX_DIGITS = "0123456789abcdefABCDEF"
LOWER_RE = re.compile(r"[a-z_][a-z0-9_]*\Z")
UPPER_RE = re.compile(r"[A-Z][A-Za-z0-9]*\Z")

# ---------------------------------------------------------------------------
# Lexer (grammar.md section 2)
# ---------------------------------------------------------------------------


class Lexer:
    """Turns source text into tokens. With inline=True it lexes the inside of
    a string interpolation: no line structure, no notes, no newlines."""

    def __init__(self, src, inline=False, line=1, col=1):
        self.src, self.inline = src, inline
        self.i, self.line, self.col = 0, line, col
        self.toks, self.notes, self.brackets = [], [], []
        self.indents = [0]
        self.logical_open = False  # the current logical line has a token
        self.cur_indent = 0  # indentation of the line that started it
        self.last_end = (line, col)

    def err(self, code, msg, line=None, col=None):
        raise CheckError(code, line or self.line, col or self.col, msg)

    def ch(self, k=0):
        j = self.i + k
        return self.src[j] if j < len(self.src) else ""

    def adv(self, k=1):
        for _ in range(k):
            c = self.src[self.i]
            self.i += 1
            if c == "\n":
                self.line, self.col = self.line + 1, 1
            else:
                self.col += 1

    def emit(self, kind, text, line, col, **kw):
        t = Tok(kind, text, line, col, **kw)
        self.toks.append(t)
        self.last_end = (self.line, self.col)
        return t

    # -- 2.6 lines and indentation ------------------------------------------
    def line_start(self):
        src, j = self.src, self.i
        while j < len(src) and src[j] == " ":
            j += 1
        n = j - self.i
        if j < len(src) and src[j] == "\t":
            self.err("E101", "tab character; indentation is spaces only", self.line, n + 1)
        if j >= len(src) or src[j] in "\r\n" or src.startswith("--", j):
            self.adv(n)  # blank or note-only line: no NEWLINE/INDENT/DEDENT (rule 1)
            return
        if src.startswith("|>", j) and self.logical_open:  # rule 4: continuation
            if n <= self.cur_indent or n % 2:
                self.err("E103", f"a '|>' continuation line must be indented deeper than its "
                         f"statement ({self.cur_indent} spaces), in steps of 2", self.line, n + 1)
            self.adv(n)
            return
        if self.logical_open:
            self.toks.append(Tok("NEWLINE", "", *self.last_end))
            self.logical_open = False
        if n % 2:
            self.err("E103", "indentation must be a multiple of 2 spaces", self.line, n + 1)
        top = self.indents[-1]
        if n > top:
            if n != top + 2:
                self.err("E103", f"indented {n - top} spaces deeper; a block is exactly 2 deeper",
                         self.line, n + 1)
            self.indents.append(n)
            self.toks.append(Tok("INDENT", "", self.line, n + 1))
        else:
            while n < self.indents[-1]:
                self.indents.pop()
                self.toks.append(Tok("DEDENT", "", self.line, n + 1))
            if n != self.indents[-1]:
                self.err("E103", "dedent does not return to an enclosing indentation level",
                         self.line, n + 1)
        self.cur_indent = n
        self.logical_open = True
        self.adv(n)

    def run(self):
        src = self.src
        at_start = not self.inline
        while True:
            if at_start:
                at_start = False
                if not self.brackets:  # rule 3: brackets join lines
                    self.line_start()
            if self.i >= len(src):
                break
            c = src[self.i]
            if c == " ":
                self.adv()
                continue
            if c == "\t":
                self.err("E101", "tab character outside a string")
            if c == "\r" and self.ch(1) == "\n":
                self.adv()
                continue
            if c == "\n":
                if self.inline:
                    self.err("E105", "newline inside an interpolation")
                self.adv()
                at_start = True
                continue
            if src.startswith("--", self.i):
                if self.inline:
                    self.err("E105", "'--' inside an interpolation")
                j = src.find("\n", self.i)
                j = len(src) if j < 0 else j
                self.notes.append(Tok("NOTE", src[self.i:j].rstrip("\r"), self.line, self.col))
                self.adv(j - self.i)
                continue
            if c == "#":
                self.err("E102", "'#' is not a token in canonical text (ids live in .beak/ids)")
            line, col = self.line, self.col
            if c in DEC_DIGITS:
                self.number()
            elif c == '"':
                self.string()
            elif c == "_" or (c.isascii() and c.isalpha()):
                self.word()
            elif src[self.i:self.i + 2] in OPS2:
                op = src[self.i:self.i + 2]
                self.adv(2)
                self.emit(op, op, line, col)
                if op == "!{":
                    self.brackets.append((op, line, col))
            elif c in OPS1:
                self.adv()
                self.emit(c, c, line, col)
                if c in OPENERS:
                    self.brackets.append((c, line, col))
                elif c in CLOSERS:
                    if not self.brackets:
                        self.err("E108", f"unmatched '{c}'", line, col)
                    op, bl, bc = self.brackets.pop()
                    if OPENERS[op] != c:
                        self.err("E108", f"'{c}' does not close '{op}' opened at {bl}:{bc}", line, col)
            elif c == "!":
                self.err("E107", "a lone '!' is not a token (negation is 'not'; '!=' and '!{' are)")
            elif c.isalpha():
                self.err("E107", "identifiers are ASCII")
            else:
                self.err("E107", f"unexpected character {c!r}")
        if self.brackets:
            op, bl, bc = self.brackets[-1]
            self.err("E108", f"'{op}' is never closed", bl, bc)
        if not self.inline:
            if self.logical_open:
                self.toks.append(Tok("NEWLINE", "", *self.last_end))
            while len(self.indents) > 1:
                self.indents.pop()
                self.toks.append(Tok("DEDENT", "", self.line, self.col))
        self.toks.append(Tok("EOF", "", self.line, self.col))
        return self.toks

    # -- 2.3 numbers ----------------------------------------------------------
    def digits(self, j, alphabet):
        src = self.src
        if j >= len(src) or src[j] not in alphabet:
            return None
        j += 1
        while j < len(src):
            if src[j] in alphabet:
                j += 1
            elif src[j] == "_" and j + 1 < len(src) and src[j + 1] in alphabet:
                j += 2
            elif src[j] == "_":
                self.err("E107", "'_' in a number must sit between two digits",
                         self.line, self.col + (j - self.i))
            else:
                break
        return j

    def number(self):
        src, i, line, col = self.src, self.i, self.line, self.col
        kind = "INT"
        if src.startswith("0x", i):
            j = self.digits(i + 2, HEX_DIGITS)
            if j is None:
                self.err("E107", "expected hex digits after '0x'")
            if src[j:j + 1] == "n":
                kind, j = "BIG", j + 1
        else:
            j = self.digits(i, DEC_DIGITS)
            has_exp = False
            if src[j:j + 1] == ".":
                nxt = src[j + 1:j + 2]
                if nxt and nxt in DEC_DIGITS:
                    j, kind = self.digits(j + 1, DEC_DIGITS), "FLOAT"
                elif nxt != ".":  # '1..10' is INT '..' INT
                    self.err("E107", "a number needs digits on both sides of '.' ('1.' is not a number)",
                             line, col + (j - i))
            if src[j:j + 1] in ("e", "E"):
                k = j + 1
                if src[k:k + 1] in ("+", "-"):
                    k += 1
                if src[k:k + 1] and src[k] in DEC_DIGITS:
                    j, kind, has_exp = self.digits(k, DEC_DIGITS), "FLOAT", True
            if src[j:j + 1] == "d":
                if has_exp:
                    self.err("E107", "a Dec literal cannot have an exponent", line, col + (j - i))
                kind, j = "DEC", j + 1
            elif src[j:j + 1] == "n":
                if kind != "INT":
                    self.err("E107", "only integer digits take the 'n' (Big) suffix", line, col + (j - i))
                kind, j = "BIG", j + 1
        if j < len(src) and (src[j].isalnum() or src[j] == "_"):
            self.err("E107", f"unexpected {src[j]!r} right after a number", line, col + (j - i))
        text = src[i:j]
        if kind == "INT":
            clean = text.replace("_", "")
            v = int(clean[2:], 16) if clean.startswith("0x") else int(clean, 10)
            if v > INT_MAX:
                self.err("E104", "Int literal does not fit in 64 bits; add the 'n' suffix for Big",
                         line, col)
        self.adv(j - i)
        self.emit(kind, text, line, col)

    # -- 2.1 identifiers, keywords, raw strings -------------------------------
    def word(self):
        src, i, line, col = self.src, self.i, self.line, self.col
        j = i
        while j < len(src) and src[j].isascii() and (src[j].isalnum() or src[j] == "_"):
            j += 1
        w = src[i:j]
        if w == "r" and src[j:j + 1] == '"':
            return self.raw()
        if j < len(src) and not src[j].isascii() and src[j].isalpha():
            self.err("E107", "identifiers are ASCII", line, col + (j - i))
        if w == "_":
            kind = "WILD"
        elif LOWER_RE.match(w):
            kind = w if w in KEYWORDS else "LOWER"
        elif UPPER_RE.match(w):
            kind = "UPPER"
        else:
            self.err("E107", f"bad name {w!r}: value names are a-z 0-9 _, type and case names "
                     "start with A-Z and have no '_'", line, col)
        self.adv(j - i)
        self.emit(kind, w, line, col)

    def raw(self):
        src, i, line, col = self.src, self.i, self.line, self.col
        if src.startswith('r"""', i):
            end = src.find('"""', i + 4)
            if end < 0:
                self.err("E105", "unterminated r\"\"\" string")
            body = src[i + 4:end]
            self.adv(end + 3 - i)
            self.emit("RAW_BLOCK", src[i:end + 3], line, col, value=raw_block_value(body))
            return
        j = i + 2
        while j < len(src) and src[j] not in '"\n':
            j += 1
        if j >= len(src) or src[j] == "\n":
            self.err("E105", "unterminated r\"...\" string (raw strings are one line and cannot hold '\"')")
        self.adv(j + 1 - i)
        self.emit("RAW", src[i:j + 1], line, col, value=src[i + 2:j])

    # -- 2.3 plain strings with interpolation ---------------------------------
    def string(self):
        src, line, col, start = self.src, self.line, self.col, self.i
        if self.inline:
            self.err("E105", "a string literal cannot appear inside an interpolation")
        self.adv()
        parts, buf = [], []
        while True:
            if self.i >= len(src) or src[self.i] == "\n":
                self.err("E105", "unterminated string (plain strings are one line)", line, col)
            c = src[self.i]
            if c == '"':
                self.adv()
                break
            if c == "\\":
                e = self.ch(1)
                if e in ('"', "\\", "n", "t", "r", "0"):
                    buf.append({"n": "\n", "t": "\t", "r": "\r", "0": "\0"}.get(e, e))
                    self.adv(2)
                    continue
                m = re.compile(r"u\{([0-9a-fA-F]+)\}").match(src, self.i + 1)
                if e == "u" and m:
                    buf.append(chr(min(int(m.group(1), 16), 0x10FFFF)))
                    self.adv(m.end() - self.i)
                    continue
                self.err("E105", f"bad escape '\\{e}'")
            if c == "{":
                if self.ch(1) == "{":
                    buf.append("{")
                    self.adv(2)
                    continue
                if buf:
                    parts.append(("text", "".join(buf)))
                    buf = []
                self.adv()
                il, ic, j, depth = self.line, self.col, self.i, 1
                while True:
                    if j >= len(src) or src[j] == "\n":
                        self.err("E105", "unterminated interpolation '{...}'", il, ic - 1)
                    if src[j] == '"':
                        self.err("E105", "a string literal cannot appear inside an interpolation "
                                 "(or the '{' is not closed)", il, ic + (j - self.i))
                    if src[j] == "{":
                        depth += 1
                    elif src[j] == "}":
                        depth -= 1
                        if depth == 0:
                            break
                    j += 1
                text = src[self.i:j]
                if not text.strip():
                    self.err("E105", "empty interpolation '{}'", il, ic - 1)
                parts.append(("interp", text, il, ic))
                self.adv(j + 1 - self.i)
                continue
            if c == "}":
                if self.ch(1) == "}":
                    buf.append("}")
                    self.adv(2)
                    continue
                self.err("E105", "unescaped '}' in a string (write '}}')")
            buf.append(c)
            self.adv()
        if buf:
            parts.append(("text", "".join(buf)))
        self.emit("STRING", src[start:self.i], line, col, parts=parts)


def raw_block_value(body):
    """The r\"\"\" dedent rule of grammar.md 2.3 (for the token dump only)."""
    if body.startswith("\r\n"):
        body = body[2:]
    elif body.startswith("\n"):
        body = body[1:]
    lines = body.split("\n")
    if len(lines) > 1 and lines[-1].strip(" ") == "":
        prefix = lines[-1]
        lines = [ln[len(prefix):] if ln.startswith(prefix) else ln for ln in lines[:-1]]
    return "\n".join(ln.rstrip("\r") for ln in lines)


def lex(src):
    if src.startswith("\ufeff"):
        raise CheckError("E107", 1, 1, "byte-order mark at the start of the file")
    lx = Lexer(src)
    return lx.run(), lx.notes


# ---------------------------------------------------------------------------
# Parser (grammar.md sections 3 and 4)
# ---------------------------------------------------------------------------

KIND_DESC = {"NEWLINE": "end of line", "INDENT": "an indented block", "DEDENT": "end of block",
             "EOF": "end of file", "LOWER": "a lower-case name", "UPPER": "an upper-case name",
             "WILD": "'_'", "STRING": "a string", "INT": "an Int literal"}


def desc(t):
    if t.kind in ("NEWLINE", "INDENT", "DEDENT", "EOF"):
        return KIND_DESC[t.kind]
    if t.kind in ("LOWER", "UPPER", "INT", "BIG", "FLOAT", "DEC", "STRING", "RAW", "RAW_BLOCK", "WILD"):
        return f"{t.kind} {t.text[:30]!r}"
    return f"'{t.text}'"


class Parser:
    """Recursive descent. Expression methods return a tiny 'kind' string
    ('name', 'call', 'other') so the parser can do its after-the-fact checks
    (assignment target, spawn of a call) without building a full AST."""

    def __init__(self, toks, in_ens=False):
        self.t, self.p = toks, 0
        self.line_ended = False  # a line-ending expression already consumed the line (4.3)
        self.table_ok = False  # inside a given/expect line (4.9, E216)
        self.in_ens = in_ens  # 'result' allowed (E403)

    # -- helpers ---------------------------------------------------------------
    @property
    def tok(self):
        return self.t[self.p]

    def la(self, k):
        return self.t[min(self.p + k, len(self.t) - 1)]

    def at(self, *kinds):
        return self.t[self.p].kind in kinds

    def at_word(self, word):
        return self.tok.kind == "LOWER" and self.tok.text == word

    def adv(self):
        t = self.t[self.p]
        if t.kind != "EOF":
            self.p += 1
        return t

    def fail(self, msg, t=None, code="E107"):
        t = t or self.tok
        raise CheckError(code, t.line, t.col, msg)

    def expect(self, kind, what=None):
        if self.tok.kind != kind:
            self.fail(f"expected {what or KIND_DESC.get(kind, repr(kind))}, got {desc(self.tok)}")
        return self.adv()

    def end_line(self):
        if self.line_ended:  # 4.3: the NEWLINE was consumed by the block that ended the line
            self.line_ended = False
            return
        if not self.at("NEWLINE"):
            self.fail(f"expected end of line, got {desc(self.tok)}")
        self.adv()

    def no_interp(self, t, where):
        if t.parts and any(p[0] == "interp" for p in t.parts):
            self.fail(f"{where} cannot interpolate", t, code="E105")

    # -- 3. file -----------------------------------------------------------------
    def parse_file(self):
        self.expect("module", "'module'")
        self.expect("LOWER", "the module name")
        self.expect("NEWLINE")
        self.expect("INDENT", "an indented 'intent' line")
        self.intent_line()
        if self.at("needs"):
            self.adv()
            if self.at_word("none"):
                self.adv()
            else:
                self.effect()
                while self.at(","):
                    self.adv()
                    self.effect()
            self.expect("NEWLINE")
        self.expect("DEDENT", "end of the module header")
        while self.at("use"):
            self.adv()
            self.expect("LOWER", "a module name")
            self.expect("NEWLINE")
        while not self.at("EOF"):
            self.top_def()

    def intent_line(self):
        self.expect("intent", "'intent'")
        s = self.expect("STRING", "a plain string")
        self.no_interp(s, "an intent string")
        self.expect("NEWLINE")

    def effect(self):
        self.expect("LOWER", "an effect name")
        if self.at("."):
            self.adv()
            self.expect("LOWER", "an effect name")

    def effects(self):
        self.expect("!{")
        self.effect()
        while self.at(","):
            self.adv()
            self.effect()
        self.expect("}", "'}'")

    def top_def(self):
        k = self.tok.kind
        if k == "type":
            self.type_def()
        elif k == "enum":
            self.enum_def()
        elif k == "fn":
            self.fn_def()
        elif k == "example":
            self.example_def()
        elif k == "spec":
            self.spec_def()
        else:
            self.fail(f"expected a top-level definition (type, enum, fn, example, spec), got {desc(self.tok)}")

    # -- 4.1 types ----------------------------------------------------------------
    def close_angle(self):
        if self.at(">"):
            self.adv()
        elif self.at(">="):  # 2.4: split '>=' into '>' and '='
            t = self.tok
            self.t[self.p] = Tok("=", "=", t.line, t.col + 1)
        else:
            self.fail(f"expected '>', got {desc(self.tok)}")

    def type_params(self):
        self.expect("<")
        self.expect("UPPER", "a type parameter")
        while self.at(","):
            self.adv()
            self.expect("UPPER", "a type parameter")
        self.close_angle()

    def type_def(self):
        self.adv()
        self.expect("UPPER", "a type name")
        if self.at("<"):
            self.type_params()
        if self.at("="):
            self.adv()
            self.parse_type()
            self.expect("NEWLINE")
        elif self.at("NEWLINE"):
            self.adv()
            self.expect("INDENT", "indented record fields")
            while True:
                self.expect("LOWER", "a field name")
                self.expect(":", "':'")
                self.parse_type()
                self.expect("NEWLINE")
                if self.at("DEDENT"):
                    break
            self.adv()
        else:
            self.fail(f"expected '=' or end of line after the type name, got {desc(self.tok)}")

    def enum_def(self):
        self.adv()
        self.expect("UPPER", "an enum name")
        if self.at("<"):
            self.type_params()
        if self.at("="):
            self.adv()
            self.case_def()
            while self.at("|"):
                self.adv()
                self.case_def()
            self.expect("NEWLINE")
        elif self.at("NEWLINE"):
            self.adv()
            self.expect("INDENT", "indented '|' cases")
            while True:
                self.expect("|", "'|' starting a case")
                self.case_def()
                self.expect("NEWLINE")
                if self.at("DEDENT"):
                    break
            self.adv()
        else:
            self.fail(f"expected '=' or end of line after the enum name, got {desc(self.tok)}")

    def case_def(self):
        self.expect("UPPER", "a case name")
        if self.at("("):
            self.adv()
            while True:
                self.expect("LOWER", "a field name")
                self.expect(":", "':'")
                self.parse_type()
                if not self.at(","):
                    break
                self.adv()
            self.expect(")", "')'")

    def parse_type(self):
        t = self.tok
        if self.at("("):  # parenthesized type: fn f()->(Fn(Int)->Int)!{db}
            self.adv()
            self.parse_type()
            self.expect(")", "')' closing a parenthesized type")
            return
        if t.kind == "UPPER" and t.text == "Fn":
            self.adv()
            self.expect("(", "'(' after Fn")
            if not self.at(")"):
                self.parse_type()
                while self.at(","):
                    self.adv()
                    self.parse_type()
            self.expect(")", "')'")
            self.expect("->", "'->' in a function type")
            self.parse_type()
            if self.at("!{"):  # greedy: binds to the innermost Fn type (see report)
                self.effects()
            return
        if self.at("LOWER"):
            self.adv()
            self.expect(".", "'.' in a qualified type name")
        self.expect("UPPER", "a type")
        if self.at("<"):
            self.adv()
            self.parse_type()
            while self.at(","):
                self.adv()
                self.parse_type()
            self.close_angle()
        if self.at("{"):
            self.refinement()

    def refinement(self):
        self.expect("{")
        self.pred()
        while self.at(","):
            self.adv()
            self.pred()
        self.expect("}", "'}' closing the refinement")

    def pred(self):
        if self.at(*CMP_OPS):
            self.adv()
            self.literal("a literal")
            return
        if self.at_word("len"):
            self.adv()
            if self.at(*CMP_OPS):
                self.adv()
                self.expect("INT", "an Int after the comparison")
            else:
                self.expect("INT", "a comparison or an Int range after 'len'")
                self.expect("..", "'..'")
                self.expect("INT")
            return
        if self.at_word("re"):
            self.adv()
            if self.at("RAW"):
                self.adv()
            else:
                s = self.expect("STRING", "a string after 're'")
                self.no_interp(s, "a 're' pattern")
            return
        self.literal("a refinement predicate (comparison, range, len or re)")
        self.expect("..", "'..' in a range predicate")
        self.literal("a literal")

    def literal(self, what):
        if self.at("-"):
            self.adv()
            if not self.at(*NUM_KINDS):
                self.fail(f"expected a number after '-', got {desc(self.tok)}")
            self.adv()
            return
        if self.at(*NUM_KINDS, "RAW", "true", "false"):
            self.adv()
            return
        if self.at("STRING"):
            self.no_interp(self.adv(), "a literal here")
            return
        self.fail(f"expected {what}, got {desc(self.tok)}")

    # -- 4.2 functions ---------------------------------------------------------
    def param(self):
        self.expect("LOWER", "a parameter name")
        self.expect(":", "':' and a type")
        self.parse_type()

    def fn_def(self):
        self.adv()
        self.expect("LOWER", "a function name")
        if self.at("<"):
            self.type_params()
        self.expect("(", "'('")
        if not self.at(")"):
            self.param()
            while self.at(","):
                self.adv()
                self.param()
        self.expect(")", "')'")
        if self.at("->"):
            self.adv()
            self.parse_type()
        if self.at("!{"):
            self.effects()
        self.expect("NEWLINE")
        self.expect("INDENT", "an indented function body")
        if self.at("intent"):
            self.intent_line()
        while self.at("req"):
            self.adv()
            self.parse_expr()
            self.end_line()
        while self.at("ens"):
            self.adv()
            self.in_ens = True
            self.parse_expr()
            self.in_ens = False
            self.end_line()
        self.stmt()
        while not self.at("DEDENT"):
            self.stmt()
        self.adv()

    # -- 4.3 statements ----------------------------------------------------------
    def binder(self):
        if self.at("LOWER", "WILD"):
            return self.adv()
        self.fail(f"expected a name or '_', got {desc(self.tok)}")

    def block(self):
        self.expect("NEWLINE")
        self.expect("INDENT", "an indented block")
        self.stmt()
        while not self.at("DEDENT"):
            self.stmt()
        self.adv()
        self.line_ended = False

    def stmt(self):
        self.line_ended = False
        k = self.tok.kind
        if k in ("let", "var"):
            self.adv()
            if k == "let":
                self.binder()
            else:
                self.expect("LOWER", "a variable name")
            if self.at(":"):
                self.adv()
                self.parse_type()
            self.expect("=", "'='")
            self.expr_line()
            self.end_line()
        elif k == "for":
            self.adv()
            self.binder()
            if self.at(","):
                self.adv()
                self.binder()
            self.expect("in", "'in'")
            self.parse_expr()
            self.block()
        elif k == "while":
            self.adv()
            self.parse_expr()
            self.block()
        elif k == "select":
            self.select_stmt()
        elif k in ("break", "continue"):
            self.adv()
            self.expect("NEWLINE")
        elif k == "return":
            self.adv()
            if not self.at("NEWLINE"):
                self.expr_line()
            self.end_line()
        else:  # assign_or_expr; 'if' and 'match' statements come through here too
            first = self.tok
            kind = self.expr_line(stmt_level=True)
            if self.at("=") and not self.line_ended:
                if kind != "name":
                    self.fail("the left side of '=' must be a plain variable name", first)
                self.adv()
                self.expr_line()
            self.end_line()

    def expr_line(self, stmt_level=False):
        if self.at("if"):
            return self.if_expr(line=True, stmt_level=stmt_level)
        if self.at("match"):
            return self.match_expr(line=True)
        return self.parse_expr()

    # -- 4.4 if and match --------------------------------------------------------
    def if_expr(self, line, stmt_level=False):
        self.adv()
        self.parse_expr()
        if self.at("then"):
            self.adv()
            self.parse_expr()
            self.expect("else", "'else' (an inline if needs both branches)")
            self.parse_expr()
            return "other"
        if not line:
            self.fail("expected 'then': a block 'if' must start a statement or be the whole right "
                      "side of let/var/=/return/given/expect")
        self.block()
        while self.at("else"):
            self.adv()
            if self.at("if"):
                self.adv()
                self.parse_expr()
                self.block()
                continue
            self.block()
            self.line_ended = True
            return "other"
        if not stmt_level:
            self.fail("an 'if' used as a value needs an 'else' block")
        self.line_ended = True
        return "other"

    def match_expr(self, line):
        self.adv()
        self.parse_expr()
        n = 1
        while self.at(","):
            self.adv()
            self.parse_expr()
            n += 1
        if self.at("|"):  # inline arms
            while self.at("|") and not self.line_ended:
                self.adv()
                self.patterns(n)
                if self.at("if"):
                    self.adv()
                    self.parse_expr()
                self.expect("->", "'->'")
                self.parse_expr()
            return "other"
        if not self.at("NEWLINE"):
            self.fail(f"expected '|' (inline arms) or end of line (block arms) after the match "
                      f"scrutinee, got {desc(self.tok)}")
        if not line:
            self.fail("a block 'match' must start a statement or be the whole right side of "
                      "let/var/=/return/given/expect (E109 if inside brackets)", code="E109")
        self.adv()
        self.expect("INDENT", "indented match arms")
        while True:
            self.patterns(n)
            if self.at("if"):
                self.adv()
                self.parse_expr()
            self.expect("->", "'->'")
            if self.at("NEWLINE"):
                self.block()
            else:
                self.expr_line()
                self.end_line()
            if self.at("DEDENT"):
                break
        self.adv()
        self.line_ended = True
        return "other"

    def patterns(self, n):
        first = self.tok
        self.pattern()
        got = 1
        while self.at(","):
            self.adv()
            self.pattern()
            got += 1
        if got != n:
            self.fail(f"{got} pattern(s) for {n} scrutinee(s)", first)

    def pattern(self):
        if self.at("WILD", "LOWER"):
            self.adv()
            return
        if self.at("UPPER"):
            self.adv()
            if self.at("."):
                self.adv()
                self.expect("UPPER", "a case name")
            if self.at("("):
                self.adv()
                self.pattern()
                while self.at(","):
                    self.adv()
                    self.pattern()
                self.expect(")", "')'")
            return
        self.literal("a pattern")

    # -- 4.6 select --------------------------------------------------------------
    def select_stmt(self):
        self.adv()
        self.expect("NEWLINE")
        self.expect("INDENT", "indented select arms")
        while True:
            if self.at("else"):
                self.adv()
            else:
                self.binder()
                self.expect("=", "'=' in a select arm")
                if not self.at_word("recv"):
                    self.fail(f"expected 'recv' in a select arm, got {desc(self.tok)}")
                self.adv()
                self.expect("(", "'('")
                self.parse_expr()
                self.expect(")", "')'")
            self.expect("->", "'->'")
            if self.at("NEWLINE"):
                self.block()
            else:
                self.expr_line()
                self.end_line()
            if self.at("DEDENT"):
                break
        self.adv()

    # -- 4.5 expressions ---------------------------------------------------------
    def lambda_ahead(self):
        """Section 6 items 1 and 2: decide whether a lambda starts here."""
        if self.at("LOWER", "WILD") and self.la(1).kind == "=>":
            return True
        if self.at("("):
            a, b = self.la(1).kind, self.la(2).kind
            if a == ")" and b == "=>":
                return True
            if a in ("LOWER", "WILD") and b == ",":
                return True
            if a in ("LOWER", "WILD") and b == ")" and self.la(3).kind == "=>":
                return True
        return False

    def parse_expr(self):
        k = self.tok.kind
        if k == "if":
            return self.if_expr(line=False)
        if k == "match":
            return self.match_expr(line=False)
        if k == "spawn":
            self.adv()
            if self.postfix() != "call":
                self.fail("'spawn' must be followed by a call")
            return "other"
        if self.lambda_ahead():
            if self.at("("):
                self.adv()
                if not self.at(")"):
                    self.binder()
                    while self.at(","):
                        self.adv()
                        self.binder()
                self.expect(")", "')'")
            else:
                self.adv()
            self.expect("=>", "'=>'")
            self.parse_expr()
            return "other"
        return self.or_expr()

    def or_expr(self):
        kind = self.and_expr()
        while self.at("or") and not self.line_ended:
            self.adv()
            self.and_expr()
            kind = "other"
        return kind

    def and_expr(self):
        kind = self.not_expr()
        while self.at("and") and not self.line_ended:
            self.adv()
            self.not_expr()
            kind = "other"
        return kind

    def not_expr(self):
        if self.at("not"):
            self.adv()
            self.not_expr()
            return "other"
        return self.cmp_expr()

    def cmp_expr(self):
        kind = self.pipe_expr()
        if self.line_ended:
            return kind
        if self.at(*CMP_OPS, "in"):
            self.adv()
            self.pipe_expr()
            kind = "other"
        elif self.at("is"):
            self.adv()
            self.expect("UPPER", "a case name after 'is'")
            if self.at("."):
                self.adv()
                self.expect("UPPER", "a case name")
            kind = "other"
        else:
            return kind
        if not self.line_ended and self.at(*CMP_OPS, "in", "is"):
            self.fail("comparisons do not chain (write 'a<b and b<c')", code="E106")
        return kind

    def pipe_expr(self):
        kind = self.add_expr()
        while self.at("|>") and not self.line_ended:
            self.adv()
            self.expect("LOWER", "a function name after '|>'")
            if self.at("."):
                self.adv()
                self.expect("LOWER", "a function name")
            if self.at("("):
                self.adv()
                if not self.at(")"):
                    self.args()
                self.expect(")", "')'")
            if self.at("?"):  # a|>f? is f(a)?
                self.adv()
            kind = "other"
        return kind

    def add_expr(self):
        kind = self.mul_expr()
        while self.at("+", "-") and not self.line_ended:
            self.adv()
            self.mul_expr()
            kind = "other"
        return kind

    def mul_expr(self):
        kind = self.unary()
        while self.at("*", "/", "%") and not self.line_ended:
            self.adv()
            self.unary()
            kind = "other"
        return kind

    def unary(self):
        if self.at("-"):
            self.adv()
            self.unary()
            return "other"
        return self.postfix()

    def postfix(self):
        kind = self.primary()
        while not self.line_ended:
            if self.at("("):
                self.adv()
                if not self.at(")"):
                    self.args()
                self.expect(")", "')'")
                kind = "call"
            elif self.at("."):
                self.adv()
                if self.at("UPPER"):  # orders.Event{...}, orders.Status.Open (module checked later)
                    head = self.tok
                    self.adv()
                    kind = self.upper_tail(head)
                    continue
                self.expect("LOWER", "a field name after '.'")
                kind = "other"
            elif self.at("?"):
                self.adv()
                kind = "other"
            else:
                break
        return kind

    def args(self):
        self.parse_expr()
        while self.at(",") and not self.line_ended:
            self.adv()
            self.parse_expr()

    def primary(self):
        t = self.tok
        k = t.kind
        if k == "LOWER":
            self.adv()
            return "name"
        if k in NUM_KINDS or k in ("RAW", "RAW_BLOCK", "true", "false"):
            self.adv()
            return "other"
        if k == "STRING":
            self.adv()
            self.check_interps(t)
            return "other"
        if k == "result":
            if not self.in_ens:
                self.fail("'result' is only allowed inside 'ens'", code="E403")
            self.adv()
            return "other"
        if k == "(":
            self.adv()
            if self.at(")"):
                self.adv()
                return "other"
            self.parse_expr()
            self.expect(")", "')'")
            return "other"
        if k == "[":
            self.adv()
            if not self.at("]"):
                self.args()
            self.expect("]", "']'")
            return "other"
        if k == "{":
            self.adv()
            if not self.at("}"):
                while True:
                    self.parse_expr()
                    self.expect(":", "':' in a map entry")
                    self.parse_expr()
                    if not self.at(","):
                        break
                    self.adv()
            self.expect("}", "'}'")
            return "other"
        if k == ".":
            self.adv()
            self.expect("LOWER", "a field name after '.'")
            while self.at("."):
                self.adv()
                self.expect("LOWER", "a field name")
            return "other"
        if k == "UPPER":
            self.adv()
            return self.upper_tail(t)
        self.fail(f"expected an expression, got {desc(t)}")

    def upper_tail(self, head):
        if self.at("{"):  # record literal
            self.adv()
            if not self.at("}"):
                while True:
                    self.expect("LOWER", "a field name")
                    if self.at(":"):
                        self.adv()
                        self.parse_expr()
                    if not self.at(","):
                        break
                    self.adv()
            self.expect("}", "'}'")
            return "other"
        if self.at("["):  # table (4.9)
            if not self.table_ok:
                self.fail("tables are allowed only in given and expect lines", head, code="E216")
            self.adv()
            self.expect("LOWER", "a field name in the table header")
            while self.at(","):
                self.adv()
                self.expect("LOWER", "a field name")
            self.expect("]", "']'")
            if not self.at("NEWLINE"):
                self.fail(f"a table header must end its line (got {desc(self.tok)})", code="E109")
            self.adv()
            self.expect("INDENT", "indented table rows")
            while True:
                self.line_ended = False
                self.args()
                self.end_line()
                if self.at("DEDENT"):
                    break
            self.adv()
            self.line_ended = True
            return "other"
        if self.at("("):  # case with payload
            self.adv()
            self.args()
            self.expect(")", "')'")
            return "other"
        if self.at("."):
            if self.la(1).kind == "UPPER":
                self.adv()
                self.adv()
                if self.at("("):
                    self.adv()
                    self.args()
                    self.expect(")", "')'")
                return "other"
            if self.la(1).kind == "LOWER" and self.la(1).text == "all":
                self.adv()
                self.adv()
                return "other"
            self.adv()
            self.fail(f"expected a case name or 'all' after '{head.text}.', got {desc(self.tok)}")
        return "other"  # bare case

    def check_interps(self, t):
        for part in t.parts or ():
            if part[0] != "interp":
                continue
            _, text, line, col = part
            toks = Lexer(text, inline=True, line=line, col=col).run()
            sub = Parser(toks, in_ens=self.in_ens)
            sub.parse_expr()
            if not sub.at("EOF"):
                sub.fail(f"unexpected {desc(sub.tok)} in an interpolation", code="E105")

    # -- 4.7 examples and specs -------------------------------------------------
    def given_line(self):
        self.adv()
        self.expect("LOWER", "a name after 'given'")
        if self.at(":"):
            self.adv()
            self.parse_type()
        self.expect("=", "'='")
        self.table_ok = True
        self.expr_line()
        self.table_ok = False
        self.end_line()

    def expect_line(self):
        self.adv()
        self.table_ok = True
        self.expr_line()
        self.table_ok = False
        self.end_line()

    def example_def(self):
        self.adv()
        self.check_interps(self.expect("STRING", "the example's name as a string"))
        self.expect("NEWLINE")
        self.expect("INDENT", "indented given/expect lines")
        seen_expect = False
        while not self.at("DEDENT"):
            self.line_ended = False
            if self.at("given"):
                self.given_line()
            elif self.at("expect"):
                self.expect_line()
                seen_expect = True
            else:
                self.fail(f"expected 'given' or 'expect', got {desc(self.tok)}")
        if not seen_expect:
            self.fail("an example needs at least one 'expect' line")
        self.adv()

    def spec_def(self):
        self.adv()
        self.check_interps(self.expect("STRING", "the spec's name as a string"))
        self.expect("NEWLINE")
        self.expect("INDENT", "an indented 'forall' line")
        self.expect("forall", "'forall'")
        self.param()
        while self.at(","):
            self.adv()
            self.param()
        self.expect("NEWLINE")
        while self.at("given"):
            self.line_ended = False
            self.given_line()
        if not self.at("expect"):
            self.fail(f"expected 'expect' (a spec has given lines, then expect lines), got {desc(self.tok)}")
        while self.at("expect"):
            self.line_ended = False
            self.expect_line()
        self.expect("DEDENT", "end of the spec (only 'expect' lines may follow the first 'expect')")


# ---------------------------------------------------------------------------
# Driver
# ---------------------------------------------------------------------------


def check_source(src):
    toks, _ = lex(src)
    Parser(toks).parse_file()


def check_file(path):
    try:
        with open(path, "rb") as f:
            data = f.read()
        try:
            src = data.decode("utf-8")
        except UnicodeDecodeError as e:
            raise CheckError("E107", 1, 1, f"file is not valid UTF-8 ({e.reason})")
        check_source(src)
    except CheckError as e:
        print(f"{path}:{e.line}:{e.col}: {e.code} {e.msg}")
        return False
    print(f"ok {path}")
    return True


def dump_tokens(path):
    with open(path, encoding="utf-8") as f:
        src = f.read()
    try:
        toks, notes = lex(src)
    except CheckError as e:
        print(f"{path}:{e.line}:{e.col}: {e.code} {e.msg}")
        return False
    merged = sorted(toks + notes, key=lambda t: (t.line, t.col, t.kind != "NOTE"))
    for t in merged:
        extra = ""
        if t.parts:
            extra = "  parts=" + repr([p[:2] for p in t.parts])
        if t.value is not None:
            extra = f"  value={t.value!r}"
        print(f"{t.line:4}:{t.col:<3} {t.kind:9} {t.text!r}{extra}")
    return True


HEAD = 'module t\n  intent "self test"\n\n'

# (name, source, expectation) where expectation is an error code that must be
# reported, "error" for any error, "ok" for must-parse, or None for "either
# outcome is acceptable".
SELF_TESTS = [
    # --- negatives ---------------------------------------------------------
    ("id marker #k3 in canonical text",
     HEAD + "fn f()->Int #k3\n  1\n", "E102"),
    ("tab indentation",
     HEAD + "fn f()->Int\n\t1\n", "E101"),
    ("3-space indentation",
     HEAD + "fn f()->Int\n   1\n", "E103"),
    ("block indented 4 deeper",
     HEAD + "fn f()->Int\n    1\n", "E103"),
    ("chained comparison a<b<c",
     HEAD + "fn f(a:Int,b:Int,c:Int)->Bool\n  a<b<c\n", "E106"),
    ("chained a==b==c",
     HEAD + "fn f(a:Int,b:Int,c:Int)->Bool\n  a==b==c\n", "E106"),
    ("lone '!' as negation",
     HEAD + "fn f(a:Bool)->Bool\n  !a\n", "E107"),
    ("float '1.' without fraction digits",
     HEAD + "fn f()->Float\n  1.\n", "E107"),
    ("float '.5' without integer digits",
     HEAD + "fn f()->Float\n  .5\n", "E107"),
    ("double underscore 1__000",
     HEAD + "fn f()->Int\n  1__000\n", "E107"),
    ("Int literal over 64 bits",
     HEAD + "fn f()->Int\n  9223372036854775808\n", "E104"),
    ("'a+--b': the note eats the rest, the line is incomplete",
     HEAD + "fn f(a:Int,b:Int)->Int\n  a+--b\n", "E107"),
    ("multi-line match inside parentheses",
     HEAD + "fn f(x:Opt<Int>)->Int\n  g(match x\n    Some(v)->v\n    None->0)\n", "error"),
    ("table not at the end of its line",
     HEAD + "type Row\n  a:Int\n\nexample \"t\"\n  expect Row[a]==x\n    1\n", "E109"),
    ("table outside given/expect",
     HEAD + "type Row\n  a:Int\n\nfn f()->List<Row>\n  Row[a]\n    1\n", "E216"),
    ("explicit type arguments json.decode<List<Int>>(s)",
     HEAD + "fn f(s:Str)->Int\n  let x=json.decode<List<Int>>(s)\n  0\n", "E106"),
    ("req used as a parameter name",
     HEAD + "fn f(req:Int)->Int\n  req\n", "E107"),
    ("block if as a value without else",
     HEAD + "fn f(c:Bool)->Int\n  let x=if c\n    1\n  x\n", "E107"),
    ("unescaped '}' in a string",
     HEAD + "fn f()->Str\n  \"a}b\"\n", "E105"),
    ("string literal inside an interpolation",
     HEAD + "fn f()->Str\n  \"a{g(\"x\")}b\"\n", "E105"),
    ("interpolation in an intent string",
     'module t\n  intent "x {y}"\n\nfn f()->Int\n  1\n', "E105"),
    ("'|>' continuation not deeper than its statement",
     HEAD + "fn f(xs:List<Int>)->Int\n  xs\n  |>sum\n", "E103"),
    ("or-pattern in a block arm",
     HEAD + "fn f(x:Opt<Int>)->Int\n  match x\n    Some(_)|None->0\n", "E107"),
    ("record pattern",
     HEAD + "fn f(x:P)->Int\n  match x\n    P{a}->a\n", "E107"),
    ("assignment to a field",
     HEAD + "fn f(p:P)\n  p.a=1\n", "E107"),
    ("record syntax inside a refinement",
     HEAD + "fn f(x:Int{a:1})->Int\n  x\n", "E107"),
    ("result outside ens",
     HEAD + "fn f()->Int\n  result\n", "E403"),
    ("unclosed bracket",
     HEAD + "fn f()->Int\n  g(1\n", "E108"),
    ("spawn of a non-call",
     HEAD + "fn f(t:Int)!{task}\n  let x=spawn t\n  wait(x)\n", "E107"),
    ("arithmetic after a pipe target (|> binds looser than +)",
     HEAD + "fn f(xs:List<Int>)->Int\n  xs|>len+1\n", "E107"),
    # --- either way ---------------------------------------------------------
    ("'a--b' (note starts at --; 'a' alone parses)",
     HEAD + "fn f(a:Int,b:Int)->Int\n  a--b\n", None),
    # --- positives ----------------------------------------------------------
    ("'>=' split after type arguments and type params",
     HEAD + "type Box<T>=List<T>\n\nenum Two<T>=One(v:T)|Zero\n\nfn f()->Map<Str,Int>\n"
     "  let m:Map<Str,Int>={}\n  let n:List<List<Int>>=[]\n  m\n", "ok"),
    ("numbers",
     HEAD + "fn f()->Int\n  let a=[0x1F,0x1Fd,1_000,0]\n  let b=[0xFFn,123n]\n"
     "  let c=[12.50d,5d]\n  let d=[1e3,2.5e-3,1.5,1E+2]\n  let r=range(1,10)\n  a\n", "ok"),
    ("strings, escapes, interpolation, raw",
     HEAD + "fn f(xs:List<Int>)->Str\n  let s=\"a{{b}}c{len(xs)+1}\\n\\u{1F600}\\\"\"\n"
     "  let r=r\"[a-z]+{x}\\d\"\n  let j=r\"\"\"\n    {\"a\":1}\n    \"\"\"\n  s\n", "ok"),
    ("refinements and function types",
     HEAD + "type Name=Str{len 1..64,re r\"[a-z]+\"}\n\ntype Temp=Float{-40.0..60.0,!=0.0}\n\n"
     "fn ap(g:Fn(Int)->Int!{db.read},x:Int{>=-5})->Int!{db.read}\n  g(x)\n", "ok"),
    ("parenthesized Fn return type with own effects", HEAD + "fn mk()->(Fn(Int)->Int)!{db}\n  x=>x\n", "ok"),
    ("pipe stage with ?", HEAD + "fn f(xs:List<Int>)->Opt<Int>\n  let a=xs|>first?\n  Some(a)\n", "ok"),
    ("qualified record and case from a module", HEAD + "use orders\nfn f()->orders.Event\n  let s=orders.Status.Open\n  orders.Event{id:1,status:s}\n", "ok"),
    ("module needs, use, enum block form",
     'module t\n  intent "x"\n  needs db.read,http,task\nuse other\n\n'
     "enum Signal\n  |Success(code:Int{0..255})\n  |Failure\n\nfn f()->Signal\n  Signal.Success(1)\n", "ok"),
    ("lambdas",
     HEAD + "fn f(xs:List<Int>)->Int\n  let a=(x)=>x+1\n  let b=()=>1\n  let c=(p,_)=>p\n"
     "  let d=_=>0\n  let e=x=>if x>0 then x else - -x\n  let g=(xs)\n  a(1)\n", "ok"),
    ("statements: while, for k,v, break, continue, return, assignment",
     HEAD + "fn f(m:Map<Str,Int>)->Int\n  var i=0\n  while i<10\n    i=i+1\n    if i==3\n"
     "      continue\n    else if i==8\n      break\n    else\n      log(i)\n  for k,v in m\n"
     "    let _=g(k,v)\n  if i>100\n    return 0\n  i\n", "ok"),
    ("match: block, guards, nested block arm, inline, multiple scrutinees",
     HEAD + "fn f(a:Int,b:Opt<Int>)->Int\n  let q=match a|1->\"one\"|_->\"many\"\n"
     "  let r=match a,b\n    1,_->x?\n    -1,Some(v) if v>0->\n      let y=v\n      y\n"
     "    _,_->match b|Some(v)->v|None->0\n  let s=match b\n    Some(v)->match a\n"
     "      0->v\n      _->a\n    None->0\n  r\n", "ok"),
    ("operators: is, in, not, and, or, pipes, continuation, ?",
     HEAD + "fn f(st:Signal,a:Int,b:List<Int>,xs:List<Int>)->Int\n"
     "  let ok=st is Signal.Success and not a in b or a>=0\n  let s=Step.all|>len\n"
     "  let t=a+1|>double==4\n  let u=(xs|>first)?\n  xs\n    |>map(x=>x*2)\n"
     "    -- a note between continuation lines\n    |>filter(x=>x%3!=0)\n    |>sum\n", "ok"),
    ("tasks: spawn, select with else, return without value",
     HEAD + "fn h(ch:Chan<Int>,stop:Chan<Unit>)!{task}\n  select\n    v=recv(ch)->log(v)\n"
     "    _=recv(stop)->\n      return\n    else->()\n  let t=spawn worker.run(ch)\n  wait(t)\n", "ok"),
    ("examples and specs with tables",
     HEAD + "type Pair\n  a:Int\n  b:Str\n\nexample \"e\"\n  given rows=Pair[a,b]\n    1,\"x\"\n"
     "    -2,r\"y\"\n  given j:Str=r\"\"\"\n    {\"a\":1}\n    \"\"\"\n  expect f(rows)==Pair[a,b]\n"
     "    1,\"x\"\n  given k=1\n  expect k==1\n\nspec \"s\"\n  forall x:Int{>=-5},y:List<Int>\n"
     "  given z=1\n  expect x+z>=-4\n", "ok"),
    ("notes everywhere (after code, at end of block, odd indent)",
     HEAD + "-- before a fn\nfn f()->Int -- after code\n  -- in body\n     -- odd indent note\n"
     "  1\n  -- end of block\n", "ok"),
]


def self_test():
    failed = 0
    for name, src, want in SELF_TESTS:
        try:
            check_source(src)
            got, detail = "ok", "parsed"
        except CheckError as e:
            got, detail = e.code, f"{e.line}:{e.col}: {e.code} {e.msg}"
        if want is None:
            verdict = "INFO"
        elif want == got or (want == "error" and got != "ok"):
            verdict = "PASS"
        else:
            verdict = "FAIL"
            failed += 1
        exp = "either" if want is None else want
        print(f"{verdict} [{exp:>6}] {name}: {detail}")
    total = sum(1 for t in SELF_TESTS if t[2] is not None)
    print(f"self-test: {total - failed}/{total} passed")
    return failed == 0


def main(argv):
    if not argv or argv[0] in ("-h", "--help"):
        print(__doc__)
        return 0 if argv else 2
    if argv[0] == "--self-test":
        return 0 if self_test() else 1
    if argv[0] == "--tokens":
        return 0 if all([dump_tokens(p) for p in argv[1:]]) else 1
    return 0 if all([check_file(p) for p in argv]) else 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
