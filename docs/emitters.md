# Writing an emitter

Status: M5 done. Python (`internal/emit/python`, [python-target.md](python-target.md)) and Go
(`internal/emit/golang`, [go-target.md](go-target.md)) are implemented; C# (M6) follows the same steps. The input is the IR ([ir.md](ir.md)); the runtime
meaning is [semantics.md](semantics.md); the acceptance test is the conformance suite
([conformance.md](conformance.md)).

## The interface

`internal/emit` (spec.md section 15):

```go
type Emitter interface {
    Target() string                                 // "python", "go", "csharp"
    MinVersion() string                             // oldest target toolchain supported
    Runtime(cfg Config) []File                      // runtime library copied into dist/<target>/
    Emit(p *ir.Program, cfg Config) ([]File, error) // one target module per Beak module, plus package files
}

type Runner interface {                             // optional: beak can run the output
    Toolchain() (string, error)                     // find the toolchain, give its version
    Compile(dir string, files []File) error         // compile or syntax-check the output
    RunExamples(dir string, cfg Config) ([]string, error) // manifest lines, one per example
}
```

`Config` holds the target package name, the beak version, `NoContracts` (`beak.toml` `[build]
contracts=false`: drop `req`, `ens` and `Check`, keep every other trap) and `Specs`: the inputs
of every spec (`SpecKey(module, spec)` -> seed, parameter names, and per case each parameter's
value as JSON), drawn by the interpreter's generators (`conform.SpecInputs`) so every target
runs identical cases. A package registers its emitter
in `init` with `emit.Register`; `emit.Lookup` gives it by name, and a known target without an
emitter gives `ErrNotImplemented` (beak build exits 2). The CLI imports the target package for
its side effect (`cmd/beak/buildcmd.go`).

## Checklist for a new target

1. **Package and registry.** `internal/emit/<target>`, `init() { emit.Register(...) }`, a blank
   import in `cmd/beak/buildcmd.go`, and the target name in `emit.known` (already there for go
   and csharp).
2. **Representation.** Decide, document in `docs/<target>-target.md` and keep stable: Int
   (64-bit, checked), Big, Float, Dec (unscaled integer plus scale, 28 digits), Str (code points
   for `len`/`at`/`slice`; ordinal comparison), Bool, Unit, List (immutable), Map (sorted by key,
   insertion-independent), records, enums (one type per case or a tagged union), Opt/Result,
   function values, and the trap type carrying the code and the node location.
3. **Runtime library.** The prelude to semantics.md exactly: checked Int arithmetic (`/`
   truncates, `%` has the dividend's sign), Dec scale rules and `div` rounding, the Float text
   form, the text form of every value, structural equality (Float by IEEE inside collections),
   the total order for sorting and map keys, JSON encode/decode with refinement checks giving
   `Err`, the portable regex dialect (ASCII classes, full match), runtime type descriptors for
   `Check` and `json.decode`. Ship it into `dist/<target>/` so generated projects are
   self-contained; no third-party dependencies.
4. **Names.** IR names are Beak names (`snake_case` functions and locals, `CamelCase` types).
   Escape target keywords and the names the generated code itself uses by one fixed rule
   (Python appends `_`); record a Beak name that had to change so the text form and JSON still
   use the Beak name.
5. **Statements.** Map each IR statement (ir.md section 4). IR locals are unique per function,
   so a target with function scope needs no renaming. A `Let` without a value only declares.
6. **Expressions.** Keep the IR's evaluation order. Emit every `Traps` code: use the runtime's
   checked operations for Int and Dec, truncating division for Int and Big, IEEE for Float.
   Every `Check` traps `E615`, every contract `E613`/`E614`, with `Src.At()` in the trap.
7. **Match.** Ordered arms, first match wins, guards after the patterns. Use native pattern
   matching only when it has the same semantics (Python `match` does; Go needs if-chains).
8. **Lambdas.** Honor `Captures`: a `PerIter` capture must be copied when the closure is made if
   the target's closures bind variables late (Python, C#); Go closures over per-iteration loop
   variables (Go 1.22+) are already right.
9. **Examples and specs.** Emit each module's examples so the runner prints
   `file|example|name|outcome` lines (`pass`, `E601` for a false expect, the trap code, `E606`),
   and each spec as a function of its forall parameters run over the embedded `Config.Specs`
   cases: `file|spec|name|pass` or `file|spec|name|E603 CAUSE|INPUT` for the first failing case
   (no shrinking on targets). The outcome of an example is its first failure; an example that
   used a task or channel also runs under schedules 1 and 2 and is `E606` when its expect
   results or trap differ from schedule 0.
10. **Effects.** One effect context with a binding per effect module (`db`, `clock`, `random`,
    `env`, `fs`, `log`, `http`): the deterministic fakes of semantics.md 7 (installed fresh for
    every example, spec case and conformance run; `given NAME=fake` replaces one: install it under
    `Let.Fake`, not the local's name), and real
    bindings for programs (clock, env, files, log, HTTP from the target's standard library; `db`
    an interface with an in-memory implementation and no driver). Pure functions never see it:
    the checker guarantees that only functions declaring effects call effect operations.
11. **Tasks.** Port the interpreter's scheduler exactly (semantics.md 6, `interp/sched.go`):
    one task runs at a time, control passes only at the listed points, schedule 0 is round
    robin in creation order, schedule k draws with SplitMix64(k) and yields at every task
    operation, `E604` when nothing is runnable, `E616` on a closed channel, a trap in a task ends
    the run. A function with the `task` effect waits for the tasks its call spawned before its
    `ens` (D10); a spawn belongs to the innermost running call of such a function, else to the
    task or example running it (ir.md, `Spawn`), so other functions need no frame. A `Select` delivers the value of the arm that ran; a recv arm binds `Opt<T>`.
    Go: goroutines with an explicit hand-over (as the interpreter); C#: threads or a custom
    synchronization context with the same hand-over (not the thread pool's own order).
12. **Generated tests and source map.** One test per example and spec in the target's standard
    test framework (Python `unittest`, Go `testing`, C# a framework-free runner or MSTest only if
    it ships with the SDK), and a way to name the Beak line of a trap raised inside the runtime
    (Python: a `.beakmap` sidecar per module read from the traceback).
13. **Contracts switch.** Honor `Config.NoContracts` for `req`, `ens` and `Check` only.
14. **Output files.** One target module per Beak module under `dist/<target>/<package>/`, a
    header line `Generated by beak <version> from <file>; do not edit.`, a comment with the node
    id (or `file:line` without a sidecar) on each definition, deterministic output (sort
    everything you collect from maps), and the target's own formatter and linter must accept the
    files unchanged (spec.md 15).
15. **Tests.** Golden files for the examples (the committed `dist/<target>/`), a determinism
    test (two builds, byte-identical), a compile check of the output, the conformance suite
    (`go test ./internal/emit/<target> -run Conformance`, skipped when the toolchain is
    missing) and a benchmark of `Emit`.

## Notes for the Go target (M5)

What the Python emitter got from Python for free and Go does not (collected in the pre-M5
review). Each is now decided in [go-target.md](go-target.md): if-chains and function literals for
`Cond` and `Match`, `_ = x` for unread locals, one package per module with exported names, Go
type parameters with explicit type arguments at every generic call, the runtime `Map`, and the
interpreter's own regex behavior (item 52 stays open). The notes, as written before M5:

- **No conditional expression and no native pattern matching.** `Cond` becomes a temporary set
  by an `if` (never a helper that evaluates both branches: they may trap or have effects);
  `Match` becomes an if-chain over subjects stored in temporaries (ir.md section 4).
- **Unused locals and imports do not compile.** Beak allows an unused `let` (W221 is a warning)
  and the IR keeps it, so emit `_ = x` where a local is never read, and import only what is used.
- **Exported names.** One Go package per Beak module needs capitalized names across modules;
  one package per project avoids that (`Uses` is acyclic either way). Pick one before writing code.
- **Generics.** Go type parameters or erasure to `any` with a conversion at each call
  (ir.md section 3); the runtime's type descriptors (`Check`, `json.decode`) need the
  instantiated types either way.
- **Numbers and text.** Int is `int64` with explicit overflow checks, Big `math/big`, Dec its own
  type over `math/big`; a Go `string` is UTF-8 bytes, so `len`, `at` and `slice` count code
  points through the runtime, while `<` on strings (byte order) already equals Beak's code-point
  order.
- **Determinism.** Never range over a Go map in the emitter or the generated code; the runtime
  map keeps keys sorted.
- **Regex.** Go's `regexp` is RE2, the dialect's model, but `\s` differs from semantics.md 9
  (open item 52): settle that item first, or the Go target inherits the interpreter's behavior.
- **Free on Go:** per-iteration loop variables (Go 1.22+) already give `PerIter`, goroutine stacks
  grow (no recursion-limit setup), and the scheduler is the interpreter's own design.

## Running the suite on a target

`beak conformance --target T [--filter TEXT] [--out DIR] [--verbose]` lowers every program in
`testdata/conformance`, emits them with the spec inputs, compiles them, runs every example and
spec and compares with `manifest.txt` (spec lines as `pass` or `E603 CAUSE`). It prints failures
and `passed / deferred / failed` counts and exits 1 on any failure. `conform.Deferral` (by a rule
on the IR) lets a target under construction defer what it does not cover yet; Python and Go defer
nothing. `beak test --target python` runs a project's generated tests the same way.
