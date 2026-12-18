You are testing how guessable a NEW programming language is. You know nothing about it except the
cheat sheet below. Do not use any tools and do not read any files: answer from the cheat sheet only.
Write code that follows the cheat sheet's syntax exactly. Keep answers short.

===== CHEAT SHEET =====
# Beak, style C: S-expressions

Everything is `(head arg arg ...)`. Indent 2 spaces per open form (formatter's job, not meaning).
Comments: `; text`.

## Module
```
(module plan
  (intent "What this module is for")
  (needs db.read db.write http))     ; effects any fn may use; (needs) if pure
```

## Types
`Int Float Bool Str (List T) (Map K V) (Opt T) (Result T E)`.
Refinements: `(Int (>= 0))` `(Int (in 1 10))` `(Str (len>= 1))` `(Str (len 1 64))`.
```
(type Event (order (Str (len>= 1))) (at (Int (>= 0))))      ; record
(enum Step Placed Packed Shipped)
(enum Action (Create (key Str) (qty Int)) (Delete (key Str)))
```
`Step.all` = all cases of a payload-free enum, in order. `Opt`: `(Some x)`, `None`.
`Result`: `(Ok x)`, `(Err e)`. No null, no exceptions.

## Functions
```
(fn backoff ((p Policy) (attempt (Int (>= 1)))) (Int (>= 0))
  (intent "Delay before the next try")
  (req (<= attempt p.max_attempts))
  (ens (<= result p.cap_ms))
  (min p.cap_ms (* p.base_ms (pow 2 (- attempt 1)))))
```
Pure by default. Effects: `(effects http db.write)` right after `intent`.
Order: `intent`, `effects`, `req` / `ens` (`result` = return value), then body forms.
The last form is the return value; `(return e)` returns early.

## Statements
```
(let x expr)                ; immutable
(var n 0)  (set n (+ n 1))  ; mutable
(if (> n 0) then-form else-form)     ; use (do f1 f2 ...) for several forms
(when (> n 0) f1 f2)        ; if without else
(for (r rows) f1 f2)
(match [state event]        ; one value, or several in [ ]
  ([(Ready a) Ok] (Ok (Succeeded a)))
  ([(Waiting a _) TimerFired] (Ok (Ready (+ a 1))))
  (_ (Err "bad event")))
```
With a single value: `(match x ((Some v) v) (None 0))`.
`(try e)` unwraps `Ok`/`Some`, or returns the `Err`/`None` early.

## Expressions
Operators are heads: `(+ a b) (== a b) (<= a b) (and a b) (not a)`; field access `p.cap_ms`;
calls `(f a b)`; records `(Report :order o :events 3)`; lists `[a b]`; maps `{"A1" 5 "B2" 3}`;
string interpolation `"bad {x}"`; lambda `(lambda (x) (* x.n 2))`, `(lambda (k v) ...)`;
field shorthand `.order` = `(lambda (x) x.order)`.
Pipeline: `(-> rows (filter .ok) (map .n))` puts each result as the FIRST argument of the next form.
Enum tests: `(is a Create)` (Bool); `a.case` = the case name as Str.

## Prelude (same in every style)
`len count(xs, x) contains(xs, x) filter map fold(xs, init, (acc, x) => ...) sort_by group_by keys values min max pow str`.
`group_by(xs, f)` gives `Map<K, List<T>>`; maps iterate in sorted key order; `map` over a map gets `(k, v)`.
`get(m, k)` gives `Opt<V>`. `json.decode<T>(s) -> Result<T, Str>` is written `(json.decode (List Reading) s)`.
HTTP: `Request{method, body}`; `http.reply(status, value) -> Response` (value sent as JSON).
DB: `db.has(table, key) -> Result<Bool, Str> !{db.read}`, `db.insert(table, key, value) -> Result<(), Str> !{db.write}`.
(Calls above are written in S-expression form: `(db.has "readings" r.key)`.)

## Examples (run as tests)
```
(example "two orders"
  (given rows [(Event :order "ORD-1" :step Placed :at 0)])
  (given db (memdb {"readings" ["k1"]}))      ; fake store for effectful code
  (expect (== (summarize rows) [])))
```

## Node ids
Every definition, statement, `req`/`ens` and match arm carries an id `#k3a9` (4 base-36 chars)
right after its head symbol: `(let #k3a9 x 1)`; for a match arm, as the first item: `(#k3a9 [..] ..)`.
The formatter assigns them; new code may leave them out.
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
(module #p3pn retry
  (intent "Retry with capped exponential backoff, as a pure state machine")
  (needs))

(type #pfao Policy
  (max_attempts (Int (>= 1)))
  (base_ms (Int (>= 1)))
  (cap_ms (Int (>= 1))))

(enum #paz2 State (Ready (attempt Int)) (Waiting (attempt Int) (delay_ms Int)) (Succeeded (attempts Int)) (GaveUp (attempts Int)))

(enum #e8l0 Event Ok Fail TimerFired)

(fn #js40 backoff ((p Policy) (attempt (Int (>= 1)))) (Int (>= 0))
  (intent "Delay before the next try: base doubled per attempt, capped")
  (ens #rzqj (<= result p.cap_ms))
  (min #xj49 p.cap_ms (* p.base_ms (pow 2 (- attempt 1)))))

(fn #qexg step ((p Policy) (state State) (event Event)) (Result State Str)
  (intent "One transition; an unexpected event is an error")
  (match #o725 [state event]
    (#ne6t [(Ready a) Ok] (Ok (Succeeded a)))
    (#p6gk [(Ready a) Fail]
      (if #yl6c (>= a p.max_attempts)
        (Ok #tmtb (GaveUp a))
        (Ok #ha8c (Waiting a (backoff p a)))))
    (#bgqv [(Waiting a _) TimerFired] (Ok (Ready (+ a 1))))
    (#jfxa _ (Err "bad event {event} in state {state.case}"))))

(fn #vfjr run ((p Policy) (events (List Event))) (Result State Str)
  (intent "Start at Ready(1) and apply events, stopping at the first error")
  (var #orvi state (Ready 1))
  (for #wh4a (e events)
    (set #wzyx state (try (step p state e))))
  (Ok #bh2p state))

(example #zzev "succeeds on the third try"
  (given #lzkl p (Policy :max_attempts 3 :base_ms 100 :cap_ms 1000))
  (expect #u2j9 (== (run p [Fail TimerFired Fail TimerFired Ok]) (Ok (Succeeded 3)))))

(example #ghrg "Ok while waiting is an error"
  (given #y9hv p (Policy :max_attempts 3 :base_ms 100 :cap_ms 1000))
  (expect #ovox (== (run p [Fail Ok]) (Err "bad event Ok in state Waiting"))))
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
(module #nmmh plan
  (intent "Diff desired bin quantities against current ones and emit a plan")
  (needs))

(enum #mf8f Action (Create (key Str) (qty (Int (>= 0)))) (Update (key Str) (from (Int (>= 0))) (to (Int (>= 0)))) (Delete (key Str)))

(fn #ivcs plan ((desired (Map Str (Int (>= 0)))) (current (Map Str (Int (>= 0))))) (List Action)
  (intent "Create, update or delete so current becomes desired, sorted by key")
  (ens #zncp (<= (len result) (+ (len desired) (len current))))
  (let #s4yb changes
    (-> desired
      (filter (lambda (k q) (!= (get current k) (Some q))))
      (map (lambda (k q)
        (match (get current k)
          ((Some old) (Update k old q))
          (None (Create k q)))))))
  (let #mp6x removals (-> current (filter (lambda (k _) (contains (keys desired) k))) (map (lambda (k _) (Delete k)))))
  (-> #ovkw (+ changes removals) (sort_by .key)))

(fn #qqy7 counts ((actions (List Action))) Str
  (intent "One-line summary of a plan")
  (let #xef4 c (-> actions (filter (lambda (a) (is a Create))) (len)))
  (let #omkh u (-> actions (filter (lambda (a) (is a Update))) (len)))
  (let #rrtn d (-> actions (filter (lambda (a) (is a Delete))) (len)))
  (return #c9zw "create={c} update={u} delete={d}"))

(example #rv7h "create, update and delete"
  (given #mkl5 desired {"A1" 5 "B2" 3 "C3" 0})
  (given #wtzu current {"B2" 3 "C3" 2 "D4" 1})
  (expect #wkm1 (== (plan desired current) [(Create "A1" 5) (Update "C3" 2 0) (Delete "D4")])))

(example #gbf2 "summary line"
  (given #hfv4 actions [(Create "A1" 5) (Update "C3" 2 0) (Delete "D4")])
  (expect #yyrc (== (counts actions) "create=1 update=1 delete=1")))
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
