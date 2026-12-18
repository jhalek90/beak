"""Throwaway structural checker for Beak style C (S-expressions).

check(text) -> list of "line N: message" strings; an empty list means the text parses.
It reads the text into forms, then validates the shape of known heads. No type checking.
"""
import re

ID_RE = re.compile(r"^#(@|[0-9a-z]{4})$")
OPEN = {"(": ")", "[": "]", "{": "}"}
CLOSE = {v: k for k, v in OPEN.items()}
TOP = {"module", "type", "enum", "fn", "example"}
DECL_ONLY = TOP | {"intent", "needs", "effects", "req", "ens", "given", "expect"}
BASE_TYPES = {"List": 1, "Map": 2, "Opt": 1, "Result": 2}
REFINE_OPS = {">=", ">", "<=", "<", "!=", "in", "len", "len>="}


class Node:
    def __init__(self, kind, line, text=None, items=None):
        self.kind, self.line, self.text, self.items = kind, line, text, items or []

    def is_sym(self, name=None):
        return self.kind == "sym" and (name is None or self.text == name)


def read(text, errs):
    """Tokenize and build a list of top-level nodes; report balance errors."""
    stack, top, line, i, n = [], [], 1, 0, len(text)
    def add(node):
        (stack[-1][1].items if stack else top).append(node)
    while i < n:
        c = text[i]
        if c == "\n":
            line += 1; i += 1
        elif c.isspace():
            i += 1
        elif c == ";":
            while i < n and text[i] != "\n":
                i += 1
        elif c in OPEN:
            stack.append((c, Node(c, line))); i += 1
        elif c in CLOSE:
            if not stack:
                errs.append(f"line {line}: unexpected '{c}'")
            elif stack[-1][0] != CLOSE[c]:
                errs.append(f"line {line}: '{c}' closes '{stack[-1][0]}' from line {stack[-1][1].line}")
                stack.pop()
            else:
                _, node = stack.pop(); add(node)
            i += 1
        elif c == '"':
            start, j = line, i + 1
            while j < n and text[j] != '"':
                if text[j] == "\\":
                    j += 1
                elif text[j] == "\n":
                    line += 1
                j += 1
            if j >= n:
                errs.append(f"line {start}: unterminated string"); return top
            add(Node("str", start, text[i + 1:j])); i = j + 1
        else:
            j = i
            while j < n and not text[j].isspace() and text[j] not in "()[]{}\";":
                j += 1
            tok = text[i:j]
            if tok.startswith("#"):
                if not ID_RE.match(tok):
                    errs.append(f"line {line}: bad node id '{tok}'")
                add(Node("id", line, tok))
            elif re.fullmatch(r"-?\d+(\.\d+)?", tok):
                add(Node("num", line, tok))
            elif tok.startswith(":"):
                add(Node("kw", line, tok))
            else:
                add(Node("sym", line, tok))
            i = j
    for ch, node in stack:
        errs.append(f"line {node.line}: '{ch}' never closed")
    return top


def strip_id(node, errs, pos=1):
    """Return items without the optional id at position pos; ids elsewhere are errors."""
    items = list(node.items)
    if len(items) > pos and items[pos].kind == "id":
        items.pop(pos)
    for it in items:
        if it.kind == "id":
            errs.append(f"line {it.line}: node id in the wrong place")
    return items


def check_type(t, errs):
    if t.kind == "sym":
        if not t.text[:1].isupper():
            errs.append(f"line {t.line}: type expected, got '{t.text}'")
        return
    if t.kind != "(" or not t.items or not t.items[0].is_sym():
        errs.append(f"line {t.line}: bad type form"); return
    head, args = t.items[0].text, t.items[1:]
    if head in BASE_TYPES:
        if len(args) != BASE_TYPES[head]:
            errs.append(f"line {t.line}: {head} takes {BASE_TYPES[head]} type argument(s)")
        for a in args:
            check_type(a, errs)
    elif head in ("Int", "Float", "Str"):
        if len(args) != 1 or args[0].kind != "(" or not args[0].items or not args[0].items[0].is_sym() \
                or args[0].items[0].text not in REFINE_OPS or not all(x.kind == "num" for x in args[0].items[1:]):
            errs.append(f"line {t.line}: bad refinement, expected e.g. (Int (>= 0)) or (Str (len 1 64))")
    else:
        errs.append(f"line {t.line}: unknown type constructor '{head}'")


def check_fields(items, errs, what):
    for f in items:
        if f.kind != "(" or len(f.items) != 2 or not f.items[0].is_sym():
            errs.append(f"line {f.line}: {what} must be (name Type)")
        else:
            check_type(f.items[1], errs)


def check_pattern(p, errs):
    if p.kind == "(":
        if not p.items or not p.items[0].is_sym() or not p.items[0].text[:1].isupper():
            errs.append(f"line {p.line}: pattern must be (Case binding...)")
    elif p.kind not in ("sym", "num", "str"):
        errs.append(f"line {p.line}: bad pattern")


def check_expr(e, errs):
    if e.kind in ("sym", "num", "str"):
        return
    if e.kind in ("kw", "id"):
        errs.append(f"line {e.line}: unexpected '{e.text}'"); return
    if e.kind in ("[", "{"):
        if e.kind == "{" and len(e.items) % 2:
            errs.append(f"line {e.line}: map literal needs key value pairs")
        for x in e.items:
            check_expr(x, errs)
        return
    if not e.items:
        errs.append(f"line {e.line}: empty form ()"); return
    if not e.items[0].is_sym():
        errs.append(f"line {e.line}: form head must be a symbol"); return
    items = strip_id(e, errs)
    head, args = items[0].text, items[1:]
    if head in DECL_ONLY:
        errs.append(f"line {e.line}: '{head}' not allowed here"); return
    arity = {"let": (2, 2), "var": (2, 2), "set": (2, 2), "if": (2, 3), "return": (1, 1),
             "try": (1, 1), "when": (2, 99), "do": (1, 99), "for": (2, 99), "->": (2, 99),
             "lambda": (2, 2), "match": (2, 99), "not": (1, 1), "is": (2, 2)}
    if head in arity and not arity[head][0] <= len(args) <= arity[head][1]:
        errs.append(f"line {e.line}: '{head}' has {len(args)} argument(s)"); return
    if head in ("let", "var", "set"):
        if not args[0].is_sym():
            errs.append(f"line {e.line}: '{head}' needs a name")
        check_expr(args[1], errs)
    elif head == "for":
        b = args[0]
        if b.kind != "(" or len(b.items) != 2 or not b.items[0].is_sym():
            errs.append(f"line {b.line}: for needs (name collection)")
        else:
            check_expr(b.items[1], errs)
        for x in args[1:]:
            check_expr(x, errs)
    elif head == "lambda":
        if args[0].kind != "(" or not all(p.is_sym() for p in args[0].items):
            errs.append(f"line {e.line}: lambda needs (params)")
        check_expr(args[1], errs)
    elif head == "match":
        scr, width = args[0], None
        if scr.kind == "[":
            width = len(scr.items)
        check_expr(scr, errs)
        for arm in args[1:]:
            if arm.kind != "(":
                errs.append(f"line {arm.line}: match arm must be (pattern expr)"); continue
            parts = strip_id(arm, errs, pos=0)
            if len(parts) != 2:
                errs.append(f"line {arm.line}: match arm must be (pattern expr)"); continue
            pat, body = parts
            if width is not None and not pat.is_sym("_"):
                if pat.kind != "[" or len(pat.items) != width:
                    errs.append(f"line {arm.line}: pattern must be a [ ] of {width}")
                else:
                    for p in pat.items:
                        check_pattern(p, errs)
            elif width is None:
                check_pattern(pat, errs)
            check_expr(body, errs)
    else:
        rest = args
        for k, x in enumerate(rest):
            if x.kind == "kw":
                if k + 1 >= len(rest) or rest[k + 1].kind == "kw":
                    errs.append(f"line {x.line}: '{x.text}' needs a value")
            else:
                check_expr(x, errs)


def check_fn(items, form, errs):
    if len(items) < 5 or not items[1].is_sym():
        errs.append(f"line {form.line}: fn needs name, (params), return type, intent, body"); return
    params = items[2]
    if params.kind != "(":
        errs.append(f"line {params.line}: fn params must be a ( ) list")
    else:
        check_fields(params.items, errs, "param")
    check_type(items[3], errs)
    rank, stage, seen = {"intent": 0, "effects": 1, "req": 2, "ens": 2}, -1, set()
    clauses = items[4:]
    if not (clauses[0].kind == "(" and clauses[0].items and clauses[0].items[0].is_sym("intent")):
        errs.append(f"line {form.line}: fn must start with (intent \"...\")")
    body_seen = False
    for c in clauses:
        head = c.items[0].text if c.kind == "(" and c.items and c.items[0].is_sym() else None
        if head in rank:
            if body_seen or rank[head] < stage or (head in seen and head in ("intent", "effects")):
                errs.append(f"line {c.line}: '{head}' out of order or repeated")
            stage = max(stage, rank[head])
            seen.add(head)
            parts = strip_id(c, errs)
            if head == "intent" and (len(parts) != 2 or parts[1].kind != "str"):
                errs.append(f"line {c.line}: intent takes one string")
            elif head == "effects" and not all(p.is_sym() for p in parts[1:]):
                errs.append(f"line {c.line}: effects takes names")
            elif head in ("req", "ens"):
                if len(parts) != 2:
                    errs.append(f"line {c.line}: {head} takes one condition")
                else:
                    check_expr(parts[1], errs)
        else:
            body_seen = True
            check_expr(c, errs)
    if not body_seen:
        errs.append(f"line {form.line}: fn has no body")


def check_top(form, errs, first):
    if form.kind != "(" or not form.items or not form.items[0].is_sym() or form.items[0].text not in TOP:
        errs.append(f"line {form.line}: top level must be module, type, enum, fn or example"); return
    items = strip_id(form, errs)
    head = items[0].text
    if first != (head == "module"):
        errs.append(f"line {form.line}: the file must start with exactly one module form")
    if head == "module":
        ok = len(items) == 4 and items[1].is_sym() and items[2].kind == "(" and items[3].kind == "("
        if not ok or not items[2].items or not items[2].items[0].is_sym("intent") or len(items[2].items) != 2 \
                or items[2].items[1].kind != "str" or not items[3].items or not items[3].items[0].is_sym("needs"):
            errs.append(f"line {form.line}: module must be (module name (intent \"...\") (needs ...))")
    elif head == "type":
        if len(items) < 3 or not items[1].is_sym():
            errs.append(f"line {form.line}: type needs a name and fields")
        else:
            check_fields(items[2:], errs, "field")
    elif head == "enum":
        if len(items) < 3 or not items[1].is_sym():
            errs.append(f"line {form.line}: enum needs a name and cases")
        for case in items[2:]:
            if case.kind == "(":
                if not case.items or not case.items[0].is_sym():
                    errs.append(f"line {case.line}: case must be (Name (field Type)...)")
                else:
                    check_fields(case.items[1:], errs, "case field")
            elif not case.is_sym():
                errs.append(f"line {case.line}: bad enum case")
    elif head == "fn":
        check_fn(items, form, errs)
    elif head == "example":
        if len(items) < 3 or items[1].kind != "str":
            errs.append(f"line {form.line}: example needs a name string and steps")
        for st in items[2:]:
            h = st.items[0].text if st.kind == "(" and st.items and st.items[0].is_sym() else None
            parts = strip_id(st, errs) if h else []
            if h == "given" and len(parts) == 3 and parts[1].is_sym():
                check_expr(parts[2], errs)
            elif h == "expect" and len(parts) == 2:
                check_expr(parts[1], errs)
            else:
                errs.append(f"line {st.line}: example steps are (given name expr) or (expect expr)")


def check(text: str) -> list:
    errs = []
    forms = read(text, errs)
    if not forms:
        errs.append("line 1: empty file")
    for k, form in enumerate(forms):
        check_top(form, errs, k == 0)
    return errs


if __name__ == "__main__":
    import sys
    for path in sys.argv[1:]:
        with open(path, encoding="utf-8") as fh:
            problems = check(fh.read())
        print(f"{path}: {'ok' if not problems else len(problems)}")
        for p in problems:
            print("  " + p)
