# Beak specification (v0.2)

Beak is a design-stage project. The toolchain so far reads, writes and checks Beak text
(milestones M1a, M1b, M2a and M2b: lexer, parser, the canonical formatter `beak fmt`, the id
sidecar with `beak show --ids` and `beak sync`, a first `beak edit`, and `beak check` with name
resolution, type checking, effects, contract rules and the static checks of examples and specs,
`beak show --effects`, `beak explain`, `beak help`) and runs it (M3: the reference interpreter,
`beak test` with fakes, generators and shrinking, `beak run`, and the conformance suite; runtime
rules in [docs/semantics.md](docs/semantics.md)) and compiles it (M4: the target-neutral IR,
[docs/ir.md](docs/ir.md), the emitter interface, [docs/emitters.md](docs/emitters.md), and the
Python emitter with its runtime library: effects with fakes and real bindings, tasks on a
deterministic scheduler, traps and contracts, generated unittest tests, `beak build`,
`beak test --target python` and `beak conformance`; [docs/python-target.md](docs/python-target.md)). This document is the source of truth for
the language and the toolchain. The repo is public: the spec, examples and benchmarks use synthetic
data and invented names only.

**Status labels.** Every section carries one:

- **decided**: approved by the project owner; the decision log is [docs/decisions.md](docs/decisions.md).
- **proposed**: written for this version to make a decision precise or to fill a gap; it stands
  until the owner changes it.
- **open**: not settled; listed in section 19.

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

Companion documents: [docs/grammar.md](docs/grammar.md) (formal grammar of syntax A),
[docs/cheatsheet.md](docs/cheatsheet.md) (the one-page sheet for agents), [examples/](examples/)
(five complete programs), [docs/decisions.md](docs/decisions.md) (D1 to D10 with reasons).

## 1. What Beak is

Status: decided.

Beak is an agent-first programming language: designed for LLM agents to write simple and complex
software quickly, with clarity to an agent and token cost as the first concerns. A toolchain turns
`.beak` source into ordinary source code in other languages (first targets: Go, Python, C#; more
later, possibly from contributors). Beak does not replace those languages; it replaces how agents
write them. Humans review the generated target code in `dist/`, not the Beak.

## 2. Goals and non-goals

Status: decided.

Goals: (a) fewer tokens per task than the same task in the target language; (b) higher first-compile
and first-test pass rate for agents; (c) fewer retry loops (precise structured errors, edit by id);
(d) bugs caught before deploy (types, effects, contracts, specs); (e) very low cost of teaching the
language to an agent; (f) readable, idiomatic, stable generated code.

Non-goals for now: human-friendly syntax; replacing existing languages; runtime speed beyond the
target's own; a big standard library; interop in v1; systems programming.

Decided facts: the source of truth is the `.beak` project; `dist/` is committed; self-contained
programs first; statically typed; node ids and edit by id are in v1; the toolchain is written in Go;
license Apache-2.0; success means any of fewer tokens, fewer retries, a higher first-pass rate or
fewer bugs.

## 3. Design principles

Status: decided.

- **P1 Guessable.** Constructs and words models already know; no novel symbol soup. A model writes
  correct Beak after reading the one-page cheat sheet.
- **P2 Small.** Few keywords, few ways to do anything, one canonical form.
- **P3 Explicit.** Types, effects and contracts are part of the signature.
- **P4 Errors are data.** Every diagnostic is a structured record with a stable code, a location
  (node id or line:col), expected and actual values and, where possible, a machine-applicable fix.
- **P5 Edit by id.** Every definition and statement has a stable node id; agents change code with
  small edit operations instead of re-emitting files.
- **P6 Deterministic core.** Parsing, checking, lowering, formatting and emitting are deterministic:
  the same input gives byte-identical output.
- **P7 Verifiable.** Examples and specs live next to the code, run on every build and form the
  conformance suite of every target.
- **P8 Tokens are a budget.** Syntax, names and formats are chosen by measured token counts.

## 4. Project layout

Status: decided (D5 for the sidecar); file formats proposed.

```
beak.toml                 project file
src/<module>.beak         one module per file; the program
tests/<module>.beak       optional modules holding only examples and specs
dist/<target>/            generated code per target; COMMITTED; never edited by hand
.beak/ids/<path>.ids      node-id sidecar per source file; COMMITTED (section 5)
.beak/cache/              local cache; NOT committed
```

- The file extension is `.beak`. A module's name MUST equal its file name without the extension.
- `dist/` is committed so reviewers see generated-code diffs; therefore every emitter MUST produce
  byte-identical output for the same input and toolchain version (P6). Every generated file starts
  with a header comment naming the generator version, the source file and "DO NOT EDIT".
- `.beak/ids/` is committed so ids survive clones and merges. Everything else under `.beak/` is
  cache. `beak new` writes a `.gitignore` with `.beak/cache/`.

`beak.toml` (proposed):

```toml
[project]
name = "orders"            # lower-case, the project name
version = "0.1.0"
beak = "0.2"               # language version the project is written against
targets = ["go", "python", "csharp"]

[build]
contracts = true           # emit req/ens and refinement checks in generated code (section 10.1)
```

## 5. Node ids and the edit protocol

Status: decided (D2 as amended by D5); formats proposed.

### 5.1 Rules (decided)

- The canonical `.beak` text MUST NOT contain ids. Ids live in the sidecar `.beak/ids/` and are
  shown inline only in the **edit view** printed by `beak show --ids` (` #<id>` at the end of the
  first line of a node, see grammar section 2.8).
- An id is a short per-file sequential base-36 number (`7`, `1k`, `2c3`), assigned once when the
  node is created and **never reused** in that file. The next free number is kept in the sidecar.
  Ids are not derived from content, so they survive edits to the node.
- Every edit carries the file checksum. An edit with a stale checksum or an unknown id is rejected
  with a structured error and changes nothing.
- Merges: edits by two agents to different ids merge cleanly; two edits to the same node conflict
  explicitly (never silently).
- When an agent edits the text directly instead of through `beak edit`, `beak fmt` and `beak sync`
  re-attach ids by structure and report what they could not match.

### 5.2 Which nodes have ids

The module header and its `intent` and `needs` lines, each `use` line, each top-level definition
(type, enum, function, example, spec), each record field and enum case, each function `intent`
line, each `req` and `ens` line, each statement at any depth, each `match` and `select` arm, each
`given`, `expect` and `forall` line, and each table row. Notes (`--`) have no id; they belong to
the next node (D7) and move with it.

### 5.3 Sidecar format (proposed; implemented in M1b, details in [docs/ids.md](docs/ids.md))

One text file per source file, `.beak/ids/src/plan.beak.ids` (the path relative to the directory
holding `beak.toml`; a file outside a project has no sidecar):

```
beak-ids 1
sum 3f9a1c07
next 2c
1 0 module 5d1e
2 1 fn 0b7a plan
3 1.0 ens 9e44
4 1.1 let 71c2 changes
```

After the three header lines, each row is `<id> <path> <kind> <fp> [<name>]`: the node's
structural path (child indexes from the file root counting only id-bearing nodes, dot-separated),
its kind, a 4-hex-digit fingerprint of its first line in canonical form (SHA-256, indentation
removed) and, optionally, the name the node defines or binds (added in M1b, open item 14). `sum` is
the first 8 hex digits of the SHA-256 of the canonical file bytes. Rows are sorted by path.

**Re-attaching** (`beak sync`, and `beak fmt` which runs it): each node of the new text takes the id
of the old row that matches, tried in this order: same path, kind and fingerprint; same kind and
fingerprint anywhere (a move) when unambiguous; same kind and name anywhere when unambiguous; under
a parent that kept its id, the same kind at the same place between the matched siblings (edited in
place). Unmatched new nodes get fresh ids; unmatched old ids are retired (never reused) and reported
as `W508`.

### 5.4 Edit batches (proposed)

M1b implements `replace`, `insert_before`, `insert_after` and `delete`; the exact contract is in
[docs/edit-protocol.md](docs/edit-protocol.md). `append`, `move` and `rename` follow in M7.
`beak edit` reads one JSON batch:

```json
{"file":"src/plan.beak","sum":"3f9a1c07","ops":[
  {"op":"replace","id":"1k","text":"let removals=current|>keys"},
  {"op":"insert_after","id":"1k","text":"-- keys only\nlet n=len(removals)"},
  {"op":"delete","id":"2b"}]}
```

| op | fields | effect |
|---|---|---|
| `replace` | `id`, `text` | replace the node and its children with the parsed text |
| `insert_before` / `insert_after` | `id`, `text` | insert sibling nodes |
| `append` | `id`, `text` | insert as the last children of a block node |
| `delete` | `id` | remove the node and its children |
| `move` | `id`, `before` or `after` (an id) | move the node |
| `rename` | `id`, `name` | rename a definition, field, case or binder, and every reference to it in the project |

- `text` is Beak source for one or more nodes, written at indentation 0; the tool re-indents it,
  parses it and formats it. All ops refer to ids in the base version named by `sum`.
- A batch is atomic: if any op fails, or the result does not parse, nothing is written.
- The reply is JSON: the new `sum`, `new_ids` mapping each op's index to the ids it created, and
  `lost`, the ids the batch retired.
  Diagnostics of the edited file (type errors and so on) follow as in section 13; they do not undo
  the edit.

### 5.5 Merges (decided, D10)

`beak merge BASE OURS THEIRS` is a three-way merge at node level, usable as a git merge driver for
`.beak` files and their sidecars. Nodes changed on only one side merge; a node changed on both sides
(same id) is a conflict `E503`: the tool keeps OURS for that node, lists each conflict as a
diagnostic and exits 3. Beak text never contains conflict markers. It ships in M7 (D10).

## 6. Syntax

Status: decided (D4, D6, D7, D9, D10); a few grammar details are marked proposed in grammar.md.

- **Style A** (D4): indentation-based blocks and English keywords. The formal grammar, the keyword
  list, the precedence table and the lookahead notes are in [docs/grammar.md](docs/grammar.md).
- **Canonical tight format** (D6): one statement per line, 2-space indentation, no optional
  spaces, a long pipeline continues on the next line with `|>` at +2, an enum with payloads has one
  case per line with a leading `|`. `beak fmt` and every write by the toolchain produce exactly this
  form; two spellings of one program MUST NOT both be canonical. Exact rules: grammar section 2.7
  and [docs/format.md](docs/format.md) (open item 13 lists the choices the formatter keeps).
- **Comments** (D7): there are no prose, block or doc comments. `intent "..."` strings describe
  modules and functions; `intent` is required on a module and on every function whose name does
  not start with `_` (D10, `E220`). Agent notes are one line each, start with `--`, attach to the
  next node, survive edits and are kept by the formatter.
- **Literals** (D9): raw strings `r"..."` and multi-line `r"""..."""`; interpolation `{x}` with
  `{{` and `}}` for literal braces; `.name` gives an enum case's name; numbers `1_000`, `0x1F`,
  `1.5`, `1e3` (Float), `12.50d` (Dec), `123n` (Big); positional record tables in examples
  (grammar section 4.9, D10).
- **Not in v1**: null, exceptions, macros, inheritance, operator overloading, implicit conversions,
  shared mutable state, tuples, explicit type arguments in expressions, or-patterns (full list:
  grammar section 5).

## 7. Types and values

Status: decided (D3, D10). Checked by the M2a type checker; the typing rules, the inference
algorithm and the prelude signatures are written out in [docs/types.md](docs/types.md). The
runtime behavior (number rules, text form, traps) is implemented by the M3 interpreter and fixed
in detail in [docs/semantics.md](docs/semantics.md) sections 2 to 5.

### 7.1 Numbers

| type | meaning | literal |
|---|---|---|
| `Int` | 64-bit signed integer | `42`, `1_000`, `0x1F` |
| `Big` | arbitrary-precision integer | `123n` |
| `Float` | IEEE-754 binary64 | `1.5`, `1e3` |
| `Dec` | decimal, for money and similar | `12.50d` |

- `Int` arithmetic (`+ - *`, unary `-`, `pow`) MUST trap on overflow (`E611`); it never wraps.
- `/` on `Int` and `Big` truncates toward zero; `%` takes the sign of the dividend (as in Go and C#;
  the Python emitter MUST NOT use `//`). Division or remainder by zero traps (`E612`).
- `Float` follows IEEE-754: division by zero gives an infinity, `NaN!=NaN`. No trap.
- There are no implicit conversions: `1+1.5` is a type error. Conversions are prelude functions:
  `float(i)`, `int(x)` (truncates; traps if out of range or NaN), `dec(x)`, `big(x)`, `str(x)`.
- `Dec` keeps its scale: `12.50d` prints as `12.50`. `+` and `-` give the larger scale, `*` the sum
  of scales. A `Dec` has at most 28 significant digits; exceeding that traps (`E611`). There is no
  `/` on `Dec`: `div(a,b,places)` divides and rounds half to even (D10).

### 7.2 Strings and booleans

- `Str` is UTF-8 text. `len(s)` counts code points, and positions (`at(s,i)`, `slice(s,a,b)`) are
  code-point indexes. There is no index operator (`s[i]`). Comparison and sorting are by code point,
  which equals UTF-8 byte order; emitters MUST use ordinal comparison (for example
  `StringComparer.Ordinal` in C#). No Unicode normalization is applied (D10).
- `Bool` is `true` or `false`; `and`, `or` short-circuit. `Unit` has the single value `()`.

### 7.3 Records, enums, aliases

- A record (`type Event` plus fields) is a product type with named fields. Values are immutable:
  "changing" a record means building a new one.
- An enum (`enum State`) is a sum type; each case has zero or more positional fields. `Step.all`
  lists the cases of a payload-free enum in declaration order. `.name` gives the case name.
- A bare case name MUST resolve to exactly one visible case (prelude `Some None Ok Err` included);
  otherwise it must be qualified, `Signal.Success` (`E213`).
- Field access on an enum value is allowed when every case has that field with the same type.
- `type Qty=Int{>=0}` is an alias; with a refinement it is a refinement type (section 10.2).
- Generic types and functions take type parameters: `type Page<T>`, `fn first<T>(xs:List<T>)`.

### 7.4 Collections, Opt and Result

- `List<T>`: immutable, ordered. `+` concatenates. `+` also joins two `Str` (D11); there is no
  implicit conversion, so `Str+Int` is `E202` (use interpolation or `str(x)`).
- `Map<K,V>`: immutable. Keys MUST be of an ordered type (`Int Big Dec Str Bool` or a payload-free
  enum, ordered by declaration). Iteration (`for`, `keys`, `values`, `entries`, printing) is always
  in ascending key order (D3).
- On a `Map`, `filter` and `map` return a `Map` with the same keys: `filter((k,v)=>...)` keeps
  entries, `map((k,v)=>...)` replaces values. `keys`, `values` and `entries` return lists;
  `entries` gives `Entry<K,V>` records with fields `key` and `value` (D9).
- `Opt<T>` is `Some(x)` or `None`; `Result<T,E>` is `Ok(x)` or `Err(e)`. `x?` propagates as in
  grammar section 4.5.
- `Chan<T>` and `Task<T>`: section 9. `Fn(A)->B!{e}`: function values (lambdas and named functions).

### 7.5 Equality, ordering and text form

- `==` is structural on every type except `Fn`, `Chan` and `Task` (`E218`). `< <= > >=` are defined
  on numbers of the same type, `Str`, `Bool` and payload-free enums only.
- The text form (`str(x)`, interpolation) is fixed: `Int` and `Big` in decimal (no `n`); `Dec` with
  its scale; `Str` as is at top level and quoted inside collections; `Bool` as `true`/`false`;
  cases as `Name` or `Name(1,"a")`; records as `Type{f:1,g:"a"}`; lists `[1,2]`; maps `{"a":1}` in
  key order; `()`. All forms are tight Beak literals.
- `Float` text (D3, D10): the shortest decimal that reads back
  to the same double; integral values keep `.0` (`3.0`); exponent form `1e+21` / `1e-7` when the
  magnitude is at least 1e21 or below 1e-6; `NaN`, `Inf`, `-Inf`.

### 7.6 Traps

Beak has no exceptions. A **trap** is an unrecoverable runtime error that stops the program (or, in
`beak test`, fails the example or spec) with a code: integer overflow `E611`, division by zero
`E612`, failed `req` `E613`, failed `ens` `E614`, failed refinement check `E615`, send on a closed
channel or a second close `E616`, conversion out of range `E617`, deadlock `E604`. Code cannot catch
a trap. Emitters lower a trap to the target's panic or an uncaught prelude error type
(`BeakTrap`), carrying the code and the source node id. Expected failures are values (`Result`,
`Opt`), never traps.

## 8. Effects

Status: decided (D8, D10). Checked by the M2b effect checker; the exact rules, the effect table
and what counts as a use are in [docs/effects.md](docs/effects.md).

- A function is pure unless its signature declares effects after the return type: `!{db.read,db.write}`.
  **The signature is the source of truth**: the body MUST NOT use an effect the signature does not
  declare (`E301`, with a fix that edits the signature). Declaring an effect the body does not use is
  a warning (`W305`).
- v1 effects (D10): `fs` (`fs.read`, `fs.write`), `db` (`db.read`, `db.write`), `http`
  (outgoing requests), `clock`, `random`, `env`, `log`, `task` (section 9). A parent effect covers
  its children: `db` allows `db.read` and `db.write`. Unknown effect names are `E303`.
- Using an effect means calling a prelude function that has it, calling a user function that
  declares it, or (for `task`) using `spawn`, `select` or a channel operation.
- Module `needs` (optional): when present it is a cap, and no function may declare an effect outside
  it (`E302`); `needs none` means every function is pure. When absent, the toolchain infers the
  union of the functions' effects and `beak show --effects` prints it.
- A lambda has the effects of what its body calls and may only use effects its enclosing function
  declares. Prelude higher-order functions (`map`, `filter`, `fold`, ...) have the effects of their
  function argument. A function-typed parameter carries its effects in its type
  (`f:Fn(Int)->Int!{db.read}`); there is no effect polymorphism for user functions in v1.
- Contracts (`req`, `ens`), refinement predicates and spec generators MUST be pure: calling an
  effectful function there is `E401`.
- In examples and specs, every effect is served by a fake (section 10.4); `beak test` never touches
  real files, databases, clocks or networks.
- `task`, `http`, `db` and `fs` are **blocking** effects. Emitters for async targets (Python, C#) make
  a function async exactly when its effects include a blocking effect (D1: effects mark which
  functions may block).

## 9. Concurrency

Status: decided (D1, D10). The static rules (channel element types, `task` effects, spawned
effects `E304`, no `var` in lambdas or spawn arguments `E214`) are checked since M2b
([docs/effects.md](docs/effects.md) section 6); scheduling, waiting, deadlock (`E604`) and the
schedule check (`E606`) are implemented by the M3 interpreter, whose exact scheduling order is
[docs/semantics.md](docs/semantics.md) section 6.

One model: lightweight **tasks** that communicate over typed **channels**, with no shared mutable
state.

- `spawn f(a,b)` evaluates the arguments, starts a task running the call and gives a `Task<T>`.
  `wait(t)` blocks until the task ends and gives its value.
- **Structured** (D10): a function that spawned tasks waits for all of them before it returns,
  even without `wait`. No task outlives the call that started it.
- `let ch:Chan<T> =chan(n)` makes a FIFO channel with capacity `n` (0 = unbuffered). `send(ch,v)`
  blocks while the channel is full. `recv(ch)` blocks while it is empty and open, and gives
  `Some(v)`, or `None` once it is closed and empty. `close(ch)` closes it; sending on a closed
  channel or closing twice traps (`E616`). `for x in ch` receives until close.
- `select` waits on several `recv` arms and runs the first one that can proceed; when several can,
  the first in source order wins; `else` runs when none can. No send arms, no timeouts in v1.
- **No shared mutable state**: all values are immutable, so passing them to a task or through a
  channel is safe. A lambda or a `spawn` argument MUST NOT refer to a `var` (`E214`). Channels are
  the only objects tasks share.
- Every task and channel operation requires the `task` effect, and a spawned call's effects MUST be
  within the spawning function's.
- A trap in a task stops the program. The reference interpreter detects a deadlock (all tasks
  blocked) as `E604`; generated code may hang instead (Go's runtime reports it).
- Programs MUST NOT depend on scheduling order. The reference interpreter uses a seeded scheduler,
  and `beak test` runs each example that uses `task` under several schedules (default 3) and reports
  `E606` if the results differ.
- **Lowering**: Go: goroutines, buffered channels, a `sync.WaitGroup` per spawning call, and
  `select` as a non-blocking pass in source order followed by a blocking `select`. Python: `asyncio`
  tasks in a `TaskGroup`, a prelude channel class over `asyncio.Queue` with close, `async def` for
  blocking functions. C#: `Task`s and `System.Threading.Channels`, `async` methods for blocking
  functions, `select` over `WaitToReadAsync` with source-order priority. Constructs that do not map
  cleanly to all three stay out of v1 (D1).

## 10. Contracts, refinements, examples and specs

Status: decided (D8, D10). Static checks since M2a and M2b (contract rules E401 to E404, example
and spec checks; [docs/effects.md](docs/effects.md) sections 5 and 7); examples and specs run
with `beak test` since M3 (fakes, generators, shrinking: [docs/semantics.md](docs/semantics.md)
sections 7, 8, 11 and 12).

### 10.1 Contracts

- `req e` lines are preconditions, checked on entry; `ens e` lines are postconditions, checked on
  return, where `result` is the return value. Both MUST be `Bool` (`E402`). `result` outside `ens`
  is `E403`. `req`, `ens` and `result` are reserved words (D8).
- Contracts may call only pure functions (D8, `E401`).
- For a function returning `Result<T,E>` or `Opt<T>`, `result` in `ens` is the `Ok`/`Some` value,
  and the `ens` holds trivially on `Err`/`None` (D10).
- A failed contract traps (`E613`, `E614`). `beak test` always checks contracts. Generated code
  checks them too unless `beak.toml` sets `contracts=false` (D10). An example cannot expect a trap
  in v1. The checker MAY report a
  contract it can prove false at compile time as `E404`.

### 10.2 Refinement types

- `T{p,q}` is `T` restricted to values satisfying every predicate. Predicates (grammar 4.1):
  comparisons and inclusive ranges on numbers, `len` on `Str`, `List` and `Map`, and `re` (full
  match) on `Str`. They are pure and decidable for a given value.
- `T{p}` is a subtype of `T`: a refined value can be used where `T` is expected.
- A `T` value flows into `T{p}` (an argument, a record field, a return value, an assignment) through
  a check. A literal that violates it is a compile error (`E204`); otherwise the compiler inserts a
  runtime check that traps (`E615`) (D10). `json.decode` and the other prelude
  parsers check refinements and return `Err` instead of trapping, so untrusted input never traps.
- Spec generators produce only values that satisfy the refinements.
- What the checker decides statically (M2a, [docs/types.md](docs/types.md) section 4): constants
  (literals, folded `+ - *`, plain strings, list and map literal lengths) are checked at compile
  time; a refined value flows into another refinement without a check when its comparisons,
  ranges and lengths imply the target's (interval reasoning; `re` only by identical pattern);
  everything else gets a runtime check. There is no theorem prover.

### 10.3 Examples

- `example "name"` blocks hold `given` lines (bindings, evaluated in order) and `expect` lines
  (`Bool` expressions). Example names are unique per file. Examples run on `beak test` and every
  `beak build`, and each emitter turns them into target tests (P7).
- A failing `expect` is `E601`; when it is a comparison, `expected` and `got` hold both sides in text
  form. A trap during an example is reported with its trap code.
- Tables (`Type[f1,f2]` plus rows) build lists of records compactly; they are allowed only in
  `given` and `expect` lines (D9, form D10).

### 10.4 Fakes

An example or spec may call effectful functions. Each effect is served by a deterministic fake:
`db` an empty in-memory store, `clock` a fixed time 0, `random` a fixed seed, `env` empty, `fs` an
empty in-memory file system, `log` captured, `http` no network (calls return `Err`), `task` the
interpreter's scheduler. `given db=memdb(...)`, `given clock=fixed_clock(100)` and the like replace a
fake: a `given` whose name is an effect module installs that fake.

### 10.5 Specs

- `spec "name"` holds one `forall` line (typed parameters), optional `given` lines and `expect` lines.
  `beak test` evaluates it for generated inputs: 100 cases by default, from a seed derived from the
  file and spec name (so runs are reproducible), with bounded sizes (lists and maps up to 8 entries
  by default). Inputs respect refinements.
- A failure is `E603` with the shrunk counterexample and the seed. Types without a generator
  (`Fn`, `Chan`, `Task`) are `E219`.

## 11. Prelude

Status: proposed (the catalog is open). Small on purpose; no `use` needed. The checked signatures
are one embedded table, `internal/types/prelude.txt`, summarized in [docs/types.md](docs/types.md)
section 7. The M3 interpreter implements every function of the table; their exact runtime
behavior is in [docs/semantics.md](docs/semantics.md).

- **Lists**: `len count filter map fold sum min max sort sort_by group_by distinct first last at
  slice range reverse any all find flat_map join`. `min`, `max`, `first`, `last`, `at`, `find` give
  `Opt`. `range(a,b)` is `[a, b)`.
- **Maps**: `len get put remove keys values entries filter map`; `get` gives `Opt`.
- **Opt and Result**: `unwrap_or ok_or`.
- **Strings**: `len at slice split join trim lower upper starts_with ends_with replace find matches str`.
- **Numbers**: `abs min max pow int float dec big div`; `parse_int parse_float parse_dec` give `Opt`.
- **Modules**: `json.decode` (checks refinements, gives `Result<T,Str>`), `json.encode`;
  `http.reply(status,value)` (pure, builds a `Response`), `http.get!{http}`; `db.has db.get db.insert
  db.delete` (`db.read`/`db.write`); `clock.now!{clock}`; `random.int!{random}`; `env.get!{env}`;
  `fs.read fs.write`; `log.info!{log}`; tasks: `chan send recv close wait`.
- **Fakes**: `memdb fixed_clock seeded mem_fs`.

## 12. Toolchain commands

Status: decided (the command list, plus `beak merge` by D10); flags proposed. Implemented so far
(M1a, M1b, M2a, M2b): `beak check` (syntax, the sidecar check, names and types, effects,
contracts, the static checks of examples and specs; `--json`, `--dump-ast`, `--dump-types`),
`beak fmt` (`--check`, `--stdout`), `beak show` (`--ids`, `--node`, `--effects`, `--json` with
`--effects`), `beak sync` (`--json`),
`beak edit` (`replace`, `insert_before`, `insert_after`, `delete`; it prints the edited file's
type diagnostics after its reply), `beak test` (M3: `--json`, `--filter`, `--seed`, `--cases`,
`--schedules`), `beak run` (M3), `beak build`, `beak conformance` and `beak test --target python` (M4, Python), `beak explain`, `beak help` and
`beak --version`; the other commands exit with code 2 and say they are not implemented yet.

One binary, `beak`. Diagnostics go to standard output, one per line: compact text by default
(`E301 src/ingest.beak:21:7 #1k effect db.write used but not declared`), or JSON lines with
`--json` (section 13). `beak --version` prints the version.

**Exit codes** (every command):

| code | meaning |
|---|---|
| 0 | success; warnings may have been printed |
| 1 | the program has problems: errors, failed examples or specs, `--check` found a difference |
| 2 | usage error: unknown command, flag, topic or error code; malformed edit batch |
| 3 | edit or merge rejected: stale checksum, unknown id, conflict; nothing was written |
| 4 | environment error: a file cannot be read or written, no `beak.toml`, a target toolchain is missing |
| 5 | internal error in beak (`E901`); a bug to report |

| command | semantics | exit codes |
|---|---|---|
| `beak new NAME [--targets go,python,csharp]` | create `NAME/` with `beak.toml`, `src/NAME.beak` (module head and one example), `.beak/ids/`, an empty `dist/` and a `.gitignore` | 0, 2 (bad name), 4 (exists) |
| `beak check [PATH...]` | parse, resolve names, type-check (refinements, exhaustiveness), check effects and contracts, and check that the sidecar matches; no formatting requirement | 0, 1, 4 |
| `beak test [PATH...] [--filter TEXT] [--seed N] [--cases N] [--schedules N] [--json]` | `check`, then run every example and spec on the reference interpreter with fakes ([docs/semantics.md](docs/semantics.md)); prints diagnostics, one line per file and a total (`--json`: diagnostics and one result object per example or spec) | 0, 1, 4 |
| `beak run FILE FN [ARG...]` | (proposed, M3) check FILE and call `FN` with Beak-literal arguments on the interpreter with the default fakes; print the text form of the result (and captured log lines) | 0, 1, 2, 4 |
| `beak build [--target go\|python\|csharp\|all] [--check] [--verify]` | `check` and `test`, then emit `dist/<target>/` for the targets in `beak.toml` (or the one named). Writes nothing unless all pass. `--check` compares instead of writing. `--verify` (proposed) would also run the emitted tests with the target's own toolchain; M4 does that with `beak test --target python` instead (open item 68). M4 implements build for `python` with `--check`, `--dump-ir` (print the IR), `--out`, `--package` and `--no-test`, checks the id sidecars first, honors `[build] contracts=false` and writes `dist/python/` (package, `beak_rt.py`, `tests/`, `README.md`, `pyproject.toml`, `.beakmap` source maps); `go` and `csharp` exit 2 (not implemented yet); `all` builds every implemented target | 0, 1, 2, 4 |
| `beak conformance [--target T] [--dir DIR] [--filter TEXT] [--out DIR] [--verbose]` | (proposed, M4) build the conformance suite for a target, run its examples and specs with the target toolchain and compare with the manifest ([docs/conformance.md](docs/conformance.md)); prints failures and passed/deferred/failed counts | 0, 1, 2, 4 |
| `beak fmt [PATH...] [--check] [--stdout]` | rewrite files to the canonical form and re-attach ids (`sync`) of files inside a project. `--check` lists files that would change; `--stdout` prints the formatted text | 0, 1 (parse error or difference), 4 |
| `beak edit [FILE\|-]` | apply one edit batch (section 5.4) atomically and print the JSON reply and the file's diagnostics (JSON) | 0 (applied, clean), 1 (applied, diagnostics), 2, 3, 4 |
| `beak show [PATH] [--ids] [--node ID] [--effects]` | print the canonical text, or with `--ids` the edit view; the first line is a note `-- src/plan.beak sum 3f9a1c07`. `--node` prints one node and its children. `--effects` prints each function's effects and the module's inferred `needs` | 0, 1, 2 (unknown id) |
| `beak sync [PATH...] [--json]` | re-attach ids after direct text edits (section 5.3), update the sidecar and print a report (moved, re-attached, new, lost); lost ids are `W508`. It does not rewrite the source | 0, 1, 4 |
| `beak explain CODE` | the meaning of a diagnostic code: cause, a minimal wrong and right example, the usual fix | 0, 2 |
| `beak help [TOPIC]` | without a topic, the topic list; `beak help cheatsheet` prints the cheat sheet; other topics: syntax, types, effects, tasks, contracts, examples, edit, errors, commands | 0, 2 |
| `beak bench [TASK...] [--target T]` | run the benchmark suite (section 16) and print a JSON report of tokens, rounds and pass rates | 0, 1, 4 |
| `beak merge BASE OURS THEIRS` | three-way node merge, usable as a git merge driver (section 5.5) | 0, 3 (conflict), 4 |

## 13. Errors as data

Status: proposed (P4 is decided). Implemented (M1a, M1b, M2a, M2b, M3): the diagnostic format, the
text and `--json` forms, all E1xx, E2xx, E3xx and E4xx codes with W221, W222 and W305, E501, E502,
E504, E505, E506, W508, W509, E801, E803 and E804, and (by `beak test`, M3) all E6xx codes; `beak explain` knows every code below, each with
an explanation and a wrong and a right example, and says which milestone checks it. The full
catalog is [docs/errors.md](docs/errors.md), generated from the code table. `beak check` reports a
file's diagnostics in checking order (syntax; names and types; effects; contracts; examples and
specs), each group by position, and a definition with type errors gets no effect or contract
diagnostics. Effect errors carry a fix that rewrites the signature (E301, E304, W305; E303 for a typo). Type errors
carry fixes where they are mechanical: a conversion, a missing match arm with an obvious body, a
qualified case name, a field or name typo, `let _=`, `let` to `var`, deleting an unreachable arm.

Each diagnostic is one JSON object (with `--json`, one per line):

```json
{"code":"E301","file":"src/ingest.beak","at":"#1k","msg":"effect db.write used but not declared","expected":"!{db.read,db.write}","got":"!{db.read}","fix":[{"op":"replace","id":"9","text":"fn store_all(rows:List<Reading>)->Result<Tally,Str>!{db.read,db.write}"}],"sum":"3f9a1c07"}
```

JSON Schema (draft 2020-12):

```json
{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "Beak diagnostic v1",
  "type": "object",
  "required": ["code", "file", "at", "msg"],
  "additionalProperties": false,
  "properties": {
    "code":     {"type": "string", "pattern": "^[EW][0-9]{3}$"},
    "file":     {"type": "string", "description": "project-relative path"},
    "at":       {"type": "string", "pattern": "^(#[0-9a-z]{1,3}|[0-9]+:[0-9]+)$",
                 "description": "node id when the node has one, else line:col"},
    "msg":      {"type": "string", "description": "one line of plain text"},
    "expected": {"type": "string"},
    "got":      {"type": "string"},
    "fix":      {"type": "array", "items": {"$ref": "#/$defs/op"},
                 "description": "edit ops (section 5.4), smallest first; apply with beak edit"},
    "sum":      {"type": "string", "pattern": "^[0-9a-f]{8}$", "description": "checksum the fix applies to"}
  },
  "$defs": {
    "op": {
      "type": "object",
      "required": ["op"],
      "properties": {
        "op":     {"enum": ["replace", "insert_before", "insert_after", "append", "delete", "move", "rename"]},
        "id":     {"type": "string"},
        "text":   {"type": "string"},
        "before": {"type": "string"},
        "after":  {"type": "string"},
        "name":   {"type": "string"}
      }
    }
  }
}
```

Rules: codes are stable once released and never change meaning; `msg` is one line; `at` is the node
id whenever the node has one (parse errors use `line:col`); `expected` and `got` are in Beak text
form; `fix` is present only when the fix is mechanical, and its ops can go to `beak edit` as they
are. Codes starting with `W` are warnings and never change the exit code.

**Code ranges:**

| range | area | first codes (proposed) |
|---|---|---|
| E1xx | syntax and lexing | E101 tab, E102 `#` in text, E103 indentation, E104 Int literal too large, E105 bad string or interpolation, E106 chained comparison, E107 unexpected token, E108 unclosed bracket, E109 line-ending expression not at end of line |
| E2xx | names and types | E201 unknown name, E202 type mismatch, E203 refinement on wrong type, E204 literal violates refinement, E205 missing field, E206 unknown field, E207 duplicate definition, E208 type cannot be inferred (add a typed `let`), E209 wrong argument count, E210 unused value, E211 match not exhaustive, E212 `?` in a function of another family, E213 ambiguous case name, E214 lambda or spawn refers to a `var`, E215 table header or row mismatch, E216 table outside an example or spec, E217 assignment to a `let` or parameter, E218 no equality or order for this type, E219 no generator for a spec parameter, E220 missing `intent`, E221 `break` or `continue` outside a loop, W221 unused `let` or `var`, W222 unreachable match arm, E223 literal regex outside the portable dialect (D11) |
| E3xx | effects | E301 effect used but not declared, E302 effect outside the module's `needs`, E303 unknown effect, E304 spawned call exceeds the caller's effects, W305 declared effect not used |
| E4xx | contracts | E401 effectful call in a contract or refinement, E402 contract is not `Bool`, E403 `result` outside `ens`, E404 contract provably false |
| E5xx | ids and edits | E501 stale checksum, E502 unknown id, E503 merge conflict on a node, E504 edit result does not parse, E505 sidecar missing or corrupt, E506 op not valid for this node kind, W508 ids lost in sync, W509 no id sidecar yet (beak check) |
| E6xx | tests and traps | E601 expect failed, E603 spec counterexample, E604 deadlock, E606 result depends on scheduling, E611 overflow, E612 division by zero, E613 `req` failed, E614 `ens` failed, E615 refinement check failed, E616 closed channel, E617 conversion out of range |
| E7xx | build and emitters | E701 target toolchain missing, E702 `dist/` out of date, E703 file in `dist/` edited by hand, E704 target test failed under `--verify` |
| E8xx | project | E801 module name differs from file name, E802 invalid `beak.toml`, E803 import cycle, E804 unknown module in `use` |
| E9xx | internal | E901 internal error |

## 14. Compiler pipeline and IR

Status: decided (the pipeline shape; source maps and the LLM-assisted pass by D10); IR details proposed.

Source → lexer and parser (grammar.md) → AST with ids from the sidecar → name resolution → type
check (refinements, exhaustiveness) → effect check → contract rules → lowering to the **IR** →
reference interpreter or per-target emitter. (M4a: the IR exists, `internal/ir`, specified in
[docs/ir.md](docs/ir.md) as the contract for every emitter; the interpreter still runs the
checked tree and the checker's types directly, open item 41, and the conformance suite ties the
two together.)

**The IR** is target-neutral, typed and small. Every IR node keeps the source node id, so diagnostics
and target errors can point back to Beak (source maps). Lowering removes all sugar:

- pipelines become calls; field shorthand and lambdas become explicit closures with captured values;
- string interpolation becomes concatenation of `str` calls;
- `match` becomes a decision tree on case tags and literals, with guards in order;
- `?` becomes an explicit test and early return;
- tables become list and record constructions; `Step.all` becomes a constant list;
- contract and refinement checks become explicit `check` nodes carrying their trap code;
- every call carries its effect set; task and channel operations are IR primitives;
- examples and specs become test cases (inputs, fakes, expectations).

The IR is deterministic in content and order (declarations sorted as in the source). The **reference
interpreter** runs the IR and defines the semantics; every target is differentially tested against
it.

**LLM-assisted pass** (D10): the deterministic core decides all semantics. An optional LLM pass may
choose idiomatic names and library mappings in generated code; its result is pinned in `.beak/` and
`dist/` so rebuilds are byte-identical, and it can never change behavior (the conformance suite must
still pass).

## 15. Emitters

Status: proposed; implemented for Python (M4a, `internal/emit`, [docs/emitters.md](docs/emitters.md)).
The implemented interface adds `MinVersion()` and passes `*ir.Program`; an optional `Runner`
(toolchain lookup, compile check, running the examples) serves the conformance harness.

An emitter turns the IR into target source. Interface, in Go:

```go
type Emitter interface {
    Target() string                               // "go", "python", "csharp"
    Prelude(cfg Config) []File                    // the runtime the generated code imports
    Emit(prog *ir.Program, cfg Config) ([]File, error)
}

type File struct {
    Path string // relative to dist/<target>/
    Data []byte
}
```

- **Inputs**: the whole checked IR program and the target section of `beak.toml`. `Emit` is a pure
  function: no file, clock, network or random access, and no map-order dependence.
- **Outputs**: files under `dist/<target>/`: one target module per Beak module, the prelude, the
  examples and specs as target tests, and a source map (`beak.map`) from target lines to Beak node
  ids. Each file starts with the "DO NOT EDIT" header. Name mapping is deterministic; target keywords
  are escaped by a fixed rule.
- **Prelude**: the per-target runtime (numeric semantics of section 7, ordinal strings, sorted maps,
  channels, traps, JSON, fakes). It is versioned with the toolchain and emitted into `dist/`, so the
  generated code has no dependency outside the target's standard library and test tool (proposed).
- **Conformance**: a target is done when (1) every example and spec of the conformance suite
  (`examples/`, `tests/`, the benchmark) passes under `beak build --verify` with the same results as
  the reference interpreter, (2) building twice gives byte-identical `dist/`, and (3) generated code
  passes the target's standard formatter and vet/lint step unchanged.

## 16. Teaching cost and benchmark

Status: decided (method); tasks proposed.

- **Cheat sheet**: [docs/cheatsheet.md](docs/cheatsheet.md) is all an agent needs to write Beak; the
  budget is about 1.2k tokens (measured with `docs/experiments/syntax/tools/count_tokens.py`, an
  offline proxy). More is fetched on demand (`beak help`, `beak explain`), and errors act as lessons.
  Measure: give an agent only the cheat sheet, run the benchmark, track pass rate against sheet size.
- **Benchmark**: generic tasks invented from scratch with synthetic data and invented names, of
  rising difficulty: (1) group and summarize event records per order; (2) normalize and compare
  structured text headers; (3) rule-based price lookup per supplier; (4) a JSON ingest handler with
  idempotency by key; (5) a retry state machine; (6) diffing desired against current key sets;
  (7) a worker-pool fan-out and fan-in. Metrics per task and target: tokens written and read,
  compile/test rounds, first-pass rate, final pass rate, bug classes caught before run. Baseline: the
  same task written directly in Go, Python and C# by the same agent.

## 17. License

Status: decided. Apache-2.0, see `LICENSE` and `NOTICE`. Whether new target emitters need a DCO is
open (section 19).

## 18. Milestones

Status: proposed.

- **M0** (done): repo basics, syntax experiment (`docs/experiments/syntax/`), decisions D1 to D10,
  this spec v0.2, the grammar, the cheat sheet and the examples.
- **M1**: in Go: lexer, parser, AST, canonical formatter (`beak fmt`), id sidecar (`beak show --ids`,
  `beak sync`). Done when every file in `examples/` parses and formats to itself. Split in two:
  **M1a** (done): lexer, parser, AST with a stable dump, structured syntax errors (E1xx),
  `beak check` (syntax only), `beak explain`, `beak help`; every example parses with zero errors.
  **M1b** (done): canonical formatter (docs/format.md), id sidecar (docs/ids.md), `beak fmt`,
  `beak show [--ids] [--node]`, `beak sync`, the E5xx codes, and a first `beak edit` with
  `replace`, `insert_before`, `insert_after` and `delete` (docs/edit-protocol.md); every example
  formats to itself.
- **M2**: name resolution, type checker (refinements, exhaustiveness), effects, contract rules,
  errors as data, `beak check`, `beak explain`. Split in two: **M2a** (done): name resolution,
  types, generics, refinements, match exhaustiveness, the E2xx codes with fixes, the prelude
  table, `beak check --dump-types` ([docs/types.md](docs/types.md)); every example type-checks
  with zero errors. **M2b** (done): effects (E3xx, W305) with signature fixes, contract rules
  (E401, E404), the task and channel rules, spec and example checks, `beak show --effects`, the
  error catalog ([docs/effects.md](docs/effects.md), [docs/errors.md](docs/errors.md)); every
  example checks with zero diagnostics.
- **M3** (done): reference interpreter (`internal/interp`, running the checked tree; no separate
  IR yet), `beak test` (examples, specs with generators and shrinking, fakes, the seeded
  scheduler, E601 to E617), `beak run`, the conformance suite (`testdata/conformance`, 77
  programs and a manifest; [docs/conformance.md](docs/conformance.md)) and the runtime rules
  ([docs/semantics.md](docs/semantics.md)); every example passes `beak test`. The benchmark tasks
  move to M8.
- **M4** (done): Python emitter and prelude, split in two. **M4a** (done): the target-neutral IR
  ([docs/ir.md](docs/ir.md), `beak build --dump-ir`), the emitter interface and registry
  ([docs/emitters.md](docs/emitters.md)), the Python emitter for the pure language and its runtime
  library `beak_rt.py` ([docs/python-target.md](docs/python-target.md)), `beak build` and
  `beak build --check`, and `beak conformance`, which passes every conformance program of the pure
  language on Python. **M4b** (done): effects in generated code (an installed effect context with
  the deterministic fakes and real bindings; db as an in-memory store with an extension point),
  tasks and channels on a port of the interpreter's scheduler (threads with explicit hand-over),
  traps with locations from a `.beakmap` source map, `contracts=false`, generated unittest tests
  for every example and spec (spec cases drawn by the interpreter and embedded), `beak test
  --target python`, the full conformance suite (114 of 114 lines) and the final `dist/python/`
  layout. **M5** (done): Go emitter ([docs/go-target.md](docs/go-target.md)): idiomatic typed Go
  (structs for records, an interface plus a struct per case for enums, Go generics, `rt.Opt`/
  `rt.Result`), the runtime package `beakrt` (standard library only), the same effects, fakes and
  real bindings as Python, tasks on goroutines with the interpreter's baton-passing scheduler,
  traps located by a per-file source map, `contracts=false`, a `go test` test per example and spec
  with the embedded spec cases, `beak build --target go|all`, `beak test --target go`, `beak
  conformance --target go` (116 of 116 lines, deterministic) and `dist/go/` (a `go.mod` module,
  gofmt and `go vet` clean). **M6**: C# emitter; conformance suite
  passing on all three.
- **M7**: the rest of `beak edit` (`append`, `move`, `rename`), `beak merge`, cheat-sheet
  teaching-cost measurement.
- **M8**: full benchmark run against plain Go, Python and C#; write up the results.
- **M9**: interop (calling target libraries and being called by them), more targets.

**Later** (ideas, not planned in any milestone):

- **Real database drivers.** Generated code talks to `db` through an interface (Python:
  `beak_rt.Db`) with an in-memory implementation; a SQL binding per target (a table of keys to
  JSON values) comes when a program needs one, as an optional add-on, never a dependency of the
  generated code.
- **The C# emitter** is milestone M6 (docs/emitters.md has the checklist; Go was M5); **interop**
  with target libraries is M9.
- **Spec shrinking on targets.** Targets run the interpreter's cases without shrinking; a target
  could shrink with the same candidate order if counterexamples on targets matter.

- **Fakes for `env` and `http`** (open item 39): `env_of(Map)` and an `http` fake with canned
  responses, added to the prelude when an example needs them.

- **Permissions from effects.** A module's inferred effects (`beak show --effects`) say exactly
  what it may touch: `db.read` but not `db.write`, no `http`, no `fs`. A tool could derive
  deployment and permission configuration from them (a read-only database role, no outgoing
  network, no file system access), so the code and its permissions cannot drift. It would need a
  mapping from effects to each platform's permission model and finer effects (which table, which
  host) than v1 has.

## 19. Open items

Status: items 21 to 51 are decided (D11, 2026-12-18); items 52 to 60 are open (found in M4a);
items 61 to 68 are open (found in M4b); item 69 records a fix from the pre-M5 review; items 70
to 76 are open (found in M5);
items 1 to 20 are as marked. On 2026-12-17 the
owner accepted the proposed answers to the twelve open items of the first v0.2 draft; they are
decision D10 in [docs/decisions.md](docs/decisions.md) and are written into the sections above.
Still open:

1. **`dist/` scaffolding.** Whether `dist/<target>/` includes a project file (`go.mod`,
   `pyproject.toml`, `.csproj`) and how generated tests are packaged.
2. **Versioning.** Compatibility promises for the language, the generated output and the prelude.
3. **Contributions.** Whether new target emitters need a DCO or contributor agreement.
4. **Table validation.** Tables (D10) are adopted; a cheat-sheet guess test on them is still worth
   running before v1 is frozen.
5. **Prelude catalog.** The function list in section 11 is a starting point, not a closed list.

Found while building the M1a parser (2026-12-17). The parser implements the simplest behavior
described here until the owner decides:

6. **Inline `if`/`match` at the start of a statement.** Grammar section 4.3 says a statement that
   starts with `if` or `match` is the block form. The parser also accepts the inline forms there
   (`if c then a else b` or `match x|A->1|B->2` as a whole statement, typically a function's last
   line), as an expression statement. Proposed: keep accepting them; the formatter keeps them inline.
7. **Unit of the column in `at`.** Columns are 1-based and count Unicode characters (code points),
   not bytes or UTF-16 units. Only strings and notes can hold non-ASCII text, so this matters
   rarely; editors using UTF-16 positions must convert.
8. **`expected` may be a description.** Spec section 13 says `expected` and `got` are Beak text. When
   no single token fits, the parser puts a short description there (`an expression`,
   `end of line`, `a definition (type, enum, fn, example or spec)`).
9. **Nesting limit.** Expressions, types, patterns and blocks nested more than 500 levels deep stop
   the parse with `E107` (this keeps hostile input from overflowing the stack). Proposed: keep
   500 as a toolchain limit, not a language rule.
10. **Raw block whose closing `"""` follows text on the same line** (`r"""[1,2]"""`). Grammar
    section 2.3 defines the dedent rule only for a closing line holding nothing but spaces. Such a
    string is taken as written, with no dedent (only a newline right after the opening is dropped).
11. **Name spelling errors.** A lower-case name containing an upper-case letter (`fooBar`) and an
    UpperCase name containing `_` are reported as `E107`; no separate code exists.

Found while building the M1b formatter and sidecar (2026-12-17). The toolchain implements the
behavior described here until the owner decides:

12. **Line width.** The format has no line-width limit (grammar section 2.7): records, calls, lists
    and lambdas stay on one line however long. Proposed: keep it for v1 (agents read tokens, not
    columns); add a width rule only if long lines turn out to hurt agents.
13. **Choices the formatter keeps.** The tree records some author choices, and the formatter keeps
    them: qualified or bare case names, number spelling (`1_000`, `0x1F`) and string escapes. So
    two spellings of one program can both be canonical, which D6 forbids by the letter. Proposed:
    accept these for v1 (they are visible, deliberate choices, and changing case names would need
    name resolution). Decided by the owner (2026-12-17): parentheses and field shorthand are
    normalized (only the parentheses precedence needs; `Report{order}` for `order:order`), and so
    are lambdas (one parameter without parentheses); docs/format.md section 5.
14. **Name column in the sidecar.** Rows carry an optional fifth column, the defined or bound name,
    so a node that both moved and changed its first line (a function whose signature changed and
    that moved) keeps its id. Proposed: keep it.
15. **Files outside a project.** A sidecar path is relative to the directory with `beak.toml`.
    Without one, `beak fmt` only formats, and `beak sync`, `beak show --ids` and `beak edit` refuse
    the file (exit 4). So `examples/` has no sidecars. Proposed: keep.
16. **Nodes without ids.** Decided by the owner (2026-12-17): cases of a one-line enum
    (`enum Step=A|B`) and inline match arms have ids, as section 5.2 says; their ids follow the
    line's own id in source order in the edit view, and `beak edit` refuses ops on them (`E506`,
    replace their line's node). Function and module `intent` lines and the module's `needs` line
    have ids too (kinds `intent`, `needs`); only `else`/`else if` lines and notes have none. An
    enum without payloads whose cases carry notes stays in the one-case-per-line form so the notes
    keep their place. Proposed: keep.
17. **`beak check` and a missing sidecar.** Decided by the owner (2026-12-17): for a file inside a
    project, `beak check` reports a missing sidecar as warning `W509` (a new file passes until its
    first sync), a corrupt one as `E505` and a stale one as `E501` (errors, "run beak sync").
    `beak show --ids` and `beak edit` still stop with `E505` on a missing sidecar.
18. **Raw block strings in the edit view.** When a node's first line ends inside a multi-line raw
    string, its ` #id` goes at the end of the line that closes the string (grammar section 2.8 says
    the first line). Raw block strings are kept byte for byte, so trailing spaces inside them stay.
19. **Sync does not format.** `beak sync` writes only the sidecar; the checksum is taken over the
    canonical text, so a file that is not canonical still syncs. Only `beak fmt` and `beak edit`
    rewrite source files. `beak edit` prints its diagnostics as JSON always.
20. **Re-attaching is a best effort.** When one statement is deleted and its neighbour edited in
    the same text change, `beak sync` cannot tell which was deleted and may keep the wrong id
    (docs/ids.md section 5). Editing through `beak edit` keeps ids exactly.

Items 21 to 51 were decided by the owner on 2026-12-18 (D11, docs/decisions.md): each is kept
as implemented, except 21 and 44, which changed, and 39 and 41, which add to the plan. The
notes below keep the reasoning; "Proposed" now reads "decided".

Found while building the M2a type checker (2026-12-17). The checker implements the behavior
described here until the owner decides; details in [docs/types.md](docs/types.md):

21. **`+` on `Str`** *(decided, D11: changed)*. `+` on two `Str` concatenates, because models write
    it constantly. There are still no implicit conversions: `Str+Int` and the like are `E202`
    with a hint to use interpolation (`"{a}{b}"`) or `str(x)`. `+` on `List` stays concatenation.
22. **Redefinition and shadowing.** *(decided, D11)* Two `let`/`var` of one name in the same block are `E207`; a
    nested block (a branch, a loop body, an arm, a lambda) may shadow an outer name without a
    warning. Proposed: keep; a shadowing warning can follow if it causes bugs.
23. **`?` in lambdas, examples and specs** *(decided, D11)* is `E212`: grammar 4.5 says `?` returns from the
    enclosing function, which a lambda body or a test line does not have. Proposed: keep.
24. **Prelude signatures** *(decided, D11)* (with open item 5). The examples fix several: `db.has` gives
    `Result<Bool,Str>`, `db.insert` gives `Result<Unit,Str>`, `http.reply(status,value)` takes any
    value, `memdb` takes `Map<Str,List<Str>>`, `count(xs,x)` counts equal elements (no predicate
    form), `get` is for maps only (`at` for lists), `min`/`max` take a list or two values,
    `len`/`count` give `Int{>=0}`. `Request` has fields `method` and `body`, `Response` has
    `status` and `body`. The prelude adds the record `Fake` (the value of `memdb(...)` and the other
    fakes); it is not a reserved name, so a module may define its own `Fake`.
25. **Overloads.** *(decided, D11)* Prelude functions may be overloaded by argument count and the type of the first
    argument (`len`, `filter`, `map`, `min`, `at`, `int`...); user functions cannot (`E207`).
    Proposed: keep.
26. **Generic constraints.** *(decided, D11)* User type parameters have no constraints: `==` on a `T` is allowed
    (so a `Fn` instantiation is not caught), order on a `T` is `E218`. Prelude type parameters `N`
    (a number) and `O` (an ordered type) are checked. Proposed: keep for v1.
27. **E211 fix bodies.** *(decided, D11)* A missing match arm needs a body; the fix gives one only when it is
    mechanical (`()` for `Unit`, `None` for `Opt`, `Err("unhandled case")` for `Result<T,Str>`).
    A placeholder expression (such as a `todo` that traps) would make the fix work for every type;
    not proposed for v1.
28. **New codes.** *(decided, D11)* `E221` (`break` or `continue` outside a loop), and warnings `W221` (unused
    `let`/`var`) and `W222` (unreachable match arm); warnings share the number space with errors.
29. **`.name` on an enum value** *(decided, D11)* always gives the case name, even when every case has a payload
    field called `name`. Proposed: keep (D9 defines `.name`); the field stays reachable by a match.
30. **Refinements in `Fn` types and nested values.** *(decided, D11)* A function value whose parameter types carry
    refinements is not checked against them (no variance rules); a value flowing into
    `List<Qty>` from `List<Int>` gets one runtime check of the whole value. Proposed: keep for v1.

Found while building the M2b effect and contract checks (2026-12-18). The checker implements the
behavior described here until the owner decides; details in [docs/effects.md](docs/effects.md):

31. **Effects of function values.** *(decided, D11)* A function value with effects that goes where a `Fn` type
    does not allow them (a lambda that reads the database passed to a parameter typed
    `Fn(Str)->Bool`) is reported as `E301` without a fix, since either side may be wrong. A new
    code would separate it from "the body uses an undeclared effect". Proposed: keep `E301`.
32. **A lambda's effects count where it is written** *(decided, D11)*, whether or not it is ever called, as
    section 8 says ("may only use effects its enclosing function declares"). So a function that
    only builds and returns an effectful lambda must declare the effect itself and in its `Fn`
    return type (`fn mk()->Fn(Int)->Int!{clock}` with `!{clock}`), and a lambda stored in a `let`
    and never called still counts. Proposed: keep (local and simple); relaxing it for lambdas that
    flow into a `Fn` type carrying their effects is possible later.
33. **The E301 fix never widens `needs`.** *(decided, D11)* When the missing effect is outside the module's
    `needs`, the fix still edits the signature, the message says the needs line forbids it, and
    the fixed file reports `E302`. Widening a cap should be a decision, not a mechanical fix.
    Proposed: keep.
34. **Report order and cascades.** *(decided, D11)* `beak check` groups a file's diagnostics by phase (names and
    types; effects; contracts; examples and specs, where `E215`, `E216` and `E219` go), then by
    position, and leaves out effect and contract diagnostics for a definition with type errors,
    and `E301`/`W305` for a signature with an unknown effect. Proposed: keep.
35. **Effects inside other types** *(decided, D11)* (`List<Fn(Int)->Int!{db.read}>`, a record field of a `Fn`
    type read and called) are carried but not compared when values flow; only a `Fn` value
    flowing directly into a `Fn` type is. Proposed: keep for v1.
36. **E404 is narrow on purpose** *(decided, D11)*: constants, a refined number compared with a constant, and
    `not`/`and`/`or` of those. `req len(xs)>0 and len(xs)==0` is not caught. Proposed: keep (no
    theorem prover, spec 10.2).
37. **W305 and parents.** *(decided, D11)* A declared parent (`!{db}`) is used when any child is, so a function
    declaring `db` that only reads gets no warning to narrow it to `db.read`. An effect used only
    in a contract gets both `E401` and `W305`. Proposed: keep; a "narrow it" hint can follow.
38. **`beak explain` for runtime and build codes** *(decided, D11)* (E6xx, E7xx, E802, E901) gives illustrative
    wrong and right examples (some are commands, not programs); they are not checked programs.
    Proposed: keep.
39. **Fakes without a constructor** *(decided, D11)*. `env`, `log`, `http` and `task` have default
    fakes (spec 10.4) but no prelude function to replace them, so `given env=...` can only be a
    type error today. Kept for v1; a small prelude addition (`env_of(Map)`, an `http` fake with
    canned responses) is on the Later list for when an example needs it.
40. **Returning a `Task`.** *(decided, D11)* A function may return the `Task<T>` it spawned; since it waits for its
    tasks before it returns (D10), the task has finished and `wait` on it gives the value at once.
    The checker allows it. Proposed: keep.

Found while building the M3 interpreter and `beak test` (2026-12-18). The interpreter implements
the behavior described here until the owner decides; details in
[docs/semantics.md](docs/semantics.md):

41. **No separate IR yet.** *(decided, D11)* The interpreter runs the checked syntax tree with the checker's types
    and runtime-check marks (section 14 describes an IR). Proposed: introduce the IR with the
    first emitter (M4), when the lowering has a second user, and keep the interpreter on the tree
    until then.
42. **`random.int(from,to)`** *(decided, D11)* draws from `[from,to)` like `range` (`from + next() mod (to-from)`,
    SplitMix64), and gives `from` without drawing when `to<=from`. Proposed: keep; a trap code
    for an empty range would be a new E6xx code.
43. **`lower`, `upper` and `trim` are ASCII-only.** *(decided, D11)* Full Unicode case mapping differs between
    targets (`upper("straße")` is `STRASSE` in Python and `STRAßE` in Go). Proposed: keep ASCII
    for v1; a Unicode variant needs pinned tables.
44. **A regex outside the portable dialect** *(decided, D11: changed)*. A pattern that is a string
    literal (in `matches` or a `re` refinement) and is outside the dialect, or does not compile,
    is the check error `E223`. A computed pattern keeps the runtime rule: it never matches.
45. **Dec equality is by value** *(decided, D11)*: `1.0d==1.00d`, and as map keys they are one key (the stored
    spelling stays). Spec 7.1 says only that a Dec keeps its scale for printing. Proposed: keep.
46. **JSON mapping.** *(decided, D11)* Payload-free cases are `"Name"`, cases with fields `{"Name":[...]}`, `Opt`
    is the value or `null`, `Result` is `{"ok":..}`/`{"err":..}`, maps with non-`Str` keys are
    arrays of pairs, NaN and infinities are `null`; decode ignores unknown members and treats a
    missing `Opt` field as `None`. Proposed: keep for v1.
47. **Specs run under schedule 0 only** *(decided, D11)*; `E606` (several schedules) applies to examples. A spec
    that uses tasks would multiply its cases by the schedules. Proposed: keep.
48. **Fake store details.** *(decided, D11)* `db.insert` replaces an existing value; a key listed by `memdb` exists
    but holds no value, so `db.get` on it is `Err`; `http.get` is always `Err`. Proposed: keep;
    `memdb` with values would need a new signature.
49. **Float details** *(decided, D11)* the spec leaves open: `-0.0` prints as `-0.0`; `%` on Float is `fmod`; sorting,
    map keys and `min`/`max` over lists use a total order with NaN last, while `<` stays IEEE.
    Proposed: keep.
50. **`beak run FILE FN ARG...`** *(decided, D11)* is a new command (debugging aid, not in the command list D10
    approved). Proposed: keep it as a proposed command.
51. **Trap locations.** *(decided, D11)* A trap points at the failing expression's position and at the id of the
    innermost line-level node (expressions have no ids); a trap inside a task points into the
    task's code. Proposed: keep.
52. **Interpreter and runtime disagree outside the conformance suite** (found by M4a's runtime
    tests against the Go interpreter). (a) Regex `\s`: docs/semantics.md section 9 includes `\v`,
    Go's RE2 does not; the Python runtime follows the docs. (b) `json.decode` of text with a
    trailing `]` or `}` after the value (`"1]"`) is `Ok` on the interpreter (Go's decoder) and `Err`
    on Python, as the docs say. (c) `json.decode` into a `Str`-keyed map reports the first bad
    member in random order on the interpreter (Go map order) and in key order on Python. (d) A
    computed pattern with unbalanced parentheses (`")("`) compiles on the interpreter (it wraps the
    text as `^(?:p)$`) and matches `""`; Python rejects it, so it never matches.
    Proposed: fix the interpreter to follow the docs in all four and add conformance programs.
53. **`parse_float("5.")`** is `Some(5.0)` on both targets (Go's parser), while docs/semantics.md
    gives the grammar `digits[.digits]`. Proposed: document the trailing point as accepted.
54. **POSIX classes after the first class item.** `[a[:digit:]]` is accepted by `types.ReDialectOK`
    (and RE2), although the dialect excludes POSIX classes. Proposed: reject it as `E223` too.
55. **Trap messages on Python.** Trap codes always match the interpreter. Since M4b every trap
    names its Beak statement and node id on Python too: traps raised inside the runtime (Int
    overflow, division by zero) are located through the `.beakmap` source map, at no cost to the
    arithmetic calls; the location is the statement, not the expression's column. JSON syntax
    error texts still come from Python's parser. Proposed: keep codes as the contract and this
    location scheme.
56. **Python emitter limits (M4a).** Dec literal patterns in `match` and guards that need
    statements (a block `if` or `match` inside a guard) are reported as "not supported" by the
    emitter; no example or conformance program uses them. Proposed: lower such arms to an
    `if`/`elif` chain in M4b.
57. **Python `dist/` layout.** (M4b) `dist/python/` holds `beak_rt.py`, one package per project
    (`dist/python/<package>/` with `__main__.py` and a `.beakmap` per module), `tests/` (one
    unittest test per example and spec), a generated `README.md` and a requirements-free
    `pyproject.toml` (name, `requires-python = ">=3.10"`, no dependencies). Proposed: keep.
58. **Emitter interface.** The implemented interface (section 15) passes `*ir.Program`, adds
    `MinVersion()` and an optional `Runner` (toolchain, compile, run examples) for the
    conformance harness. Proposed: adopt it as section 15.
59. **`beak conformance`** is a new command (M4a), like `beak run` not in the D10 command list.
    Proposed: keep it as a proposed toolchain command.
60. **Representation choices for Python** (docs/python-target.md): `List` is `tuple`, `Map` a
    runtime class `rt.Map`, records and cases frozen slotted dataclasses (one class per enum case),
    `Opt`/`Result` runtime classes, names that clash with Python keywords or builtins get a
    trailing `_`. Proposed: keep; they are visible in every generated file and hard to change
    after M4b.
61. **Effect context on targets** (M4b). Generated Python reads effects from one installed
    context (`rt.install(rt.Effects.real())`, a module global), not from a parameter: the checker
    already guarantees that only functions declaring an effect use it, and signatures stay
    identical to the Beak ones. Examples and tests install fresh fakes per run. Proposed: the same
    design for Go (a package variable) and C# (a static), docs/python-target.md "Effects wiring".
62. **`clock.now()` in the real world** has no unit in the spec; the Python binding gives Unix
    time in milliseconds. Proposed: specify milliseconds since the Unix epoch in spec.md 10.4.
63. **Spec runs on targets** (M4b) use the cases the interpreter's generators draw, embedded as
    JSON at build time, and do not shrink: a failing spec on a target reports `E603` with the
    failing line's code and the first failing input (case number and seed), and the conformance
    harness compares `pass`/`E603 CAUSE` only. A parameter of type `Opt<Opt<T>>` drawn as
    `Some(None)` decodes as `None` (JSON `null` for both). Proposed: keep; port shrinking later if
    needed (Later list).
64. **Python tasks are threads** with an explicit hand-over (one runs at a time), a port of the
    interpreter's scheduler, chosen so generated code needs no async/generator rewrite. Each
    hand-over is an OS thread switch: `fanout`'s spec (100 cases with tasks) takes about 0.2 s.
    Proposed: keep; revisit only if task-heavy programs need it.
65. **IR: select as a value** (M4b bug fix). The lowering dropped the arm values of a `select`
    that ends a function, and typed a recv arm's binding as `T` instead of the `Opt<T>` that the
    checker and interpreter use; both fixed (docs/ir.md), with new IR goldens. Recorded for the
    Go and C# emitters.
66. **Generated entry points.** `python -m <package> MODULE FUNCTION JSON...` calls a function
    with the real effects, arguments decoded from JSON into the parameter types; generated
    modules carry an `ENTRY` table for it. Not in spec.md; proposed: keep as the Python form of
    `beak run` for built code.
67. **Python emitter limits** (item 56) are unchanged: Dec literal patterns and guards that need
    statements are still "not supported"; no example or conformance program uses them.
    Proposed: lower such arms to an if/elif chain when a program needs them.
68. **`beak build --verify`** (section 13) is not implemented; M4b added `beak test --target
    python` (runs the generated unittest tests, prints `beak test`'s summary) instead. Proposed:
    replace `--verify` with `beak test --target T` in the command table.
69. **IR: a `given` fake names its effect** (bug fix, pre-M5 review). A repeated `given
    clock=...`, or a `given` after a `forall` of the same name, is lowered to a renamed local
    (`clock_2`), and the Python emitter installed the fake under the local's name, so the
    interpreter passed and Python failed. `Let.Fake` is now the effect module (docs/ir.md);
    conformance program `fake_given_twice`. Recorded for the Go and C# emitters.
70. **Go: real programs run on the deterministic scheduler** (M5). Generated Go runs tasks as
    goroutines that pass a baton (one at a time), in tests and in real programs (`go run . MODULE
    FUNCTION`, `rt.RunMain`), so a program behaves exactly as its tests did. Free-running
    goroutines in real mode would be faster for CPU-bound tasks but make the order of results
    across tasks differ from the tests, and the checker does not prove that values shared through
    channels are race-free. Proposed: keep; revisit with M9 interop.
71. **Item 52 now has two targets on the interpreter's side.** The Go runtime uses the same Go
    libraries as the interpreter, so it agrees with the interpreter and not with semantics.md (and
    Python) on regex `\s` (no `\v`), `json.decode` accepting a trailing `]` or `}`, and a computed
    regex with unbalanced parentheses. One exception: a `Map<Str,_>` decode reports errors in
    sorted key order on Go (the interpreter's order can vary). Proposed: fix item 52 in the
    interpreter and the Go runtime together, with conformance programs, before M6.
72. **Go representation** (M5; docs/go-target.md): one package per Beak module with exported
    CamelCase functions and fields (`beak:"name"` tags keep the Beak names), enums as an interface
    plus one struct per case (values converted to the interface where they are made), Opt and
    Result as generic structs, `[]T` for lists, `rt.Map[K,V]` for maps, Unit-returning functions
    returning `rt.Unit{}`, Go generics with explicit type arguments. Proposed: keep (the Go
    counterpart of item 60).
73. **Go dist layout** (item 1 for Go): `dist/go/go.mod` with the bare package name as module path
    (`module examples`), `go 1.22`, no requirements; packages per module, `beakrt/`, `main.go`.
    Proposed: keep.
74. **Go emitter limits.** `spawn` with more than four arguments and a match guard whose
    statements can return from the function (a `?` inside a guard) are "not supported" emitter
    errors; nothing in the examples or the suite uses them. Dec literal patterns and guards that
    need statements are supported (unlike Python, items 56 and 67). Proposed: lift when a program
    needs them (a `SpawnN` taking a closure; a guard function returning a flag).
75. **The type of an open type parameter.** The IR leaves a type the checker could not pin as a
    parameter named `?` (`json.encode(Ok(1))`: the error type of the `Result`). Go needs a type
    there and uses `rt.Unit`; the value is never inspected. Proposed: have the checker default
    such parameters to `Unit` in the IR so every target sees the same type.
76. **Lowering detail: a `?` returns an `Err`/`None` typed by its operand.** `x?` lowers to
    `return Err(t.error)` whose case-literal type is the operand's `Result<A,E>`, not the
    function's `Result<B,E>`. Python never noticed; Go retypes it from the enclosing function's
    result. Proposed: lower it with the function's result type (ir.md).
