# Grammar check (TEMPORARY)

**Temporary, throwaway.** `check_grammar.py` is an independent check of
[`docs/grammar.md`](../../grammar.md) v0.2. It is not the Beak toolchain (that will be written in
Go) and it should be deleted once the Go parser exists.

It was written from `docs/grammar.md` alone, to answer two questions:

1. Can the grammar be implemented as a hand-written recursive-descent parser with the lookahead
   that its section 6 lists?
2. Do the programs in [`examples/`](../../../examples) conform to it?

## Run

Python 3.10 or later, standard library only. From the repo root:

```
python docs/experiments/grammar-check/check_grammar.py examples/*.beak
python docs/experiments/grammar-check/check_grammar.py --self-test
python docs/experiments/grammar-check/check_grammar.py --tokens examples/retry.beak
```

A file check prints `ok FILE` or `FILE:line:col: E1xx message` (first error only) and exits 0
only if every file passes. `--self-test` runs built-in snippets: negatives that must be rejected
(an id `#k3` in the text, tabs, 3-space indentation, `a<b<c`, a lone `!`, `1.`, a multi-line
`match` inside parentheses, a table that does not end its line, and more) and positives that must
parse. `--tokens` dumps the token stream, with notes shown in place.

## What it checks

- The lexer of grammar.md section 2: identifiers and keywords, number literals, strings with
  `{expr}` interpolation (each interpolated expression is parsed too), raw strings, operators,
  `--` notes as trivia, NEWLINE/INDENT/DEDENT with the 2-space rule, bracket joining, `|>`
  continuation lines, the `>=` split after a type argument list, and `#` and tabs as errors.
- The parser of sections 3 and 4: everything from the module header down to tables, including
  line-ending expressions (section 4.3) and non-associative comparisons.
- Three cheap placement rules: `result` only in `ens` (E403), tables only in `given`/`expect`
  lines (E216), and one pattern per `match` scrutinee.

## What it does not check

No type checking, name resolution, effect checking, exhaustiveness, ids or sidecars, module name
versus file name (E801), or formatting (it accepts non-canonical spacing). Passing this check does
not mean that a program compiles.
