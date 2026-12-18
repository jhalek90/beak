# Decisions log

Approved design decisions, newest last. Each entry has the date, what was decided and a short reason.
The normative text is in [spec.md](../spec.md) and [grammar.md](grammar.md). Do not change a decision
silently: propose a change as an open item in `spec.md` section 19 and ask the owner.

Earlier decisions (before D1): `.beak` source is the source of truth; `dist/` is committed; license
Apache-2.0; the toolchain is written in Go; no job-derived content in this public repo.

## D1 Concurrency (2026-12-17)

One small model: lightweight tasks that communicate over typed channels, with no shared mutable
state. Effects mark which functions may block. Lowering: goroutines (Go), async tasks (Python),
`Task` plus channels (C#). Anything that does not map cleanly to all three stays out of v1.

Why: it is the smallest model the three first targets share, and it needs no locks or shared memory
rules, which are hard for agents to get right.

## D2 Node ids (2026-12-17; amended by D5)

Ids are assigned once at creation, never reused, and not derived from content, so they survive
edits. A file checksum makes stale edits fail; an edit naming a missing id fails with a structured
error. Different ids merge cleanly; edits to the same node conflict explicitly. (The original format,
4 random base-36 characters inline, was replaced by D5.)

Why: agents edit by small operations on stable ids instead of rewriting files (P5), and two agents
must be able to work on one file without silent overwrites.

## D3 Numbers and strings (2026-12-17)

`Int` is 64-bit signed and overflow is an error, not a wrap; `Big` is arbitrary precision; `Float` is
IEEE-754 double with a fixed formatting rule; `Dec` is a decimal type; `Str` is UTF-8 indexed by code
point; no implicit conversions; maps iterate in sorted key order. Edge cases (`Dec` rounding, the
`Float` formatting algorithm, `Str` normalization) were left to specify.

Why: every target must give the same answer for the same program; silent wraps, culture-dependent
string order and random map order are classic cross-language differences.

## D4 Syntax style A (2026-12-17)

Indentation-based blocks with English keywords are the base syntax.

Why: the syntax experiment ([experiments/syntax/REPORT.md](experiments/syntax/REPORT.md)) found A
27% cheaper than Go with tests and 6% cheaper than Python, with the smallest cheat sheet, and its
guess test passed with no parse errors. The terse style D was 12% cheaper but most of that was
spacing, and its sigils were ambiguous.

## D5 Ids live in a sidecar (2026-12-17; amends D2)

The canonical text has no ids. They live in a committed sidecar (`.beak/ids`) and appear inline only
in an edit view (`beak show --ids`). They are short per-file sequential base-36 ids, never reused
(the counter is in the sidecar). Every edit carries the file checksum; a stale or unknown id is
rejected. Merges as in D2. After direct text edits, `beak fmt`/`beak sync` re-attach ids by
structure and report what they could not match.

Why: inline 4-character ids cost about 21% more tokens on every read; sequential ids cost 13% and a
sidecar costs nothing for an agent that is only reading.

## D6 Canonical tight format (2026-12-17)

One deterministic formatter: no optional spaces, one statement per line, 2-space indentation, a
pipeline continues on the next line with `|>` at +2, long enums one case per line with a leading `|`,
and in the edit view an id goes on the first line of a node only.

Why: the tight form is about 6% cheaper, and humans review `dist/`, not `.beak`. One form means two
spellings of the same program never exist (P2).

## D7 Comments (2026-12-17)

No prose, block or doc comments. `intent "..."` strings describe modules and functions. Free notes
exist only as one-line agent notes starting with `--`, attached to the next node and kept by the
formatter.

Why: the owner sees little need for human-style comments in `.beak`, but short notes help agents;
`--` is cheap and does not clash with anything (`#` was the experiment's id marker).

## D8 Effects and contracts (2026-12-17)

Effects on the signature line `!{...}` are the source of truth. A module's `needs` is optional: when
present it caps the functions' effects, otherwise it is inferred and shown. `req` and `ens` are
reserved words. Contracts may call only pure functions.

Why: one place to read a function's effects; no duplicated lists that drift; the experiment found
`req` clashing with a natural parameter name; effectful contracts would make checks change behavior.

## D9 Literals (2026-12-17)

Raw strings `r"..."` and `r"""..."""`; interpolation `{x}` with `{{` and `}}`; `.name` gives an enum
case's text; numbers `1_000`, `0x1F`, `1.5`, `1e3`, `12.50d` (Dec), `123n` (Big). On a `Map`, `filter`
and `map` return a `Map` (`map` maps the values); `keys`, `values` and `entries` give lists. Examples
may use compact positional record tables (to be validated).

Why: escaped JSON and regexes cost tokens; every guess-test agent asked what `filter` on a map
returns; example data was 37% of the experiment's tokens.

## How v0.2 applied them (2026-12-17)

Task #1418 wrote these into `spec.md` v0.2 and `docs/grammar.md`. Where a decision needed more
detail, the detail is marked *proposed* there and the questions are in `spec.md` section 19 (for
example the table syntax, the pipeline break threshold and structured concurrency). None of D1 to D9
was changed.
