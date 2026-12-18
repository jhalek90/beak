"""Throwaway structural parser for Beak style D (terse sigils).

check(text) -> list of "line N: message" strings; empty means the file parses.
Parses lines, types, patterns and expressions; does no type checking.
"""
import re

TOKEN = re.compile(r'''
   (?P<id>\#(?:@|[0-9a-z]{4}))
  |(?P<str>"(?:\\.|[^"\\])*")
  |(?P<num>\d+(?:\.\d+)?)
  |(?P<name>[A-Za-z_][A-Za-z0-9_]*)
  |(?P<op>:=|->|==|!=|<=|>=|&&|\|\||\.\.|\?\?|=:|[-+*/%<>=!?:,.|\\~&@$^()\[\]{}])
  |(?P<ws>[ ]+)
''', re.X)
OPEN, CLOSE = '([{', ')]}'
PRIM = {'I', 'F', 'B', 'S'}
CMP = {'==', '!=', '<', '<=', '>', '>=', '~'}


class Err(Exception):
    pass


def tokenize(line, ln):
    out, i = [], 0
    while i < len(line):
        if line.startswith('//', i):
            break
        m = TOKEN.match(line, i)
        if not m:
            raise Err(f'line {ln}: unexpected character {line[i]!r}')
        if m.lastgroup != 'ws':
            out.append((m.lastgroup, m.group()))
        i = m.end()
    return out


class P:
    def __init__(self, toks, ln):
        self.t, self.i, self.ln = toks, 0, ln

    def peek(self, k=0):
        j = self.i + k
        return self.t[j] if j < len(self.t) else ('eof', '')

    def at(self, *vals):
        return self.peek()[1] in vals and self.peek()[0] != 'str'

    def next(self):
        tok = self.peek()
        self.i += 1
        return tok

    def fail(self, msg):
        raise Err(f'line {self.ln}: {msg} (at {self.peek()[1] or "end"!r})')

    def expect(self, v):
        if not self.at(v):
            self.fail(f'expected {v!r}')
        return self.next()

    def kind(self, k):
        if self.peek()[0] != k:
            self.fail(f'expected {k}')
        return self.next()[1]

    def nl(self):
        while self.peek()[0] == 'nl':
            self.i += 1

    def end(self):
        if self.peek()[0] != 'eof':
            self.fail('unexpected trailing tokens')

    def seq(self, closer, item):
        self.nl()
        while not self.at(closer):
            item()
            self.nl()
            if not self.at(closer):
                self.expect(',')
                self.nl()
        self.next()

    # ---- types ----
    def typ(self):
        if self.at('['):
            self.next(); self.typ(); self.expect(']')
        elif self.at('{'):
            self.next(); self.typ(); self.expect(':'); self.typ(); self.expect('}')
        elif self.peek()[0] == 'name' and self.peek()[1][0].isupper():
            self.next()
            if self.at('{'):
                self.next()
                if self.peek()[0] == 'num':
                    self.next(); self.expect('..'); self.kind('num')
                elif self.at('>=', '<=', '>', '<', '==', '!='):
                    self.next(); self.kind('num')
                else:
                    self.fail('bad refinement')
                self.expect('}')
        else:
            self.fail('expected a type')
        while True:
            if self.at('?'):
                self.next()
            elif self.at('!') and self.peek(1)[1] != '{':
                self.next(); self.typ()
            else:
                return

    def field(self):
        self.kind('name'); self.expect(':'); self.typ()

    def effects(self):
        if self.at('!'):
            self.next(); self.expect('{')
            self.seq('}', self.dotted)

    def dotted(self):
        self.kind('name')
        while self.at('.'):
            self.next(); self.kind('name')

    # ---- patterns ----
    def pat(self):
        tk, v = self.peek()
        if tk in ('num', 'str'):
            self.next()
        elif tk == 'name':
            self.next()
            if self.at('('):
                self.next(); self.seq(')', self.pat)
        else:
            self.fail('expected a pattern')

    def arm(self):
        self.pat()
        while self.at(','):
            self.next(); self.pat()
        self.expect('->')
        if self.peek()[0] not in ('eof', 'nl') and not self.at(')', ']'):
            self.expr()
            return False
        return True  # empty body: block follows

    # ---- expressions ----
    LEVELS = [['|'], ['||'], ['&&'], list(CMP), ['+', '-'], ['*', '/', '%']]

    def expr(self, lvl=0):
        if lvl == len(self.LEVELS):
            return self.unary()
        self.expr(lvl + 1)
        while self.at(*self.LEVELS[lvl]):
            self.next()
            self.nl()
            self.expr(lvl + 1)  # a bare stage name (xs|len) is just a name

    def unary(self):
        if self.at('!', '-'):
            self.next()
            return self.unary()
        self.primary()
        self.postfix()

    def postfix(self):
        while True:
            if self.at('.'):
                self.next()
                if self.at('$'):
                    self.next()
                else:
                    self.kind('name')
            elif self.at('('):
                self.next(); self.seq(')', self.expr)
            elif self.at('?'):
                self.next()
            elif self.at('<') and self.t[self.i - 1][0] == 'name' and self.try_typeargs():
                pass
            else:
                return

    def try_typeargs(self):
        save = self.i
        try:
            self.next(); self.typ(); self.expect('>')
            if not self.at('('):
                raise Err('')
            return True
        except Err:
            self.i = save
            return False

    def primary(self):
        tk, v = self.peek()
        if tk in ('num', 'str'):
            self.next()
        elif tk == 'name':
            self.next()
            if v[0].isupper() and self.at('{'):
                self.next(); self.seq('}', self.recfield)
        elif self.at('$'):
            self.next()
            if self.peek()[1] != 'r':
                self.fail('only $r is allowed in expressions')
            self.next()
        elif self.at('.'):
            self.next(); self.kind('name')
        elif self.at('('):
            self.next(); self.nl(); self.expr(); self.nl(); self.expect(')')
        elif self.at('['):
            self.next(); self.seq(']', self.expr)
        elif self.at('{'):
            self.next(); self.seq('}', self.mapentry)
        elif self.at('\\'):
            self.next()
            if self.at('('):
                self.next(); self.seq(')', lambda: self.kind('name'))
            else:
                self.kind('name')
            self.expect('->'); self.expr()
        elif self.at('??'):
            self.next(); self.expr()
            if self.peek()[0] != 'nl':
                self.fail('match expression needs its arms on the next lines')
            while self.peek()[0] == 'nl' and self.peek(1)[0] not in ('nl', 'eof') \
                    and self.peek(1)[1] not in CLOSE:
                self.next()
                if self.arm():
                    self.fail('arm inside an expression needs a body')
        else:
            self.fail('expected an expression')

    def recfield(self):
        self.kind('name')
        if self.at(':'):
            self.next(); self.expr()

    def mapentry(self):
        self.expr(1); self.expect(':'); self.expr()


def logical_lines(text):
    """Join physical lines while brackets are open; strip ids at line ends."""
    out, cur, depth, start, indent = [], [], 0, 0, 0
    for n, raw in enumerate(text.splitlines(), 1):
        if not cur:
            if not raw.strip() or raw.strip().startswith('//'):
                continue
            if '\t' in raw[:len(raw) - len(raw.lstrip())]:
                raise Err(f'line {n}: tabs are not allowed')
            start, indent = n, len(raw) - len(raw.lstrip(' '))
        toks = tokenize(raw.strip(), n)
        if toks and toks[-1][0] == 'id':
            toks = toks[:-1]
        for tk, v in toks:
            if tk == 'id':
                raise Err(f'line {n}: an id must end the line')
            if tk == 'op' and v in OPEN:
                depth += 1
            elif tk == 'op' and v in CLOSE:
                depth -= 1
                if depth < 0:
                    raise Err(f'line {n}: unbalanced {v!r}')
        cur += toks
        if depth > 0:
            cur.append(('nl', ''))
        else:
            out.append((start, indent, cur))
            cur = []
    if cur:
        raise Err(f'line {start}: unclosed bracket')
    return out


OPENERS = {'fn', 'if', 'else', 'for', 'match', 'example', 'armblock'}


def parse_line(p, ctx):
    """Return the line kind. ctx: 'top', 'fn', 'body', 'match', 'example'."""
    v = p.peek()[1]
    if ctx == 'top':
        if p.at('@'):
            p.next(); p.kind('name'); p.kind('str'); p.effects(); p.end(); return 'module'
        if p.at('$'):
            p.next(); p.kind('name'); p.expect('{'); p.seq('}', p.field); p.end(); return 'record'
        if p.at('%'):
            p.next(); p.kind('name'); p.expect('=')
            while True:
                p.kind('name')
                if p.at('('):
                    p.next(); p.seq(')', p.field)
                if not p.at('|'):
                    break
                p.next()
            p.end(); return 'enum'
        if p.at('&'):
            p.next(); p.kind('name'); p.expect('('); p.seq(')', p.field)
            p.typ(); p.effects(); p.kind('str'); p.end(); return 'fn'
        if p.at('=:'):
            p.next(); p.kind('str'); p.end(); return 'example'
        p.fail('top level allows only @ $ % & =: lines')
    if ctx == 'match':
        return 'armblock' if p.arm() else (p.end() or 'arm')
    if p.at('<', '>'):
        if ctx != 'fn':
            p.fail('contracts (< >) must come right after the function header')
        p.next(); p.expr(); p.end(); return 'contract'
    if p.at('??'):
        p.next(); p.expr()
        while p.at(','):
            p.next(); p.expr()
        p.end(); return 'match'
    if p.at('?'):
        p.next(); p.expr(); p.end(); return 'if'
    if p.at(':') and p.peek(1)[0] == 'eof':
        p.next(); return 'else'
    if p.at('*'):
        p.next(); p.kind('name'); p.expect(':'); p.expr(); p.end(); return 'for'
    if p.at('^'):
        p.next(); p.expr(); p.end(); return 'stmt'
    if p.at('~'):
        p.next(); p.kind('name'); p.expect('='); p.expr(); p.end(); return 'stmt'
    if p.at('='):
        if ctx != 'example':
            p.fail('expectations (=) belong in an example block')
        p.next(); p.expr(); p.end(); return 'stmt'
    if p.peek()[0] == 'name' and p.peek(1)[1] in ('=', ':='):
        p.next(); p.next(); p.expr(); p.end(); return 'stmt'
    if v in ('@', '$', '%', '&', '=:'):
        p.fail('definitions are only allowed at top level')
    p.expr(); p.end(); return 'stmt'


def check(text):
    errors = []
    try:
        lines = logical_lines(text)
    except Err as e:
        return [str(e)]
    # stack of (indent, ctx, opener kind)
    stack = [(0, 'top', None)]
    prev_kind, prev_indent, seen_module, last_sib = None, 0, False, {}
    for ln, indent, toks in lines:
        if indent % 2:
            errors.append(f'line {ln}: indentation must be a multiple of 2')
            continue
        if indent > prev_indent:
            if prev_kind not in OPENERS or indent != prev_indent + 2:
                errors.append(f'line {ln}: unexpected indent')
                continue
        elif prev_kind in OPENERS:
            errors.append(f'line {ln}: expected an indented block')
        while stack[-1][0] > indent:
            stack.pop()
        if indent > stack[-1][0]:
            k = prev_kind
            ctx = {'fn': 'fn', 'example': 'example', 'match': 'match'}.get(k, 'body')
            if stack[-1][1] == 'example' and k in ('if', 'else', 'for'):
                ctx = 'example'
            stack.append((indent, ctx, k))
        elif indent != stack[-1][0]:
            errors.append(f'line {ln}: dedent does not match any block')
            continue
        ctx = stack[-1][1]
        p = P(toks, ln)
        try:
            kind = parse_line(p, ctx)
        except Err as e:
            errors.append(str(e))
            kind = 'error'
        if kind == 'module':
            if seen_module or ln != lines[0][0]:
                errors.append(f'line {ln}: the module line must come first, once')
            seen_module = True
        if kind == 'else' and last_sib.get(indent) not in ('if',):
            errors.append(f"line {ln}: ':' (else) must follow a ? block")
        if ctx == 'fn' and kind not in ('contract', 'error'):
            stack[-1] = (indent, 'body', stack[-1][2])  # contracts are over
        last_sib = {i: s for i, s in last_sib.items() if i < indent}
        last_sib[indent] = kind
        prev_kind, prev_indent = kind, indent
    if prev_kind in OPENERS:
        errors.append('end of file: expected an indented block')
    if lines and not seen_module:
        errors.append('line 1: file must start with an @module line')
    return errors


if __name__ == '__main__':
    import sys
    bad = 0
    for path in sys.argv[1:]:
        errs = check(open(path, encoding='utf-8').read())
        bad += bool(errs)
        print(path, 'OK' if not errs else '\n  ' + '\n  '.join(errs))
    sys.exit(1 if bad else 0)
