# Beak

Beak is an agent-first programming language: it is designed for LLM agents to write simple and complex software quickly, with clarity to an agent and token cost as the first concerns. A toolchain turns `.beak` source into ordinary source code in other languages. The first planned targets are Go, Python and C#, and more may follow, possibly from contributors.

Beak does not aim to replace those languages. It aims to replace how agents write them. The generated target code is what humans review, not the Beak source.

## Status

Early design. There is a spec ([spec.md](spec.md), v0.2), a formal grammar ([docs/grammar.md](docs/grammar.md)), a one-page cheat sheet ([docs/cheatsheet.md](docs/cheatsheet.md)) and example programs ([examples/](examples/)), and nothing else yet: **no compiler, no toolchain, no working features.** Each spec section says whether it is decided, proposed or open.

## Repository layout

| Path | What it is |
| --- | --- |
| `spec.md` | The language and toolchain spec (v0.2) |
| `docs/grammar.md` | Formal grammar (EBNF) of the syntax |
| `docs/cheatsheet.md` | The one-page sheet that teaches Beak to an agent |
| `docs/decisions.md` | Approved design decisions and why |
| `docs/experiments/` | The syntax experiment and a temporary grammar checker |
| `examples/` | Complete example programs (not compiled: there is no compiler yet) |
| `dist/` | Generated builds, committed (empty for now) |
| `CLAUDE.md` | Rules for AI agents working on this repo |
| `LICENSE`, `NOTICE` | Apache-2.0 |

Planned, not created yet: `cmd/beak/` and `internal/` for the toolchain (written in Go), and `tests/`.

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
