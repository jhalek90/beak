# Syntax experiment: token cost and guessability of five candidate styles

Status: experiment report for the owner's decision (spec section 16, "Syntax style"). It
recommends a style but decides nothing. Everything here is synthetic: invented programs, names
and data.

## Summary

- **Token cost** (o200k proxy, all four programs, no node ids): Go with its tests 2797, Python 2177,
  **A 2045**, B 2107, C 2194, **D 1801**, E 2901. Style A is 27% under Go and 6% under Python.
  D is the cheapest, 12% under A. E is the dearest, 42% over A.
- **Most of D's lead is formatting, not sigils.** Taking A, dropping its optional spaces, shortening
  its type names and removing `let` brings it to 1869, so A then trails D by only 3.8%.
- **Inline node ids are expensive**: about 4.4 tokens per 4-char base-36 id, which adds 21% to style A.
  Sequential per-file ids (`#12`) add 13%. A sidecar costs nothing in the source but about 550 tokens
  if an agent has to read it.
- **Guessability** (one fresh Sonnet agent per style, cheat sheet only): every style scored 5/5 on
  reading and found and fixed the seeded bug by node id. In writing, A, B and C passed with
  no parse errors, D used one construct its cheat sheet never defines, and E made 3 parse
  errors in 2 programs.
- **Recommendation: style A** (indentation with English keywords) as the base, plus three changes to
  test next: tighter canonical spacing, ids shown on demand rather than stored inline, and a cheaper
  form for example data. B is the close alternative. Details in section 5.


## 1. Method

**Programs.** There are four small generic programs, specified in [PROGRAMS.md](PROGRAMS.md):
(a) `order_events` groups events per order and gives a verdict, (b) `retry` is a retry-with-backoff
state machine, (c) `ingest` is a JSON ingest handler with idempotency by key (effects `http`,
`db.read`, `db.write`), and (d) `plan` diffs desired against current keys. Each exists as plain
idiomatic Go (with a `_test.go`) and plain Python (with test functions), and these baselines pass
their tests. Each also exists in each of the five candidate styles. Every version carries the same
two examples, and the Go and Python baselines carry one intent doc line per module and per
function, so the comparison is like for like.

**Styles.** All five styles have the same semantics: static types with refinements, enums,
`Opt`/`Result` instead of null and exceptions, effects in the signature, `req`/`ens` contracts,
example blocks, an intent string per module and function, and pipelines. Each has a one-page
cheat sheet. The sheets share the same prelude section word for word, so only the syntax differs.

| | style | blocks | keywords | folder |
|---|---|---|---|---|
| A | indentation + English keywords | indent | `fn type enum match req ens needs` | [A-indent](A-indent/) |
| B | braces + English keywords | `{ }` | same as A | [B-braces](B-braces/) |
| C | S-expressions | `( )` | heads: `(fn ...)`, `(let ...)` | [C-sexpr](C-sexpr/) |
| D | terse sigils | indent | `@ $ % & < > ~ ? * ?? ^ =:` | [D-terse](D-terse/) |
| E | one keyword-first statement per line, no nested punctuation | `end` | `let call new pipe case ...` | [E-lines](E-lines/) |

**Node ids.** Ids go on every definition header, statement, `req`/`ens` line, match arm and
example line, and the node set is the same in A to D. E needs more nodes because nested
expressions become extra `let` lines. The committed `.beak` files carry inline ids (`#k3a9`, four
base-36 characters). `tools/count_tokens.py` derives the variants: no ids, inline 4-char,
inline 3-char, inline sequential (`#12`), and a sidecar map (`id line`, one row per node).

**Tokenizer (proxy).** Claude's tokenizer is not available offline, and no API key or external
service was used. The counts use tiktoken 0.14.0 `o200k_base` (main numbers) and `cl100k_base`
(cross-check), installed in a throwaway virtual environment outside the repo. They are a proxy,
not Claude's counts; see section 6.

**Parse checks.** Each style has a structural checker in `tools/checkers/` (a real tokenizer,
plus delimiter, line-form, header-order and indentation rules, but no type checking). All 20
reference files pass their checker.

## 2. Token counts

Proxy tokenizer: tiktoken `o200k_base`. The `cl100k_base` totals agree with it to within 1% for
every row. Beak numbers are without ids. "vs Go" and "vs Python" are token ratios. Go counts
include the `_test.go` file. The full tables, with characters and per-program cl100k counts, are in
[results.md](results.md).

### Per program (o200k tokens / lines / tokens per line)

| version | order_events | retry | ingest | plan |
|---|---|---|---|---|
| Go + tests | 744 / 92 / 8.1 | 656 / 79 / 8.3 | 873 / 94 / 9.3 | 524 / 65 / 8.1 |
| Go, code only | 442 / 66 / 6.7 | 494 / 64 / 7.7 | 492 / 64 / 7.7 | 316 / 45 / 7.0 |
| Python + tests | 651 / 63 / 10.3 | 563 / 61 / 9.2 | 546 / 49 / 11.1 | 417 / 42 / 9.9 |
| A indent | 570 / 45 / 12.7 | 471 / 36 / 13.1 | 552 / 40 / 13.8 | 452 / 27 / 16.7 |
| B braces | 576 / 46 / 12.5 | 492 / 48 / 10.2 | 575 / 45 / 12.8 | 464 / 37 / 12.5 |
| C S-expr | 595 / 46 / 12.9 | 492 / 35 / 14.1 | 601 / 42 / 14.3 | 506 / 29 / 17.4 |
| D terse | 500 / 33 / 15.2 | 417 / 28 / 14.9 | 501 / 30 / 16.7 | 383 / 21 / 18.2 |
| E lines | 852 / 112 / 7.6 | 615 / 87 / 7.1 | 712 / 86 / 8.3 | 722 / 95 / 7.6 |

### All four programs

| version | tokens | chars | lines | tok/line | vs Go | vs Python |
|---|---:|---:|---:|---:|---:|---:|
| Go + tests | 2797 | 9247 | 330 | 8.5 | 1.00 | 1.28 |
| Python + tests | 2177 | 7787 | 215 | 10.1 | 0.78 | 1.00 |
| **A** indent | **2045** | 6485 | 148 | 13.8 | **0.73** | **0.94** |
| B braces | 2107 | 6688 | 176 | 12.0 | 0.75 | 0.97 |
| C S-expr | 2194 | 6925 | 152 | 14.4 | 0.78 | 1.01 |
| **D** terse | **1801** | 5275 | 112 | 16.1 | **0.64** | **0.83** |
| E lines | 2901 | 9667 | 380 | 7.6 | 1.04 | 1.33 |

Beak carries more than the baselines: refinement types, declared effects, contracts and an intent
string on every function. Python leaves most of that out, which is why Beak beats Python by only
6% (A) to 17% (D), while it beats Go by 27% to 36%. On `ingest`, Python is as short as A. On
`plan`, Python is shorter than A, B and C, because `collections.Counter` and the set union of
keys are very dense idioms.

### Node ids: inline versus sidecar (all four programs)

| style | nodes | no ids | inline 4-char | inline 3-char | inline seq `#12` | sidecar file | tokens per 4-char id |
|---|---:|---:|---:|---:|---:|---:|---:|
| A | 97 | 2045 | 2474 (+21%) | 2417 (+18%) | 2308 (+13%) | 554 | 4.4 |
| B | 97 | 2107 | 2557 (+21%) | 2500 (+19%) | 2391 (+13%) | 554 | 4.6 |
| C | 97 | 2194 | 2551 (+16%) | 2494 (+14%) | 2385 (+9%) | 554 | 3.7 |
| D | 97 | 1801 | 2242 (+24%) | 2185 (+21%) | 2076 (+15%) | 554 | 4.5 |
| E | 220 | 2901 | 3741 (+29%) | 3599 (+24%) | 3363 (+16%) | 1258 | 3.8 |

A random 4-char base-36 id is not one token: ` #k3a9` usually splits into 3 to 5 pieces. The sidecar
(`id line`, one row per node) adds no tokens to the source, but an agent that wants to edit by id
must see the ids somewhere, through the sidecar, a view command or inline. E needs 2.3 times as many
nodes as the others, because every temporary is a statement.

### Where D's savings come from

| variant (all four programs, o200k) | tokens | vs A |
|---|---:|---:|
| A as written | 2045 | 0 |
| A, tight spacing (no optional spaces around operators and after `,` `:`) | 1921 | -6.1% |
| A, short type names (`I S F B`, `[T]`) | 2037 | -0.4% |
| A, no `let`, `\|` instead of `\|>` | 2038 | -0.3% |
| A, all three | 1869 | -8.6% |
| D | 1801 | -11.9% |

In style A, the **example blocks are 37% of all tokens** (758 of 2045), mostly record literals with
field names, and the intent lines are about 9%. Choosing a cheaper form for example data would save more
than any choice between A and D.

### Cheat sheet size

| style | tokens o200k | lines |
|---|---:|---:|
| A | 1028 | 73 |
| B | 1072 | 79 |
| C | 1122 | 69 |
| D | 1129 | 57 |
| E | 1119 | 90 |

All are under the 1.5k budget. About 230 tokens of each are the shared prelude section. D needs
its table of sigils, so it ends up with the largest sheet despite the shortest programs.

## 3. Guessability test

**Setup.** One fresh Claude Sonnet agent per style, so five in all. Each read one file,
`guess/<style>/prompt.md` (2.8k to 3.5k tokens), and made no other tool calls. The prompt held only
the cheat sheet and three tasks:

1. Write two new programs that are not among the four: `stock`, with a pipeline, a refinement and an
   example, and `codes`, with an enum carrying a payload, a match, effects, `Result` with `?`, a `req`
   and an example with a fake db.
2. Read `retry` in that style, with its inline ids, and answer 5 questions: two evaluations, which
   effects a function declares, the node id of an arm, and what a contract means.
3. Fix a seeded bug in `plan`: the `not` that keeps only removed keys was dropped, so every current
   key gets a Delete. Answer as an edit, `replace #id with: ...`.

The answers are in `guess/<style>/answer.md`. The scores come from `tools/score_guess.py`
([guess/SCORES.md](guess/SCORES.md)), which runs the written programs through the style's checker and
applies the fix edit to the buggy file. I reviewed every answer by hand as well.

**Cost.** The five agents used about 45k tokens each, or about 226k in all. Most of that is the agents'
fixed system context; the prompts themselves are about 15k tokens altogether. The four forks that
translated the styles and wrote the checkers used about 90k to 135k each.

| style | W1 parses | W2 parses | read (5 Qs) | fix: right id, parses, restores the reference | first-try parse errors |
|---|---|---|---|---|---|
| A | yes | yes* | 5/5 | yes | 0 |
| B | yes | yes | 5/5 | yes | 0 |
| C | yes | yes | 5/5 | yes | 0 |
| D | yes | no** | 5/5 | yes | 0 hard, 1 undefined construct |
| E | no | no | 5/5 | yes | 3 |

\* The A checker first rejected `let value = match prio` with its arms on the next lines. The A cheat
sheet explicitly allows that form, so the fault was in the checker, which is now fixed. The agent's
code was right.
\** D's `v=??prio` with its arms on the next lines: the D cheat sheet never says how a match is
written as an expression, the D checker accepts it only inside brackets, and the agent guessed. By
hand review it is a reasonable reading, so I count it as a hole in the sheet, not a mistake.

**Mistakes and the features behind them**

- **E: flat expressions fight ordinary code.** All three of E's errors came from the "one
  operator, no nesting" rule: `expect got == list "B2"`, `expect got == Ok true` and
  `req not call starts_with code " "`. E's translator ran into the same rule, so contracts like
  `len(result) <= len(events)` needed helper functions. There was also one semantic slip:
  `do call db.insert ...` drops the error, because the agent was unsure whether `try` belongs there.
- **Every agent asked whether `filter` and `map` over a `Map` give back a `Map` or a `List`.** This is
  a gap in the prelude, not in the syntax, and it applies to every style.
- Other things the agents raised: whether `starts_with` and `memdb` exist, how a fake `db` reaches
  the code (implicitly or as a parameter), whether an example may hold several `expect` lines, how to
  sort a list of strings (D and E), and where the effects go relative to the intent in D's header.
- Reading and fixing did not separate the styles at all: all five got 5/5 and the right edit.
  Those two tasks were too easy to tell the styles apart.

**Limits.** There was one run per style, with one model (Sonnet), and the cheat sheets were written
by the same model family. Only writing separated the styles, and it mainly sets E apart from the
other four. A larger test would need several runs per style, at least one weaker model, and a
longer program to write.

## 4. Ambiguities and design problems found

| style | problem |
|---|---|
| all | The program `retry` has an `Event` case named `Ok`, which clashes with `Result`'s `Ok(x)`; only the argument tells them apart. Case names need a namespace rule, or a reserved list. |
| all | `req` is a contract keyword and also a natural name for a request parameter. I renamed the parameter to `request` in `ingest`. |
| all | JSON inside string literals needs escaped quotes (`\"key\"`). These cost tokens in the `ingest` examples. |
| A | A `match` inside a lambda inside a pipeline spans lines inside brackets. Whether it is indentation-sensitive there is unclear (the checker joins lines while brackets are open). |
| B | Refinement braces and block braces are the same character: `-> Int{>=0} {` parses only through a whitespace rule. `match Name {` could be read as a record literal `Name{...}`. |
| C | Ids sit inside forms, so `(min #xj49 a b)` puts an id where a reader expects an argument. An `if` with a missing condition still has two arguments and parses. |
| D | `!` marks both effects (`!{..}`) and a result's error type (`T!E`), as in `Tally!S!{db.read,db.write}`. `<` and `>` are contracts at the start of a line, comparisons inside expressions, and generic brackets in `json.decode<[Reading]>`. `~` is both "mutable" and the case test. Match as an expression is undefined. |
| E | Fixed-arity prefix types read ambiguously to people: in `Map Str Int min 0`, does the refinement go with `Int` or with the map? Contracts and closures need helper functions. `effects none` is repeated on every function. |

## 5. Recommendation

**Style A, indentation with English keywords, as the base syntax.** The reasons:

1. **Cost.** A is the cheapest style that keeps English keywords: 27% under Go and 6% under
   Python, with the smallest cheat sheet (1028 tokens).
2. **Guessability.** A, B and C all passed every check. A relies on Python- and
   Rust-like forms that models already know (P1), so it needs the shortest cheat sheet.
3. **Room for cheap wins.** The measured gap to D is mostly formatting. If the canonical formatter
   drops optional spaces, A recovers about half of D's lead (-6.1%) and keeps its keywords. The
   sigils themselves are worth only about 3 to 4% and bring real ambiguities.

**Hybrid tweaks to test in the next round.** These are not decided.

- **Ids:** don't keep 4-char random ids inline in the text an agent reads by default (+21%). Either
  keep them in a sidecar and show them inline only in the view an agent uses to edit (for example a
  `beak show --ids` command), or, if they stay inline, use short per-file sequential ids (+13%).
- **Formatting:** test a "tight" canonical form for A (-6%). Humans review `dist/`, not `.beak`, so
  the human-readability cost is small. Agents may still write with spaces, and the formatter
  normalizes them.
- **Example data:** examples are 37% of A's tokens. Positional record literals in examples, or a table
  form such as `given rows = Event[order, step, at] ("ORD-1", Placed, 10) ...`, would save more than
  any choice of syntax.

**Alternatives, if the owner weighs things differently**

- **B (braces):** 3% dearer than A and just as guessable. It is the better choice if
  whitespace-mangled edits turn out to be a real failure mode, but it needs a fix for the
  refinement-brace clash.
- **D (terse):** 12% cheaper than A. It goes against P1 ("no novel symbol soup"), its sigils overlap,
  and it has the largest cheat sheet. Worth it only if raw token cost beats everything else.
- **C (S-expressions):** 7% dearer than A, the easiest to parse, and guessable. Inline ids sit
  awkwardly inside forms.
- **E (lines):** 42% dearer than A, with 2.3 times the nodes, and it caused the only real parse errors.
  Not recommended.

## 6. What could not be measured

- **Claude's own tokenizer.** It is not available offline, and using an API key was ruled out. All
  counts come from OpenAI's open BPE encodings. The ratios between styles are probably stable, since
  o200k and cl100k agree to within 1%, but absolute counts will differ. Sigil-dense text (D) and
  random ids are the most sensitive to the vocabulary.
- **Real compile or test pass rates.** No compiler exists yet. "Parses" means the throwaway
  structural checker accepts the file plus my review by hand. Nothing is type-checked or run.
- **Statistical guessability.** There was one run per style, one model, and short tasks.
- **Edit-protocol cost.** This counts what it costs to read ids, not the round trips of a real
  edit-by-id session.

## 7. Top 5 open questions

1. **Id format and visibility.** Inline, sidecar or on demand? Random or per-file sequential? How long
   should ids be? Should there be a checksum? How do ids survive merges between two agents? Each
   4-char inline id costs about 4.4 tokens, so 100 ids is about 440 tokens per file read.
2. **Canonical formatting rules.** Tight or spaced (-6%)? Where do multi-line pipelines and long
   enums break? Do ids go on continuation lines, or only on the first line of a node?
3. **Comments.** Are there free comments at all beyond `intent` strings? If so, which marker: `#`
   clashes with ids, while `--` and `//` are both cheap. Does the formatter keep them?
4. **Effects and contracts layout.** The module's `needs` repeats the function effects. Should one be
   inferred from the other? Should effects stay on the signature line or move to their own line? How
   should the `req` keyword and a `req` parameter clash be resolved? Should contracts be able to call
   helper functions?
5. **String and number literals.** Do we need raw strings or JSON literals (escaped JSON is costly in
   examples)? What are the interpolation rules (`{x}`, and how to write a literal brace)? How is an
   enum case turned into a string (`.case`)? What are the number literal forms (`1_000`, floats,
   `Dec`)? Do `filter` and `map` over a `Map` return a map or a list (every test agent asked this)?

## 8. Files

- Cheat sheets: [A](A-indent/CHEATSHEET.md), [B](B-braces/CHEATSHEET.md), [C](C-sexpr/CHEATSHEET.md),
  [D](D-terse/CHEATSHEET.md), [E](E-lines/CHEATSHEET.md).
- Sample programs: `<style>/order_events.beak`, `retry.beak`, `ingest.beak`, `plan.beak`. Baselines are in
  `baseline/go/<program>/` and `baseline/python/`.
- Guessability: [guess/PROMPT_TEMPLATE.md](guess/PROMPT_TEMPLATE.md), `guess/<style>/prompt.md` and
  `answer.md`, plus [guess/SCORES.md](guess/SCORES.md).
- Tools and how to rerun: [tools/README.md](tools/README.md).

### Sample: `retry` in style A, with inline ids

```
module retry #p3pn
  intent "Retry with capped exponential backoff, as a pure state machine"
  needs none

type Policy #pfao
  max_attempts: Int{>=1}
  base_ms: Int{>=1}
  cap_ms: Int{>=1}

enum State = Ready(attempt: Int) | Waiting(attempt: Int, delay_ms: Int) | Succeeded(attempts: Int) | GaveUp(attempts: Int) #paz2

enum Event = Ok | Fail | TimerFired #e8l0

fn backoff(p: Policy, attempt: Int{>=1}) -> Int{>=0} #js40
  intent "Delay before the next try: base doubled per attempt, capped"
  ens result <= p.cap_ms #rzqj
  min(p.cap_ms, p.base_ms * pow(2, attempt - 1)) #xj49

fn step(p: Policy, state: State, event: Event) -> Result<State, Str> #qexg
  intent "One transition; an unexpected event is an error"
  match state, event #o725
    Ready(a), Ok -> Ok(Succeeded(a)) #ne6t
    Ready(a), Fail -> #p6gk
      if a >= p.max_attempts #yl6c
        Ok(GaveUp(a)) #tmtb
      else
        Ok(Waiting(a, backoff(p, a))) #ha8c
    Waiting(a, _), TimerFired -> Ok(Ready(a + 1)) #bgqv
    _ -> Err("bad event {event} in state {state.case}") #jfxa

fn run(p: Policy, events: List<Event>) -> Result<State, Str> #vfjr
  intent "Start at Ready(1) and apply events, stopping at the first error"
  var state = Ready(1) #orvi
  for e in events #wh4a
    state = step(p, state, e)? #wzyx
  Ok(state) #bh2p

example "succeeds on the third try" #zzev
  given p = Policy{max_attempts: 3, base_ms: 100, cap_ms: 1000} #lzkl
  expect run(p, [Fail, TimerFired, Fail, TimerFired, Ok]) == Ok(Succeeded(3)) #u2j9

example "Ok while waiting is an error" #ghrg
  given p = Policy{max_attempts: 3, base_ms: 100, cap_ms: 1000} #y9hv
  expect run(p, [Fail, Ok]) == Err("bad event Ok in state Waiting") #ovox
```

The same program in D, for contrast: [D-terse/retry.beak](D-terse/retry.beak). In E:
[E-lines/retry.beak](E-lines/retry.beak).

