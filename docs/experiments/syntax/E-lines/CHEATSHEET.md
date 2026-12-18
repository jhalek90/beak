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
