You are testing how guessable a NEW programming language is. You know nothing about it except the
cheat sheet below. Do not use any tools and do not read any files: answer from the cheat sheet only.
Write code that follows the cheat sheet's syntax exactly. Keep answers short.

===== CHEAT SHEET =====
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
@retry "Retry with capped exponential backoff, as a pure state machine" !{} #p3pn
$Policy{max_attempts:I{>=1},base_ms:I{>=1},cap_ms:I{>=1}} #pfao
%State=Ready(attempt:I)|Waiting(attempt:I,delay_ms:I)|Succeeded(attempts:I)|GaveUp(attempts:I) #paz2
%Event=Ok|Fail|TimerFired #e8l0

&backoff(p:Policy,attempt:I{>=1})I{>=0} "Delay before the next try: base doubled per attempt, capped" #js40
  > $r<=p.cap_ms #rzqj
  min(p.cap_ms,p.base_ms*pow(2,attempt-1)) #xj49

&step(p:Policy,state:State,event:Event)State!S "One transition; an unexpected event is an error" #qexg
  ??state,event #o725
    Ready(a),Ok->Ok(Succeeded(a)) #ne6t
    Ready(a),Fail-> #p6gk
      ?a>=p.max_attempts #yl6c
        Ok(GaveUp(a)) #tmtb
      :
        Ok(Waiting(a,backoff(p,a))) #ha8c
    Waiting(a,_),TimerFired->Ok(Ready(a+1)) #bgqv
    _->Err("bad event {event} in state {state.$}") #jfxa

&run(p:Policy,events:[Event])State!S "Start at Ready(1) and apply events, stopping at the first error" #vfjr
  ~state=Ready(1) #orvi
  *e:events #wh4a
    state:=step(p,state,e)? #wzyx
  Ok(state) #bh2p

=:"succeeds on the third try" #zzev
  p=Policy{max_attempts:3,base_ms:100,cap_ms:1000} #lzkl
  =run(p,[Fail,TimerFired,Fail,TimerFired,Ok])==Ok(Succeeded(3)) #u2j9

=:"Ok while waiting is an error" #ghrg
  p=Policy{max_attempts:3,base_ms:100,cap_ms:1000} #y9hv
  =run(p,[Fail,Ok])==Err("bad event Ok in state Waiting") #ovox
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
@plan "Diff desired bin quantities against current ones and emit a plan" !{} #nmmh
%Action=Create(key:S,qty:I{>=0})|Update(key:S,from:I{>=0},to:I{>=0})|Delete(key:S) #mf8f

&plan(desired:{S:I{>=0}},current:{S:I{>=0}})[Action] "Create, update or delete so current becomes desired, sorted by key" #ivcs
  > len($r)<=len(desired)+len(current) #zncp
  changes=desired|filter(\(k,q)->get(current,k)!=Some(q))|map(\(k,q)->??get(current,k) #s4yb
    Some(old)->Update(k,old,q)
    None->Create(k,q))
  removals=current|filter(\(k,_)->contains(keys(desired),k))|map(\(k,_)->Delete(k)) #mp6x
  changes+removals|sort_by(.key) #ovkw

&counts(actions:[Action])S "One-line summary of a plan" #qqy7
  c=actions|filter(\a->a~Create)|len #xef4
  u=actions|filter(\a->a~Update)|len #omkh
  d=actions|filter(\a->a~Delete)|len #rrtn
  "create={c} update={u} delete={d}" #c9zw

=:"create, update and delete" #rv7h
  desired={"A1":5,"B2":3,"C3":0} #mkl5
  current={"B2":3,"C3":2,"D4":1} #wtzu
  =plan(desired,current)==[Create("A1",5),Update("C3",2,0),Delete("D4")] #wkm1

=:"summary line" #gbf2
  actions=[Create("A1",5),Update("C3",2,0),Delete("D4")] #hfv4
  =counts(actions)=="create=1 update=1 delete=1" #yyrc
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
