# Names experiment: what do Beak's type and keyword names cost in tokens? (task #1424)

Question (from Quick): why `Chan<T>` and not `Tcn`, why `Float` and not `Fl`? Would shorter names save tokens?
Findings only: no language, parser or spec change is applied. Full tables: [results.md](results.md) (generated).
Rerun: [tools/README.md](tools/README.md).

## Method and its limits

* Counts come from tiktoken `o200k_base` and `cl100k_base` (0.14.0), a PROXY for Claude's tokenizer, which is
  not available offline. No API, no key, no external service; the venv lives outside the repo.
* About 140 names: 17 types, 4 constructors, 34 keywords (+`len` in refinements), 8 effects, 75 prelude and
  fake names, each with 3 to 6 alternatives (abbreviated, other casing, synonyms from Go, Rust, Python, C#,
  Haskell, symbols). Each alternative is marked G (guessable), P (plausible) or I (invented).
* Measured four ways: bare, with a leading space, in two small synthetic lines, and **real use**: one name at
  a time substituted in the code of the five examples (never in strings, comments or intent lines), then the
  token delta of the five files. Baseline: **3206 tokens (o200k), 3197 (cl100k)**, 10290 characters.
* Not measured: guessability (needs a model run; the G/P/I tier and the risk column below are judgment), names
  the examples never use (`Big`, `Entry`, `Task`, `Fn`, `while`, `break`, `random`, many prelude names; those have
  bare and synthetic numbers only), Claude's own merges (a 1 or 2 token delta may flip), whether a substituted
  program still parses (substitution is mechanical).
* Sample size is small: five programs, several hundred name uses. A delta of 1 or 2 tokens is noise.

## 1. Is Quick's intuition right?

No. The two swaps asked about save nothing, and the real effect is elsewhere.

| change | bare tokens (o200k/cl100k) | delta over the five examples |
|---|---|---|
| `Chan` -> `Tcn` | 1/1 -> 2/2 | +0/+0 (8 uses; `Tcn` is no cheaper, bare it is worse) |
| `Chan` -> `Ch`, `Cn` | 1/1 -> 1/1, 1/2 | +0/+0 |
| `Chan` -> `Channel`, `Pipe`, `Queue` | 1/1 -> 1/1 | +0/+0 |
| `Float` -> `Fl` | 1/1 -> 1/1 | +0/+0 (1 use) |
| `Float` -> `F64`, `f64`, `Flt` | 1/1 -> 2/2 | +0/+0 to +1 |
| `Float` -> `Double`, `Real` | 1/1 -> 1/1 | +0/+0 |

`Chan`, `Float`, `Int`, `List`, `Map`, `Opt`, `Result`, `Some`, `None`, `Ok`, `Err` and all 35 keywords are
already a single token, bare and with a leading space, in both encodings. A shorter spelling cannot go below one
token, so there is nothing to win; it can only lose (`Tcn`, `F64`, `Flt`, `Rqt` split into 2 pieces).

## 2. Current names that cost more than one token

Only compound and module-qualified prelude names, all of them `snake_case` words or `module.name` pairs:

| name | tokens bare (o200k/cl100k) | uses in examples |
|---|---|---:|
| `sort_by`, `group_by`, `unwrap_or`, `flat_map`, `ok_or` | 2/2 | 2, 1, 1, 0, 0 |
| `starts_with`, `ends_with`, `parse_int`, `parse_float`, `parse_dec` | 2/2 | 0 |
| `json.decode`, `json.encode`, `http.reply`, `db.has`, `db.insert`, `db.delete` | 2/2 | 1, 0, 6, 1, 1, 0 |
| `clock.now` (3 in cl100k in context), `memdb`, `fixed_clock` (3 in context) | 2/2 | 1, 3, 2 |

That is 19 uses of 2-token names in the five examples (6 of them `http.reply`). Alternatives that cost 1 token
(`partition` for `group_by`, `default` for `unwrap_or`, `mdb` for `memdb`) save 1 to 3 tokens each over the five
files, at the price of a different meaning or an invented word. Not worth it.

## 3. The surprise: a longer name is cheaper in one place

`Str` is 1 token alone but costs **2 in context**: BPE merges `:String`, `<String` and `(a:String` into one token
but not `:Str`, so `a:Str` is `a` `:` `Str` and `a:String` is `a` `:String`.

| change | uses | delta o200k / cl100k | share of the five examples |
|---|---:|---|---|
| `Str` -> `String` (or `string`) | 23 | **-21 / -21** | -0.7% |
| `Str` -> `str` | 23 | -12 / -12 | -0.4% |
| `Str` -> `Text` | 23 | -9 / -9 | -0.3% |
| `List` -> `Array` | 19 | -14 / -14 | -0.4% |
| `List` -> `list` | 19 | -13 / -13 | -0.4% |
| `Map` -> `M` (invented) | 8 | -7 / -7 | -0.2% |
| `Int` -> `int` | 26 | -1 / -1 | 0 |
| `Int` -> `Integer`, `Num`, `I64` | 26 | +21 to +26 | +0.7% to +0.8% |

Same mechanism, opposite sign: `Int` is already merged (`:Int` is one token), `Integer` is not. This is a
property of the proxy vocabularies. It is consistent across the two encodings, but Claude's vocabulary may
merge differently, so confirm before acting on it (see section 7).

## 4. Everything else: no meaningful gain

Almost every other substitution is +0/+0 over the five files, because the names are already one token in
context. Rows that move by more than 1 token (full list in results.md):

| name | alternative | delta o200k / cl100k | verdict |
|---|---|---|---|
| `clock` (effect) | `time` | -2 / -2 | not worth it, loses the meaning |
| `db` (effect) | `d` | -2 / -2 | invented, no |
| `memdb` | `mdb` | -3 / -3 | invented, no |
| `fixed_clock` | `fclk` | -2 / -2 | invented, no |
| `sort_by` | `sb` | -2 / -2 | invented, no (`sortBy` is 0/-2) |
| `sum` | `add` | -1 / -1 | wrong meaning |
| `forall` | `for_all` | +5 / +5 | worse |
| `map` | `fmap`, `xform` | +9 / +9 | worse |
| `Request` | `Req`, `Rq` | +4 / +4 | worse |
| `http.reply` | `http.resp`, `http.rp` | +6 / +0, +6 / +6 | worse |
| `chan` | `make_chan` | +4 / +4 | worse |
| `None` | `Nn` | +3 / +3 | worse |

## 5. Casing of user-defined names

110 user-defined identifiers in the examples, only 12 of them multi-word (`max_attempts`, `first_or_stop`,
`GaveUp`, `TimerFired`, ...). Renamed mechanically (builtins untouched), total tokens of the five files:

| values | types and cases | grammar-valid | delta o200k | delta cl100k |
|---|---|---|---|---|
| snake (today) | Pascal | yes | 0 | 0 |
| camel | Pascal | yes | -7 (-0.2%) | -2 (-0.1%) |
| snake | snake | no (types are Upper) | +6 | -9 |
| camel | snake | no | -1 | -11 |
| Pascal | Pascal | no | +34 (+1.1%) | +60 (+1.9%) |

`snake_case` and `camelCase` are within noise (a handful of tokens over 3200); `PascalCase` for values is
clearly worse. Keep today's convention (`lower_case` values, `UpperCase` types), which also keeps the grammar's
type-versus-value rule.

## 6. Totals if the cheapest alternative were adopted for each name

Applied together to the five examples (o200k/cl100k; baseline 3206/3197):

| scenario | names changed | delta o200k | delta cl100k |
|---|---:|---|---|
| `Str` -> `String` only | 1 | -21 (-0.7%) | -21 (-0.7%) |
| cheapest guessable (G) alternative wherever it saves | 8 | -42 (-1.3%) | -41 (-1.3%) |
| cheapest G or plausible | 9 | -43 (-1.3%) | -41 (-1.3%) |
| cheapest of all, even invented | 14 | -59 (-1.8%) | -57 (-1.8%) |

The 8 in the G scenario: `Int`->`int`, `Str`->`String`, `List`->`Array`, `clock`->`time`, `len`->`length`,
`sum`->`add`, `group_by`->`partition`, `unwrap_or`->`default`. Three quarters of that saving is `Str` and
`List`; the rest are 1 to 2 token wins that change meaning or break the case rule. Even the invented, unguessable
ceiling is under 2%.

For scale: the syntax experiment found short names plus sigils worth 3 to 4% of style A, and the edit view with
ids costs about 25% more than plain text. Names are not where the tokens are.

## 7. Recommendations

What counts as meaningful: at least 10 tokens saved over the five examples in both encodings (about 0.3%, roughly
1 token in at least 10 uses), with an alternative that is a word or convention models already know and that keeps
the meaning. At that bar exactly one name passes.

**Worth a decision (needs the owner, D3 touches `Str`)**

1. `Str` -> `String`: -21 tokens (-0.7%), `String` is the name in Go, Java, C#, Rust, Kotlin, Swift; guessability
   risk is nil, arguably better than `Str` (a model that writes `String` from habit is right). Cost: 3 more
   characters per use, a docs change in D3, the cheat sheet, grammar and every example. Verify with a real
   Claude tokenizer first, because the whole gain comes from the `:Str` merge.

**Considered and rejected**

2. `List` -> `Array` (-14): `Array` promises fixed size in most languages; `list` breaks the Upper-types rule.
3. `Chan` -> `Tcn`/`Ch`, `Float` -> `Fl`/`F64`: 0 tokens saved, and `Tcn`, `Fl` are unguessable (a model must
   read the cheat sheet; a wrong guess costs a retry, far more than a token).
4. The 2-token compound names (`sort_by`, `group_by`, `unwrap_or`, `http.reply`, `json.decode`, `memdb`,
   `fixed_clock`): 1 to 3 tokens each in total; they are the names models know from other libraries.

**Keep as they are**

`Int Big Float Dec Bool Unit List Map Opt Result Chan Task Fn Entry Request Response Some None Ok Err`, all
keywords (`fn let var if else match for in while return and or not is spawn select example spec given expect
forall module intent needs use type enum req ens result`), effect names, `len filter map fold sum min max keys
values get put remove chan send recv close wait` and the camel/snake convention.

**Rule of thumb**

1. Tokens do not fall below 1 per name, and Beak's names are already 1 token, so only a *multi-token* name or a
   *punctuation merge* can be improved. Check both before renaming.
2. A name a model has seen in the same role often (`String`, `Channel`, `Option`) is as cheap as a short
   invented one and cheaper to get right. Prefer the common word of the target languages; never invent a
   shortening (`Tcn`, `Fl`, `Rqt` are 2 tokens bare in the encodings used here).
3. Compound `snake_case` names are 2 tokens; accept it unless they appear in hot paths, and never trade a known
   word for a 1-token invented one.
4. Re-measure any naming proposal with `tools/measure_names.py` on the real examples; the merge with `:`, `<`
   and `|>` decides, not the word length.

## 8. What could not be measured

* Claude's tokenizer: every number here is a proxy, and section 3's gain depends on merges with `:` and `<`
  that another vocabulary may not share.
* Guessability and error rate (the larger cost): needs a model run, like the syntax experiment's guess test. A
  `Str`->`String` change should be checked that way too.
* Names unused by the five examples, and the effect of names in `beak explain` output, error messages and the
  cheat sheet.
* Programs outside the examples (the examples are small and synthetic; use counts of `Str`, `List` and `Int`
  may differ in real code, but the per-use effect should carry over).
