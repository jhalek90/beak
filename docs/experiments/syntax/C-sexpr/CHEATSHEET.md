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
