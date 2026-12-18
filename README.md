# Beak

Beak is an agent-first programming language: it is designed for LLM agents to write simple and complex software quickly, with clarity to an agent and token cost as the first concerns. A toolchain turns `.beak` source into ordinary source code in other languages. The first planned targets are Go, Python and C#, and more may follow, possibly from contributors.

Beak does not aim to replace those languages. It aims to replace how agents write them. The generated target code is what humans review, not the Beak source.

## Status

Early design. There is a spec ([spec.md](spec.md), v0.2), a formal grammar ([docs/grammar.md](docs/grammar.md)), a one-page cheat sheet ([docs/cheatsheet.md](docs/cheatsheet.md)), example programs ([examples/](examples/)) and the first part of the toolchain (milestone M1a): a lexer and parser in Go with `beak check`, which reports **syntax errors only**. There is no type checker, interpreter or code generator yet. Each spec section says whether it is decided, proposed or open.

## Build and try it

Needs Go 1.26 or later; the toolchain uses the standard library only.

```
go build -o bin/beak ./cmd/beak        # bin/beak.exe on Windows
bin/beak check examples/*.beak         # 0 errors, exit code 0
bin/beak check --json examples         # diagnostics as JSON lines (a directory is searched)
bin/beak check --dump-ast examples/plan.beak
bin/beak explain E107                  # what an error code means, with an example
bin/beak help                          # commands and help topics; beak help cheatsheet
```

`beak check` with no paths checks `src/`. Exit codes: 0 no errors, 1 errors, 2 usage error,
4 a file cannot be read, 5 internal error. A diagnostic looks like this:

```
E106 src/plan.beak:6:12 comparisons do not chain; join them with 'and'
{"code":"E106","file":"src/plan.beak","at":"6:12","msg":"comparisons do not chain; join them with 'and'","got":"<"}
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
| `examples/` | Complete example programs (they parse; nothing compiles them yet) |
| `cmd/beak/` | The `beak` command |
| `internal/` | Toolchain packages: `lexer`, `parser`, `ast`, `diag`, `help` |
| `testdata/` | Golden tests for the lexer and parser |
| `dist/` | Generated builds, committed (empty for now) |
| `CLAUDE.md` | Rules for AI agents working on this repo |
| `LICENSE`, `NOTICE` | Apache-2.0 |

Planned, not created yet: `tests/`.

## How it is meant to be used

A Beak project is meant to look like this (planned, not implemented):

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
