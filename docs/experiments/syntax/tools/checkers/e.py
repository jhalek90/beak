"""Throwaway structural checker for Beak style E (one keyword-first statement per line).

check(text) -> list of "line N: message"; empty means the text parses under E-lines/CHEATSHEET.md.
It checks shapes only (no types, no name resolution). Stdlib only.
"""
import re
import sys

TOKEN = re.compile(r'\s*(?:("(?:\\.|[^"\\])*")|(-?\d+(?:\.\d+)?)|(\.[A-Za-z_]\w*)'
                   r'|([A-Za-z_]\w*(?:\.[A-Za-z_]\w*)*)|(==|!=|<=|>=|<|>|\+|-|\*|/|%|=|\|))')
ID = re.compile(r'\s+#(@|[0-9a-z]{4})\s*$')
OPS = {'==', '!=', '<=', '>=', '<', '>', '+', '-', '*', '/', '%', 'and', 'or', 'is'}
KEYWORDS = {'module', 'intent', 'needs', 'record', 'enum', 'fn', 'example', 'field', 'case',
            'param', 'returns', 'effects', 'req', 'ens', 'let', 'var', 'set', 'if', 'elif',
            'else', 'end', 'for', 'in', 'match', 'return', 'do', 'given', 'expect', 'pipe',
            'call', 'try', 'new', 'list', 'dict', 'not', 'all', 'case_of', 'none',
            'and', 'or', 'is'}
PRELUDE = {'len', 'count', 'contains', 'filter', 'map', 'fold', 'sort_by', 'group_by', 'keys',
           'values', 'min', 'max', 'pow', 'str', 'get'}
NO_ID = {'field', 'param', 'returns', 'effects', 'intent', 'needs', 'end', 'else', 'elif'}
ARITY = {'List': 1, 'Opt': 1, 'Map': 2, 'Result': 2}
REFINE = {'Int': {'min': 1, 'max': 1, 'range': 2}, 'Float': {'min': 1, 'max': 1, 'range': 2},
          'Str': {'minlen': 1, 'len': 2}, 'Bool': {}}
HEADER_ORDER = ['intent', 'param', 'returns', 'effects', 'contract']


class Err(Exception):
    pass


def tokenize(s):
    toks, pos = [], 0
    while pos < len(s):
        if s[pos:].strip() == '':
            break
        m = TOKEN.match(s, pos)
        if not m or m.end() == pos:
            ch = s[pos:].lstrip()[0]
            raise Err(f"unexpected character {ch!r} (no brackets, parentheses or commas in E)")
        kind = next(i for i in range(1, 6) if m.group(i) is not None)
        toks.append((('str', 'num', 'field', 'name', 'op')[kind - 1], m.group(kind)))
        pos = m.end()
    return toks


def is_atom(t):
    k, v = t
    return k in ('str', 'num', 'field') or (k == 'name' and v not in KEYWORDS)


def atoms(ts, what):
    for t in ts:
        if not is_atom(t):
            raise Err(f"{what}: expected an atom, got {t[1]!r}")


def expr(ts):
    if not ts:
        raise Err("missing expression")
    vals = [t[1] for t in ts]
    head = vals[0]
    if head == 'try':
        if len(vals) < 2 or vals[1] != 'call':
            raise Err("`try` must be followed by `call`")
        return expr(ts[1:])
    if head == 'call':
        if len(ts) < 2 or ts[1][0] != 'name' or ts[1][1] in KEYWORDS:
            raise Err("`call` needs a function name")
        return atoms(ts[2:], 'call argument')
    if head == 'new':
        if len(ts) < 2 or not ts[1][1][:1].isupper():
            raise Err("`new` needs a record type name")
        rest = ts[2:]
        if len(rest) % 2:
            raise Err("`new` takes name/value pairs")
        for i in range(0, len(rest), 2):
            if rest[i][0] != 'name':
                raise Err(f"`new`: field name expected, got {rest[i][1]!r}")
            atoms([rest[i + 1]], 'field value')
        return
    if head == 'list':
        return atoms(ts[1:], 'list item')
    if head == 'dict':
        if len(ts[1:]) % 2:
            raise Err("`dict` takes key/value pairs")
        return atoms(ts[1:], 'dict item')
    if head in ('not', 'case_of'):
        if len(ts) != 2:
            raise Err(f"`{head}` takes exactly one atom")
        return atoms(ts[1:], head)
    if head == 'all':
        if len(ts) != 2 or not ts[1][1][:1].isupper():
            raise Err("`all` takes one enum name")
        return
    nops = sum(1 for k, v in ts if (k == 'op' and v != '=') or v in ('and', 'or', 'is'))
    if nops > 1:
        raise Err("more than one operator in an expression; use `let` temporaries")
    if len(ts) == 3 and (ts[1][0] == 'op' or ts[1][1] in ('and', 'or', 'is')) and ts[1][1] != '=':
        return atoms([ts[0], ts[2]], 'operand')
    if nops:
        raise Err("operator expressions must be `atom OP atom`")
    if ts[0][0] == 'name' and head[:1].isupper():
        return atoms(ts[1:], 'case argument')
    if len(ts) == 1:
        return atoms(ts, 'expression')
    raise Err(f"cannot parse expression starting with {head!r}")


def typ(ts, i):
    if i >= len(ts) or ts[i][0] != 'name' or not ts[i][1][:1].isupper():
        raise Err("type expected")
    name = ts[i][1]
    i += 1
    for _ in range(ARITY.get(name, 0)):
        i = typ(ts, i)
    if name in REFINE and i < len(ts) and ts[i][1] in REFINE[name]:
        n = REFINE[name][ts[i][1]]
        nums = ts[i + 1:i + 1 + n]
        if len(nums) != n or any(t[0] != 'num' for t in nums):
            raise Err(f"refinement `{ts[i][1]}` needs {n} number(s)")
        i += 1 + n
    return i


def whole_type(ts):
    if typ(ts, 0) != len(ts):
        raise Err("extra words after type")


def effects(ts):
    if [t[1] for t in ts] == ['none']:
        return
    if not ts:
        raise Err("list effects or write `none`")
    atoms(ts, 'effect')


def binding(ts, kw):
    if len(ts) < 3 or ts[0][0] != 'name' or ts[0][1] in KEYWORDS or ts[1][1] != '=':
        raise Err(f"`{kw}` must be `{kw} name = expr`")
    return ts[2:]


def check(text):
    errs = []
    stack = []          # entries: [kind, state]
    seen_module = False
    for n, raw in enumerate(text.splitlines(), 1):
        line = raw
        m = ID.search(line)
        has_id = bool(m)
        if m:
            line = line[:m.start()]
        try:
            code = re.sub(r'\s--\s.*$|^\s*--.*$', '', line)
            ts = tokenize(code)
            if not ts:
                continue
            kw = ts[0][1]
            rest = ts[1:]
            top = stack[-1] if stack else None
            if kw not in KEYWORDS and not (top and top[0] == 'pipe'):
                raise Err(f"line must start with a keyword, got {kw!r}")
            if has_id and kw in NO_ID:
                raise Err(f"`{kw}` lines carry no node id")
            if kw == 'end':
                if rest:
                    raise Err("`end` stands alone")
                if not stack:
                    raise Err("`end` without an open block")
                stack.pop()
                continue
            if top and top[0] == 'pipe':
                if kw not in PRELUDE:
                    raise Err(f"pipe stage must be a prelude function, got {kw!r}")
                atoms(rest, 'stage argument')
                continue
            if not seen_module:
                if kw != 'module' or len(rest) != 1:
                    raise Err("file must start with `module name`")
                seen_module = True
                stack.append(['module', 0])
                continue
            if top and top[0] == 'module':
                if kw == 'intent' and top[1] == 0:
                    if len(rest) != 1 or rest[0][0] != 'str':
                        raise Err("`intent` takes one string")
                    top[1] = 1
                    continue
                if kw == 'needs' and top[1] == 1:
                    effects(rest)
                    top[1] = 2
                    stack.pop()
                    continue
                raise Err("module header is `module`, `intent`, `needs`")
            if top is None:
                if kw in ('record', 'enum'):
                    if len(rest) != 1 or not rest[0][1][:1].isupper():
                        raise Err(f"`{kw}` takes one capitalized name")
                    stack.append([kw, 0])
                elif kw == 'fn':
                    if len(rest) != 1 or rest[0][0] != 'name':
                        raise Err("`fn` takes one name")
                    stack.append(['fn', -1])
                elif kw == 'example':
                    if len(rest) != 1 or rest[0][0] != 'str':
                        raise Err("`example` takes one string")
                    stack.append(['example', 0])
                else:
                    raise Err(f"`{kw}` not allowed at top level")
                continue
            if top[0] == 'record':
                if kw != 'field' or not rest or rest[0][0] != 'name':
                    raise Err("records contain only `field name Type` lines")
                whole_type(rest[1:])
                continue
            if top[0] == 'enum':
                if kw != 'case' or not rest or not rest[0][1][:1].isupper():
                    raise Err("enums contain only `case Name [field Type]...` lines")
                i = 1
                while i < len(rest):
                    if rest[i][0] != 'name':
                        raise Err("case field name expected")
                    i = typ(rest, i + 1)
                continue
            if top[0] == 'fn' and top[1] != 'body':
                slot = 'contract' if kw in ('req', 'ens') else kw
                if slot in HEADER_ORDER:
                    idx = HEADER_ORDER.index(slot)
                    if idx < top[1] or (idx == top[1] and slot in ('intent', 'returns', 'effects')):
                        raise Err(f"`{kw}` out of order in fn header")
                    if top[1] < 0 and slot != 'intent':
                        raise Err("fn header starts with `intent`")
                    if idx > 2 and top[1] < 2:
                        raise Err("`returns` missing before this line")
                    top[1] = idx
                    if slot == 'intent':
                        if len(rest) != 1 or rest[0][0] != 'str':
                            raise Err("`intent` takes one string")
                    elif slot == 'param':
                        if not rest or rest[0][0] != 'name':
                            raise Err("`param name Type`")
                        whole_type(rest[1:])
                    elif slot == 'returns':
                        whole_type(rest)
                    elif slot == 'effects':
                        effects(rest)
                    else:
                        expr(rest)
                    continue
                if top[1] < 2:
                    raise Err("fn header needs `intent`, `param`s and `returns` before statements")
                top[1] = 'body'
            if top[0] == 'match':
                if kw == 'case':
                    pats = [[]]
                    for t in rest:
                        if t[1] == '|':
                            pats.append([])
                        else:
                            pats[-1].append(t)
                    if not (len(pats) == top[1] or (len(pats) == 1 and [t[1] for t in pats[0]] == ['_'])):
                        raise Err(f"case needs {top[1]} pattern(s) separated by |")
                    for p in pats:
                        if not p or not (p[0][1] == '_' or p[0][1][:1].isupper()):
                            raise Err("pattern must be `_` or `Case binder...`")
                        atoms(p[1:], 'binder')
                    top.append('arm')
                    continue
                if len(top) < 3:
                    raise Err("statement in `match` before the first `case`")
            statement(kw, rest, stack)
        except Err as e:
            errs.append(f"line {n}: {e}")
    if stack:
        errs.append(f"end of file: {len(stack)} block(s) not closed with `end`")
    return errs


def statement(kw, rest, stack):
    top = stack[-1]
    if kw in ('given', 'expect') and not any(b[0] == 'example' for b in stack):
        raise Err(f"`{kw}` only inside an example")
    if kw in ('let', 'var', 'set', 'given'):
        if kw == 'set' and rest and rest[0][1] == 'set':
            raise Err("double `set`")
        e = binding(rest, kw)
        if kw == 'let' and e[0][1] == 'pipe':
            atoms(e[1:], 'pipe input')
            if len(e) != 2:
                raise Err("`pipe` takes one atom")
            stack.append(['pipe', 0])
            return
        return expr(e)
    if kw in ('if', 'elif'):
        if kw == 'elif' and top[0] != 'if':
            raise Err("`elif` outside `if`")
        expr(rest)
        if kw == 'if':
            stack.append(['if', 0])
        return
    if kw == 'else':
        if top[0] != 'if' or rest:
            raise Err("`else` stands alone inside an `if`")
        return
    if kw == 'for':
        if len(rest) != 3 or rest[1][1] != 'in' or rest[0][0] != 'name':
            raise Err("`for name in atom`")
        atoms([rest[2]], 'for source')
        stack.append(['for', 0])
        return
    if kw == 'match':
        if not rest:
            raise Err("`match` needs at least one atom")
        atoms(rest, 'match subject')
        stack.append(['match', len(rest)])
        return
    if kw in ('return', 'expect', 'req', 'ens'):
        return expr(rest)
    if kw == 'do':
        if not rest or rest[0][1] not in ('call', 'try'):
            raise Err("`do` takes a call")
        return expr(rest)
    raise Err(f"`{kw}` is not a statement")


if __name__ == '__main__':
    bad = 0
    for path in sys.argv[1:]:
        with open(path, encoding='utf-8') as f:
            es = check(f.read())
        print(f"{path}: {'ok' if not es else str(len(es)) + ' error(s)'}")
        for e in es:
            print('  ' + e)
        bad += bool(es)
    sys.exit(1 if bad else 0)
