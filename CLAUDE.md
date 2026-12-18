# CLAUDE.md: rules for agents working on Beak

Beak is an agent-first language whose toolchain compiles `.beak` to Go, Python and C#. See `spec.md` (v0.2). Status: spec and grammar, no toolchain code yet.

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
- The toolchain is written in Go (version pinned later).
- Layout: `spec.md`; `docs/` (`grammar.md`, `cheatsheet.md`, `decisions.md`, `experiments/`); `examples/` (reference programs in the final syntax); `cmd/beak/` (planned); `internal/` (planned); `dist/` (generated per target, COMMITTED, never hand-edited); `tests/`. In Beak projects: `beak.toml`, `src/*.beak`, `.beak/ids/` (id sidecar, COMMITTED) and `.beak/cache/` (ignored).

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
- `docs/experiments/grammar-check/check_grammar.py` is a TEMPORARY Python checker for `docs/grammar.md` (stdlib only): `python docs/experiments/grammar-check/check_grammar.py examples/*.beak`. Keep it passing when you change the grammar or examples until the Go parser (M1) replaces it.
- The word "lambda" in grammar docs is the language construct and is a legitimate hit of the banned-word scan.
