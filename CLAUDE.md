# CLAUDE.md: rules for agents working on Beak

Beak is an agent-first language whose toolchain compiles `.beak` to Go, Python and C#. See `spec.md` (v0.2). Status: M1a done (lexer, parser, AST, `beak check` for syntax only); see `docs/architecture.md`.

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
- Layout: `spec.md`; `docs/` (`grammar.md`, `cheatsheet.md`, `decisions.md`, `experiments/`); `examples/` (reference programs in the final syntax); `cmd/beak/` (the CLI); `internal/` (`lexer`, `parser`, `ast`, `diag`, `help`); `testdata/` (lexer and parser goldens); `dist/` (generated per target, COMMITTED, never hand-edited); `tests/`. In Beak projects: `beak.toml`, `src/*.beak`, `.beak/ids/` (id sidecar, COMMITTED) and `.beak/cache/` (ignored).

## Language conventions

- Source files use the `.beak` extension; one module per file, module name = file name.
- Syntax A (indentation + English keywords) in the canonical tight format: 2-space indent, one statement per line, no optional spaces (`f(a+1,x:Int)`), 3+ stage pipelines one `|>` per line at +2. Write every `.beak` file in that form; `docs/grammar.md` section 2.7 has the exact rules.
- No ids in `.beak` text (they live in `.beak/ids/`); no comments except one-line `--` agent notes and `intent "..."` strings.
- Approved decisions are D1-D10 in `docs/decisions.md`. Never change one silently: add an open item to `spec.md` section 19 and ask the owner on the board.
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
- Go checks: `go build ./... && go vet ./... && go test ./...`, and `gofmt -l cmd internal` must print nothing. `go test ./...` also runs the experiment's baseline Go packages under `docs/experiments/` (they pass; leave them). On a Windows CRLF checkout `gofmt -l .` lists those baseline files: check `cmd internal` only.
- Golden files: after an intended change to token dumps, AST dumps or syntax diagnostics, run `go test ./internal/lexer ./internal/parser -update` and review the diff in `testdata/`. Every file in `examples/` must parse with zero errors (`TestExamplesParse`).
- Fuzz: `go test ./internal/parser -run '^$' -fuzz FuzzParse -fuzztime 60s`; a failing input lands in `internal/parser/testdata/fuzz/` and is committed with the fix. Bench: `go test ./internal/parser -run '^$' -bench . -benchmem`.
- `internal/help/topics/cheatsheet.md` is a copy of `docs/cheatsheet.md` (Go embed cannot reach `docs/`); copy it over when the cheat sheet changes (`TestCheatsheetInSync` fails otherwise).
- New E-codes go in `internal/diag/codes_eNxx.go` (one file per range) and in `spec.md` section 13; see `docs/architecture.md`.
