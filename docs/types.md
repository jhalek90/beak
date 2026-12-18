# Beak typing rules (M2a)

Status: **proposed**. This is how `internal/types` checks a program; it makes spec.md sections 7
(types) and 10.2 (refinements) precise. Effects and contract rules (E3xx, E401, E404) are M2b,
in [effects.md](effects.md).
Open questions found while building it are items 21 to 30 of spec.md section 19.

`beak check` runs it on every file that parses. `beak check --dump-types FILE` prints what it
inferred: every definition, the type of every binding, and the runtime refinement checks
(`check line:col Type`). Diagnostics are E2xx (and W221, W222) with `expected`, `got` and, when a
sidecar gives node ids, a `fix` that `beak edit` applies as is. `beak explain E2xx` explains one.

## 1. Names

| what | where it is looked up |
|---|---|
| a value name `x` | the innermost block, then outer blocks, then parameters; then the module's functions; then the prelude's |
| a type `T` | type parameters, the built-in types, the module's types and aliases, the prelude's records (`Entry Request Response Fake`) |
| `m.f`, `m.T`, `m.E.C` | `m` is a prelude module (`json http db clock random env fs log`) or a module named in a `use` line |
| a bare case `C` | every case of the module's enums plus the prelude's `Some None Ok Err`; it must match exactly one (E213) |

- Names starting with `_` are private: another module cannot use them (E201).
- Duplicates are E207: types, functions, fields, cases, parameters, type parameters, example and
  spec names, and two `let`/`var` of one name in the same block. A nested block may shadow an
  outer name (no warning). Built-in type names cannot be redefined. A module's own function
  shadows a prelude function of the same name.
- `use m` finds `m.beak` among the files checked, else in the same directory (E804). Use cycles
  are E803; a module named unlike its file is E801.
- Unknown names (E201) and fields (E206) get a fix when one candidate is a likely typo (at most 2
  edits, at most one edit per 3 letters).

## 2. Types

`Int Big Float Dec Str Bool Unit`, `List<T> Map<K,V> Chan<T> Task<T>`, `Fn(A,B)->R!{effects}`,
records, enums, aliases (expanded where they are used), and type parameters. `Opt<T>` and
`Result<T,E>` are ordinary generic enums of the prelude (`Some(value:T)|None`,
`Ok(value:T)|Err(error:E)`); `Entry<K,V>` is a prelude record (`key`, `value`).

- **Numbers:** no implicit conversions. Arithmetic `+ - * / %` needs two operands of one number
  type and gives that type without refinement. `+` also joins two lists and two `Str` (D11); `Str+Int` is E202
  (use interpolation or `str(x)`). `Dec` has no `/` (use `div`). The fix for a mismatch converts with
  `float int dec big str`, or respells an Int literal (`3.0`, `3d`, `3n`, `"3"`).
- **Records:** a literal gives every field once (E205, E206, E207); `Box{w,h}` reads local names.
  Field access substitutes the record's type arguments.
- **Enums:** a case with payload takes exactly its fields (E209). `E.all` is a `List<E>` of a
  payload-free enum. On an enum value, `.name` is the case name (`Str`), and `.f` works when every
  case has field `f` with the same type (E206 otherwise).
- **Equality and order (E218):** `== !=` on two values of one type that holds no `Fn`, `Chan` or
  `Task`. `< <= > >=`, `sort`, `min`, `max`, `sort_by` and `group_by` keys and `Map` keys need an
  ordered type: a number, `Str`, `Bool` or a payload-free enum. On a type parameter `==` is
  allowed and order is not (user generics have no constraints).
- **Statements:** an expression statement must be `Unit` (E210; the fix adds `let _=`); only a
  `var` can be assigned (E217; the fix turns the `let` into a `var`); `break`/`continue` only in
  a loop (E221). `for` walks a `List` or `Chan` (one binder) or a `Map` (two, `k,v`).
- **Values of blocks:** a function body's last statement is its value; `return`, `break` and
  `continue` have no value and fit any type. `if` as a value needs `else` and branches of one
  type; so do `match` arms and `select` arms. A `var` without a type takes the value's type
  without its refinement; a `let` keeps it.
- **`x?`** (E212): `x` is an `Opt` in a function returning `Opt`, or a `Result` in a function
  returning a `Result` with the same error type. Not in lambdas, examples or specs.
- **Tables** are `List<T>` of a record; the header names every field once and each row has one
  value per column (E215); only in `given` and `expect` lines (E216).
- **Specs:** `forall` parameters need a generator: no `Fn`, `Chan`, `Task` (E219).
- **Contracts:** `req`/`ens` are `Bool` (E402); `result` exists only in `ens` (E403) and is the
  `Some`/`Ok` value for a function returning `Opt`/`Result`.
- **Fakes:** `given db=memdb(...)` (a `given` named after an effect module) installs a fake and
  binds no name; its value must be a `Fake`.

## 3. Inference

Local, bidirectional, first order:

1. Every expression is checked with an optional **expected type** (from a typed `let`, a
   parameter, a field, a return type, the other operand). Lambdas take their parameter types
   from it; `[]`, `{}`, `None` and generic cases take their type arguments from it.
2. A call of a generic function gives each type parameter a fresh **variable**. Arguments are
   checked left to right, plain arguments first and lambdas (and `.field` shorthands) after, so a
   lambda sees the types the other arguments fixed: `xs|>map(x=>x.total)`.
3. **Unification** makes two types equal, binding variables (with an occurs check). It ignores
   refinements: `Int{>=0}` and `Int` unify. A variable is bound to the type without its top-level
   refinement. Prelude type parameters `N` (a number) and `O` (an ordered type) are constraints
   checked when the variable is bound (E202, E218).
4. A variable that ends a function unbound in the type of a `let`, `var` or `given` is E208
   ("give it with a typed let"). There is no let-polymorphism, no higher-rank type and no
   subtyping besides refinements. Effects in `Fn` types are not unified; the effect check compares them ([effects.md](effects.md) section 3).
5. Prelude functions may be **overloaded** (`len` on `List`, `Str`, `Map`): candidates are chosen
   by argument count, then by the head of the first argument's type. User functions cannot be.

An error type absorbs everything it meets, so one mistake gives one diagnostic; at most 50
errors per file are reported (diag.MaxErrors), and only one error per source position.

## 4. Refinements (spec.md 10.2)

`T{p,...}` with `T` a number type for comparisons and ranges, `Str`/`List`/`Map` for `len`, `Str`
for `re` (E203 otherwise; the literal must fit `T`, a range must not be empty, a pattern must
compile). `T{p} <: T`: a refined value goes anywhere its base type does. When a value of type `G`
flows into `T{p}` (an argument, a field, a case payload, a return value, a `let`/`var`/`given`
with a type, an assignment, a list or map element, a table cell), the checker decides:

| the value | result |
|---|---|
| a constant that violates `p` | **E204**, compile error |
| a constant that satisfies every predicate | nothing to check |
| `G` is itself refined and its predicates imply `p` | nothing to check |
| anything else | a **runtime check** (trap E615), recorded in `Info.Checks` |

- **Constants**: number literals, unary minus, `+ - *` of constants (folded exactly, as
  rationals), strings without interpolation (length in code points, `re` as a full match), and the
  length of list and map literals.
- **Implication** is decided on intervals: the bounds of `G`'s comparisons and ranges (and
  separately of its `len` predicates) against each predicate of `p`; `re` only by the same pattern
  text. So `Int{1..8}` flows into `Int{1..64}` and `Int{0..100}` into `Int{>=0}` with no check.
  There is no theorem prover: `a+1` with `a:Int{>=1}` into `Int{>=1}` gets a runtime check.
- Nested refinements (`List<Int>` into `List<Qty>`) get one runtime check on the whole value.
  `len`, `count` return `Int{>=0}`.
- Not checked statically: refinements inside `Fn` parameter types, and predicates on values
  computed at run time. `json.decode` checks refinements and returns `Err` (spec 10.2).
- Patterns in `re` use RE2 syntax (Go's `regexp`); emitters must keep to the common subset.

## 5. Match

Patterns are `_`, a binder, a literal, or a case with nested patterns, one per subject. Each
pattern must fit its subject's type (E202, E209). Exhaustiveness and reachability use Maranget's
usefulness algorithm over the pattern matrix: enums and `Bool` have a finite set of
constructors, numbers and strings do not (they need `_` or a binder).

- Arms with a guard do not count toward exhaustiveness.
- **E211** lists up to 8 missing patterns (`Ready(_),Success`). For a block match whose value is
  `Unit`, `Opt` or `Result<T,Str>`, the fix inserts the missing arms after the last one with the
  body `()`, `None` or `Err("unhandled case")`; otherwise there is no mechanical body.
- **W222**: an arm that the unguarded arms above it already cover; the fix deletes it.

## 6. Warnings

W221 a `let`/`var` that is never read (names starting with `_` are exempt). W222 an unreachable
arm. Warnings never change the exit code.

## 7. The prelude

One embedded table, [`internal/types/prelude.txt`](../internal/types/prelude.txt), written in
Beak declaration syntax; `fn json.decode` is the function `decode` of module `json`. It holds
what spec.md section 11, the examples and the cheat sheet use:

| group | names |
|---|---|
| types | `Opt<T>` (`Some None`), `Result<T,E>` (`Ok Err`), `Entry<K,V>{key,value}`, `Request{method,body}`, `Response{status,body}`, `Fake` |
| lists | `len count filter map fold sum min max sort sort_by group_by distinct first last at slice range reverse any all find flat_map join` |
| maps | `len get put remove keys values entries filter map` (`filter`/`map` take `(k,v)=>`) |
| Opt, Result | `unwrap_or ok_or` |
| strings | `len at slice split join trim lower upper starts_with ends_with replace find matches str` |
| numbers | `abs min max pow div int float dec big parse_int parse_float parse_dec` |
| modules | `json.decode json.encode http.reply http.get db.has db.get db.insert db.delete clock.now random.int env.get fs.read fs.write log.info` |
| tasks | `chan send recv close wait` |
| fakes | `memdb fixed_clock seeded mem_fs` |

Signatures worth knowing: `count(xs,x)` counts elements equal to `x`; `get` is for maps (`at`
for lists and strings); `min`/`max` take a list (giving `Opt`) or two values; `db.has` gives
`Result<Bool,Str>` and `db.insert` `Result<Unit,Str>`; `http.reply(status,value)` takes any
value; `memdb` takes `Map<Str,List<Str>>` (table name to known keys). Nothing the examples use is
missing from spec section 11.
