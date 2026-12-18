# CLAUDE.md: rules for agents working on Beak

Beak is an agent-first language whose toolchain compiles `.beak` to Go, Python and C#. See `spec.md` (v0.2). Status: M1a to M5 done (lexer, parser, AST, `beak fmt`, the id sidecar with `beak show --ids` and `beak sync`, a first `beak edit`, `beak check` with names, types, effects and contracts, the reference interpreter with `beak test` and `beak run`, the IR and the complete Python emitter (effects, tasks, generated tests) with `beak build`, `beak test --target python` and `beak conformance`, and the Go emitter with `--target go`; `docs/types.md`, `docs/effects.md`, `docs/semantics.md`, `docs/ir.md`, `docs/python-target.md`, `docs/go-target.md`); M6 (C# emitter) is next; see `docs/architecture.md`.

## Public-repo rule (most important)

This repo is PUBLIC. Nothing in it may be derived from the project owner's job or any employer, customer or vendor:

- no real code, schemas, table/column names, internal system names;
- no real hostnames, IPs, GUIDs/UUIDs, phone numbers, account or transaction ids;
- no customer, vendor, carrier or employer names;
- no step-by-step copies or close paraphrases of real tasks.

Benchmark tasks, examples and tests are generic and synthetic: invented names (orders, shipments, sensor readings) and made-up data. Ask on the board before adding any real-world dataset. If unsure whether something is job-derived, leave it out and ask.

Mentioning Corvid (the public dashboard this is built with) is fine.

## Project facts

- License: Apache-2.0 (`LICENSE`, `NOTICE`). Do not add code under another license.
- The toolchain is written in Go 1.26 (`go.mod`, module `github.com/jhalek90/beak`), standard library only: no third-party modules.
- Layout: `spec.md`; `docs/` (`grammar.md`, `format.md`, `ids.md`, `edit-protocol.md`, `types.md`, `effects.md`, `semantics.md`, `conformance.md`, `ir.md`, `emitters.md`, `python-target.md`, `go-target.md`, `errors.md`, `cheatsheet.md`, `decisions.md`, `experiments/`); `examples/` (reference programs in the final syntax); `cmd/beak/` (the CLI); `internal/` (`lexer`, `parser`, `ast`, `diag`, `help`, `format`, `ids`, `edit`, `types`, `interp`, `ir`, `emit`, `emit/python`, `emit/golang`, `conform`, `version`); `testdata/` (lexer, parser, formatter, type-checker and IR goldens; `conformance/`, the runtime suite); `dist/` (generated per target, COMMITTED, never hand-edited; `dist/python/` and `dist/go/` are the builds of `examples/`); `tests/`. In Beak projects: `beak.toml`, `src/*.beak`, `.beak/ids/` (id sidecar, COMMITTED) and `.beak/cache/` (ignored).

## Language conventions

- Source files use the `.beak` extension; one module per file, module name = file name.
- Syntax A (indentation + English keywords) in the canonical tight format: 2-space indent, one statement per line, no optional spaces (`f(a+1,x:Int)`), 3+ stage pipelines one `|>` per line at +2. Write every `.beak` file in that form and run `beak fmt` on it (`beak fmt --check examples` must list nothing); `docs/format.md` has the exact rules.
- Never hand-edit `.beak/ids/` sidecars: `beak sync`, `beak fmt` and `beak edit` write them (`docs/ids.md`). After editing a `.beak` file in a project by hand, run `beak sync` and commit the sidecar with it.
- No ids in `.beak` text (they live in `.beak/ids/`); no comments except one-line `--` agent notes and `intent "..."` strings.
- Approved decisions are D1-D11 in `docs/decisions.md`. Never change one silently: add an open item to `spec.md` section 19 and ask the owner on the board.
- Keep the cheat sheet (`docs/cheatsheet.md`) under about 1.2k tokens and in step with the grammar.

## Commit hygiene

- Small commits, one concern each, clear messages.
- No secrets, tokens, `.env` files or personal data. Do not push; the owner pushes.

## Pre-commit self-check

Run over the staged changes (`git diff --cached`) before every commit and fix or justify any hit:

1. IPv4 addresses: `git diff --cached | grep -nE '\b([0-9]{1,3}\.){3}[0-9]{1,3}\b'`
2. GUID/UUID-like strings: `git diff --cached | grep -niE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}'`
3. Digit runs of 10 or more: `git diff --cached | grep -nE '[0-9]{10,}'`
4. Banned words (job-derived categories; extend this list when told new names): telecom, carrier, vendor, SIP, CDR, trunk, SingleStore, Lambda, customer or employer names, any real company or internal system name. Also check hostnames and emails.
5. No real-world datasets or copied real code.

Legitimate hits (for example this list, or the word "vendor" in a rule) are fine only when they are clearly not data.

## Project notes

- Syntax experiment results are in `docs/experiments/syntax/REPORT.md` (style A was then chosen, D4). Experiment tools: `docs/experiments/syntax/tools/README.md`. Token counts use tiktoken 0.14 `o200k_base` as an offline proxy, installed in a venv outside the repo (`<venv-python> docs/experiments/syntax/tools/count_tokens.py FILE...` counts single files); never commit a venv or `go.mod` there. The system Python's tiktoken may be too old for `o200k_base`.
- `docs/experiments/grammar-check/check_grammar.py` was a throwaway Python checker for the grammar; the Go parser (`beak check`, M1a) replaces it. It may stay as history but need not pass; the Go toolchain never depends on Python.
- The word "lambda" in grammar docs is the language construct and is a legitimate hit of the banned-word scan.
- Go checks: `go build ./... && go vet ./... && go test ./...`, and `gofmt -l cmd internal` must print nothing. `go test ./...` also runs the experiment's baseline Go packages under `docs/experiments/` (they pass; leave them). On a Windows CRLF checkout (`core.autocrlf`) `gofmt -l` lists every file; check LF copies instead: `for f in $(find cmd internal -name '*.go'); do tr -d '\r' < $f | gofmt -l; done` must print nothing.
- Golden files: after an intended change to token dumps, AST dumps, syntax diagnostics or the format, run `go test ./internal/lexer ./internal/parser ./internal/format -update` and review the diff in `testdata/`. Every file in `examples/` must parse with zero errors (`TestExamplesParse`) and be canonical (`TestExamplesCanonical`). A new AST field that holds a position or a layout choice must be skipped in `ast.Equal` (`internal/ast/equal.go`), or the formatter round-trip tests fail.
- Fuzz: `go test ./internal/parser -run '^$' -fuzz FuzzParse -fuzztime 60s` (likewise `./internal/format` `FuzzFormat`, `./internal/ids` `FuzzSync`); a failing input lands in the package's `testdata/fuzz/` and is committed with the fix. Bench: `go test ./internal/parser ./internal/format -run '^$' -bench . -benchmem`.
- Sidecars and `beak sync`/`show --ids`/`edit` need a `beak.toml` at or above the file; `examples/` has none, so it has no sidecars. To try ids on the examples, copy them into a temporary project (a dir with `beak.toml` and `src/`).
- `internal/help/topics/cheatsheet.md` is a copy of `docs/cheatsheet.md` (Go embed cannot reach `docs/`); copy it over when the cheat sheet changes (`TestCheatsheetInSync` fails otherwise).
- New E-codes go in `internal/diag/codes_eNxx.go` (one file per range) and in `spec.md` section 13; see `docs/architecture.md`. Warnings share the number space with errors (W221 follows E220), and every code needs an explanation with a wrong and a right example (`TestCodes`).
- Type checker goldens: `go test ./internal/types -update` rewrites `testdata/types/` (invalid programs to JSON diagnostics, valid programs and examples to `--dump-types` output); review the diff. Test programs there must be canonical. Every example must type-check with no diagnostics (`TestExamplesTypeCheck`). Fuzz with `go test ./internal/types -run '^$' -fuzz FuzzCheck -fuzztime 60s`.
- The prelude's signatures are one table, `internal/types/prelude.txt` (Beak declaration syntax, parsed once); change prelude functions there and in `docs/types.md` section 7. Prelude type parameters named `N` and `O` are the number and ordered constraints.
- Names experiment (`docs/experiments/names/REPORT.md`): Beak's type, keyword and prelude names are already 1 token (o200k/cl100k), so shortening (`Tcn`, `Fl`) saves nothing; only `Str` (2 tokens in `:Str`) beats its longer form `String`. Re-measure with `docs/experiments/names/tools/measure_names.py` before renaming for tokens.
- `docs/errors.md` is generated from the code table in `internal/diag`: after adding or changing a code's `Info`, run `go test ./internal/diag -update` (`TestErrorsDoc` fails otherwise).
- Effects are recorded during type checking (`useEff` in `internal/types`), not in a separate pass: a new construct that calls something or touches a channel must call `useEff`, or its effects go unchecked. `docs/effects.md` has the effect table; `TestEffectTableInSync` ties it to `prelude.txt`. `diag.Phase` decides a code's report group (types, effects, contracts, examples/specs).
- Runtime semantics live in `docs/semantics.md` and, executable, in `testdata/conformance/` (each program checks clean and is canonical; `manifest.txt` holds every example's and spec's expected outcome). After an intended runtime change run `go test ./internal/interp -run Conformance -update` and review the manifest diff; emitters (M4+) must pass the same files (`docs/conformance.md`).
- The interpreter (`internal/interp`) runs the checked AST with `types.Info` (types, `Checks`, `Generators`); it reaches checker data only through `internal/types/export.go`. A new prelude function needs a case in `internal/interp/builtins.go` as well as `prelude.txt`. Fuzz: `go test ./internal/interp -run '^$' -fuzz FuzzRun -fuzztime 60s`; bench: `go test ./internal/interp -run '^$' -bench .` (`BenchmarkExamples` tests/s, `BenchmarkLoop` steps/s).
- D11: `+` joins `Str` (and lists) but never converts (`Str+Int` is E202); a literal regex outside the portable dialect is `E223` (`types.ReDialectOK`, shared with the interpreter's runtime rule).
- Task code runs on goroutines that hand over control explicitly; an interpreter is single-run and not safe for concurrent use. `lower`/`upper`/`trim` are ASCII-only and regexes use the portable dialect (`docs/semantics.md` section 9) so every target agrees.
- The IR (`internal/ir`, `docs/ir.md`) is the only input of emitters; they never read the AST or `types.Info`. After an intended lowering change run `go test ./internal/ir -update` and review `testdata/ir/`. Fuzz: `go test ./internal/ir -run '^$' -fuzz FuzzLower -fuzztime 60s`.
- `dist/python/` is the golden output of the Python emitter for `examples/`: after an emitter or runtime change run `go test ./internal/emit/python -update` (needs no Python) and review the diff; `beak build examples --check --out dist` must say up to date. The runtime source is `internal/emit/python/runtime/beak_rt.py` (embedded and copied to `dist/python/beak_rt.py`); never edit the copy in `dist/`. Its tests: `python -m unittest test_beak_rt` in that directory.
- Python runs (`beak conformance`, the emitter's conformance and compile tests) find the interpreter as `BEAK_PYTHON`, `python3`, `python` or `py -3` and skip without Python 3.10+; on the owner's Windows machine that finds `python` (3.10.9); `BEAK_PYTHON="py -3.13"` tests the newest one. Python is never a dependency of the Go toolchain.
- Python target (M4b): effects go through one installed context (`rt.install`, fakes per test run), never a parameter; tasks are threads with an explicit hand-over porting `interp/sched.go` (keep the two in step); spec cases are drawn by the interpreter at build time and embedded as JSON (`conform.SpecInputs`, `emit.Config.Specs`), so a generator change shows up in `dist/python/` too; targets do not shrink, so conformance compares spec lines as `pass`/`E603 CAUSE`. `dist/python/tests/` and `*.beakmap` are generated like the package (never hand-edit).
- Every emitter installs a `given` fake under `Let.Fake` (the effect), never the local's possibly renamed `Name`; a new emitter (C#, M6) follows `docs/emitters.md` and can copy the Go target's choices where the language allows (`docs/go-target.md`).
- Bump `internal/version.Beak` with every milestone; it is written into every generated file header, so `go test ./internal/emit/python -update` and `go test ./internal/emit/golang -update` must follow.
- Go target (M5, `docs/go-target.md`): `dist/go/` is the golden build of `examples/` (`go test ./internal/emit/golang -update`, review the diff; `beak build examples --check --out dist` covers both targets). The runtime source is `internal/emit/golang/runtime/beakrt/` (a package of this module too, so `go test ./...` tests it; embedded without its `_test.go` files and copied to `dist/go/beakrt/`); never edit the copy in `dist/`. `dist/go` has its own `go.mod`, so the beak module's `go test ./...` skips it. Generated code is typed Go and goes through `go/format` in the emitter; an Int literal must be `int64(n)` wherever Go would infer `int` (`expr` vs `ctx` in `expr.go`). The emitter's Go-toolchain tests skip without `go` (`BEAK_GO` overrides).
