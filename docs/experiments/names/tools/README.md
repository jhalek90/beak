# Name-cost tools

Throwaway helper for the names experiment in `docs/experiments/names/`. Not part of the Beak toolchain.
No keys, no API, no network use by the script itself (tiktoken downloads its two encoding files once, the
same as in `docs/experiments/syntax/tools/README.md`).

## Setup (outside the repo)

```
python -m venv <some-folder-outside-the-repo>/tokvenv
<that-folder>/tokvenv/Scripts/python -m pip install tiktoken      # Windows; bin/python elsewhere
```

It needs tiktoken newer than 0.6 (for `o200k_base`); the numbers here are from 0.14.0. Never commit the venv.

## Rerun

From the repo root:

```
<venv-python> docs/experiments/names/tools/measure_names.py --out docs/experiments/names/results.md
```

`results.md` is generated: baseline, names that cost more than one token, every name with its alternatives,
cheapest alternatives, adoption scenarios and the casing table. `REPORT.md` is the hand-written reading of it.
Rerun after the examples change; the totals in `REPORT.md` then need a refresh.

## How it measures

* Inventory: types, constructors, keywords, effects and prelude names, each with 3 to 6 alternatives marked
  G (guessable: a word or convention models know in that role), P (plausible) or I (invented). The tier is a
  judgment, not a measurement. Edit the lists at the top of the script to add names.
* Bare, with a leading space, and in two small synthetic lines per name (whole-line tokens).
* REAL USE: the examples in `examples/` are split into code, strings, comments and intent lines; one name at a
  time is substituted in the code only, and the token delta of the five files is counted in both encodings.
  This captures merges with punctuation (`:String` is one token, `:Str` is two).
* Scenarios: the cheapest alternatives applied together, by tier and by category.
* Casing: user-defined identifiers of the examples renamed mechanically (snake, camel, Pascal) for values and
  for types and cases.

## Limits

* Claude's tokenizer is not available offline. The two OpenAI encodings are a proxy; they agree with each
  other within a token or two on almost every row, but a merge such as `:String` could differ in Claude's
  vocabulary. Treat a delta of 1 or 2 tokens as noise and only larger or repeated ones as signal.
* Only the five examples are measured, so names the examples never use (`Big`, `Entry`, `Task`, `Fn`,
  `while`, `break`, many prelude names) have bare and synthetic-line numbers only.
* Tokens are not guessability. Whether a model writes the name correctly without the cheat sheet cannot be
  measured offline; the G/P/I tier and the report's risk column are judgment.
* Alternatives may clash with other Beak names or with the grammar (`||`, `:`, `->`); the script substitutes
  mechanically and does not check that the result still parses.
