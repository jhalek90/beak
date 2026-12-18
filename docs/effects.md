# Beak effects, contracts and test checks (M2b)

Status: **proposed**. This is how `internal/types` checks effects (spec.md section 8), the task
and channel rules (section 9), contracts (10.1) and the static side of examples and specs
(10.3 to 10.5). Running examples and specs is M3. Open questions found while building it are
items 31 to 39 of spec.md section 19. The full list of codes is [errors.md](errors.md).

## 1. The effects

| effect | parent | used by (prelude) | blocking |
|---|---|---|---|
| `fs` | | covers `fs.read` and `fs.write` | yes |
| `fs.read` | `fs` | `fs.read` | yes |
| `fs.write` | `fs` | `fs.write` | yes |
| `db` | | covers `db.read` and `db.write` | yes |
| `db.read` | `db` | `db.has`, `db.get` | yes |
| `db.write` | `db` | `db.insert`, `db.delete` | yes |
| `http` | | `http.get` (`http.reply` is pure) | yes |
| `clock` | | `clock.now` | no |
| `random` | | `random.int` | no |
| `env` | | `env.get` | no |
| `log` | | `log.info` | no |
| `task` | | `chan`, `send`, `recv`, `close`, `wait`, and `spawn`, `select`, `for x in ch` | yes |

Any other name is `E303` (with a fix for a likely typo), wherever it is written: a signature, a
`Fn` type, a `needs` line. A parent covers its children: a function declaring `!{db}` may use
`db.read` and `db.write`; one declaring `!{db.read}` may not call a function declaring `!{db}`.
Blocking effects (D1) decide which functions the async emitters make async; `beak show --effects`
marks them.

## 2. Uses

A function's **used effects** are collected from its body (its `req`/`ens` lines are apart, see
section 5):

| construct | uses |
|---|---|
| a call of a prelude function | the effects in its prelude signature |
| a call of a user function (`f(x)`, `x\|>f`, `m.f(x)`) | the effects its signature declares (never its body: the signature is the source of truth) |
| a call of a function value (a parameter or a `let` of type `Fn(A)->B!{e}`) | the effects in that `Fn` type |
| a lambda written in the body | everything its body uses, whether or not it is called |
| a prelude higher-order function (`map`, `filter`, `fold`, `any`, ...) | its own effects (none) plus those of its function argument: a lambda's body, or the `Fn` type of a named function or value |
| `spawn f(x)` | `task`, plus what the call uses |
| `select`, `for x in ch` | `task` |

The check, after the function's body type-checks with no error (otherwise effect diagnostics
would follow from the type errors and are left out):

- **E301** for each used effect that no declared effect covers, reported at its first use. The
  fix replaces the function node with its text and the signature's effect list extended (the
  declared order kept, the missing effects appended, children of a declared parent dropped).
  `beak edit` applies it as is; the body goes along unchanged.
- **E304** instead of E301 when the use is inside a `spawn` (the spawned call, or its
  arguments): a spawned call's effects must be within the spawning function's (spec 9). Same fix.
- **W305** for each declared effect that covers no use. The fix removes the unused effects (and
  adds any missing ones). An effect used only in a contract does not count.

Not effect polymorphism: a user function that calls a `Fn` parameter must declare that
parameter's effects itself, and it cannot be generic over them (spec 8, v1).

## 3. Function types

A `Fn` type lists the effects its values may have: `f:Fn(Int)->Int!{db.read}`. A lambda's type
gets the effects its body uses; a named function's value gets its declared effects. When a
function value goes where a `Fn` type is expected (an argument of a user function, a typed
`let`, a return value, a record field), its effects must be covered by that type's, or it is
**E301** without a fix ("add the effect to that Fn type or remove the call"). The parameters of
prelude higher-order functions are the exception: they take any effects, and the call has them
(section 2). Effects inside other types (`List<Fn(Int)->Int>`) are not compared in v1.

## 4. Modules

- `needs a,b` is a cap: a function that declares an effect outside it is **E302** (no fix: widen
  the line on purpose or move the function). `needs none` means every function is pure. An E301
  fix never widens `needs`; when the missing effect is outside it, the E301 message says so and
  the fixed file then reports E302.
- Without a `needs` line, the module's effects are **inferred**: the union of its functions'
  declared effects. `beak show FILE --effects` prints it:

```
-- examples/ingest.beak effects
module ingest inferred clock,db.read,db.write needs db,clock
fn store_all db.read,db.write blocking
fn handle db.read,db.write,clock blocking
```

  One line per function: its declared effects (`pure` when none), `used ...` when the body uses
  fewer or other effects than declared, `blocking` when it has a blocking effect. `--json` prints
  one object: `{"file","module","needs","inferred","blocking","fns":[{"name","declared","used","blocking"}]}`
  (`needs` is `null` without a needs line, `[]` for `needs none`).

## 5. Contracts

- `req` and `ens` lines are `Bool` (**E402**); `result` exists only in `ens` (**E403**) and is
  the `Ok`/`Some` value for a function returning `Result`/`Opt` (the `ens` then holds on
  `Err`/`None`). `req`, `ens` and `result` are keywords, so they cannot name a binding (a syntax
  error, E107).
- Contracts must be pure: any effect used in a `req` or `ens` line, a lambda inside it included,
  is **E401** (one per call).
- Refinement predicates are pure by construction (comparisons, ranges, `len` and `re` with
  literals only, grammar 4.1), and spec generators are built in, so they cannot raise E401 in v1.
- **E404** reports a contract that simple constant analysis proves false: `false`; comparisons of
  number or string constants; a value with a number refinement (a parameter, `result`, `len(...)`
  which is `Int{>=0}`) compared with a constant the refinement rules out (`req n<0` with
  `n:Int{>=1}`, `ens result<0` for a return type `Int{>=0}`); and `not`, `and`, `or` of those.
  Anything else is checked at run time (E613, E614). Only after the function type-checks clean.

## 6. Tasks and channels (spec 9, D10)

Static checks, all part of typing and effects:

- `Chan<T>` is typed: `send(ch,v)` needs `v:T`, `recv(ch)` gives `Opt<T>`, `for x in ch` binds
  `x:T`, a `select` arm `v=recv(ch)` binds `v:Opt<T>` and needs a `Chan` (E202).
- `spawn` takes a call and gives `Task<T>`; `wait(t)` gives `T`. A spawned call's effects must
  be within the caller's (E304), and every task or channel operation needs `task` (E301).
- No shared mutable state: a lambda (at any depth) or a `spawn` argument that refers to a `var`
  is **E214**. Every value is immutable; channels are the only shared objects. `Chan` and `Task`
  have no equality (E218) and no spec generator (E219).
- Structured concurrency (a function waits for the tasks it spawned before it returns) and
  deadlock detection are runtime semantics of the interpreter (M3): a deadlock traps with
  **E604**, which the checker never reports. No static deadlock analysis is in v1.

## 7. Examples and specs (static side; running them is M3)

- Example names are unique per file, and spec names too (E207).
- `expect` lines are `Bool` (E202); `given` lines bind names in order.
- Tables (`Type[f1,f2]` and rows) only in `given` and `expect` lines (E216); header and rows
  must fit the record (E215).
- `forall` parameters are typed (the grammar requires it) and need a generator: no `Fn`, `Chan`
  or `Task` anywhere in the type (E219). The checker lists them in `Info.Generators` with their
  refined types, so the interpreter draws only values that satisfy the refinements; the types
  dump prints them as `forall name:Type`.
- Effects in examples and specs are served by fakes (spec 10.4), so they need no declaration.
  `given db=memdb(...)` (a `given` named after an effect module) installs a fake; its value must
  be a fake (`memdb`, `fixed_clock`, `seeded`, `mem_fs`), otherwise E202.

## 8. Order and cascades

`beak check` reports per file: syntax (E1xx), then for a file that parses, the sidecar check,
then names and types, effects, contracts, and the example and spec checks (E215, E216, E219), each
group by position. A definition with type errors gets no effect or contract diagnostics, and a
signature with an unknown effect (E303) gets no E301 or W305. `diag.Phase` gives each code's
group.
