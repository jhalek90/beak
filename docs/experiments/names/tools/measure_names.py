"""Measure token costs of Beak's type, keyword, effect and prelude names against alternatives.

Usage: <venv-python> measure_names.py [--out results.md]
Needs tiktoken >= 0.7 (o200k_base). Offline once the encodings are cached. It is a PROXY for Claude's
tokenizer (see README.md). It never touches the network by itself and needs no keys.

What it does, per name:
  * bare / with a leading space / in two small synthetic contexts (tokens of the whole line);
  * REAL USE: the name (current or alternative) is substituted, one name at a time, in the code of the
    reference programs in examples/ (never inside strings, intent lines or comments), and the token
    delta of the five files is counted for both encodings.
Then it measures adoption scenarios (all substitutions at once) and identifier-casing variants.
"""
import glob
import os
import re
import sys

import tiktoken

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", "..", "..", ".."))
O200 = tiktoken.get_encoding("o200k_base")
CL100 = tiktoken.get_encoding("cl100k_base")
ENCS = (O200, CL100)


def tok(text, enc=O200):
    return len(enc.encode(text))


# ---------------------------------------------------------------------------------------------
# The inventory. spec: "G:alts|P:alts|I:alts" = Guessable (a word or convention models know in this
# role from mainstream languages), Plausible (a model would probably guess it, with doubt),
# Invented (needs the cheat sheet). A leading "~" in a name's pattern field is not used.
# ---------------------------------------------------------------------------------------------
# (category, current name, alternatives spec, custom regex or None)
TYPES = [
    ("Int", "G:int Integer|P:I Num|I:I64"), ("Big", "G:BigInt bigint|P:Z|I:Bg"),
    ("Float", "G:float Double Float64|P:F64 f64 Real|I:Fl Flt"), ("Dec", "G:Decimal decimal|P:Money|I:Dc"),
    ("Str", "G:String string str|P:Text S|I:Sr"), ("Bool", "G:Boolean bool|P:B|I:Bl"),
    ("Unit", "G:Void|P:Nil|I:U Un"), ("List", "G:Vec Array list Seq|P:L Arr|I:Ls"),
    ("Map", "G:Dict HashMap dict|P:Table|I:M Mp"), ("Opt", "G:Option Optional Maybe|P:Op|I:O"),
    ("Result", "G:Outcome Either|P:Res R|I:Rs"), ("Chan", "G:Channel chan|P:Pipe Queue Ch|I:Tcn Cn"),
    ("Task", "G:Future Promise Job|P:Fut|I:Tk Tsk"), ("Fn", "G:Func Function Lambda|P:F|I:Fx"),
    ("Entry", "G:Pair KeyValue|P:KV Item|I:Ent Ey"), ("Request", "G:Req|P:Rq|I:Rqt"),
    ("Response", "G:Resp|P:Reply Rsp|I:Rs"),
]
CONSTRUCTORS = [
    ("Some", "G:Just|P:Has|I:Sm"), ("None", "G:Nothing Null Nil|P:Empty|I:Nn"),
    ("Ok", "G:Success Right|P:Good|I:K"), ("Err", "G:Error Failure Left|P:Fail Bad|I:Er"),
]
KEYWORDS = [
    ("module", "G:mod package namespace|P:unit|I:md"), ("intent", "G:doc purpose|P:why goal|I:int"),
    ("needs", "G:uses requires effects|P:caps|I:nd"), ("use", "G:import using|P:open|I:us"),
    ("type", "G:struct record class data|P:t|I:ty"), ("enum", "G:variant union|P:choice sum|I:en"),
    ("fn", "G:func def function fun|P:proc f|I:fx"), ("req", "G:requires pre require|P:precondition|I:rq"),
    ("ens", "G:ensures post ensure|P:guarantee|I:en"), ("result", "G:ret returns|P:res out|I:rs"),
    ("let", "G:val const|P:set bind|I:lt"), ("var", "G:mut mutable|P:variable|I:vr"),
    ("if", "G:when|P:cond|I:i"), ("then", "G:->|P:=>|I:th"), ("else", "G:otherwise|P:orelse|I:el"),
    ("match", "G:case switch|P:when|I:mt"), ("for", "G:foreach each|P:loop|I:fr"),
    ("in", "G:of|P:|I:"), ("while", "G:until|P:loop|I:wh"), ("break", "G:stop exit|P:halt|I:bk"),
    ("continue", "G:next skip|P:cont|I:ct"), ("return", "G:ret yield|P:give out|I:rt"),
    ("and", "G:&&|P:&|I:an"), ("or", "G:|||P:|I:"), ("not", "G:!|P:~ neg|I:nt"),
    ("is", "G:instanceof isa|P::|I:"), ("true", "G:True|P:yes|I:tr"), ("false", "G:False|P:no|I:fs"),
    ("spawn", "G:go async fork|P:start run|I:sp"), ("select", "G:choose race|P:alt|I:sl"),
    ("example", "G:test sample|P:eg case|I:ex"), ("spec", "G:property prop law|P:check rule|I:sc"),
    ("given", "G:with setup where|P:arrange fixture|I:gv"), ("expect", "G:assert should|P:check eq|I:ex"),
    ("forall", "G:for_all any|P:all|I:fa"),
]
CONTEXTUAL = [  # (name, spec, custom regex, note)
    ("len (in refinement)", "G:length size|P:n|I:ln", r"(?<=\{)len(?=[ >=<])"),
]
EFFECTS = [
    ("db", "G:database sql|P:store|I:d"), ("fs", "G:file files io disk|P:|I:f"),
    ("http", "G:net network web|P:https|I:ht"), ("clock", "G:time timer|P:now|I:ck"),
    ("random", "G:rand rng|P:entropy|I:rn"), ("env", "G:environ config|P:getenv|I:ev"),
    ("log", "G:logging print|P:trace|I:lg"), ("task", "G:async concurrency|P:par|I:tk"),
]
PRELUDE = [
    ("len", "G:length size count|P:n sz|I:ln"), ("count", "G:cnt tally num|P:|I:ct"),
    ("filter", "G:where keep select|P:flt|I:fl"), ("map", "G:fmap each apply|P:xform|I:mp"),
    ("fold", "G:reduce foldl inject aggregate|P:acc|I:fd"), ("sum", "G:total add|P:plus|I:sm"),
    ("min", "G:minimum|P:least|I:mn"), ("max", "G:maximum|P:most|I:mx"),
    ("sort", "G:sorted order|P:|I:st"), ("sort_by", "G:sortBy sorted_by order_by sortby|P:sort_on|I:sb"),
    ("group_by", "G:groupBy groupby partition|P:bucket|I:gb"), ("distinct", "G:unique uniq dedup|P:nub|I:ds"),
    ("first", "G:head|P:hd car|I:fs"), ("last", "G:tail|P:end final|I:ls"),
    ("at", "G:get nth index|P:idx|I:a"), ("slice", "G:sub take|P:|I:sl"), ("range", "G:seq iota|P:rng upto|I:rg"),
    ("reverse", "G:rev reversed|P:flip|I:rv"), ("any", "G:some exists|P:anyof|I:an"),
    ("all", "G:every|P:forall|I:al"), ("find", "G:search lookup locate|P:detect|I:fd"),
    ("flat_map", "G:flatMap flatmap concat_map mapcat|P:collect bind|I:fm"), ("join", "G:concat|P:glue|I:jn"),
    ("keys", "G:names|P:ks ids|I:ky"), ("values", "G:vals elems|P:vs|I:vl"),
    ("get", "G:lookup fetch|P:find|I:gt"), ("put", "G:set insert assoc add store|P:|I:pt"),
    ("remove", "G:delete del drop|P:rm without|I:rmv"), ("entries", "G:items pairs|P:kvs|I:en"),
    ("unwrap_or", "G:unwrapOr value_or default getOrElse orElse or_else|P:or_default|I:uo"),
    ("ok_or", "G:okOr ok_or_else|P:or_err to_result|I:oo"), ("str", "G:string to_string tostr to_s|P:text show|I:s"),
    ("split", "G:splitn|P:cut|I:sp"), ("trim", "G:strip|P:trimspace|I:tr"),
    ("lower", "G:lowercase tolower downcase to_lower|P:lcase|I:lw"), ("upper", "G:uppercase toupper upcase to_upper|P:ucase|I:up"),
    ("starts_with", "G:startsWith startswith has_prefix|P:begins_with prefix|I:sw"),
    ("ends_with", "G:endsWith endswith has_suffix|P:suffix|I:ew"), ("replace", "G:subst replace_all|P:sub repl|I:rp"),
    ("matches", "G:regex test|P:re_match|I:mt"), ("abs", "G:absolute fabs|P:magnitude|I:ab"),
    ("pow", "G:power exp|P:expt|I:pw"), ("int", "G:integer to_int toint|P:i64|I:in"),
    ("float", "G:to_float toFloat double|P:f64|I:fl"), ("dec", "G:decimal to_dec|P:|I:dc"),
    ("big", "G:bigint to_big|P:|I:bg"), ("div", "G:divide quot idiv|P:floordiv|I:dv"),
    ("parse_int", "G:parseInt atoi|P:int_of_str str_to_int|I:pi"), ("parse_float", "G:parseFloat atof|P:str_to_float|I:pf"),
    ("parse_dec", "G:parseDecimal|P:str_to_dec|I:pd"),
    ("json.decode", "G:json.parse json.loads json.unmarshal json.from|P:json.read|I:json.dc"),
    ("json.encode", "G:json.stringify json.dumps json.marshal json.to|P:json.write|I:json.ec"),
    ("http.reply", "G:http.respond http.response|P:http.send http.resp|I:http.rp"),
    ("db.has", "G:db.contains db.exists|P:db.hs|I:db.h"), ("db.insert", "G:db.add db.put|P:db.ins|I:db.in"),
    ("db.delete", "G:db.remove db.del|P:db.rm|I:db.dl"), ("clock.now", "G:clock.time clock.current|P:clock.t|I:clock.nw"),
    ("chan", "G:channel make_chan|P:ch|I:cn"), ("send", "G:push emit write|P:put tx|I:sd"),
    ("recv", "G:receive take read|P:rx pop|I:rc"), ("close", "G:shut finish|P:end done|I:cl"),
    ("wait", "G:await sync join|P:get|I:wt"), ("memdb", "G:mem_db fake_db mock_db inmemdb|P:in_memory_db|I:mdb"),
    ("fixed_clock", "G:fake_clock fixedClock mock_clock frozen_clock|P:clock_at|I:fclk"),
]

NOTES = {
    "Float": "`float` is also a conversion function in the prelude, `Float` keeps types and values apart by case.",
    "Chan": "`Tcn` and `Cn` mean nothing to a model; `Channel` is the Go/C# word.",
    "Result": "`Res` clashes with Response; `Either` has the wrong meaning (Left/Right).",
    "Opt": "`Option` is the Rust/Scala/Java word and `Maybe` the Haskell one; both are common.",
    "fn": "`def`/`func`/`fun` are all well known; `fn` is the Rust spelling.",
    "or": "`||` collides with the pipe/bar tokens of match one-liners; grammar change.",
    "is": "`:` collides with type annotations.",
    "then": "`->` collides with return types and match arms.",
    "in": "single token already; nothing to gain.",
    "type": "`struct`/`record` change what the word promises.",
}

# Contexts: '@' is replaced by the name. Types also get <..> args by arity.
ARITY = {"List": 1, "Map": 2, "Opt": 1, "Result": 2, "Chan": 1, "Task": 1, "Entry": 2, "Fn": 2}
KW_CTX = {
    "module": "module m", "intent": '  intent "x"', "needs": "  needs db", "use": "use m", "type": "type A",
    "enum": "enum A=B|C", "fn": "fn f(a:Int)->Int", "req": "  req a>0", "ens": "  ens a>0", "result": "  ens @>0",
    "let": "  let a=1", "var": "  var a=1", "if": "  if a>0", "then": "  @ a", "else": "  else", "match": "  match a",
    "for": "  for a in b", "in": "  for a in b", "while": "  while a", "break": "    break", "continue": "    continue",
    "return": "    return a", "and": "  if a and b", "or": "  if a or b", "not": "  if not a", "is": "  if a is B",
    "true": "  let a=true", "false": "  let a=false", "spawn": "  let t=spawn f(x)", "select": "  select",
    "example": 'example "x"', "spec": 'spec "x"', "given": "  given a=1", "expect": "  expect a==1", "forall": "  forall a:Int",
}


def parse_spec(spec):
    out = []
    for part in spec.split("|"):
        if ":" not in part[:2]:
            continue
        tier, alts = part[0], part[2:]
        for a in alts.split():
            out.append((a, tier))
    return out


def build():
    """Return a list of entries: dict(cat, name, alts, pat, kind)."""
    es = []
    w = r"(?<![\w.])%s(?![\w])"
    for n, s in TYPES:
        es.append(dict(cat="Types", name=n, alts=parse_spec(s), pat=w % re.escape(n), kind="type"))
    for n, s in CONSTRUCTORS:
        es.append(dict(cat="Constructors", name=n, alts=parse_spec(s), pat=w % re.escape(n), kind="ctor"))
    for n, s in KEYWORDS:
        es.append(dict(cat="Keywords", name=n, alts=parse_spec(s), pat=w % re.escape(n), kind="kw"))
    for n, s, pat in CONTEXTUAL:
        es.append(dict(cat="Keywords", name=n, alts=parse_spec(s), pat=pat, kind="ctx"))
    for n, s in EFFECTS:
        es.append(dict(cat="Effects", name=n, alts=parse_spec(s), pat=w % re.escape(n), kind="effect"))
    for n, s in PRELUDE:
        p = re.escape(n)
        pat = r"(?<![\w.])%s(?=\()|(?<=\|>)%s(?![\w(:])" % (p, p)
        es.append(dict(cat="Prelude", name=n, alts=parse_spec(s), pat=pat, kind="fn"))
    return es


# ---------------------------------------------------------------------------------------------
# Splitting a Beak file into code and non-code (strings, comments, intent lines)
# ---------------------------------------------------------------------------------------------
def segments(text):
    segs, code, i, n = [], [], 0, len(text)

    def flush():
        if code:
            segs.append((True, "".join(code)))
            code.clear()

    def lit(s):
        flush()
        segs.append((False, s))

    while i < n:
        c = text[i]
        if text.startswith("--", i):
            j = text.find("\n", i)
            j = n if j < 0 else j
            lit(text[i:j]); i = j
        elif text.startswith('r"""', i) and not (i and (text[i - 1].isalnum() or text[i - 1] == "_")):
            j = text.find('"""', i + 4)
            j = n if j < 0 else j + 3
            lit(text[i:j]); i = j
        elif c == "r" and text.startswith('r"', i) and not (i and (text[i - 1].isalnum() or text[i - 1] == "_")):
            j = text.find('"', i + 2)
            j = n if j < 0 else j + 1
            lit(text[i:j]); i = j
        elif c == '"':
            line_start = text.rfind("\n", 0, i) + 1
            before = ("".join(code) + "") if False else text[line_start:i]
            j = i + 1
            if before.strip() == "intent":
                while j < n and text[j] != '"':
                    j += 2 if text[j] == "\\" else 1
                lit(text[i:j + 1]); i = j + 1
                continue
            buf = ['"']
            while j < n and text[j] != '"':
                if text[j] == "\\":
                    buf.append(text[j:j + 2]); j += 2
                elif text.startswith("{{", j) or text.startswith("}}", j):
                    buf.append(text[j:j + 2]); j += 2
                elif text[j] == "{":
                    k = text.find("}", j)
                    lit("".join(buf)); buf = []
                    code.append("{"); code.append(text[j + 1:k]); code.append("}")
                    flush(); j = k + 1
                else:
                    buf.append(text[j]); j += 1
            buf.append('"')
            lit("".join(buf)); i = j + 1
        else:
            code.append(c); i += 1
    flush()
    return segs


def load_examples():
    files = sorted(glob.glob(os.path.join(ROOT, "examples", "*.beak")))
    out = {}
    for f in files:
        with open(f, encoding="utf-8", newline="") as fh:
            out[os.path.basename(f)] = fh.read().replace("\r\n", "\n")
    return out


EFFECT_LIST = re.compile(r"!\{[^}]*\}|(?<=needs )[^\n]*")


def apply_one(segs, entry, new):
    """Substitute one name in the code of the segmented text. Returns (text, uses)."""
    out, uses = [], 0
    for is_code, s in segs:
        if not is_code:
            out.append(s); continue
        if entry["kind"] == "effect":
            def sub_list(m):
                nonlocal uses
                r, k = re.subn(entry["pat"], lambda _: new, m.group(0))
                uses += k
                return r
            s = EFFECT_LIST.sub(sub_list, s)
        else:
            s, k = re.subn(entry["pat"], lambda _: new, s)
            uses += k
        out.append(s)
    return "".join(out), uses


def spans(segs, entry):
    """(start, end) character spans of the current name's uses in the original text."""
    out, pos = [], 0
    for is_code, seg in segs:
        if is_code:
            if entry["kind"] == "effect":
                for m in EFFECT_LIST.finditer(seg):
                    for k in re.finditer(entry["pat"], m.group(0)):
                        out.append((pos + m.start() + k.start(), pos + m.start() + k.end()))
            else:
                for k in re.finditer(entry["pat"], seg):
                    out.append((pos + k.start(), pos + k.end()))
        pos += len(seg)
    return out


def touching(text, sp, enc):
    """Tokens that overlap each span: average and maximum over the spans (ASCII text: bytes = chars)."""
    ids = enc.encode(text)
    bounds, at = [], 0
    for t in ids:
        n = len(enc.decode_single_token_bytes(t))
        bounds.append((at, at + n)); at += n
    counts = [sum(1 for a, b in bounds if a < e and b > s0) for s0, e in sp]
    return counts


def total(texts):
    return [sum(tok(t, e) for t in texts) for e in ENCS]


# ---------------------------------------------------------------------------------------------
def contexts(entry, name):
    k, cur = entry["kind"], entry["name"]
    if k == "type":
        a = ARITY.get(cur, 0)
        t = name + ("<" + ",".join(["Int", "Str"][:a]) + ">" if a and not name.startswith("(") else "")
        return ["fn f(a:%s)->%s" % (t, t), "  let v:%s =x" % t]
    if k == "ctor":
        if cur == "None":
            return ["  return " + name, "    %s->0" % name]
        return ["  %s(a)" % name, "    %s(x)->x" % name]
    if k in ("kw", "ctx"):
        if k == "ctx":
            return ["  req len(a)>0".replace("len", name), "  a:Str{%s>=1}" % name]
        c = KW_CTX.get(cur, "  @ a")
        if "@" not in c:
            c = c.replace(cur, "@", 1) if cur in c else "  @ a"
        return [c.replace("@", name), "x\n" + c.replace("@", name) + "\n  y"]
    if k == "effect":
        return ["fn f()->Int!{%s}" % name, "  needs %s,log" % name]
    return ["  let a=%s(xs,b)" % name, "  xs|>%s(.a)" % name]


def rowfor(entry, name, tier, segs_all, base, texts_orig=()):
    cur = entry["name"] if name is None else name
    nm = entry["name"] if name is None else name
    probe = "len" if (name is None and entry["kind"] == "ctx") else nm
    bare = [tok(probe, e) for e in ENCS]
    sp = [tok(" " + probe, e) for e in ENCS]
    cx = contexts(entry, probe)
    c1 = [tok(cx[0], e) for e in ENCS]
    c2 = [tok(cx[1], e) for e in ENCS]
    uses, texts = 0, []
    for segs in segs_all:
        t, u = apply_one(segs, entry, nm)
        uses += u; texts.append(t)
    tot = total(texts)
    touch = [0, 0, 0, 0]
    if name is None:
        allc = [[], []]
        for segs, text in zip(segs_all, texts_orig):
            sp_ = spans(segs, entry)
            for i, enc in enumerate(ENCS):
                allc[i] += touching(text, sp_, enc)
        touch = [sum(c) / len(c) if c else 0 for c in allc] + [max(c) if c else 0 for c in allc]
    return dict(name=nm, tier=tier, bare=bare, sp=sp, c1=c1, c2=c2, uses=uses, touch=touch,
                delta=[tot[0] - base[0], tot[1] - base[1]])


def fmt2(p):
    return "%d/%d" % (p[0], p[1])


def sdelta(d):
    return "%+d/%+d" % (d[0], d[1])


# ---------------------------------------------------------------------------------------------
# Identifier casing variants
# ---------------------------------------------------------------------------------------------
RESERVED_EXTRA = set("""len re none all recv name now has decode encode reply insert method body status error
db http json clock random env fs log task read write Request Response memdb fixed_clock seeded mem_fs
Some None Ok Err Step""".split()) - {"Step"}
IDENT = re.compile(r"[A-Za-z_][A-Za-z0-9_]*")
WORD = re.compile(r"[A-Z]?[a-z]+\d*|[A-Z]+(?![a-z])\d*|\d+")


def words(ident):
    if "_" in ident.strip("_"):
        return [w for w in ident.split("_") if w]
    return WORD.findall(ident) or [ident]


def style(ident, how):
    ws = [w.lower() for w in words(ident)]
    lead = "_" if ident.startswith("_") else ""
    if how == "snake":
        return lead + "_".join(ws)
    if how == "camel":
        return lead + ws[0] + "".join(w.capitalize() for w in ws[1:])
    return lead + "".join(w.capitalize() for w in ws)


def reserved(entries):
    r = set(RESERVED_EXTRA) | {"_", "x"}
    for e in entries:
        r.add(e["name"].split(".")[0]); r.add(e["name"].split(".")[-1])
    r |= {n for n, _ in TYPES} | {n for n, _ in CONSTRUCTORS}
    return r


def user_idents(segs_all, res):
    ids = set()
    for segs in segs_all:
        for c, s in segs:
            if c:
                ids |= {m for m in IDENT.findall(s) if m not in res}
    return ids


def recase(segs, mapping):
    return "".join(IDENT.sub(lambda m: mapping.get(m.group(0), m.group(0)), s) if c else s for c, s in segs)


# ---------------------------------------------------------------------------------------------
def main():
    out_path = None
    if "--out" in sys.argv:
        out_path = sys.argv[sys.argv.index("--out") + 1]
    ex = load_examples()
    segs_all = [segments(t) for t in ex.values()]
    assert "".join("".join(s for _, s in segs) for segs in segs_all) == "".join(ex.values())
    base = total(list(ex.values()))
    entries = build()
    W = []
    w = W.append

    w("# Name token costs: generated results\n")
    w("Generated by `tools/measure_names.py` (tiktoken %s; `o200k_base` and `cl100k_base`). Numbers are o200k/cl100k "
      "unless a column says otherwise. This is a PROXY: Claude's tokenizer is not available offline.\n" % getattr(tiktoken, "__version__", "?"))
    w("## Baseline: the five examples\n")
    w("| file | tokens o200k | tokens cl100k | chars |\n|---|---:|---:|---:|")
    for name, t in ex.items():
        w("| %s | %d | %d | %d |" % (name, tok(t), tok(t, CL100), len(t)))
    w("| **total** | %d | %d | %d |\n" % (base[0], base[1], sum(len(t) for t in ex.values())))

    results = []  # (entry, current_row, [alt rows])
    for e in entries:
        cur = rowfor(e, None, "-", segs_all, base, list(ex.values()))
        alts = [rowfor(e, a, t, segs_all, base) for a, t in e["alts"]]
        results.append((e, cur, alts))

    # --- current names that cost more than one token
    w("## Current names that cost more than 1 token\n")
    w("Two views. **bare / +space** = tokens of the name alone and with a leading space. **in context** = how many tokens "
      "touch the name at its real uses in the five examples (average over the uses; max in brackets), o200k/cl100k. "
      "A name that is one token on its own can still cost more in context, because BPE merges it with the punctuation before it "
      "(`:String` is one token, `:` + `Str` is two); this view does not show that, the 'delta 5 files' columns below do. Names with no use in the examples show only the bare view.\n")
    w("| name | category | bare o/c | +space o/c | in context avg (max) o/c | uses |\n|---|---|---|---|---|---:|")
    for e, cur, _ in results:
        t = cur["touch"]
        if max(cur["bare"] + cur["sp"]) > 1 or (cur["uses"] and max(t[0], t[1]) > 1.05):
            ctxs = "%.1f (%d) / %.1f (%d)" % (t[0], t[2], t[1], t[3]) if cur["uses"] else "-"
            w("| `%s` | %s | %s | %s | %s | %d |" % (e["name"], e["cat"], fmt2(cur["bare"]), fmt2(cur["sp"]), ctxs, cur["uses"]))
    w("")

    # --- per-category tables
    w("## All names and alternatives\n")
    w("Columns: tier (G guessable, P plausible, I invented), bare and leading-space tokens (o200k/cl100k), two synthetic "
      "context lines (whole-line tokens), real uses in the five examples and the token delta of the five files when that name "
      "is substituted for the current one (o200k/cl100k; negative = cheaper).\n")
    cat = None
    for e, cur, alts in results:
        if e["cat"] != cat:
            cat = e["cat"]
            w("### %s\n" % cat)
            w("| name | tier | bare | +space | ctx1 | ctx2 | uses | delta 5 files |\n|---|---|---|---|---|---|---:|---|")
        for r in [cur] + alts:
            mark = "**`%s`**" % r["name"] if r is cur else "`%s`" % r["name"]
            w("| %s | %s | %s | %s | %s | %s | %d | %s |" % (
                mark, r["tier"], fmt2(r["bare"]), fmt2(r["sp"]), fmt2(r["c1"]), fmt2(r["c2"]), r["uses"],
                "(current)" if r is cur else sdelta(r["delta"])))
    w("")

    # --- best alternatives
    def best(alts, tiers):
        c = [a for a in alts if a["tier"] in tiers]
        return min(c, key=lambda a: (a["delta"][0] + a["delta"][1], a["name"])) if c else None

    w("## Cheapest alternative per name that is actually used in the examples\n")
    w("'Best G' = cheapest guessable alternative, 'best G+P' = cheapest guessable or plausible, "
      "'best any' = cheapest at all (may be invented). Delta over the five files, o200k/cl100k.\n")
    w("| name | uses | best G | delta | best G+P | delta | best any | delta |\n|---|---:|---|---|---|---|---|---|")
    pick = {"G": {}, "GP": {}, "ANY": {}}
    for e, cur, alts in results:
        if cur["uses"] == 0:
            continue
        bg, bp, ba = best(alts, "G"), best(alts, "GP"), best(alts, "GPI")
        for key, b in (("G", bg), ("GP", bp), ("ANY", ba)):
            if b and b["delta"][0] < 0 and b["delta"][1] <= 0:
                pick[key][e["name"]] = b["name"]
        cell = lambda b: ("`%s` | %s" % (b["name"], sdelta(b["delta"]))) if b else "- | -"
        w("| `%s` | %d | %s | %s | %s |" % (e["name"], cur["uses"], cell(bg), cell(bp), cell(ba)))
    w("")

    # --- scenarios: all substitutions at once
    ent = {e["name"]: e for e in entries}

    def scenario(mapping):
        texts, uses = [], 0
        for segs in segs_all:
            cur = segs
            for name, new in mapping.items():
                t, u = apply_one(cur, ent[name], "\x00%d\x00" % list(mapping).index(name))
                uses += u
                cur = segments(t.replace("\x00", "\x01"))  # keep placeholders out of later patterns
            texts.append(cur)
        final = []
        for cur in texts:
            t = "".join(s for _, s in cur)
            for i, (name, new) in enumerate(mapping.items()):
                t = t.replace("\x01%d\x01" % i, new)
            final.append(t)
        return final, uses

    w("## Adoption scenarios (all substitutions applied together to the five examples)\n")
    w("| scenario | names changed | uses replaced | tokens o200k | tokens cl100k | delta o200k | delta cl100k |\n|---|---:|---:|---:|---:|---:|---:|")
    scen = {}
    for label, key in (("cheapest guessable (G) where it saves", "G"), ("cheapest G or plausible where it saves", "GP"),
                       ("cheapest of all, even invented", "ANY")):
        texts, uses = scenario(pick[key])
        t = total(texts)
        scen[key] = (texts, t)
        w("| %s | %d | %d | %d | %d | %+d (%.1f%%) | %+d (%.1f%%) |" % (
            label, len(pick[key]), uses, t[0], t[1], t[0] - base[0], 100.0 * (t[0] - base[0]) / base[0],
            t[1] - base[1], 100.0 * (t[1] - base[1]) / base[1]))
    notes = []
    for thr in (5, 10, 20):
        m = {}
        for e, cur, alts in results:
            b = best(alts, "G")
            if cur["uses"] and b and -b["delta"][0] >= thr and b["delta"][1] <= 0:
                m[e["name"]] = b["name"]
        texts, uses = scenario(m)
        t = total(texts)
        w("| G alternatives saving at least %d tokens (o200k) on their own | %d | %d | %d | %d | %+d (%.1f%%) | %+d (%.1f%%) |" % (
            thr, len(m), uses, t[0], t[1], t[0] - base[0], 100.0 * (t[0] - base[0]) / base[0],
            t[1] - base[1], 100.0 * (t[1] - base[1]) / base[1]))
        notes.append("- names at >= %d: %s" % (thr, ", ".join("`%s`->`%s`" % kv for kv in m.items()) or "none"))
    w("")
    for n_ in notes:
        w(n_)
    for key in ("G", "GP", "ANY"):
        w("- picks for scenario %s: %s" % (key, ", ".join("`%s`->`%s`" % kv for kv in pick[key].items()) or "none"))
    w("")
    # per-category adoption of cheapest guessable
    w("### Saving by category (cheapest guessable per name, applied by category)\n")
    w("| category | names changed | delta o200k | delta cl100k |\n|---|---:|---:|---:|")
    for c in ("Types", "Constructors", "Keywords", "Effects", "Prelude"):
        m = {n: v for n, v in pick["G"].items() if next(e for e in entries if e["name"] == n)["cat"] == c}
        texts, _ = scenario(m)
        t = total(texts)
        w("| %s | %d | %+d | %+d |" % (c, len(m), t[0] - base[0], t[1] - base[1]))
    w("")

    # --- casing
    res = reserved(entries)
    ids = user_idents(segs_all, res)
    multi = sorted(i for i in ids if len(words(i)) > 1)
    w("## Identifier casing (user-defined names in the five examples)\n")
    w("%d distinct user-defined identifiers, %d of them multi-word (%s). Builtin names are not renamed. "
      "Types and enum cases start uppercase in Beak today (`Upper` types and cases, `lower_case` values), so "
      "rows with lower-case types or upper-case values break the grammar's case rule (D-notes in docs/grammar.md); "
      "they are measured only to show the cost of the casing itself.\n" % (len(ids), len(multi), ", ".join("`%s`" % m for m in multi)))
    w("| values | types and cases | grammar-valid | tokens o200k | tokens cl100k | delta o200k | delta cl100k |\n|---|---|---|---:|---:|---:|---:|")
    for vs in ("snake", "camel", "pascal"):
        for ts in ("pascal", "snake", "camel"):
            mapping = {i: style(i, ts if i[0].isupper() else vs) for i in ids}
            texts = [recase(segs, mapping) for segs in segs_all]
            t = total(texts)
            valid = "yes" if ts == "pascal" and vs in ("snake", "camel") else "no"
            tag = " (today)" if vs == "snake" and ts == "pascal" else ""
            w("| %s%s | %s | %s | %d | %d | %+d | %+d |" % (vs, tag, ts, valid, t[0], t[1], t[0] - base[0], t[1] - base[1]))
    w("")
    w("Per-name view of the multi-word identifiers (tokens in the signature form ` name:`):\n")
    w("| name | snake o/c | camel o/c | Pascal o/c |\n|---|---|---|---|")
    for m in multi:
        cells = []
        for how in ("snake", "camel", "pascal"):
            s = " " + style(m, how)
            cells.append("%s %d/%d" % ("`%s`" % style(m, how), tok(s), tok(s, CL100)))
        w("| `%s` | %s |" % (m, " | ".join(cells)))
    w("")

    text = "\n".join(W) + "\n"
    if out_path:
        with open(out_path, "w", encoding="utf-8", newline="\n") as f:
            f.write(text)
    else:
        sys.stdout.write(text)


if __name__ == "__main__":
    main()
