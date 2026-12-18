# Beak cheat sheet (v0.2)

One file = one module, `name.beak`. Indent 2 spaces, one statement per line, tight spacing (`f(a+1,x:Int)`).
`lower_case` values, functions, fields; `UpperCase` types and cases. Notes: `-- text`, one line; nothing else.

```
module plan
  intent "What this module is for"
  needs db,clock -- optional effect cap; `needs none` = pure
use orders -- then orders.f(x)
```

## Types
`Int` (64-bit, overflow traps) `Big` `Float` `Dec` `Str` `Bool` `Unit` `List<T>` `Map<K,V>` `Opt<T>` `Result<T,E>`.
Refinements: `Int{>=0}` `Int{1..30}` `Str{len>=1}` `Str{len 1..64}` `Str{re r"[A-Z]{3}"}`.
```
type Event -- record
  order:Str{len>=1}
  at:Int{>=0}
type Qty=Int{>=0} -- alias
enum Step=Placed|Packed|Shipped
enum Action -- with payloads: one case per line
  |Create(key:Str,qty:Qty)
  |Delete(key:Str)
```
`Step.all` lists the cases; `a.name` is the case name. `Some(x) None Ok(x) Err(e)`; no null, no exceptions.

## Functions
```
fn store(rows:List<Event>)->Result<Int,Str>!{db.write}
  intent "What it does"
  req len(rows)>0
  ens result<=len(rows) -- result = the (Ok) return value
  var n=0
  for r in rows
    db.insert("events",r.order,r)?
    n=n+1
  Ok(n)
```
Pure unless `!{...}` follows the return type. Effects: `db db.read db.write fs http clock random env log task`.
`intent` required (except `_name` fns). Contracts are pure. Last expression = result; `return e` exits.
`x?` unwraps `Ok`/`Some` or returns the `Err`/`None`. Discard: `let _=f(x)`.

## Statements and expressions
`let x=e` `var x=e` `x=e` `if`/`else if`/`else` `for x in xs` `for k,v in m` `while c` `break` `continue`.
```
match state,signal
  Ready(a),Success->Ok(Done(a))
  Ready(a),Failure if a>=3->Ok(GaveUp(a))
  _,_->Err("bad {signal.name}")
```
`let v=match x` (arms below) works; one-line: `if c then a else b`, `match get(m,k)|Some(v)->v|None->0`.
Operators: `+ - * / %` (`+` also joins Str and List), `== != < <= > >=`, `and or not`, `x in xs`, `a is Create`.
Records `Event{order:"A",at:1}` (`Event{order,at}` if names match), lists `[a,b]`, maps `{"k":1}`.
Lambdas `x=>x*2`, `(k,v)=>v>0`; `.order` means `x=>x.order`.
Pipeline `a|>f(b)` is `f(a,b)`, tighter than `==`, looser than `+`; 3+ stages one per line:
```
events
  |>group_by(.order)
  |>map((order,evs)=>len(evs))
  |>values
```
Generic calls get types from context: `let r:Result<Event,Str> =json.decode(s)`.
Strings: `"n={n}"` interpolates, `{{` `}}` are braces, `r"raw\d"`, `r"""` multi-line raw `"""`.
Numbers: `1_000 0x1F 1.5 1e3 12.50d 123n`. No implicit conversions: `float(i)`, `int(f)`, `str(x)`.

## Prelude
`len count filter map fold(xs,init,(acc,x)=>...) sum min max sort_by group_by distinct at range keys values get put remove unwrap_or`.
On a Map, `filter`/`map` take `(k,v)=>` and return a Map; maps iterate in key order.
`json.decode` `http.reply(status,value)` `db.has db.insert` `clock.now()`.

## Tasks (effect `task`)
`let ch:Chan<Job> =chan(8)` `send(ch,v)` `recv(ch)` gives Opt, `close(ch)`, `for j in ch` (until closed),
`let t=spawn f(x)` `wait(t)`. `select` arms: `v=recv(ch)->...`, `else->...`. Tasks share only channels.

## Examples and specs (run by `beak test`)
```
example "two orders"
  given db=memdb({"events":[]}) -- effect fake
  given evs=Event[order,at] -- table: header, then one row per line
    "ORD-1",10
    "ORD-2",12
  expect summarize(evs)==[]
spec "no more reports than events"
  forall evs:List<Event>
  expect len(summarize(evs))<=len(evs)
```
Edit by node id: `beak show --ids`, then `beak edit`.
