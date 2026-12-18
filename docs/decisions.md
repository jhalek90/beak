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

## D10 Answers to the v0.2 open items (2026-12-17)

The owner accepted the proposed answers to all twelve open items of the first `spec.md` v0.2 draft:

1. A function waits for every task it spawned before it returns (structured concurrency). `select`
   is in v1 with `recv` arms only, the first ready arm in source order wins, plus `else`; no send arms,
   no timeouts.
2. Contract and refinement checks stay on in generated code by default (`contracts=false` in
   `beak.toml` strips them). An example cannot expect a trap in v1.
3. A value flowing into a refined type gets an inserted runtime check that traps; a literal that
   violates it is a compile error. Prelude parsers return `Err` instead of trapping.
4. No explicit type arguments in expressions; a typed `let` gives the type.
5. `Dec`: at most 28 significant digits, no `/`, `div(a,b,places)` rounds half to even. `Float`
   text: shortest round-trip, exponent form at 1e21 and above or below 1e-6. `Str`: no
   normalization, no `s[i]` operator (`at(s,i)` by code point).
6. Tables (`Type[f1,f2]` plus one row per line) in `given` and `expect` lines only. A guess test on
   them is still recommended before v1 is frozen.
7. In `ens` on a `Result`/`Opt` return, `result` is the `Ok`/`Some` value; the contract holds
   trivially on `Err`/`None`.
8. Format: a pipeline breaks one stage per line at 3+ stages; payload enums one case per line,
   payload-free enums on one line; no line-width limit; a space between a closing `>` and `=`.
9. `beak merge BASE OURS THEIRS` is added as a command (git merge driver), for M7.
10. Effects: the fixed v1 set `fs db http clock random env log task` with `.read`/`.write` children;
    blocking effects (`task http db fs`) make functions async in Python and C#; no effect
    polymorphism for user higher-order functions.
11. `intent` is required on every function whose name does not start with `_` (the open item asked
    "every function or only non-private ones"; the narrower rule was chosen so private helpers stay
    cheap).
12. Target errors map back through ids kept in the IR and a `beak.map` source map per target; the
    LLM-assisted pass is optional, pinned, and can never change behavior. Still open: `dist/`
    scaffolding, versioning promises, a DCO for emitters.

Why: each answer was the one `spec.md` already used as its working rule; accepting them lets M1
start on a fixed grammar.

## How v0.2 applied them (2026-12-17)

Task #1418 wrote these into `spec.md` v0.2 and `docs/grammar.md`. Where a decision needed more
detail, the detail is marked *proposed* there and the questions are in `spec.md` section 19 (for
example the table syntax, the pipeline break threshold and structured concurrency). None of D1 to D9
was changed. D10 then recorded the owner's answers to those questions.

## D11 Open items 21-51 resolved (2026-12-18)

The owner accepted the implemented behavior for all open items 21 to 51 of `spec.md` section 19
("go with the recommendations unless they are really important"), with these specifics:

1. Item 21 changed: `+` on `Str` is allowed and concatenates, since models write `"a"+b` all the
   time and refusing it costs retries. Still no implicit conversions: `Str+Int` is `E202` with a
   hint to use interpolation or `str(x)`. `+` on `List` stays concatenation.
2. Items 22-30: kept (same-block redefinition `E207`, nested shadowing without a warning, `?` in a
   lambda, example or spec is `E212`; item 27 has no `todo` placeholder in v1).
3. Items 31-38 and 40: kept (a lambda's effects count where it is written; the `E301` fix never
   widens `needs`).
4. Item 39: kept for v1; `env`, `log`, `http` and `task` have no fake constructor. A small prelude
   addition (`env_of(Map)`, an `http` fake with canned responses) joins the Later list.
5. Item 41: no separate IR yet; it is designed with the M4 emitter.
6. Items 42 and 45-51: kept (47: specs run under schedule 0 only, `E606` applies to examples).
7. Item 43: `lower`, `upper` and `trim` stay ASCII-only in v1, because Unicode case mapping differs
   across Go, Python and C#; Unicode versions can come later as explicit functions.
8. Item 44 changed: a regex that is a string literal and is outside the portable dialect (or does
   not compile) is the check error `E223`; computed patterns keep the runtime rule.
9. Name experiment (#1424): `Str`, `Chan`, `Float` and the rest keep their names (the best saving
   was under 1.3%); revisit `Str` -> `String` only if a real-tokenizer measurement shows a bigger gain.

Why: each answer was the behavior already built and working, and the two changes remove a
guessing trap (`+` on text) and a silent failure (a pattern that never matches).
