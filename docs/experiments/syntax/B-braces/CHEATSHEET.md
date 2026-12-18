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
