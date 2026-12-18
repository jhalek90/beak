"""Structural checker for Beak style B (braces + English keywords).

check(text) -> list of "line N: message"; an empty list means the text parses.
No type checking. Reuses the lexer and expression parser of a.py.
"""
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from a import EFFECT_ROOTS, P, ParseError, lex_line, statement  # noqa: E402


def logical_lines(text):
    """Split into logical lines; a '{' ending a line at bracket depth 0 opens a block,
    a '}' starting a line at depth 0 closes one. Other brackets join lines."""
    out, errs, depth, cur = [], [], 0, None
    for no, raw in enumerate(text.splitlines(), 1):
        indent, toks, _, e = lex_line(raw, no, "//")
        errs += e
        if not toks:
            continue
        if cur is not None and (depth > 0 or toks[0].val == "|>"):
            cur["toks"] += toks
        else:
            closes = toks[0].val == "}" and toks[0].kind == "op"
            if closes:
                toks = toks[1:]
            cur = {"line": no, "indent": indent, "toks": toks, "closes": closes, "opens": False}
            out.append(cur)
            if toks and toks[-1].val == "{" and toks[-1].kind == "op":
                d = 0
                for t in toks[:-1]:
                    if t.kind == "op" and t.val in ("(", "[", "{"):
                        d += 1
                    elif t.kind == "op" and t.val in (")", "]", "}"):
                        d -= 1
                if d == 0:
                    cur["opens"] = True
                    toks = toks[:-1]
                    cur["toks"] = toks
        for t in toks:
            if t.kind == "op" and t.val in ("(", "[", "{"):
                depth += 1
            elif t.kind == "op" and t.val in (")", "]", "}"):
                depth -= 1
        if depth < 0:
            errs.append(f"line {no}: unbalanced closing bracket")
            depth = 0
    if depth:
        errs.append("line end: unbalanced brackets at end of file")
    return out, errs


def fields_inline(p, enum):
    """Inside '{ ... }' on one line: fields 'name: Type' or enum cases."""
    p.expect("{")
    while not p.accept("}"):
        if enum:
            p.enum_case()
        else:
            p.name(); p.expect(":"); p.type_()
        if not p.at("}"):
            p.expect(",")


def check(text):
    lines, errs = logical_lines(text)
    stack = [{"kind": "top", "n": 0, "phase": 0, "last": None, "line": 0}]
    seen_module = False
    need = {"type": "fields", "enum": "cases", "fn": "a body", "example": "an expect", "match": "arms",
            "module": "an intent", "if": "a body", "stmts": "a body", "else": "a body"}

    def close(no):
        if len(stack) == 1:
            errs.append(f"line {no}: '}}' without an open block")
            return None
        b = stack.pop()
        if b["kind"] in need and not b["n"]:
            errs.append(f"line {b['line']}: {b['kind']} block needs {need[b['kind']]}")
        return b

    for ln in lines:
        toks, no = ln["toks"], ln["line"]
        if ln["closes"]:
            close(no)
        if ln["indent"] != 2 * (len(stack) - 1):
            errs.append(f"line {no}: indent should be {2 * (len(stack) - 1)} spaces")
        if not toks:
            if ln["opens"]:
                errs.append(f"line {no}: '{{' needs a header")
            continue
        top, head, opens = stack[-1], toks[0].val, None
        p = P(toks, no, brace_match=True)
        kind = top["kind"]
        try:
            if head == "else":
                if not ln["closes"] or top["last"] not in ("if", "elif"):
                    p.err("else must follow '}' of an if block")
                p.next()
                if p.accept("if"):
                    p.expr()
                    opens = "if"
                else:
                    opens = "else"
                p.done()
            elif ln["closes"]:
                p.err("only 'else' may follow '}' on the same line")
            elif kind == "top":
                if head == "module":
                    if seen_module or top["n"]:
                        p.err("module must be the first and only module")
                    seen_module = True
                    p.next(); p.name(); p.done()
                    opens = "module"
                elif not seen_module:
                    p.err("file must start with 'module'")
                elif head in ("type", "enum"):
                    p.next(); p.name()
                    if ln["opens"]:
                        opens = head
                    else:
                        fields_inline(p, head == "enum")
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
            elif kind in ("type", "enum"):
                if kind == "enum":
                    p.enum_case()
                else:
                    p.name(); p.expect(":"); p.type_()
                p.expect(",")
                p.done()
            elif kind == "example":
                if head == "given":
                    p.next(); p.name(); p.expect("="); p.expr()
                elif head == "expect":
                    p.next(); p.expr()
                else:
                    p.err("example block allows given and expect")
                p.done()
            elif kind == "match":
                if p.arm():
                    if not ln["opens"]:
                        p.err("arm needs a body or '{'")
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
                else:
                    if kind == "fn" and not top.get("intent"):
                        p.err("fn needs an intent string as its first line")
                    top["phase"] = 2
                    opens = statement(p, toks)
            if opens and not ln["opens"]:
                p.err(f"'{{' expected to open the {opens} block")
            if ln["opens"] and not opens:
                p.err("unexpected '{' at end of line")
        except ParseError as e:
            errs.append(f"line {e.line}: {e.msg}")
            if ln["opens"] and not opens:
                # keep the block structure so one bad header does not cascade
                guess = {"module": "module", "type": "type", "enum": "enum", "fn": "fn",
                         "example": "example", "if": "if", "for": "stmts", "match": "match"}
                opens = guess.get(head, "stmts") if kind != "match" else "stmts"
        top["n"] += 1
        top["last"] = "elif" if opens == "if" and head == "else" else ("if" if opens == "if" else None)
        if opens and ln["opens"]:
            stack.append({"kind": opens, "n": 0, "phase": 0, "last": None, "line": no})
    if len(stack) > 1:
        errs.append(f"line end: {len(stack) - 1} block(s) not closed with '}}'")
    if not seen_module:
        errs.append("line 1: missing module")
    return errs


if __name__ == "__main__":
    bad = 0
    for path in sys.argv[1:]:
        with open(path, encoding="utf-8") as f:
            es = check(f.read())
        bad += bool(es)
        print(f"{path}: {'OK' if not es else str(len(es)) + ' error(s)'}")
        for e in es:
            print("  " + e)
    sys.exit(1 if bad else 0)
