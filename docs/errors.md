# Beak error catalog

Generated from `internal/diag` by `go test ./internal/diag -update`; do not edit by hand.
`beak explain CODE` prints the same text. Codes starting with W are warnings and never change
the exit code. Ranges and the JSON form: spec.md section 13.

| code | title | checked from |
|---|---|---|
| [E101](#e101) | tab character | M1a |
| [E102](#e102) | '#' in source text | M1a |
| [E103](#e103) | bad indentation | M1a |
| [E104](#e104) | bad number literal | M1a |
| [E105](#e105) | bad string or interpolation | M1a |
| [E106](#e106) | chained comparison | M1a |
| [E107](#e107) | unexpected token | M1a |
| [E108](#e108) | unclosed or mismatched bracket | M1a |
| [E109](#e109) | line-ending expression not at the end of its line | M1a |
| [E201](#e201) | unknown name | M2a |
| [E202](#e202) | type mismatch | M2a |
| [E203](#e203) | refinement on the wrong type | M2a |
| [E204](#e204) | literal violates a refinement | M2a |
| [E205](#e205) | missing field | M2a |
| [E206](#e206) | unknown field | M2a |
| [E207](#e207) | duplicate definition | M2a |
| [E208](#e208) | type cannot be inferred (add a typed let) | M2a |
| [E209](#e209) | wrong argument count | M2a |
| [E210](#e210) | unused value | M2a |
| [E211](#e211) | match not exhaustive | M2a |
| [E212](#e212) | '?' in a function of another family | M2a |
| [E213](#e213) | ambiguous case name | M2a |
| [E214](#e214) | lambda or spawn refers to a var | M2a |
| [E215](#e215) | table header or row mismatch | M2a |
| [E216](#e216) | table outside an example or spec | M2a |
| [E217](#e217) | assignment to a let or parameter | M2a |
| [E218](#e218) | no equality or order for this type | M2a |
| [E219](#e219) | no generator for a spec parameter | M2a |
| [E220](#e220) | missing intent | M2a |
| [E221](#e221) | break or continue outside a loop | M2a |
| [E223](#e223) | regex literal outside the portable dialect | D11 |
| [E301](#e301) | effect used but not declared | M2b |
| [E302](#e302) | effect outside the module's needs | M2b |
| [E303](#e303) | unknown effect | M2b |
| [E304](#e304) | spawned call exceeds the caller's effects | M2b |
| [E401](#e401) | effectful call in a contract or refinement | M2b |
| [E402](#e402) | contract is not Bool | M2a |
| [E403](#e403) | result outside ens | M2a |
| [E404](#e404) | contract provably false | M2b |
| [E501](#e501) | stale checksum | M1b |
| [E502](#e502) | unknown id | M1b |
| [E503](#e503) | merge conflict on a node | M7 |
| [E504](#e504) | edit result does not parse | M1b |
| [E505](#e505) | sidecar missing or corrupt | M1b |
| [E506](#e506) | op not valid for this node kind | M1b |
| [E601](#e601) | expect failed | M3 |
| [E603](#e603) | spec counterexample | M3 |
| [E604](#e604) | deadlock | M3 |
| [E606](#e606) | result depends on scheduling | M3 |
| [E611](#e611) | overflow | M3 |
| [E612](#e612) | division by zero | M3 |
| [E613](#e613) | req failed | M3 |
| [E614](#e614) | ens failed | M3 |
| [E615](#e615) | refinement check failed | M3 |
| [E616](#e616) | closed channel | M3 |
| [E617](#e617) | conversion out of range | M3 |
| [E701](#e701) | target toolchain missing | M4 |
| [E702](#e702) | dist/ out of date | M4 |
| [E703](#e703) | file in dist/ edited by hand | M4 |
| [E704](#e704) | target test failed under --verify | M4 |
| [E801](#e801) | module name differs from file name | M2a |
| [E802](#e802) | invalid beak.toml | M3 |
| [E803](#e803) | import cycle | M2a |
| [E804](#e804) | unknown module in use | M2a |
| [E901](#e901) | internal error | M1a |
| [W221](#w221) | unused let or var | M2a |
| [W222](#w222) | unreachable match arm | M2a |
| [W305](#w305) | declared effect not used | M2b |
| [W508](#w508) | ids lost in sync | M1b |
| [W509](#w509) | no id sidecar yet | M1b |

## E1xx: syntax and lexing

### E101

**tab character** (checked from M1a)

Tabs are not allowed outside string literals. Indent with 2 spaces per level.

Wrong:

```
fn f()->Int
	intent "one"
	1
```

Right:

```
fn f()->Int
  intent "one"
  1
```

### E102

**'#' in source text** (checked from M1a)

'#' marks node ids only in the edit view (beak show --ids). Canonical .beak text has no ids and no '#'. Delete the ' #id' suffix; notes start with '--'.

Wrong:

```
let x=1 #k2
```

Right:

```
let x=1
```

### E103

**bad indentation** (checked from M1a)

Indentation is a multiple of 2 spaces. A block is exactly 2 deeper than its header, a dedent must land on an enclosing level, and a '|>' continuation line must be deeper than the line it continues.

Wrong:

```
fn f()->Int
   intent "three spaces"
   1
```

Right:

```
fn f()->Int
  intent "two spaces"
  1
```

### E104

**bad number literal** (checked from M1a)

A number is malformed ('1.', '1_', '0x', '1e') or an Int does not fit in 64 bits. Put digits on both sides of '.', use '_' only between digits, and write big values with the 'n' suffix (Big).

Wrong:

```
let big=99999999999999999999
```

Right:

```
let big=99999999999999999999n
```

### E105

**bad string or interpolation** (checked from M1a)

A string is unterminated, has an unknown escape, a lone '}' or a bad '{expr}' part, or interpolates where only a plain string is allowed (intent, literal patterns, refinements). Literal braces are '{{' and '}}'; strings inside '{...}' are not allowed.

Wrong:

```
let s="total: {n} }"
```

Right:

```
let s="total: {n} }}"
```

### E106

**chained comparison** (checked from M1a)

Comparisons do not chain: 'a<b<c' is not allowed. Join two comparisons with 'and'.

Wrong:

```
if 0<x<10
```

Right:

```
if 0<x and x<10
```

### E107

**unexpected token** (checked from M1a)

The parser found a token where the grammar allows something else; 'expected' lists what fits there. A lone '!' is this error too: negation is 'not'.

Wrong:

```
if !done
```

Right:

```
if not done
```

### E108

**unclosed or mismatched bracket** (checked from M1a)

A '(', '[' or '{' is not closed before the end of the file, or a closing bracket does not match the open one. Brackets join lines, so an unclosed one swallows the rest of the file.

Wrong:

```
let xs=[1,2,3
```

Right:

```
let xs=[1,2,3]
```

### E109

**line-ending expression not at the end of its line** (checked from M1a)

A block 'if', a block 'match' and a table end with an indented block, so they must be the last thing on their line and cannot sit inside brackets. Use the inline forms ('if c then a else b', 'match x|A->1|B->2') or bind the value with 'let' first.

Wrong:

```
let y=f(match x
  A->1
  B->2)
```

Right:

```
let y=f(match x|A->1|B->2)
```

## E2xx: names and types

### E201

**unknown name** (checked from M2a)

A name, type, case, field-less module member or module is not defined where it is used. Check the spelling (the fix suggests the closest name when one is near), add a 'use' line for another module, or define it. Names starting with _ are private to their module.

Wrong:

```
fn total(orders:List<Order>)->Int
  intent "Sum of quantities"
  len(order)
```

Right:

```
fn total(orders:List<Order>)->Int
  intent "Sum of quantities"
  len(orders)
```

### E202

**type mismatch** (checked from M2a)

A value has a different type than the place it goes to: an argument, a field, a return value, a branch of if or match, an operand. `+` joins two Str or two lists, never a Str and another type. Beak has no implicit conversions; for numbers the fix wraps the value in float(...), int(...), dec(...), big(...) or str(...), or respells a literal (3 -> 3.0). The parser also reports E202 for an 'if' used as a value without 'else'.

Wrong:

```
fn half(x:Float)->Float
  intent "Half of x"
  x/2
```

Right:

```
fn half(x:Float)->Float
  intent "Half of x"
  x/2.0
```

### E203

**refinement on the wrong type** (checked from M2a)

Comparisons and ranges refine Int, Big, Float and Dec; len refines Str, List and Map; re refines Str. The literal must fit the base type (Int{>=0.5} is wrong), a range must not be empty, and a pattern must compile (RE2 syntax, full match).

Wrong:

```
type Name=Str{>=3}
```

Right:

```
type Name=Str{len>=3}
```

### E204

**literal violates a refinement** (checked from M2a)

A constant (a literal, a negated literal, simple arithmetic on literals, a string without interpolation, or the length of a list or map literal) flows into a refinement type it does not satisfy. Values that are not constant get a runtime check instead, which traps with E615 when it fails.

Wrong:

```
type Qty=Int{>=0}
fn none()->Qty
  intent "Nothing"
  -1
```

Right:

```
type Qty=Int{>=0}
fn none()->Qty
  intent "Nothing"
  0
```

### E205

**missing field** (checked from M2a)

A record literal must give every field: there are no default values. 'expected' lists the record's fields, 'got' the missing ones. Write Box{width,height} when local names match the fields.

Wrong:

```
Box{width:1}
```

Right:

```
Box{width:1,height:2}
```

### E206

**unknown field** (checked from M2a)

The record has no field of that name, the value has no fields at all, or (on an enum value) not every case has the field with the same type. .name on an enum value gives the case name. The fix corrects a typo when one field is close.

Wrong:

```
o.qtty
```

Right:

```
o.qty
```

### E207

**duplicate definition** (checked from M2a)

Two definitions in one scope have the same name: types, enums, functions, fields, cases, parameters, type parameters, example or spec names, or two let/var bindings in the same block (a nested block may shadow). Built-in type names (Int ... Request Response) cannot be redefined.

Wrong:

```
let y=x
let y=x+1
```

Right:

```
let y=x
let z=y+1
```

### E208

**type cannot be inferred (add a typed let)** (checked from M2a)

The checker infers types locally, from arguments and the expected type. An empty list or map, a None, or a generic call whose type parameter shows only in the result (json.decode, chan) needs the type from context: give it with a typed let.

Wrong:

```
let xs=[]
```

Right:

```
let xs:List<Int> =[]
```

### E209

**wrong argument count** (checked from M2a)

A call, a case with payload, a lambda, a pattern or a generic type has more or fewer arguments than its definition: f(a,b) for a function of one parameter, Pin(1) for Pin(x:Int,y:Int), v=>... where (k,v)=>... is expected, Page for Page<T>, for k,v over a List.

Wrong:

```
m|>map(v=>v+1)
```

Right:

```
m|>map((k,v)=>v+1)
```

### E210

**unused value** (checked from M2a)

An expression statement must have type Unit, so a Result is never ignored by accident. Use the value, or discard it on purpose with let _=. The fix adds let _=.

Wrong:

```
db.insert("t",k,v)
```

Right:

```
let _=db.insert("t",k,v)
```

### E211

**match not exhaustive** (checked from M2a)

Some values match no arm. 'expected' lists example patterns that are missing. Arms with a guard do not count toward exhaustiveness. Add the arms, or a _ arm. Numbers and strings need a _ or binder arm. When the match gives Unit, Opt or Result<T,Str> the fix inserts the arms with (), None or Err("unhandled case").

Wrong:

```
match s
  Placed->"placed"
  Packed->"packed"
```

Right:

```
match s
  Placed->"placed"
  Packed->"packed"
  _->"other"
```

### E212

**'?' in a function of another family** (checked from M2a)

x? on an Opt returns None from a function that returns Opt; on a Result it returns the Err from a function that returns Result with the same error type. There is no conversion between Opt and Result: use ok_or(x,e)?. ? cannot be used in a lambda, an example or a spec.

Wrong:

```
fn f(s:Str)->Result<Int,Str>
  intent "Parse"
  Ok(parse_int(s)?)
```

Right:

```
fn f(s:Str)->Result<Int,Str>
  intent "Parse"
  Ok(ok_or(parse_int(s),"not a number")?)
```

### E213

**ambiguous case name** (checked from M2a)

A bare case name must belong to exactly one visible enum, the prelude's Some None Ok Err included. Qualify it with the enum name. When the expected type tells which enum is meant, the fix qualifies it.

Wrong:

```
enum Signal=Ok|Fail
fn f()->Signal
  intent "Ok"
  Ok
```

Right:

```
enum Signal=Ok|Fail
fn f()->Signal
  intent "Ok"
  Signal.Ok
```

### E214

**lambda or spawn refers to a var** (checked from M2a)

Lambdas and spawn arguments capture values, never variables, so no state is shared. Read the var into a let first.

Wrong:

```
var k=1
xs|>map(x=>x+k)
```

Right:

```
var k=1
let step=k
xs|>map(x=>x+step)
```

### E215

**table header or row mismatch** (checked from M2a)

A table's header must name every field of the record exactly once, and every row must give one value per header column, in header order.

Wrong:

```
given rows=Row[key]
  "a"
```

Right:

```
given rows=Row[key,n]
  "a",1
```

### E216

**table outside an example or spec** (checked from M2a)

Tables build test data; they are allowed only in given and expect lines. In code, write a list of record literals.

Wrong:

```
fn rows()->List<Row>
  intent "Rows"
  Row[key,n]
    "a",1
```

Right:

```
fn rows()->List<Row>
  intent "Rows"
  [Row{key:"a",n:1}]
```

### E217

**assignment to a let or parameter** (checked from M2a)

Only a var can be assigned. Parameters, let bindings and loop or pattern binders are fixed. The fix turns the let into a var.

Wrong:

```
let x=0
x=x+1
```

Right:

```
var x=0
x=x+1
```

### E218

**no equality or order for this type** (checked from M2a)

== and != work on every type except Fn, Chan and Task (and values holding them). < <= > >= work on numbers of one type, Str, Bool and payload-free enums only, and so do sort, min, max and map keys.

Wrong:

```
fn bigger(a:Box,b:Box)->Bool
  intent "Compare"
  a<b
```

Right:

```
fn bigger(a:Box,b:Box)->Bool
  intent "Compare"
  a.w<b.w
```

### E219

**no generator for a spec parameter** (checked from M2a)

beak test draws spec inputs from generators; there are none for Fn, Chan and Task. Take plain data as forall parameters and build the rest in given lines.

Wrong:

```
forall f:Fn(Int)->Int
```

Right:

```
forall n:Int
```

### E220

**missing intent** (checked from M2a)

Every function whose name does not start with _ needs an intent line as its first line (D10), so an agent reading the code knows what it is for.

Wrong:

```
fn area(s:Shape)->Int
  s.w*s.h
```

Right:

```
fn area(s:Shape)->Int
  intent "Area of a rectangle"
  s.w*s.h
```

### E221

**break or continue outside a loop** (checked from M2a)

break and continue end or skip one round of the innermost for or while; outside a loop they mean nothing. Use return to leave a function.

Wrong:

```
fn f()
  break
```

Right:

```
fn f()
  return
```

### E223

**regex literal outside the portable dialect** (checked from D11)

A regex written as a string literal (in matches(s,"...") or a re refinement) must use the portable dialect that every target regex engine agrees on: literals, classes, \d \w \s (ASCII only), groups (...) and (?:...), alternation and greedy quantifiers. Flags, named groups, \p{..} classes, \Q..\E, \A, \z, POSIX classes, backreferences and lookaround are errors, as is a pattern that does not compile. A pattern that is not a literal is checked when it runs and never matches.

Wrong:

```
fn f(s:Str)->Bool
  intent "Case-insensitive check"
  matches(s,"(?i)abc")
```

Right:

```
fn f(s:Str)->Bool
  intent "Check for abc in either case"
  matches(s,"[aA][bB][cC]")
```

## E3xx: effects

### E301

**effect used but not declared** (checked from M2b)

The signature is the source of truth for effects: a body may use only the effects its signature declares after the return type. Using an effect means calling a prelude or user function that has it, calling a function value whose Fn type has it, or (for task) spawn, select, a channel operation or a for over a channel. A lambda's effects count for the function it is written in. The fix rewrites the signature with the missing effect. E301 is also reported, without a fix, when a function value with effects goes where its Fn type does not allow them (a lambda passed to a parameter typed Fn(Str)->Bool).

Wrong:

```
fn now_ms()->Int
  intent "The time"
  clock.now()
```

Right:

```
fn now_ms()->Int!{clock}
  intent "The time"
  clock.now()
```

### E302

**effect outside the module's needs** (checked from M2b)

A module's needs line is an optional cap: no function of the module may declare an effect outside it, and 'needs none' means every function is pure. Widen the needs line on purpose, or move the effectful function to another module. Without a needs line the module's effects are inferred (beak show --effects).

Wrong:

```
module report
  intent "Pure reports"
  needs none

fn now_ms()->Int!{clock}
  intent "The time"
  clock.now()
```

Right:

```
module report
  intent "Reports with a clock"
  needs clock

fn now_ms()->Int!{clock}
  intent "The time"
  clock.now()
```

### E303

**unknown effect** (checked from M2b)

The v1 effects are fs (fs.read, fs.write), db (db.read, db.write), http, clock, random, env, log and task. A parent covers its children. The fix corrects a likely typo.

Wrong:

```
fn f()->Int!{time}
```

Right:

```
fn f()->Int!{clock}
```

### E304

**spawned call exceeds the caller's effects** (checked from M2b)

A spawned call runs as a task of the spawning function, so its effects must be within that function's declared effects (and spawn itself needs task). The fix adds the missing effects to the spawning function's signature.

Wrong:

```
fn store_async(r:Row)->Result<Unit,Str>!{task}
  intent "Store in a task"
  wait(spawn store(r))
```

Right:

```
fn store_async(r:Row)->Result<Unit,Str>!{task,db.write}
  intent "Store in a task"
  wait(spawn store(r))
```

## E4xx: contracts

### E401

**effectful call in a contract or refinement** (checked from M2b)

req and ens lines, refinement predicates and spec generators must be pure: they run on every call and in every target, so they may not read a database, the clock or anything else with an effect. Refinement predicates are pure by construction (literals only) and spec generators are built in, so in v1 E401 comes from req and ens lines, lambdas inside them included. Check the condition in the body and return an error value instead.

Wrong:

```
fn load(k:Str)->Result<Row,Str>!{db.read}
  intent "Load a known row"
  req unwrap_or(db.has("rows",k),false)
  ...
```

Right:

```
fn load(k:Str)->Result<Row,Str>!{db.read}
  intent "Load a known row"
  req len(k)>0
  ...
```

### E402

**contract is not Bool** (checked from M2a)

A req or ens line is a condition: its expression must have type Bool.

Wrong:

```
req n
```

Right:

```
req n>0
```

### E403

**result outside ens** (checked from M2a)

result names the return value, so it exists only in ens lines (for a function returning Opt or Result, the Some or Ok value). Elsewhere, bind the value with let. result, req and ens are reserved words: they cannot name a binding.

Wrong:

```
fn f()->Int
  intent "One"
  result
```

Right:

```
fn f()->Int
  intent "One"
  ens result==1
  1
```

### E404

**contract provably false** (checked from M2b)

Simple constant analysis shows the contract can never hold, so every call would trap (E613 for req, E614 for ens). The checker decides only the obvious cases: false, comparisons of constants, a refined value (a parameter, result, len(...)) compared with a constant its refinement rules out, and not, and, or of those. There is no theorem prover: other contracts are checked at run time.

Wrong:

```
fn f(n:Int{>=1})->Int
  intent "Positive"
  req n<0
  n
```

Right:

```
fn f(n:Int{>=1})->Int
  intent "Positive"
  req n<1_000
  n
```

## E5xx: ids and edits

### E501

**stale checksum** (checked from M1b)

The file changed since its ids were last synced, or an edit names a checksum ('sum') that is not the file's current one. Ids shown for an older text may point at the wrong nodes, so nothing is shown or changed. Run 'beak sync' (after a direct text edit) or 'beak show --ids' again, and use the new sum.

Wrong:

```
beak show --ids src/plan.beak   (after editing the text by hand)
```

Right:

```
beak sync src/plan.beak
beak show --ids src/plan.beak
```

### E502

**unknown id** (checked from M1b)

No node of the file has this id. Ids are per file and never reused: a deleted node's id stays retired. Look the id up again with 'beak show --ids FILE'.

Wrong:

```
beak show src/plan.beak --node zz
```

Right:

```
beak show src/plan.beak --node 1k
```

### E503

**merge conflict on a node** (checked from M7)

Two sides of a merge changed the same node (the same id). beak merge keeps OURS for that node and lists the conflict; edit the node by id to settle it. Beak text never holds conflict markers.

Wrong:

```
ours: let n=len(xs) #7
theirs: let n=count(xs,0) #7
```

Right:

```
beak edit with one replace of #7 that keeps the intended line
```

### E504

**edit result does not parse** (checked from M1b)

An edit's text, or the file after the edit, has a syntax error. The whole batch is rejected and nothing is written. Send text in canonical form at indentation 0.

Wrong:

```
{"op":"replace","id":"7","text":"let n=len(xs"}
```

Right:

```
{"op":"replace","id":"7","text":"let n=len(xs)"}
```

### E505

**sidecar missing or corrupt** (checked from M1b)

The id sidecar .beak/ids/<file>.ids is missing, cannot be read or does not fit the file (bad header or rows, duplicate ids or paths). Never edit it by hand. A missing sidecar is made by 'beak sync'; a corrupt one can be deleted and rebuilt with 'beak sync', which gives every node a fresh id.

Wrong:

```
beak show --ids src/new_module.beak   (never synced)
```

Right:

```
beak sync src/new_module.beak
```

### E506

**op not valid for this node kind** (checked from M1b)

An edit op does not fit the node: deleting the module header, an op on an inline node that shares its line (a case of a one-line enum, an inline match arm: replace its line's node instead), two ops touching overlapping lines; from M7 also 'append' on a node without a block or 'rename' on a statement that binds no name.

Wrong:

```
{"op":"replace","id":"3","text":"Packed"}   (#3 is a case of enum Step=Placed|Packed)
```

Right:

```
{"op":"replace","id":"2","text":"enum Step=Placed|Packed|Shipped"}
```

## E6xx: tests and traps

### E601

**expect failed** (checked from M3)

An expect line of an example was false. When it is a comparison, expected and got hold both sides in text form. Fix the code or the expectation.

Wrong:

```
example "sum"
  expect add(1,2)==4
```

Right:

```
example "sum"
  expect add(1,2)==3
```

### E603

**spec counterexample** (checked from M3)

A spec's expect line failed for a generated input. The diagnostic gives the shrunk counterexample and the seed, so the run can be repeated with --seed.

Wrong:

```
spec "abs is positive"
  forall n:Int
  expect abs(n)>0
```

Right:

```
spec "abs is not negative"
  forall n:Int{0..1_000}
  expect abs(n)>=0
```

### E604

**deadlock** (checked from M3)

Every task is blocked (on recv, send or wait), so none can go on. The reference interpreter detects it and traps; generated code may hang instead. Usually a channel is never closed, or a send has no receiver on an unbuffered channel.

Wrong:

```
let ch:Chan<Int> =chan(0)
send(ch,1)
```

Right:

```
let ch:Chan<Int> =chan(1)
send(ch,1)
```

### E606

**result depends on scheduling** (checked from M3)

beak test runs each example that uses task under several schedules, and the results differed. Programs must not depend on which task runs first: sort the results, or collect them in a fixed order.

Wrong:

```
for s in out
  scores=scores+[s]
scores
```

Right:

```
for s in out
  scores=scores+[s]
scores|>sort_by(.sensor)
```

### E611

**overflow** (checked from M3)

Int arithmetic left the 64-bit range, or a Dec exceeded 28 significant digits. Beak traps instead of wrapping. Use Big for large integers.

Wrong:

```
let x=9_223_372_036_854_775_807+1
```

Right:

```
let x=9_223_372_036_854_775_807n+1n
```

### E612

**division by zero** (checked from M3)

Int or Big division or remainder by zero traps (Float gives an infinity). Check the divisor first.

Wrong:

```
total/count
```

Right:

```
if count==0 then 0 else total/count
```

### E613

**req failed** (checked from M3)

A precondition was false on entry: the caller broke the function's contract. Fix the caller, or return an error value instead of requiring.

Wrong:

```
fn half(n:Int)->Int
  intent "Half"
  req n>=0
  n/2
...
half(-4)
```

Right:

```
half(4)
```

### E614

**ens failed** (checked from M3)

A postcondition was false on return: the function broke its own contract. Fix the body (or the ens line).

Wrong:

```
fn inc(n:Int)->Int
  intent "Add one"
  ens result>n
  n-1
```

Right:

```
fn inc(n:Int)->Int
  intent "Add one"
  ens result>n
  n+1
```

### E615

**refinement check failed** (checked from M3)

A value that the checker could not prove flowed into a refinement type and did not satisfy it at run time. Check the value first (if n>=0 ...), or parse untrusted input with json.decode, which returns Err instead of trapping.

Wrong:

```
fn qty(n:Int)->Qty
  intent "As a quantity"
  n
```

Right:

```
fn qty(n:Int)->Opt<Qty>
  intent "As a quantity"
  if n>=0 then Some(n) else None
```

### E616

**closed channel** (checked from M3)

A send on a closed channel, or a second close of one. Close a channel once, from the side that sends, after the last send.

Wrong:

```
close(ch)
send(ch,1)
```

Right:

```
send(ch,1)
close(ch)
```

### E617

**conversion out of range** (checked from M3)

int(x) of a Float, Dec or Big that does not fit Int, or of NaN or an infinity. Check the range first, or keep the value as Big.

Wrong:

```
int(1e30)
```

Right:

```
big(1e30)
```

## E7xx: build and emitters

### E701

**target toolchain missing** (checked from M4)

beak build --verify runs the generated tests with the target's own toolchain (go, python, dotnet), and it is not installed or not on PATH. Install it, or build without --verify.

Wrong:

```
beak build --target go --verify   (no go on PATH)
```

Right:

```
beak build --target go
```

### E702

**dist/ out of date** (checked from M4)

beak build --check found that dist/ differs from what the sources generate. Run beak build and commit dist/ with the sources.

Wrong:

```
beak build --check   (after changing src/)
```

Right:

```
beak build
```

### E703

**file in dist/ edited by hand** (checked from M4)

Generated files start with a DO NOT EDIT header and are rewritten on every build. Change the Beak source instead and rebuild.

Wrong:

```
editing dist/go/orders.go
```

Right:

```
editing src/orders.beak, then beak build
```

### E704

**target test failed under --verify** (checked from M4)

An example or spec passed on the reference interpreter but failed as a generated target test: an emitter bug. Report it with the file and the target.

Wrong:

```
beak build --verify   (a Python test fails)
```

Right:

```
report the emitter bug with the failing example
```

## E8xx: project

### E801

**module name differs from file name** (checked from M2a)

A module's name must equal its file name without .beak, so 'use name' can find it.

Wrong:

```
-- in src/orders.beak
module order
```

Right:

```
-- in src/orders.beak
module orders
```

### E802

**invalid beak.toml** (checked from M3)

beak.toml does not parse, or a value is wrong: an unknown target, a missing name, a language version this toolchain does not know.

Wrong:

```
[project]
targets = ["rust"]
```

Right:

```
[project]
targets = ["go", "python"]
```

### E803

**import cycle** (checked from M2a)

Modules may not use each other in a cycle (a uses b, b uses a, or a module using itself). Move the shared definitions into a third module both use.

Wrong:

```
module a ... use b
module b ... use a
```

Right:

```
module a ... use common
module b ... use common
```

### E804

**unknown module in use** (checked from M2a)

'use name' needs a file name.beak in the same directory (or among the files checked). Prelude modules (json http db clock random env fs log) need no use line.

Wrong:

```
use json
```

Right:

```
-- no use line: json.decode(s) works as is
```

## E9xx: internal

### E901

**internal error** (checked from M1a)

Beak itself failed (a bug), not your program. Please report it with the input file; the exit code is 5.

Wrong:

```
E901 src/plan.beak:1:1 internal error in the type checker: ...
```

Right:

```
report it with src/plan.beak; nothing in the program needs to change
```

## E2xx: names and types

### W221

**unused let or var** (checked from M2a)

A let or var binding is never read. Remove it, use it, or name it _ (or _name) to discard on purpose. A warning: the exit code does not change.

Wrong:

```
let n=len(xs)
0
```

Right:

```
let _=len(xs)
0
```

### W222

**unreachable match arm** (checked from M2a)

The arms above already match every value this arm matches (arms with a guard do not count), so it never runs. Move it up or delete it; the fix deletes it. A warning: the exit code does not change.

Wrong:

```
match s
  _->0
  Placed->1
```

Right:

```
match s
  Placed->1
  _->0
```

## E3xx: effects

### W305

**declared effect not used** (checked from M2b)

The signature declares an effect the body never uses, so callers must declare it too for nothing. A declared parent (db) counts as used when the body uses one of its children. Effects used only in req or ens lines do not count (contracts must be pure, E401). The fix removes the unused effects.

Wrong:

```
fn add(a:Int,b:Int)->Int!{log}
  intent "Sum"
  a+b
```

Right:

```
fn add(a:Int,b:Int)->Int
  intent "Sum"
  a+b
```

## E5xx: ids and edits

### W508

**ids lost in sync** (checked from M1b)

After a direct text edit, beak sync (or beak fmt) could not match a node of the old text to any node of the new one, so its id is retired and never reused. This is expected for deleted nodes; for an edited node the new node got a fresh id. Edit through ids to keep them.

Wrong:

```
-- deleted the line 'let n=len(xs)' #7 by hand, then beak sync
```

Right:

```
W508 src/plan.beak:1:1 #7 id lost in sync: let n (was at 2.1)
```

### W509

**no id sidecar yet** (checked from M1b)

beak check found a file in a project that has no id sidecar in .beak/ids/ yet, usually a new file that was never synced. Checking goes on and the exit code is not affected, but beak show --ids and beak edit need the sidecar (they stop with E505). Run 'beak sync' (or 'beak fmt') and commit the sidecar with the file.

Wrong:

```
beak check src/new_module.beak   (never synced: W509)
```

Right:

```
beak sync src/new_module.beak
```
