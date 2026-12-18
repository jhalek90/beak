# The Beak IR (M4)

Status: implemented (`internal/ir`, milestone M4a; the select sink fixed in M4b; `Let.Fake`
names the effect and the gaps a second emitter would hit are written down since the pre-M5
review). The IR is the contract between the front end
and every emitter (Python M4, Go M5, C# M6): an emitter reads only the IR and never the syntax
tree or the checker. Runtime meaning is fixed by [semantics.md](semantics.md); this document says
how the IR spells it. spec.md section 14 gives the pipeline.

## 1. Pipeline

```
[]*types.Info (checked, no errors; ids attached when the sidecar matches)
  -> ir.Lower      *ir.Program   (deterministic; never panics: an unexpected shape is an error)
  -> ir.Dump       stable text   (beak build --dump-ir, golden tests in testdata/ir/)
  -> emit.Emitter  []emit.File   (dist/<target>/)
```

`Lower` takes every module of a run (used modules included) and keeps their order. The same input
always gives the same IR and the same dump (`TestDeterministic`). `FuzzLower` lowers every
program the checker accepts and fails on any error.

## 2. Program, modules, definitions

| node | fields |
|---|---|
| `Program` | `Modules` in input order (not sorted by `Uses`: a target that needs a module's dependencies first sorts them itself) |
| `Module` | `Name`, `File`, `Intent`, `Needs` (nil when absent), `Uses`, `Types`, `Funcs`, `Tests` (all in source order). `Uses` never forms a cycle (the checker reports `E803`), so one target package per module is possible. |
| `TypeDef` | a record (`Fields`) or an enum (`Cases` with `Index` = declaration order); `Params` for generics. Aliases are gone: their uses are the resolved type (with the alias's refinements). |
| `Func` | `TParams` (type parameter names), `Params`, `Ret`, `Effects` (declared), `Intent`, `Req`, `Ens`, `EnsUnwrap` (the result is `Opt`/`Result`: `ens` sees the `Some`/`Ok` payload as `result` and is skipped on `None`/`Err`), `Body` |
| `Contract` | `Code` (`E613` req, `E614` ens), `Pre` statements, `Cond`, `Text` (the Beak source) |
| `Test` | an example or a spec (`Spec`, `Forall` with refined types), `Body`: `given` lets, `Expect` lines and the temporaries they need. A spec's `Forall` parameters are its inputs; the cases come from `emit.Config.Specs`, not from the IR. |

Every line-level node carries `Src`: the sidecar id (empty without a sidecar) and `line:col`.
`Src.At()` gives `#id` or `line:col`; trap messages and source-map comments use it.

## 3. Types

`Type` has a `Kind` (`Int Big Float Dec Str Bool Unit List Map Chan Task Fn Named Param Never`),
`Args`, `Ret` and `Effects` (Fn), `Module`/`Name`/`Enum` (Named; `Module` is empty for the
prelude types `Opt Result Entry Request Response Fake`), `Name` (Param) and `Refine` (the
predicates at this level). Generics are erased: a type parameter stays `Param` in signatures, and
every expression carries the instantiated type the checker inferred. So a `Call` of a generic
function has the instantiated `T` (`Int`) while the callee's `Ret` is a `Param`: a target that
erases generics to a top type converts the result at the call; one with its own generics may
instantiate instead.

The prelude types are not defined in the IR (their `Module` is empty); every target's runtime
provides them as `internal/types/prelude.txt` declares them: `enum Opt<T>` (`Some(value:T)`,
`None`), `enum Result<T,E>` (`Ok(value:T)`, `Err(error:E)`), records `Entry<K,V>` (`key`,
`value`), `Request` (`method:Str`, `body:Str`), `Response` (`status:Int`, `body:Str`) and `Fake`
(`effect:Str`, the value of `memdb(...)` and the other fake constructors).

A refinement predicate (`Pred`) is `PCmp` (`Op Lo`), `PRange` (`Lo..Hi`), `PLenCmp`, `PLenRange`
or `PRe` (`Re`, matched in full in the portable dialect, semantics.md 9). `Lo` and `Hi` are exact
rationals as text (`5`, `-1/2`); `Text` is the Beak spelling for messages (`>=0`, `len 1..8`).

## 4. Statements

| statement | meaning |
|---|---|
| `Let Name Type Value Mutable Given Fake` | bind a new local (`var` when `Mutable`; `Given` for example lines; `Fake` names the effect module when a `given` installs an effect fake: install it under `Fake`, never under `Name`, which may carry a suffix such as `clock_2`). `Value` nil only *declares* a temporary that `Assign` sets on every path. |
| `Assign Name Value` | set a local |
| `Eval X` | evaluate for effects, drop the value |
| `If Cond Then Else` | |
| `Match Subjects Arms` | subjects are any expressions (calls, trapping arithmetic), evaluated once, left to right, before any arm is tried: a target that tests a subject more than once stores it first. Arms (`Patterns` one per subject, `GuardPre`, `Guard`, `Body`) are tried in order; a guard (`GuardPre` then `Guard`) runs only when the patterns match; exactly one arm runs (the checker proved exhaustiveness). Arms after an unguarded all-wildcard arm are dropped. |
| `For Kind Names Types Iter Body` | `ForList`; `ForMap` (ascending key order; names are key and value, or key only); `ForChan` (receive until closed and empty) |
| `While Pre Cond Body` | `Pre` recomputes the condition's temporaries before every test |
| `Return Value` | nil means Unit. Inside a lambda body it leaves the lambda. |
| `Break`, `Continue` | innermost loop |
| `Expect Cond` / `Expect Got Want` | an `expect` line; the `Got`/`Want` form is a top-level `==` (both sides evaluated once, `got` first: semantics.md 12). `Text` is the Beak source of the condition, for the `E601` message. |
| `Select Arms` | spec.md 9; `SelArm` is `Name Type Chan Body` or `Else`. A recv arm binds `Name` to what `recv` gives (`Type` is `Opt<T>`: `None` when the channel is closed). Like `Match`, the arm bodies deliver the select's value to its sink (`Return`, `Assign`), so a select can end a function |

**Patterns** (in `Arm.Patterns`): `PWild` (`_`), `PBind Name Type` (binds a new local, unique
like every other), `PLit Lit` (Int, Big, Float, Dec or Str literal or Bool, compared by Beak
equality: a Dec pattern `1.0d` matches `1.00d`, a Float pattern by IEEE `==`) and
`PCase Type Case Args` (the enum type, the case name, one pattern per payload field in
declaration order).

**Locals are unique per function.** A binding that shadows a visible one (or reuses a name
bound earlier in the same function) gets a numbered suffix (`x_2`), so targets whose scopes are
per function (Python) keep Beak's block scoping. Temporaries are `_t1`, `_t2`, ... Lambdas share
their function's name space.

**Value-producing blocks.** A function body, a block `if`/`match` arm or a lambda body delivers
its value to a sink: `Return` (function and lambda tails), `Assign` to a declared temporary
(blocks in expression position), or nothing. So `if`, `match` and `?` never appear inside an
expression.

## 5. Expressions

An expression contains no statements and is evaluated left to right, depth first. When a later
operand needs statements (an inline `match`, a `?`, an `and` whose right side needs statements),
the earlier operands that are not stable (anything but a literal, a local or a function
reference) are first stored in temporaries, so the order of effects and traps is exactly the
source order. Every expression knows its type (`TypeOf`).

| expression | meaning |
|---|---|
| `Lit` | canonical `Value`: Int/Big digits, Float the shortest round-trip text in Go `g` form with `.0` on integral values (`1e+21`, `3.0`), `NaN`, `Inf`, `-Inf`; Dec with its scale (`12.50`); Str the decoded text; `true`/`false`; `()` |
| `Local`, `FuncRef` (`Module` empty = this module), `PreludeRef` (a prelude op used as a value) | |
| `Unary Op X Traps` | `neg` (Traps `E611` on Int), `not` |
| `Binary Op Operand X Y Traps` | `add sub mul div rem` on numbers (`add` also joins Str and List), `eq ne lt le gt ge` (Operand = the compared type; equality is Beak's structural equality, Float by IEEE), `in` (Operand = the collection: List membership by equality, Map key, Str substring), `and or` (short-circuit, only when the right side needs no statements). Traps: Int `add sub mul` E611, Int `div` E611 E612, Int `rem` E612, Big `div rem` E612, Dec `add sub mul` E611. |
| `Cond C Th El` | inline `if` whose branches need no statements |
| `Call Module Name Args Effects` | a direct call of a module function (Effects = its declared effects) |
| `CallValue Fn Args Effects` | a call of a function value |
| `Prim Op Args TypeArg Traps Effects` | a prelude operation (below) |
| `GetField X Name` | a record field, or a field every case of an enum has (also `value`/`error` of Opt/Result after a `?` test) |
| `CaseName X` | `x.name` |
| `IsCase X Enum Case` | `x is Case` |
| `ListLit`, `MapLit Keys Vals` (source order; a later equal key replaces the value and keeps the first key) | |
| `RecordLit Names Fields` | fields in **source order** (evaluation order); targets reorder when they must |
| `CaseLit Case Args` | |
| `Lambda Params Captures Body` | `Body` ends in a `Return`. `Captures` lists the outer locals used; they are never `var`s (`E214`), so capturing by reference or by value agrees, except that `PerIter` marks a capture bound inside the innermost loop around the lambda: each iteration has its own binding, so a target with late-binding closures must copy it at creation. Calling a lambda is not a call frame for the structured wait (below). |
| `Format Parts` | string interpolation: the text form (semantics.md 3) of each part, Str parts as they are |
| `Check X Want` | runtime refinement check of `X` against `Want` (top level and inside: elements, keys, values, fields, payloads); a violation traps `E615` |
| `Spawn Fn Args` | start a task (spec.md 9): the spawner evaluates `Fn` and `Args`, left to right; the task runs `Fn(Args)` when the scheduler picks it. The task belongs to the innermost running call of a function whose `Effects` include `task` (a lambda that spawns belongs to the function calling it), else to the task or example running it; that call waits for it before it returns (D10). Only functions with `task` need such a frame: the checker keeps every other function from spawning, directly or through a function value. Its type is `Task<T>`. |

Desugaring: pipelines are calls; `.a.b` is a one-parameter lambda; tables are lists of records;
`Type.all` is a list of cases; `x?` is `let t=x; if t is None/Err: return None/Err(t.error)`
followed by `t.value`; `match` and block `if` in expression position assign a temporary.

### Prelude operations

`Prim.Op` is the prelude name, with a suffix where the checker chose an overload by the first
argument's type: `len.list len.str len.map`, `filter.list filter.map`, `map.list map.map`,
`at.list at.str`, `slice.list slice.str`, `find.list find.str`, `min.list max.list` (one list)
and `min.2 max.2` (two values), `unwrap_or.opt unwrap_or.result`, `sum.int sum.big sum.float
sum.dec`, `abs.*`, `pow.*`, and the conversions `int.* float.* dec.* big.*` named by the source
type (`int.float`). Module functions keep their dotted name (`json.decode`, `db.get`). Every other
name is the prelude name (`count fold sort sort_by group_by distinct first last range reverse
any all flat_map join get put remove keys values entries ok_or split trim lower upper
starts_with ends_with replace matches str div parse_int parse_float parse_dec json.encode
http.reply chan send recv close wait memdb fixed_clock seeded mem_fs` and the effect modules).
`json.decode` carries the decoded type in `TypeArg`. `Traps` lists `E611` (`sum.int sum.dec
abs.int pow.int pow.dec div`), `E612` (`div`) and `E617` (`int.float int.dec int.big dec.float
dec.big big.float`). `Effects` lists the effect of `db.* clock.now random.int env.get fs.*
log.info http.get` and of the task operations (`task`).

## 6. The text dump

`ir.Dump` prints one module per block: definitions, then functions (contracts, then `body`),
then tests. One statement per line, two spaces per level; expressions are S-expressions
(`(add:Int!E611 a b)`, `(prim len.list xs)`, `(call plan desired current)`, `(check E615
Int{>=0} x)`); a lambda prints its statements on one line between braces with its captures in
brackets (`*` marks a per-iteration capture); each line-level node ends with `@#id` or
`@line:col`. Literals print as Beak literals with a kind suffix where needed (`5n`, `1.5f`,
`12.50d`). `beak build --dump-ir PATH` prints it; `go test ./internal/ir -update` rewrites the
goldens in `testdata/ir/`.

## 7. Rules for emitters

- Read only the IR (and `emit.Config`); never the syntax tree or `types.Info`.
- Keep the evaluation order of the IR: arguments left to right, record fields in `RecordLit`
  order (reorder only through temporaries), map entries in order.
- Implement every `Traps` code, every `Check` and every `Contract` with the trap code and
  `Src.At()`. A trap is not catchable by Beak code.
- Structural equality: `eq` must follow semantics.md 4 (Float by IEEE even inside collections).
- Treat `Match` as ordered tests; use the target's pattern matching only where it gives the same
  first-match semantics.
- Names: the IR names are Beak names; escape target keywords by a fixed rule (docs/emitters.md).
- Install a `given` fake under `Let.Fake` (the effect module), not under the local's name.
- Not in the IR, and the target's own choice: the value representation, the runtime library,
  how a trap finds its Beak line (Python: a source map), the spec inputs (`emit.Config.Specs`)
  and the example runner's output (conformance.md).
