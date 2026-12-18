# Beak, style D: terse sigils

One file = one module. Indent 2 spaces; a block is everything indented under its header line.
One statement per line. No spaces needed around `:` `,` `=`. Comments: `// text`.

## Sigils at the start of a line
| sigil | meaning | example |
|---|---|---|
| `@` | module, intent, effects | `@plan "Diff bins" !{db.read,db.write,http}` (`!{}` if pure) |
| `$` | record | `$Event{order:S{>=1},at:I{>=0}}` |
| `%` | enum | `%Action=Create(key:S,qty:I)\|Delete(key:S)` |
| `&` | function | `&backoff(p:Policy,a:I{>=1})I{>=0} "Delay before next try"` |
| `<` | requires (pre) | `< a<=p.max_attempts` |
| `>` | ensures (post) | `> $r<=p.cap_ms` (`$r` = return value) |
| `~` | mutable var | `~n=0` then `n:=n+1` |
| `?` | if / else | `?n>0` block, then `:` block for else |
| `*` | for | `*r:rows` block |
| `??` | match | `??state,event` then arms `Ready(a),Ok->Ok(Succeeded(a))` |
| `^` | early return | `^Err("bad")` |
| `=:` | example | `=:"two orders"` block |
| `=` | expectation (in example) | `=summarize(rows)==[]` |

## Types
`I F B S` (Int Float Bool Str), `[T]` list, `{K:V}` map, `T?` optional, `T!E` result.
Refinement braces after a type: `I{>=0}` `I{1..10}`; on `S` they limit the length: `S{>=1}` `S{1..64}`.
Effects after the return type: `&handle(rq:Request)Response!{http,db.write} "intent"`.
`Step.all` = all cases of a payload-free enum. `Some(x)` `None` `Ok(x)` `Err(e)`. No null, no exceptions.

## Function body
Order: header line (with its intent string), `<` and `>` lines, then statements.
The last expression is the return value.
```
&backoff(p:Policy,a:I{>=1})I{>=0} "Delay before the next try"
  > $r<=p.cap_ms
  min(p.cap_ms,p.base_ms*pow(2,a-1))
```
`x=expr` binds an immutable name. An arm body may be an indented block under `Pat->`.
`expr?` unwraps `Ok`/`Some`, or returns the `Err`/`None` early.

## Expressions
`+ - * / %  == != < <= > >=  && || !`, `x.f`, `f(a,b)`, records `Report{order:o,events:3}`
(`Report{order,events:3}` when the name matches), lists `[a,b]`, maps `{"A1":5}`,
interpolation `"bad {x}"`, lambda `\x->x.n*2`, `\(k,v)->...`, field shorthand `.order`.
Pipeline: `a|f(b)` means `f(a,b)`: `rows|filter(.ok)|map(.n)`; `|` binds loosest.
Enum tests: `a~Create` (Bool); `a.$` = the case name as Str.

## Prelude (same in every style)
`len count(xs, x) contains(xs, x) filter map fold(xs, init, (acc, x) => ...) sort_by group_by keys values min max pow str`.
`group_by(xs, f)` gives `Map<K, List<T>>`; maps iterate in sorted key order; `map` over a map gets `(k, v)`.
`get(m, k)` gives `Opt<V>`. `json.decode<T>(s) -> Result<T, Str>` is written `json.decode<[Reading]>(s)`.
HTTP: `Request{method, body}`; `http.reply(status, value) -> Response` (value sent as JSON).
DB: `db.has(table, key) -> Result<Bool, Str> !{db.read}`, `db.insert(table, key, value) -> Result<(), Str> !{db.write}`.
(Write these with D syntax: `[T]`, `\x->`, `T!E`, no spaces.)

## Examples (run as tests)
```
=:"two orders"
  rows=[Event{order:"ORD-1",step:Placed,at:0}]
  db=memdb({"readings":["k1"]})
  =summarize(rows)==[]
```

## Node ids
Every definition line, statement, `<`/`>` line and match arm ends with an id `#k3a9`
(4 base-36 chars). The formatter assigns them; new code may leave them out.
