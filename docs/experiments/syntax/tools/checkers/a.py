"""Structural checker for Beak style A (indentation + English keywords).

check(text) -> list of "line N: message"; an empty list means the text parses.
No type checking. The lexer and expression parser here are reused by b.py.
"""
import re

OPS = ["|>", "->", "=>", "==", "!=", "<=", ">=", "..", "+", "-", "*", "/", "%",
       "<", ">", "=", "(", ")", "[", "]", "{", "}", ",", ":", ".", "?", "!", "|"]
ID_RE = re.compile(r"#(@|[0-9a-z]{4})(?![0-9A-Za-z_])")
EFFECT_ROOTS = {"http", "db", "fs", "net", "clock", "random", "env", "log"}
CMP = {"==", "!=", "<", "<=", ">", ">="}


class ParseError(Exception):
    def __init__(self, line, msg):
        super().__init__(msg)
        self.line, self.msg = line, msg


class Tok:
    def __init__(self, kind, val, line, col, end):
        self.kind, self.val, self.line, self.col, self.end = kind, val, line, col, end

    def __repr__(self):
        return f"{self.kind}:{self.val}"


def lex_line(src, lineno, comment):
    """Tokens of one physical line; returns (indent, tokens, had_id, errors)."""
    toks, errs, i, n = [], [], 0, len(src)
    indent = len(src) - len(src.lstrip(" "))
    if "\t" in src[:indent + 1]:
        errs.append(f"line {lineno}: tabs are not allowed")
    i = indent
    while i < n:
        c = src[i]
        if c == " ":
            i += 1
        elif src.startswith(comment, i):
            break
        elif c == '"':
            j = i + 1
            while j < n and src[j] != '"':
                j += 2 if src[j] == "\\" else 1
            if j >= n:
                errs.append(f"line {lineno}: unterminated string")
                j = n - 1
            toks.append(Tok("str", src[i:j + 1], lineno, i, j + 1))
            i = j + 1
        elif c == "#":
            m = ID_RE.match(src, i)
            if not m:
                errs.append(f"line {lineno}: bad node id (want #xxxx, 4 base-36 chars)")
                i += 1
                while i < n and src[i].isalnum():
                    i += 1
                continue
            toks.append(Tok("id", m.group(0), lineno, i, m.end()))
            i = m.end()
        elif c.isdigit():
            m = re.compile(r"\d+(\.\d+)?").match(src, i)
            toks.append(Tok("num", m.group(0), lineno, i, m.end()))
            i = m.end()
        elif c.isalpha() or c == "_":
            m = re.compile(r"[A-Za-z_][A-Za-z0-9_]*").match(src, i)
            toks.append(Tok("name", m.group(0), lineno, i, m.end()))
            i = m.end()
        else:
            for op in OPS:
                if src.startswith(op, i):
                    toks.append(Tok("op", op, lineno, i, i + len(op)))
                    i += len(op)
                    break
            else:
                errs.append(f"line {lineno}: unexpected character {c!r}")
                i += 1
    had_id = bool(toks) and toks[-1].kind == "id"
    if had_id:
        toks.pop()
    for t in toks:
        if t.kind == "id":
            errs.append(f"line {lineno}: node id must end the line")
    toks = [t for t in toks if t.kind != "id"]
    return indent, toks, had_id, errs


class P:
    """Recursive-descent parser over one logical line's tokens."""

    def __init__(self, toks, line, brace_match=False):
        self.t, self.i, self.line, self.brace_match = toks, 0, line, brace_match

    def peek(self, k=0):
        j = self.i + k
        return self.t[j] if j < len(self.t) else None

    def at(self, val, k=0):
        t = self.peek(k)
        return t is not None and t.val == val and t.kind in ("op", "name")

    def err(self, msg):
        t = self.peek()
        raise ParseError(t.line if t else self.line, msg + (f" near {t.val!r}" if t else " at end of line"))

    def next(self):
        t = self.peek()
        if t is None:
            self.err("unexpected end")
        self.i += 1
        return t

    def expect(self, val):
        if not self.at(val):
            self.err(f"expected {val!r}")
        return self.next()

    def accept(self, val):
        if self.at(val):
            return self.next()
        return None

    def name(self):
        t = self.peek()
        if t is None or t.kind != "name":
            self.err("expected a name")
        return self.next()

    def done(self):
        if self.peek() is not None:
            self.err("unexpected extra tokens")

    # types --------------------------------------------------------------
    def type_(self):
        if self.accept("("):
            self.expect(")")
            return
        t = self.name()
        while self.at(".") and self.peek(1) and self.peek(1).kind == "name":
            self.next(), self.next()
        if self.accept("<"):
            self.type_()
            while self.accept(","):
                self.type_()
            self.expect(">")
        b = self.peek()
        if b is not None and b.val == "{" and b.col == self.t[self.i - 1].end:
            self.next()
            self.refinement()
        elif b is not None and b.val == "{" and t.val[:1].isupper() and self.refine_ok_ahead():
            self.err("refinement braces must touch the type name")

    def refine_ok_ahead(self):
        t = self.peek(1)
        return t is not None and (t.val in CMP or t.val == "len" or t.kind == "num")

    def refinement(self):
        if self.accept("len"):
            pass
        elif self.accept("re"):
            if self.next().kind != "str":
                self.err("re needs a string")
            self.expect("}")
            return
        if self.peek() and self.peek().val in CMP:
            self.next()
            self.number()
        else:
            self.number()
            self.expect("..")
            self.number()
        self.expect("}")

    def number(self):
        self.accept("-")
        if not self.peek() or self.peek().kind != "num":
            self.err("expected a number in refinement")
        self.next()

    def effects(self):
        self.expect("!")
        self.expect("{")
        if self.accept("}"):
            return
        while True:
            root = self.name()
            if root.val not in EFFECT_ROOTS:
                raise ParseError(root.line, f"unknown effect {root.val!r}")
            while self.accept("."):
                self.name()
            if self.accept("}"):
                return
            self.expect(",")

    # expressions ----------------------------------------------------------
    def expr(self):
        self.or_()
        while self.accept("|>"):
            self.or_()

    def or_(self):
        self.and_()
        while self.accept("or"):
            self.and_()

    def and_(self):
        self.not_()
        while self.accept("and"):
            self.not_()

    def not_(self):
        if self.accept("not"):
            return self.not_()
        self.add()
        if self.peek() and self.peek().val in CMP and self.peek().kind == "op":
            self.next()
            self.add()
        elif self.accept("is"):
            self.name()
        if self.peek() and self.peek().val in CMP and self.peek().kind == "op":
            self.err("comparisons do not chain")

    def add(self):
        self.mul()
        while self.peek() and self.peek().kind == "op" and self.peek().val in "+-" and len(self.peek().val) == 1:
            self.next()
            self.mul()

    def mul(self):
        self.unary()
        while self.peek() and self.peek().kind == "op" and self.peek().val in ("*", "/", "%"):
            self.next()
            self.unary()

    def unary(self):
        if self.accept("-"):
            return self.unary()
        self.postfix()

    def postfix(self):
        first = self.primary()
        while True:
            t = self.peek()
            if t is None:
                return
            if t.val == "." and self.peek(1) and self.peek(1).kind == "name":
                self.next(), self.next()
            elif t.val == "(" and t.kind == "op":
                self.next()
                self.args(")")
            elif t.val == "?":
                self.next()
            elif t.val == "{" and first is not None and first.val[:1].isupper() and t.col == self.t[self.i - 1].end:
                self.next()
                self.record_fields()
            elif t.val == "<" and first is not None and self.try_generic_call():
                pass
            else:
                return

    def try_generic_call(self):
        save = self.i
        try:
            self.next()
            self.type_()
            self.expect(">")
            if not self.at("("):
                raise ParseError(0, "")
            return True
        except ParseError:
            self.i = save
            return False

    def args(self, close):
        if self.accept(close):
            return
        while True:
            self.expr()
            if self.accept(close):
                return
            self.expect(",")

    def record_fields(self):
        if self.accept("}"):
            return
        while True:
            self.name()
            if self.accept(":"):
                self.expr()
            if self.accept("}"):
                return
            self.expect(",")

    def lambda_ahead(self):
        """At '(' : is this '(a, b) =>' ?"""
        j = self.i + 1
        while j < len(self.t) and self.t[j].kind == "name" or (j < len(self.t) and self.t[j].val == ","):
            j += 1
        return j < len(self.t) and self.t[j].val == ")" and j + 1 < len(self.t) and self.t[j + 1].val == "=>"

    def primary(self):
        t = self.peek()
        if t is None:
            self.err("expected an expression")
        if t.kind in ("num", "str"):
            self.next()
            return None
        if t.kind == "name":
            if t.val == "match":
                self.next()
                self.match_expr()
                return None
            if t.val in ("let", "var", "return", "if", "for", "else", "fn", "type", "enum"):
                self.err(f"keyword {t.val!r} cannot start an expression")
            self.next()
            if self.at("=>"):
                self.next()
                self.expr()
                return None
            if self.at("->"):
                self.err("lambdas use '=>' ('->' is for match arms and return types)")
            return t
        if t.val == "." and self.peek(1) and self.peek(1).kind == "name":
            self.next(), self.next()
            return None
        if t.val == "(":
            if self.lambda_ahead():
                self.next()
                while not self.accept(")"):
                    self.next()
                self.expect("=>")
                self.expr()
                return None
            self.next()
            if self.accept(")"):
                return None
            self.expr()
            self.expect(")")
            return None
        if t.val == "[":
            self.next()
            self.args("]")
            return None
        if t.val == "{":
            self.next()
            if self.accept("}"):
                return None
            while True:
                self.expr()
                self.expect(":")
                self.expr()
                if self.accept("}"):
                    return None
                self.expect(",")
        self.err("expected an expression")

    def match_expr(self):
        self.expr()
        while self.accept(","):
            self.expr()
        if self.brace_match:
            self.expect("{")
            while not self.accept("}"):
                self.arm(inline=True)
        else:
            closers = {")", "]", "}", ","}
            count = 0
            while self.peek() is not None and self.peek().val not in closers:
                self.arm(inline=True)
                count += 1
            if not count:
                if self.peek() is None:
                    self.block_match = True  # `let x = match y`, arms on the next indented lines
                else:
                    self.err("match needs arms")

    # patterns -------------------------------------------------------------
    def pattern(self):
        t = self.next()
        if t.kind in ("num", "str"):
            return
        if t.kind != "name":
            raise ParseError(t.line, f"bad pattern near {t.val!r}")
        if self.accept("("):
            self.pattern()
            while self.accept(","):
                self.pattern()
            self.expect(")")

    def arm(self, inline=False):
        """Pattern list '->' [expr]. Returns True when the body is a block."""
        self.pattern()
        while self.accept(","):
            self.pattern()
        if self.at("=>"):
            self.err("match arms use '->' (=> is for lambdas)")
        self.expect("->")
        if self.peek() is None:
            if inline:
                self.err("arm needs a body")
            return True
        self.expr()
        return False

    def fn_header(self):
        self.name()
        self.expect("(")
        if not self.accept(")"):
            while True:
                self.name()
                self.expect(":")
                self.type_()
                if self.accept(")"):
                    break
                self.expect(",")
        self.expect("->")
        self.type_()
        if self.at("!"):
            self.effects()

    def enum_case(self):
        c = self.name()
        if not c.val[:1].isupper():
            raise ParseError(c.line, "enum cases start with a capital letter")
        if self.accept("("):
            while True:
                self.name()
                self.expect(":")
                self.type_()
                if self.accept(")"):
                    break
                self.expect(",")


def statement(p, toks):
    """Parse one statement; returns the block kind it opens, or None."""
    head = toks[0].val if toks else ""
    if head in ("let", "var"):
        p.next()
        p.name()
        p.expect("=")
        p.expr()
    elif len(toks) > 1 and toks[0].kind == "name" and toks[1].val == "=" and toks[1].kind == "op":
        p.next(), p.next()
        p.expr()
    elif head == "return":
        p.next()
        p.expr()
    elif head == "if":
        p.next()
        p.expr()
        p.done()
        return "if"
    elif head == "for":
        p.next()
        p.name()
        p.expect("in")
        p.expr()
        p.done()
        return "stmts"
    elif head == "match":
        p.next()
        p.expr()
        while p.accept(","):
            p.expr()
        p.done()
        return "match"
    elif head in ("req", "ens", "intent", "given", "expect", "needs"):
        p.err(f"{head!r} is not allowed here")
    else:
        p.expr()
    p.done()
    return "match" if getattr(p, "block_match", False) else None


def logical_lines(text, comment):
    """Join physical lines while brackets are open or the next line starts with '|>'."""
    out, errs, depth, cur = [], [], 0, None
    for no, raw in enumerate(text.splitlines(), 1):
        indent, toks, had_id, e = lex_line(raw, no, comment)
        errs += e
        if not toks:
            continue
        if cur is not None and (depth > 0 or toks[0].val == "|>"):
            cur["toks"] += toks
        else:
            if depth < 0:
                errs.append(f"line {no}: unbalanced closing bracket")
                depth = 0
            cur = {"line": no, "indent": indent, "toks": toks}
            out.append(cur)
        for t in toks:
            if t.kind == "op" and t.val in "([{" and len(t.val) == 1:
                depth += 1
            elif t.kind == "op" and t.val in ")]}" and len(t.val) == 1:
                depth -= 1
    if depth != 0:
        errs.append("line end: unbalanced brackets at end of file")
    return out, errs


OPENS = {"module", "type", "fn", "example"}


def check(text):
    lines, errs = logical_lines(text, "--")
    stack = [{"ind": 0, "kind": "top", "n": 0, "phase": 0, "last": None, "line": 0}]
    pending = None
    seen_module = False

    def close(b):
        need = {"type": "fields", "fn": "a body", "example": "an expect", "match": "arms",
                "module": "an intent", "if": "a body", "stmts": "a body", "else": "a body"}
        if b["kind"] in need and not b["n"]:
            errs.append(f"line {b['line']}: {b['kind']} block needs {need[b['kind']]}")

    for ln in lines:
        toks, ind, no = ln["toks"], ln["indent"], ln["line"]
        if ind % 2:
            errs.append(f"line {no}: indent must be a multiple of 2")
        if pending:
            if ind == pending["ind"]:
                stack.append(pending)
            else:
                errs.append(f"line {no}: expected an indented block after line {pending['line']}")
                close(pending)
            pending = None
        while len(stack) > 1 and ind < stack[-1]["ind"]:
            close(stack.pop())
        top = stack[-1]
        if ind != top["ind"]:
            errs.append(f"line {no}: unexpected indent")
            continue
        p = P(toks, no)
        head = toks[0].val
        opens = None
        try:
            kind = top["kind"]
            if kind == "top":
                if head == "module":
                    if seen_module or top["n"]:
                        p.err("module must be the first and only module line")
                    seen_module = True
                    p.next(); p.name(); p.done()
                    opens = "module"
                elif not seen_module:
                    p.err("file must start with 'module'")
                elif head == "type":
                    p.next(); p.name(); p.done()
                    opens = "type"
                elif head == "enum":
                    p.next(); p.name(); p.expect("=")
                    p.enum_case()
                    while p.accept("|"):
                        p.enum_case()
                    p.done()
                elif head == "fn":
                    p.next(); p.fn_header(); p.done()
                    opens = "fn"
                elif head == "example":
                    p.next()
                    if p.next().kind != "str":
                        p.err("example needs a name string")
                    p.done()
                    opens = "example"
                else:
                    p.err("top level allows module, type, enum, fn, example")
            elif kind == "module":
                if head == "intent":
                    if top["n"]:
                        p.err("intent comes first")
                    p.next()
                    if p.next().kind != "str":
                        p.err("intent needs a string")
                elif head == "needs":
                    p.next()
                    if not p.accept("none"):
                        while True:
                            root = p.name()
                            if root.val not in EFFECT_ROOTS:
                                p.err(f"unknown effect {root.val!r}")
                            while p.accept("."):
                                p.name()
                            if not p.accept(","):
                                break
                else:
                    p.err("module block allows intent and needs")
                p.done()
            elif kind == "type":
                p.name(); p.expect(":"); p.type_(); p.done()
            elif kind == "example":
                if head == "given":
                    p.next(); p.name(); p.expect("="); p.expr()
                elif head == "expect":
                    p.next(); p.expr()
                    top["phase"] = 1
                else:
                    p.err("example block allows given and expect")
                p.done()
            elif kind == "match":
                if p.arm():
                    opens = "stmts"
                p.done()
            else:  # fn, if, else, stmts
                if head == "intent":
                    if kind != "fn" or top["n"]:
                        p.err("intent must be the first line of a fn")
                    p.next()
                    if p.next().kind != "str":
                        p.err("intent needs a string")
                    p.done()
                    top["intent"] = True
                elif head in ("req", "ens"):
                    if kind != "fn" or top["phase"] > 1:
                        p.err(f"{head} goes after intent, before the body")
                    if not top.get("intent"):
                        p.err(f"{head} must come after the fn intent")
                    p.next(); p.expr(); p.done()
                    top["phase"] = 1
                elif head == "else":
                    if top["last"] not in ("if", "elif"):
                        p.err("else without a preceding if block")
                    p.next()
                    if p.accept("if"):
                        p.expr()
                        p.done()
                        opens, top["last"] = "if", "elif"
                    else:
                        p.done()
                        opens, top["last"] = "else", None
                    top["n"] += 1
                    pending = {"ind": ind + 2, "kind": opens, "n": 0, "phase": 0, "last": None, "line": no}
                    continue
                else:
                    if kind == "fn" and not top.get("intent"):
                        p.err("fn needs an intent string as its first line")
                    top["phase"] = 2
                    opens = statement(p, toks)
        except ParseError as e:
            errs.append(f"line {e.line}: {e.msg}")
            # keep the block structure so one bad header does not cascade
            guess = {"module": "module", "type": "type", "fn": "fn", "example": "example",
                     "if": "if", "for": "stmts", "match": "match"}
            opens = opens or (guess.get(head) if top["kind"] != "type" else None)
            if top["kind"] == "match" and toks[-1].val == "->":
                opens = "stmts"
        top["n"] += 1
        top["last"] = opens if opens == "if" else None
        if opens:
            pending = {"ind": ind + 2, "kind": opens, "n": 0, "phase": 0, "last": None, "line": no}
    if pending:
        errs.append(f"line {pending['line']}: block has no body")
    while len(stack) > 1:
        close(stack.pop())
    if not seen_module:
        errs.append("line 1: missing module")
    return errs


if __name__ == "__main__":
    import sys
    bad = 0
    for path in sys.argv[1:]:
        with open(path, encoding="utf-8") as f:
            es = check(f.read())
        bad += bool(es)
        print(f"{path}: {'OK' if not es else str(len(es)) + ' error(s)'}")
        for e in es:
            print("  " + e)
    sys.exit(1 if bad else 0)
