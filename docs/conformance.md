# The conformance suite

Status: M3; the emitter harness is M4 (Python and, since M5, Go pass every line). The suite pins Beak's runtime semantics ([semantics.md](semantics.md)) as programs, so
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
   code; `pass` must pass. Every target ports the interpreter's scheduler (emitters.md, Tasks),
   so it detects deadlock and reports `E604` itself.
4. `E606` lines: like the interpreter, a target re-runs an example that used a task or channel
   under schedules 1 and 2 and reports `E606` when its results differ from schedule 0 (Python
   does since M4b); a target under construction may defer these lines (`conform.Deferral`), never
   pass them silently.
5. Spec lines: an emitter that runs specs as property tests must report `E603` for the same
   specs. The shrunk input matches only if it ports the generator and shrinker of semantics.md
   section 11 exactly (SplitMix64, FNV-1a seed); otherwise it compares the outcome code only.

Run the reference side with `go test ./internal/interp -run Conformance` (it fails on any
difference) or `beak test testdata/conformance`. After an intended semantic change, regenerate
with `go test ./internal/interp -run Conformance -update` and review the diff of the manifest.

## Running it on a target (M4)

`beak conformance --target T` and the Go test `go test ./internal/emit/T -run Conformance` (skipped
when the target toolchain is missing) share one harness, `internal/conform`, designed once for
every target:

1. Load and check every program, lower it to the IR ([ir.md](ir.md)).
2. **Defer** what the target does not cover yet, by a rule on the IR (`conform.Deferral`; it
   defers nothing since M4b, and is the hook for Go and C# while they are built). Deferred lines
   are listed with the reason, never silently dropped.
3. Draw every spec's cases with the interpreter's generators (`conform.SpecInputs`: the default
   seed and 100 cases), emit the modules as one target package (`conformance`) plus the runtime,
   into a temporary directory (`--out DIR` keeps it).
4. Compile every generated file with the target toolchain (Python: its own parser, no bytecode
   written).
5. Run the package's example runner. It prints exactly one line per example and spec in manifest
   form, `file|example|name|outcome`, where `outcome` is `pass`, `E601` (an expect was false; the
   first failure of the example wins), `E606` (schedule-dependent) or the trap code (anything
   after a space is a message and is ignored), and `file|spec|name|pass` or
   `file|spec|name|E603 CAUSE|INPUT`. A target exception that is not a Beak trap is `E901`.
6. Compare with the manifest line by line and report `passed`, `deferred` and `failed`. Spec lines
   compare `pass` or `E603 CAUSE` only: targets run the same cases but do not shrink, so their
   input is the first failing case, not the interpreter's shrunk counterexample.

Every target provides the same runner contract: each generated module exposes its examples as an
ordered list of `(name, function)` and its source file name, and a package entry point runs them
all (Python: `python -m <package>`; Go: `go run .`, the generated `main.go`; C# will have a
generated `main` that prints the same lines). On Python and Go all 116 lines pass and nothing is
deferred; the Go emitter's test also runs the built package twice and requires the same lines
(determinism).

## Adding a program

Keep it small and synthetic (CLAUDE.md public-repo rule), one concern per file, with an intent on
the module and on every function. Write expectations as `expect str(x)=="..."` when the text form
is what is being pinned. Run `beak fmt` on it, then regenerate the manifest and check that every
new line says what you meant.
