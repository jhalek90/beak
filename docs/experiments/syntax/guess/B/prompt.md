You are testing how guessable a NEW programming language is. You know nothing about it except the
cheat sheet below. Do not use any tools and do not read any files: answer from the cheat sheet only.
Write code that follows the cheat sheet's syntax exactly. Keep answers short.

===== CHEAT SHEET =====
# Beak, style B: braces + English keywords

One file = one module. Blocks are `{ ... }`; the `{` ends the header line, `}` sits on its own line.
One statement per line, no semicolons. Comments: `// text`.

## Module
```
module plan {
  intent "What this module is for"
  needs db.read, db.write, http     // effects any fn may use; `needs none` if pure
}
```

## Types
`Int Float Bool Str List<T> Map<K, V> Opt<T> Result<T, E>`.
Refinement braces touch the type name, no space: `Int{>=0}` `Int{1..10}` `Str{len>=1}` `Str{len 1..64}`.
A block `{` always has a space before it.
```
type Event { order: Str{len>=1}, at: Int{>=0} }      // record
enum Step { Placed, Packed, Shipped }
enum Action { Create(key: Str, qty: Int), Delete(key: Str) }
```
Long records/enums may put one field or case per line, each ending with `,`.
`Step.all` = all cases of a payload-free enum, in order. `Opt`: `Some(x)`, `None`.
`Result`: `Ok(x)`, `Err(e)`. No null, no exceptions.

## Functions
```
fn backoff(p: Policy, attempt: Int{>=1}) -> Int{>=0} {
  intent "Delay before the next try"
  req attempt <= p.max_attempts
  ens result <= p.cap_ms
  min(p.cap_ms, p.base_ms * pow(2, attempt - 1))
}
```
Pure by default. Effects go after the return type: `-> Response !{http, db.write} {`.
Order inside the body: `intent`, then `req` / `ens` lines (`result` = return value), then statements.
The last expression is the return value; `return e` returns early.

## Statements
```
let x = expr            // immutable
var n = 0               // mutable, then: n = n + 1
if n > 0 {
  ...
} else {
  ...
}
for r in rows {
  ...
}
match state, event {    // one value, or several separated by commas
  Ready(a), Ok -> Ok(Succeeded(a))
  Waiting(a, _), TimerFired -> Ok(Ready(a + 1))
  _ -> Err("bad event")
}
```
An arm body may also be a block: `Pat -> {` ... `}`.
`expr?` unwraps `Ok`/`Some`, or returns the `Err`/`None` early.

## Expressions
`+ - * / %  == != < <= > >=  and or not`, `x.field`, `f(a, b)`,
records `Report{order: o, events: 3}` (`Report{order, events: 3}` when the name matches),
lists `[a, b]`, maps `{"A1": 5}`, string interpolation `"bad {x}"`,
lambda `x => x.n * 2`, `(k, v) => ...`, field shorthand `.order` = `x => x.order`.
Pipeline: `a |> f(b)` means `f(a, b)`: `rows |> filter(.ok) |> map(.n)`; `|>` binds loosest.
Enum tests: `a is Create` (Bool); `a.case` = the case name as Str.
A `match` can be an expression.

## Prelude (same in every style)
`len count(xs, x) contains(xs, x) filter map fold(xs, init, (acc, x) => ...) sort_by group_by keys values min max pow str`.
`group_by(xs, f)` gives `Map<K, List<T>>`; maps iterate in sorted key order; `map` over a map gets `(k, v)`.
`get(m, k)` gives `Opt<V>`. `json.decode<T>(s) -> Result<T, Str>`.
HTTP: `Request{method, body}`; `http.reply(status, value) -> Response` (value sent as JSON).
DB: `db.has(table, key) -> Result<Bool, Str> !{db.read}`, `db.insert(table, key, value) -> Result<(), Str> !{db.write}`.

## Examples (run as tests)
```
example "two orders" {
  given rows = [Event{order: "ORD-1", step: Placed, at: 0}]
  given db = memdb({"readings": ["k1"]})      // fake store for effectful code
  expect summarize(rows) == []
}
```

## Node ids
Every definition header, statement, `req`/`ens` line and match arm ends with an id `#k3a9`
(4 base-36 chars), after any `{`. The formatter assigns them; new code may leave them out.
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
module retry { #p3pn
  intent "Retry with capped exponential backoff, as a pure state machine"
  needs none
}

type Policy { max_attempts: Int{>=1}, base_ms: Int{>=1}, cap_ms: Int{>=1} } #pfao

enum State { #paz2
  Ready(attempt: Int),
  Waiting(attempt: Int, delay_ms: Int),
  Succeeded(attempts: Int),
  GaveUp(attempts: Int),
}

enum Event { Ok, Fail, TimerFired } #e8l0

fn backoff(p: Policy, attempt: Int{>=1}) -> Int{>=0} { #js40
  intent "Delay before the next try: base doubled per attempt, capped"
  ens result <= p.cap_ms #rzqj
  min(p.cap_ms, p.base_ms * pow(2, attempt - 1)) #xj49
}

fn step(p: Policy, state: State, event: Event) -> Result<State, Str> { #qexg
  intent "One transition; an unexpected event is an error"
  match state, event { #o725
    Ready(a), Ok -> Ok(Succeeded(a)) #ne6t
    Ready(a), Fail -> { #p6gk
      if a >= p.max_attempts { #yl6c
        Ok(GaveUp(a)) #tmtb
      } else {
        Ok(Waiting(a, backoff(p, a))) #ha8c
      }
    }
    Waiting(a, _), TimerFired -> Ok(Ready(a + 1)) #bgqv
    _ -> Err("bad event {event} in state {state.case}") #jfxa
  }
}

fn run(p: Policy, events: List<Event>) -> Result<State, Str> { #vfjr
  intent "Start at Ready(1) and apply events, stopping at the first error"
  var state = Ready(1) #orvi
  for e in events { #wh4a
    state = step(p, state, e)? #wzyx
  }
  Ok(state) #bh2p
}

example "succeeds on the third try" { #zzev
  given p = Policy{max_attempts: 3, base_ms: 100, cap_ms: 1000} #lzkl
  expect run(p, [Fail, TimerFired, Fail, TimerFired, Ok]) == Ok(Succeeded(3)) #u2j9
}

example "Ok while waiting is an error" { #ghrg
  given p = Policy{max_attempts: 3, base_ms: 100, cap_ms: 1000} #y9hv
  expect run(p, [Fail, Ok]) == Err("bad event Ok in state Waiting") #ovox
}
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
module plan { #nmmh
  intent "Diff desired bin quantities against current ones and emit a plan"
  needs none
}

enum Action { #mf8f
  Create(key: Str, qty: Int{>=0}),
  Update(key: Str, from: Int{>=0}, to: Int{>=0}),
  Delete(key: Str),
}

fn plan(desired: Map<Str, Int{>=0}>, current: Map<Str, Int{>=0}>) -> List<Action> { #ivcs
  intent "Create, update or delete so current becomes desired, sorted by key"
  ens len(result) <= len(desired) + len(current) #zncp
  let changes = desired #s4yb
    |> filter((k, q) => get(current, k) != Some(q))
    |> map((k, q) => match get(current, k) {
         Some(old) -> Update(k, old, q)
         None -> Create(k, q)
       })
  let removals = current |> filter((k, _) => contains(keys(desired), k)) |> map((k, _) => Delete(k)) #mp6x
  changes + removals |> sort_by(.key) #ovkw
}

fn counts(actions: List<Action>) -> Str { #qqy7
  intent "One-line summary of a plan"
  let c = actions |> filter(a => a is Create) |> len #xef4
  let u = actions |> filter(a => a is Update) |> len #omkh
  let d = actions |> filter(a => a is Delete) |> len #rrtn
  "create={c} update={u} delete={d}" #c9zw
}

example "create, update and delete" { #rv7h
  given desired = {"A1": 5, "B2": 3, "C3": 0} #mkl5
  given current = {"B2": 3, "C3": 2, "D4": 1} #wtzu
  expect plan(desired, current) == [Create("A1", 5), Update("C3", 2, 0), Delete("D4")] #wkm1
}

example "summary line" { #gbf2
  given actions = [Create("A1", 5), Update("C3", 2, 0), Delete("D4")] #hfv4
  expect counts(actions) == "create=1 update=1 delete=1" #yyrc
}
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
