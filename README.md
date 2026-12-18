# Beak

Beak is an agent-first programming language: it is designed for LLM agents to write simple and complex software quickly, with clarity to an agent and token cost as the first concerns. A toolchain turns `.beak` source into ordinary source code in other languages. The first planned targets are Go, Python and C#, and more may follow, possibly from contributors.

Beak does not aim to replace those languages. It aims to replace how agents write them. The generated target code is what humans review, not the Beak source.

## Status

Early design. There is a spec ([spec.md](spec.md), v0.2), a formal grammar ([docs/grammar.md](docs/grammar.md)), a one-page cheat sheet ([docs/cheatsheet.md](docs/cheatsheet.md)), example programs ([examples/](examples/)) and the first part of the toolchain (milestones M1a, M1b, M2a, M2b, M3, M4 and M5): a lexer and parser in Go, the canonical formatter `beak fmt`, node ids in a committed sidecar (`beak show --ids`, `beak sync`), a first `beak edit` that changes code by node id, and `beak check`, which reports syntax errors, **name and type errors** (generics, refinement types, match exhaustiveness; [docs/types.md](docs/types.md)) and **effect and contract errors** (undeclared or unused effects, module `needs` caps, impure or always-false contracts, task and channel rules; [docs/effects.md](docs/effects.md)) with suggested fixes. `beak show --effects` prints what each function and module may touch. Every error code is in [docs/errors.md](docs/errors.md). The reference interpreter runs examples and specs: `beak test` (fakes for every effect, a deterministic task scheduler, spec generators with shrinking; [docs/semantics.md](docs/semantics.md)) and `beak run` to call one function, checked against a conformance suite of 80 programs ([docs/conformance.md](docs/conformance.md)) that every emitter must also pass. The first code generator, for **Python**, is done (M4): `beak build` lowers checked code to a target-neutral IR ([docs/ir.md](docs/ir.md)) and emits idiomatic Python 3.10+ with a self-contained runtime library into `dist/python/` ([docs/python-target.md](docs/python-target.md)): real effects through one installed context (deterministic fakes in tests), tasks and channels on a port of the interpreter's scheduler, traps that name the Beak line, and a unittest test for every example and spec. It passes the whole conformance suite. The **Go** generator is done too (M5): typed, idiomatic Go 1.22+ (structs, interfaces, generics) with a standard-library-only runtime package in `dist/go/` ([docs/go-target.md](docs/go-target.md)), the same effects and scheduler, a `go test` test for every example and spec, and the whole conformance suite passing. C# follows. Each spec section says whether it is decided, proposed or open.

## Build and try it

Needs Go 1.26 or later; the toolchain uses the standard library only.

```
go build -o bin/beak ./cmd/beak        # bin/beak.exe on Windows
bin/beak check examples/*.beak         # 0 errors, exit code 0
bin/beak check --json examples         # diagnostics as JSON lines (a directory is searched)
bin/beak check --dump-ast examples/plan.beak
bin/beak check --dump-types examples/retry.beak   # inferred types and runtime refinement checks
bin/beak show --effects examples/ingest.beak      # each function's effects, the module's inferred effects
bin/beak test examples                 # run every example and spec on the reference interpreter
bin/beak run examples/retry.beak backoff "Policy{max_attempts:3,base_ms:100,cap_ms:1000}" 3
bin/beak build examples --target python    # check, test, then write dist/python/ (package, beak_rt.py, tests/)
bin/beak test examples --target python     # run the generated unittest tests with Python 3.10+
bin/beak build examples --target go        # write dist/go/ (go.mod, a package per module, beakrt/, go tests)
bin/beak test examples --target go         # run the generated go tests (Go 1.22+)
bin/beak build examples --check            # exit 1 when the committed dist/ is stale (for CI)
bin/beak build --dump-ir examples/plan.beak   # the target-neutral IR as text
bin/beak conformance --target python       # run the conformance suite on generated Python (needs Python 3.10+)
bin/beak conformance --target go           # the same on generated Go
bin/beak explain E107                  # what an error code means, with an example
bin/beak help                          # commands and help topics; beak help cheatsheet
```

`beak build` reads the targets from `beak.toml` (`targets = ["python"]` under `[project]`) or
takes `--target` (`python`, `go` or `all`); `csharp` is recognized but not implemented yet (exit 2).
Generated Python and Go run with the standard library only:

```
cd dist/python
python -m unittest discover -s tests       # every example and spec of the committed build
python -m examples                         # one result line per example and spec
python -m examples retry backoff '{"max_attempts":3,"base_ms":100,"cap_ms":1000}' 3   # real effects

cd dist/go
go test ./...                              # every example and spec as a go test
go run .                                   # one result line per example and spec
go run . retry backoff '{"max_attempts":3,"base_ms":100,"cap_ms":1000}' 3            # real effects
```

`[build] contracts = false` in `beak.toml` leaves `req`, `ens` and refinement checks out of the
generated code (D10); overflow and division traps stay.

`beak check` with no paths checks `src/`. Exit codes: 0 no errors, 1 errors, 2 usage error,
4 a file cannot be read, 5 internal error. A diagnostic looks like this:

```
E106 src/plan.beak:6:12 comparisons do not chain; join them with 'and'
{"code":"E106","file":"src/plan.beak","at":"6:12","msg":"comparisons do not chain; join them with 'and'","got":"<"}
```

In a project with an id sidecar, type errors point at node ids and carry fixes that `beak edit`
applies as they are:

```
{"code":"E211","file":"src/steps.beak","at":"#i","msg":"match is not exhaustive: no arm for Packed, Shipped","expected":"Packed | Shipped","fix":[{"op":"insert_after","id":"j","text":"Packed->()\nShipped->()"}],"sum":"316020dd"}
```

Effects are part of the signature. A function that reads the database without declaring it gets
`E301`, and its fix rewrites the signature (send `sum` and `fix` to `beak edit` as a batch; the
file then checks clean):

```
{"code":"E301","file":"src/stock.beak","at":"#5","msg":"effect db.read used but not declared: db.has has it; add it to the signature of on_hand","expected":"!{db.read}","got":"pure","fix":[{"op":"replace","id":"3","text":"fn on_hand(sku:Str)->Result<Bool,Str>!{db.read}\n  intent \"Is the item stocked\"\n  db.has(\"items\",sku)"}],"sum":"0ec8141b"}
```

### Format, ids and edits

```
bin/beak fmt examples --check          # lists files that are not canonical (none)
bin/beak fmt src                       # rewrite in canonical form, re-attach ids
bin/beak show src/plan.beak            # the canonical text
bin/beak show --ids src/plan.beak      # the edit view: ids inline, checksum on the first line
bin/beak show src/plan.beak --node 9   # one node and its children
bin/beak sync src                      # after editing the text by hand: re-attach ids, report
bin/beak edit < batch.json             # replace / insert / delete nodes by id
```

The canonical format is in [docs/format.md](docs/format.md): 2-space indentation, no optional
spaces, long pipelines one stage per line. Ids, the `.beak/ids/` sidecar and how `beak sync`
re-attaches ids after a text edit are in [docs/ids.md](docs/ids.md); the edit batch format is in
[docs/edit-protocol.md](docs/edit-protocol.md). Ids, `sync`, `show --ids` and `edit` work for files
in a project (a `beak.toml` at or above them). An excerpt of the edit view:

```
-- src/ingest.beak sum 10ee14af
module ingest #1
  intent "Accept sensor readings as JSON, store each key once, refuse readings from the future" #2
  needs db,clock #3

type Reading #4
  key:Str{len 1..64} #5
```

Tests: `go test ./...`. Architecture and how to add an error code: [docs/architecture.md](docs/architecture.md).

## Repository layout

| Path | What it is |
| --- | --- |
| `spec.md` | The language and toolchain spec (v0.2) |
| `docs/grammar.md` | Formal grammar (EBNF) of the syntax |
| `docs/cheatsheet.md` | The one-page sheet that teaches Beak to an agent |
| `docs/decisions.md` | Approved design decisions and why |
| `docs/experiments/` | The syntax experiment and a temporary grammar checker |
| `examples/` | Complete example programs (they check, pass `beak test` and build to `dist/python/examples/` and `dist/go/`) |
| `cmd/beak/` | The `beak` command |
| `internal/` | Toolchain packages: `lexer`, `parser`, `ast`, `diag`, `help`, `format`, `ids`, `edit`, `types`, `interp`, `ir`, `emit` (with `emit/python`), `conform` |
| `testdata/` | Golden tests for the lexer, parser, formatter, type checker and IR; the conformance suite |
| `docs/types.md` | The typing rules, inference, refinement checks and the prelude |
| `docs/format.md`, `docs/ids.md`, `docs/edit-protocol.md` | The canonical format, node ids and the sidecar, edits by id |
| `dist/` | Generated builds, committed: `dist/python/` is the Python build of `examples/` (package, runtime, `tests/`, README, pyproject), `dist/go/` the Go build (module, packages with go tests, `beakrt/`, `main.go`) |
| `CLAUDE.md` | Rules for AI agents working on this repo |
| `LICENSE`, `NOTICE` | Apache-2.0 |

Planned, not created yet: `tests/`.

## How it is meant to be used

A Beak project is meant to look like this (`beak.toml`, `src/` and `.beak/ids/` work today; `beak new` and `dist/` are planned):

```
beak.toml        project name, version, targets
src/*.beak       the program
dist/            generated code per target (go, python, csharp), committed
.beak/ids/       node-id sidecar, committed (.beak/cache/ is not)
```

You edit `src/`; the toolchain generates `dist/`; reviewers read the generated code in `dist/`.

## License

Apache License 2.0, see [LICENSE](LICENSE) and [NOTICE](NOTICE).

## Following along

Watch this repository and read `spec.md`, which is the source of truth for where the design stands. Open questions are listed at the end of the spec. The project is developed with AI agents, using Corvid as the working environment.
