# Beak specification (draft v0.1)

Status: working draft. Everything here is a proposal and will change. The repo is public: no secrets, hosts, customer data or real personal data in the spec, examples or benchmarks (synthetic data only).

## 1. What Beak is

Beak is an agent-first programming language: designed for LLMs to write simple and complex software quickly, with clarity to an agent and token cost as the first concerns. A toolchain turns `.beak` source into ordinary source code in other languages (first targets: Go, Python, C#; more later, possibly from contributors). Beak does not replace those languages; it replaces how agents write them. Humans review the generated target code, not the Beak.

## 2. Goals and non-goals

Goals:

- (a) fewer tokens per task than the same task in the target language;
- (b) higher first-compile and first-test pass rate for agents;
- (c) fewer retry loops (precise structured errors, edit-by-id);
- (d) bugs caught before deploy (types, effects, contracts, specs);
- (e) very low cost of teaching the language to an agent;
- (f) readable, idiomatic, stable generated code.

Non-goals (for now): human-friendly syntax; replacing existing languages; runtime speed beyond the target's own; a big standard library; interop in v1 (later); rewriting systems software.

## 3. Decisions so far

Decided by the project owner:

- The source of truth is the `.beak` project. `dist/` holds the generated builds per target and is **committed** (reviewers see generated-code diffs, so output must be stable between builds).
- Self-contained programs first. Calling existing Go/Python/C# libraries (and being imported by them) is a later, nice-to-have.
- The benchmark is a set of "complex" generic tasks, written from scratch with synthetic data (section 12).
- Success metrics: any of fewer tokens, fewer retries, higher first-pass rate, fewer bugs.
- Teaching cost must be minimal; node ids and edit-by-id are in v1.
- Statically typed. The compiler may use an LLM, with the guardrails in section 9 (proposal, to confirm).
- License: Apache-2.0 (section 14).
- The toolchain itself is written in Go.

## 4. Design principles

- **P1 Guessable.** Use constructs and words models already know; no novel symbol soup. A model should write correct Beak after reading a one-page cheat sheet.
- **P2 Small.** Few keywords, few ways to do anything; one canonical form (the formatter is part of the language; two spellings of the same program do not exist).
- **P3 Explicit.** Types, effects (what a function may touch: fs, net, db, clock, random, env) and contracts are part of the signature.
- **P4 Errors are data.** Every compiler/test error is a structured record with an exact node id, a code, expected/actual and, where possible, a machine-applicable fix.
- **P5 Edit by id.** Every definition and statement has a stable node id; agents change code with small edit operations instead of re-emitting files.
- **P6 Deterministic core.** Parsing, typechecking, lowering and formatting are deterministic; the same input gives byte-identical output.
- **P7 Verifiable.** Examples and specs live next to the code, run on every build, and are the conformance suite for every target.
- **P8 Tokens are a budget.** The grammar, names and error formats are chosen by measuring token counts with real tokenizers, not by taste.

## 5. Project layout (proposal)

```
beak.toml            project name, version, targets, pinned toolchain
src/*.beak           the program
tests/               extra examples/specs, fixtures (synthetic)
dist/go/  dist/python/  dist/csharp/   generated, committed, one folder per target
.beak/               tool state (id map, pins, cache); format documented
```

Each generated file starts with a header: generator version, source file and node-id comments where useful, "DO NOT EDIT".

## 6. Toolchain

A command line tool, one binary named `beak`. The toolchain is written in Go (decided; the Go version will be pinned later).

```
beak new            create a project
beak check          parse, typecheck, effects, contracts (errors as JSON or compact text)
beak test           run examples and specs on the reference interpreter
beak build --target go|python|csharp|all   generate dist/
beak fmt            canonical form
beak edit           apply edit operations by node id (stdin or file)
beak explain CODE   what an error code means, with a tiny example (teaching on demand)
beak help TOPIC     short help pages for agents
beak bench          run the benchmark suite and report tokens / pass rates
```

## 7. Language core (v0 sketch)

Names and syntax will change.

Modules have an intent string and a `needs` list (effects). Types: primitives, records, enums (sum types), lists, maps, optional, result; refinement types (`Int{>=0}`, `Str{re"..."}`). Functions are pure by default; effects are declared with `!{...}`; `req`/`ens` contracts; a `do` body of expressions and pipelines. Pattern matching. No null (optional/result instead), no exceptions (result types), no implicit conversions, no operator overloading, no inheritance, no macros in v1. Concurrency model: pending (see open questions). `spec` blocks (forall properties) and `example` blocks (given/expect) live in the same file.

Numeric semantics are fully specified (fixed-width and arbitrary-precision types, overflow behavior, float formatting) so every target behaves the same.

### Illustrative example

Illustrative only; the syntax will change. Invented data: orders and shipments.

```
module shipments
  intent "Summarize shipment attempts per order"
  needs   none

type Status = Delivered | Failed(reason: Str) | InTransit

type Attempt = {
  order:  Str{re"ORD-[0-9]{4}"}
  n:      Int{>=1}
  status: Status
}

type Summary = {
  order:    Str
  attempts: Int
  final:    Status
}

fn summarize(rows: List<Attempt>) -> List<Summary>
  ens  result.len <= rows.len
  do
    rows
      |> group_by(.order)
      |> map((order, g) =>
           let last = g |> max_by(.n)
           Summary{ order: order, attempts: g.len, final: last.status })
      |> sort_by(.order)

example "two attempts, then delivered"
  given rows = [
    Attempt{ order: "ORD-1001", n: 1, status: Failed("no access") },
    Attempt{ order: "ORD-1001", n: 2, status: Delivered },
    Attempt{ order: "ORD-1002", n: 1, status: InTransit } ]
  expect summarize(rows) == [
    Summary{ order: "ORD-1001", attempts: 2, final: Delivered },
    Summary{ order: "ORD-1002", attempts: 1, final: InTransit } ]

spec "never more summaries than rows"
  forall rows: List<Attempt>
  holds summarize(rows).len <= rows.len
```

## 8. Node ids and edit protocol

Every top-level definition and every statement has an id (short, stable, content-independent: it survives edits to the node). The canonical text carries ids; edit operations refer to them: insert-before/after, replace, delete, move, rename, wrap.

Rules still to decide: id format and length (token cost vs uniqueness), how ids are assigned on creation, how merges and concurrent edits by two agents are handled, how ids survive reformatting.

## 9. Compiler pipeline

Source -> parse -> typed AST -> checks (types, effects, contracts) -> lowering to a small target-neutral IR -> per-target emitter -> target source in `dist/`.

LLM use, proposal: the deterministic core above decides all semantics. An optional LLM-assisted pass may choose idiomatic names, comments and library mappings; its result is recorded and pinned in `.beak/` and `dist/` so rebuilds are byte-identical, and it can never change behavior (the conformance suite must still pass). LLMs also help write new target emitters at authoring time. To be confirmed.

Targets: each emitter is a plugin with a small documented interface and a prelude (the per-target runtime: JSON, HTTP, SQL, key-value store, time...). A target is "done" when it passes the whole conformance suite and the benchmark compiles and runs.

Reference interpreter: defines the exact semantics and runs examples/specs without any target toolchain; every target is differentially tested against it.

## 10. Errors as data (sketch)

```json
{"code":"E212","at":"fn#f09.s2","msg":"effect fs.write used but not declared","expected":"declared","got":"missing","fix":[{"op":"add_effect","fn":"f09","effect":"fs.write"}]}
```

Rules: stable codes, one line of human text, always the node id, always the smallest fix we can compute.

## 11. Teaching cost

Budget: a cheat sheet of about 1-2k tokens that is all an agent needs to write correct code; examples fetched on demand (`beak help`, `beak explain`), not preloaded; errors act as lessons. Measure: give an agent only the cheat sheet and run the benchmark; track pass rate versus cheat-sheet size.

## 12. Benchmark

All benchmark tasks are generic and invented from scratch. They use **synthetic data and invented names** only (orders, shipments, suppliers, sensor readings). They are not copies or close paraphrases of any real-world system, schema or dataset.

Task categories, of rising difficulty, each with a plain-language statement, fixtures and tests:

1. group and summarize event records per order;
2. normalize and compare structured text headers;
3. rule-based price lookup with per-supplier rules;
4. a JSON ingest service with a database writer and idempotency by key;
5. a retry/backoff state machine;
6. diffing a desired set of keys against a current set.

Metrics per task and per target: tokens written, tokens read, number of compile/test rounds, first-pass rate, final pass rate, bug classes caught before run. Baseline: the same task written directly in Go, Python and C# by the same agent.

## 13. Standard library (small on purpose)

strings, lists, maps, json, time, math, text/regex, http client/server, sql (generic), key-value store, files, env, logging. Everything else comes through target libraries once interop exists.

## 14. License

Apache-2.0. See `LICENSE` and `NOTICE`. Open question: whether to require a contributor agreement or DCO for new target emitters (section 16).

## 15. Milestones (proposal)

- M0: repo basics: license, README, CLAUDE.md, spec.md
- M1: grammar, lexer, parser, AST, canonical formatter, node ids (toolchain in Go)
- M2: typechecker, effects, contracts, errors as data
- M3: reference interpreter, examples/specs runner, first benchmark tasks
- M4: Python emitter + prelude
- M5: Go emitter
- M6: C# emitter; conformance suite passing on all three
- M7: edit protocol (`beak edit`), explain/help, cheat sheet and teaching-cost measurement
- M8: full benchmark run versus plain Go/Python/C#, write up results
- M9: interop (call out to / be imported by target libraries), more targets

## 16. Open questions

- Concurrency and async model (goroutines vs async/await vs threads): pick the smallest common model.
- Id format and merge rules (section 8).
- Syntax style: indentation-based or braces; keywords as English words vs symbols; decided by token measurements.
- How errors from the target compiler/runtime map back to Beak node ids (source maps).
- Whether `dist/` includes the target project scaffolding (go.mod, requirements, csproj) and package/tests.
- Versioning and compatibility promises for the language and the generated output.
- LLM-assisted pass: scope and pinning format (section 9).
- Contributor agreement / DCO for new target emitters.
