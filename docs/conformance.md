# The conformance suite

Status: M3. The suite pins Beak's runtime semantics ([semantics.md](semantics.md)) as programs, so
that the reference interpreter and every emitter (Python M4, Go M5, C# M6) are tested against
exactly the same files.

## Layout

`testdata/conformance/` holds small Beak modules, one concern each, named by area:

| prefix | covers |
|---|---|
| `int_` `big_` `dec_` `float_` `conv` `parse_` `number_` | Int overflow (E611), division and remainder rules (E612), Big, Dec scale, the 28-digit limit and `div` rounding, Float text and specials, conversions (E617), parsing |
| `str_` | code-point `len`/`at`/`slice`/`find`, ordinal order, interpolation, the text form and its escapes, ASCII-only `lower`/`upper`/`trim` |
| `list_` `map_` `equality` `records` `generics` `lambdas` `control_flow` | collections (sorted map iteration, stable sorts), structural equality, records, erased generics, function values, loops |
| `enum_` `opt_result` | match (guards, literals, several subjects), `.name`, `Type.all`, `is`, `?` propagation |
| `refine_` | runtime refinement checks (E615) on arguments, returns, lengths, patterns, nested values |
| `contract_` | `req` (E613), `ens` (E614), `ens` on `Result`/`Opt` |
| `task_` | fan-in, `wait`, FIFO channels, structured waiting, `select` priority, deadlock (E604), closed channels (E616), traps in tasks, schedule dependence (E606) |
| `json_` | `json.encode`, `json.decode` with refinements, round trips |
| `regex_` | the full-match, ASCII-class regex dialect |
| `fake_` | the default fakes and `memdb`, `fixed_clock`, `seeded`, `mem_fs` |
| `spec_` | generators honoring refinements, shrinking of Int, Str, List, records and enums, traps as counterexamples |

Every file checks with no errors and is in canonical form. An example cannot expect a trap in v1
(spec.md 10.1), so a program that tests a trap has an example that traps, usually after an
example that passes.

## The manifest

`testdata/conformance/manifest.txt` lists the expected outcome of every example and spec, one
line each, in file order and then source order:

```
int_overflow_add.beak|example|max plus zero is fine|pass
int_overflow_add.beak|example|max plus one traps|E611
task_schedule_dependent.beak|example|arrival order|E606
spec_shrink_int.beak|spec|small numbers|E603 E601|n=10
```

The outcome is `pass`, or the code of the first failure: a trap code, `E601` (an expect was
false), `E606` (the result depends on the schedule) or `E603 CAUSE` (a spec counterexample, with
the code of the failing line and the shrunk input). Lines starting with `--` are comments.

## How an emitter consumes it

1. Compile each program with the emitter (examples become target tests, P7).
2. Run each example; record `pass`, or the trap code the generated code raised (`BeakTrap` with
   its code), or `E601` for a false `expect`.
3. Compare with the manifest. An example whose outcome is a trap code must raise exactly that
   code; `pass` must pass. `E604` may be reported as a hang caught by a timeout on targets whose
   runtime cannot detect deadlock (spec.md 9).
4. `E606` lines exist for the reference interpreter, which runs task examples under several
   schedules; an emitter checks only that the example's first `expect` (`len`) holds and may skip
   the line.
5. Spec lines: an emitter that runs specs as property tests must report `E603` for the same
   specs. The shrunk input matches only if it ports the generator and shrinker of semantics.md
   section 11 exactly (SplitMix64, FNV-1a seed); otherwise it compares the outcome code only.

Run the reference side with `go test ./internal/interp -run Conformance` (it fails on any
difference) or `beak test testdata/conformance`. After an intended semantic change, regenerate
with `go test ./internal/interp -run Conformance -update` and review the diff of the manifest.

## Adding a program

Keep it small and synthetic (CLAUDE.md public-repo rule), one concern per file, with an intent on
the module and on every function. Write expectations as `expect str(x)=="..."` when the text form
is what is being pinned. Run `beak fmt` on it, then regenerate the manifest and check that every
new line says what you meant.
