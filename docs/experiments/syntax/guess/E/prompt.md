You are testing how guessable a NEW programming language is. You know nothing about it except the
cheat sheet below. Do not use any tools and do not read any files: answer from the cheat sheet only.
Write code that follows the cheat sheet's syntax exactly. Keep answers short.

===== CHEAT SHEET =====
# Beak, style E: one keyword-first statement per line

Every line starts with a keyword. One statement per line. No nested brackets or parentheses
anywhere: build values step by step with `let`. Blocks end with `end`. Indent 2 spaces
(cosmetic). Comments: `-- text`. Strings use `"..."`, with `{name}` interpolation.

## Module
```
module plan
intent "What this module is for"
needs db.read db.write http       -- `needs none` if pure
```

## Types (prefix words, fixed arity, so no brackets)
`Int Float Bool Str`, `List T`, `Map K V`, `Opt T`, `Result T E` (e.g. `Map Str List Int`).
Refinements follow the type: `Int min 0`, `Int range 1 10`, `Str minlen 1`, `Str len 1 64`.
```
record Event
  field order Str minlen 1
  field at Int min 0
end
enum Action
  case Create key Str qty Int
  case Delete key Str
end
```
`all Step` = all cases of a payload-free enum. `Opt`: `Some x` / `None`. `Result`: `Ok x` / `Err e`.

## Functions
```
fn backoff
  intent "Delay before the next try"
  param p Policy
  param attempt Int min 1
  returns Int min 0
  effects none                -- or: effects http db.write
  req attempt <= p.max_attempts
  ens result <= p.cap_ms
  let e = attempt - 1
  let f = call pow 2 e
  let raw = p.base_ms * f
  return call min p.cap_ms raw
end
```
Header lines in this order: `intent`, `param`s, `returns`, `effects`, `req`/`ens`. Then statements.

## Expressions (the part after `=`, `return`, `if`, `req` ...)
One of: an atom (name, `a.b` path, number, string, `.field`);
`atom OP atom` with one operator: `+ - * / % == != < <= > >= and or is`;
`not atom`; `call f atom...`; `try call f atom...` (unwrap `Ok`/`Some` or return the error);
`new Report order o events n` (record, named fields);
`Create k q` (enum case, positional); `list a b c`; `dict "A1" 5 "B2" 3`.
`x is Create` tests a case; `case_of x` is the case name as Str.

## Statements
```
let x = <expr>            var n = 0            set n = n + 1
if <expr>   ...   elif <expr>   ...   else   ...   end
for r in rows   ...   end
match state event          -- one value or several
  case Ready a | Ok        -- patterns separated by |
    return Ok s
  case _
    return Err "bad"
end
return <expr>             do call f a b        -- call for effect
```

## Pipelines (no lambdas: stages take named functions or .fields)
```
let reports = pipe events
  group_by .order
  map to_report            -- to_report is a fn of this module
end
```
Each stage is a prelude call whose first argument is the previous value.

## Prelude (same in every style)
`len count(xs, x) contains(xs, x) filter map fold(xs, init, (acc, x) => ...) sort_by group_by keys values min max pow str`.
`group_by(xs, f)` gives `Map<K, List<T>>`; maps iterate in sorted key order; `map` over a map gets `(k, v)`.
`get(m, k)` gives `Opt<V>`. `json.decode<T>(s) -> Result<T, Str>` is written `call json.decode List Reading s`.
HTTP: `Request{method, body}`; `http.reply(status, value) -> Response` (value sent as JSON).
DB: `db.has(table, key) -> Result<Bool, Str> !{db.read}`, `db.insert(table, key, value) -> Result<(), Str> !{db.write}`.
(Call them the E way: `try call db.has "readings" r.key`.)

## Examples (run as tests)
```
example "two orders"
  given e1 = new Event order "ORD-1" step Placed at 0
  given rows = list e1
  given db = call memdb "readings" "k1"     -- fake store for effectful code
  let got = call summarize rows
  expect got == list
end
```

## Node ids
Every definition line (`module record enum fn example`), statement, `req`/`ens` line and `case`
arm of a match ends with an id `#k3a9` (4 base-36 chars). Not on `field`, `param`, enum `case`,
`intent`, `end`. The formatter assigns them; new code may leave them out.
===== END CHEAT SHEET =====

TASK 1 (write). Write two new programs in this language, each a complete module file. Leave node ids out.
W1 `stock`: a record `Move` (sku: string of length 1..12, delta: Int). A function `levels(moves)`
  that returns a Map from sku to the sum of its deltas (use a pipeline). A function
  `low(levels, threshold: Int{>=0})` that returns the skus whose level is below the threshold,
  sorted. Each module and function has an intent. Add one example for `low`.
W2 `codes`: an enum `Priority` = Low | High(reason: Str). A function `register(code, prio)`, where
  code is a string of length 1..16, with effects db.read and db.write: if table "codes" already has
  the code it returns Ok(false); otherwise, for High it inserts the code with value the reason,
  for Low it inserts the code with value "low", and returns Ok(true). Use a match on prio. It
  ensures nothing extra (no ens), but requires the code not to start with a space (use a `req`
  with a call `starts_with(code, " ")`). Add one example with a fake db.

TASK 2 (read). Here is a program:
```
module retry #p3pn
intent "Retry with capped exponential backoff, as a pure state machine"
needs none

record Policy #pfao
  field max_attempts Int min 1
  field base_ms Int min 1
  field cap_ms Int min 1
end

enum State #paz2
  case Ready attempt Int
  case Waiting attempt Int delay_ms Int
  case Succeeded attempts Int
  case GaveUp attempts Int
end

enum Event #e8l0
  case Ok
  case Fail
  case TimerFired
end

fn backoff #js40
  intent "Delay before the next try: base doubled per attempt, capped"
  param p Policy
  param attempt Int min 1
  returns Int min 0
  effects none
  ens result <= p.cap_ms #rzqj
  let e = attempt - 1 #xj49
  let f = call pow 2 e #qexg
  let raw = p.base_ms * f #o725
  return call min p.cap_ms raw #ne6t
end

fn step #p6gk
  intent "One transition; an unexpected event is an error"
  param p Policy
  param state State
  param event Event
  returns Result State Str
  effects none
  match state event #yl6c
    case Ready a | Ok #tmtb
      let s = Succeeded a #ha8c
      return Ok s #bgqv
    case Ready a | Fail #jfxa
      if a >= p.max_attempts #vfjr
        let g = GaveUp a #orvi
        return Ok g #wh4a
      else
        let d = call backoff p a #wzyx
        let w = Waiting a d #bh2p
        return Ok w #zzev
      end
    case Waiting a _ | TimerFired #lzkl
      let n = a + 1 #u2j9
      let r = Ready n #ghrg
      return Ok r #y9hv
    case _ #ovox
      let name = case_of state #g0zy
      return Err "bad event {event} in state {name}" #vj3s
  end
end

fn run #z1u5
  intent "Start at Ready(1) and apply events, stopping at the first error"
  param p Policy
  param events List Event
  returns Result State Str
  effects none
  var state = Ready 1 #xkkl
  for e in events #xm8p
    set state = try call step p state e #i4yd
  end
  return Ok state #mdpv
end

example "succeeds on the third try" #hzyr
  given p = new Policy max_attempts 3 base_ms 100 cap_ms 1000 #ed4g
  given evs = list Fail TimerFired Fail TimerFired Ok #f8rf
  given s = Succeeded 3 #ndh3
  given want = Ok s #nu6j
  let got = call run p evs #z799
  expect got == want #fqm2
end

example "Ok while waiting is an error" #tzco
  given p = new Policy max_attempts 3 base_ms 100 cap_ms 1000 #q5j5
  given evs = list Fail Ok #qh9e
  given want = Err "bad event Ok in state Waiting" #s3k6
  let got = call run p evs #hnan
  expect got == want #qmly
end
```
Answer in one line each:
Q1. With p = max_attempts 3, base_ms 100, cap_ms 1000, what does run(p, [Fail, TimerFired, Fail, Fail]) return?
Q2. With the same p, what is backoff(p, 5)?
Q3. Which effects does `step` declare?
Q4. What is the node id of the match arm (or case) that handles TimerFired?
Q5. What does the contract on `backoff` promise?

TASK 3 (fix). In this program, the example "create, update and delete" fails: the plan contains
an unexpected Delete. Find the bug and fix it.
```
module plan #nmmh
intent "Diff desired bin quantities against current ones and emit a plan"
needs none

enum Action #mf8f
  case Create key Str qty Int min 0
  case Update key Str from Int min 0 to Int min 0
  case Delete key Str
end

fn plan_fits #ivcs
  intent "Contract helper: at most one action per key"
  param actions List Action
  param desired Map Str Int
  param current Map Str Int
  returns Bool
  effects none
  let nd = call len desired #zncp
  let nc = call len current #s4yb
  let room = nd + nc #mp6x
  let n = call len actions #ovkw
  return n <= room #qqy7
end

fn plan #xef4
  intent "Create, update or delete so current becomes desired, sorted by key"
  param desired Map Str Int min 0
  param current Map Str Int min 0
  returns List Action
  effects none
  ens call plan_fits result desired current #omkh
  var out = list #rrtn
  let dkeys = call keys desired #c9zw
  for k in dkeys #rv7h
    let wq = call get desired k #mkl5
    let cq = call get current k #wtzu
    match wq cq #wkm1
      case Some q | None #gbf2
        let a = Create k q #hfv4
        let one = list a #yyrc
        set out = out + one #tywt
      case Some q | Some old #tira
        if q != old #gqzm
          let a = Update k old q #u9ur
          let one = list a #oqko
          set out = out + one #n28l
        end
      case _ #t85m
    end
  end
  let ckeys = call keys current #nwu1
  for k in ckeys #wvvo
    let kept = call contains dkeys k #afk7
    if kept #rgc0
      let a = Delete k #fwqs
      let one = list a #x93y
      set out = out + one #per6
    end
  end
  return call sort_by out .key #lcqw
end

fn counts #ydkg
  intent "One-line summary of a plan"
  param actions List Action
  returns Str
  effects none
  var c = 0 #vgjg
  var u = 0 #uuhj
  var d = 0 #vbbk
  for a in actions #osg2
    if a is Create #byzl
      set c = c + 1 #mov0
    elif a is Update
      set u = u + 1 #h32d
    else
      set d = d + 1 #uw0h
    end
  end
  return "create={c} update={u} delete={d}" #so7w
end

example "create, update and delete" #nyi7
  given desired = dict "A1" 5 "B2" 3 "C3" 0 #k74q
  given current = dict "B2" 3 "C3" 2 "D4" 1 #it7s
  given a1 = Create "A1" 5 #xqns
  given a2 = Update "C3" 2 0 #a8u1
  given a3 = Delete "D4" #uvdw
  given want = list a1 a2 a3 #w0uv
  let got = call plan desired current #b49z
  expect got == want #xiq5
end

example "summary line" #b61c
  given a1 = Create "A1" 5 #jrq9
  given a2 = Update "C3" 2 0 #s3vf
  given a3 = Delete "D4" #nalx
  given actions = list a1 a2 a3 #hl6s
  let got = call counts actions #birb
  expect got == "create=1 update=1 delete=1" #abed
end
```
Answer as an edit: "replace #<id> with:" followed by the corrected line(s), nothing else.

OUTPUT FORMAT: exactly these sections, in order:
### W1
```
<code>
```
### W2
```
<code>
```
### READ
Q1: ...
Q2: ...
Q3: ...
Q4: ...
Q5: ...
### FIX
replace #<id> with:
```
<code>
```
### NOTES
One to three lines: what in the cheat sheet was unclear or missing.
