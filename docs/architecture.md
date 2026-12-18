# Toolchain architecture (M1a, M1b, M2a, M2b, M3, M4, M5)

The `beak` toolchain is written in Go, standard library only. In milestone M1a it reads `.beak`
files, builds a syntax tree and reports syntax errors as data. M1b adds the canonical formatter,
the node-id sidecar and edits by id. M2a adds name resolution and type checking, M2b effects,
contract rules and the static checks of examples and specs, M3 the reference interpreter and
`beak test`, M4 the IR and the Python emitter with effects, tasks and generated tests, M5 the Go
emitter (spec.md section 18).

## Packages

| package | job |
|---|---|
| `cmd/beak` | the CLI: `check`, `fmt`, `show`, `sync`, `edit`, `test`, `run`, `explain`, `help`, `--version`; argument handling and exit codes |
| `internal/lexer` | source text to tokens: layout tokens, literals, string parts, attached notes |
| `internal/parser` | tokens to an `ast.File`, with error recovery; never panics |
| `internal/ast` | node types, spans, id slots, notes; `Dump` prints the stable S-expression form |
| `internal/diag` | the `Diagnostic` type, its text and JSON forms, the per-file `List`, the code table |
| `internal/help` | `beak help` pages, embedded with `go:embed` |
| `internal/format` | tree to canonical text (docs/format.md), plus the line range of every line-level node |
| `internal/ids` | id-bearing nodes, the `.beak/ids/` sidecar, re-attaching ids (`sync`), the edit view (docs/ids.md) |
| `internal/edit` | edit batches by id: replace, insert, delete (docs/edit-protocol.md) |
| `internal/types` | name resolution, type inference, refinements, exhaustiveness, E2xx with fixes; the prelude table (docs/types.md); effects (E3xx, W305), contract rules (E401, E404) and `show --effects` (docs/effects.md) |
| `internal/interp` | the reference interpreter (docs/semantics.md): values, the prelude, fakes, the task scheduler, JSON, refinement checks; `Program.Test` runs examples and specs (generators, shrinking, E601 to E617); `Program.SpecInputs` draws spec cases for emitters |
| `internal/ir` | the target-neutral IR (docs/ir.md): `Lower` from checked modules, `Dump` for `beak build --dump-ir` and the goldens in `testdata/ir/` |
| `internal/emit` | the emitter interface, the optional `Runner`, the target registry (docs/emitters.md) |
| `internal/emit/golang` | the Go emitter, its embedded runtime package `runtime/beakrt/` (values, effects, scheduler, runner; also a package of this module, tested by `go test ./...`), the generated go tests, `go.mod`, `main.go` and the `rt.SourceMap` line tables, and the runner (`Compile` = `go vet`, `RunExamples`, `RunTests`; docs/go-target.md) |
| `internal/emit/python` | the Python emitter, its embedded runtime `runtime/beak_rt.py` (effects, scheduler, test runners), the generated tests, README, pyproject and `.beakmap` source maps, and the runner (`Compile`, `RunExamples`, `RunTests`; docs/python-target.md) |
| `internal/conform` | the conformance harness shared by `beak conformance` and the emitter tests, and `SpecInputs` for `beak build`/`beak test --target` (docs/conformance.md) |
| `internal/version` | the toolchain version written into generated headers |

## Data flow

```
file bytes
  -> lexer.Lex            []Token (+ diagnostics E101-E105, E107, E108)
  -> parser               *ast.File (+ diagnostics E103-E109, E202)
  -> diag.List            sorted by position, at most 50 errors per file
  -> cmd/beak             text lines or JSON lines on stdout, exit code

*ast.File
  -> format.File          canonical text + line range per line-level node
  -> ids.Collect          id-bearing nodes: path, kind, name, first-line fingerprint
  -> ids.Reconcile        ids from the old sidecar (or fresh), report     (beak sync, fmt)
  -> ids.Attach           ids from a sidecar whose sum matches            (beak show --ids, edit)
  -> ids.EditView         canonical text with " #id" on first lines

[]*ast.File (parsed without errors; ids attached when the sidecar matches)
  -> types.Check          per file: diagnostics (E2xx, W221, W222, E3xx, W305, E4xx), the
                          type of every expression, the runtime refinement checks, the
                          spec generators                                    (beak check, edit)
  -> types.EffectsOf      declared and used effects per function, the module's inferred
                          effects                                            (beak show --effects)
  -> types.Dump           definitions, bindings and checks as text           (--dump-types)

[]*types.Info (no errors)
  -> interp.NewProgram    modules with their functions and uses
  -> Program.Test         per example: run the lines in a fresh interpreter (schedule 0, then
                          1..S-1 when tasks were used: E606); per spec: generate, run, shrink
                          (E603)                                              (beak test)
  -> Program.RunLines     the value of a given line                          (beak run)

[]*types.Info (no errors)
  -> ir.Lower             *ir.Program: typed, desugared, explicit checks    (beak build --dump-ir)
  -> emit.Emitter.Emit    target files + Runtime files -> dist/<target>/     (beak build [--check])
  -> conform.Run          emit, compile, run examples and specs, compare with the manifest (beak conformance)
  -> python.RunTests      run dist/python/tests with unittest (beak test --target python)
  -> golang.RunTests      run go test ./... in dist/go (beak test --target go)
```

**IR lowering.** One pass per function over the checked tree with a scope chain: names that
shadow get numbered IR names; every expression is lowered with a statement buffer, and `seq`
spills earlier operands to temporaries when a later one needs statements (so order is kept);
block `if`/`match` deliver their value to a sink (return, assign a temporary, drop). Lambdas
record their captures while names are looked up through the lambda boundaries.

**Python emitter.** Per module: type definitions, then the type descriptors the checks need
(emitted in dependency order, records and enums through thunks so recursive types work), then
functions and examples, assembled with only the imports that were used. Expressions are printed
with Python precedence; a lambda whose body needs statements is hoisted to a local `def` just
before the statement that uses it.

**Go emitter.** Per module (one Go package each): type definitions, functions, examples and the
`Tests`/`Funcs` tables, then the descriptor functions and package-level descriptors; the text is
assembled with only the imports used and run through `go/format`, so a syntax slip is an emitter
error. Statement marker comments placed before formatting give the source-map line table, then
are removed. Expressions are typed Go: an expression's Go type is always the Go type of its IR
type (Int literals become `int64(n)` where Go would infer `int`).

**Interpreter.** A tree walker over the checked AST: `eval` for expressions (with the runtime
refinement check of `Info.Checks` after each marked expression), `exec` for statements returning a
control code (return, break, continue); `?` and a `return` inside an expression-position block
unwind with a panic caught at the function call. Traps are `*interp.Trap` panics carrying the code,
the node and the innermost line node (for its id). Values are Go types: `int64`, `*big.Int`,
`float64`, `Dec`, `string`, `bool`, `Unit`, `*List`, `*Map` (sorted keys), `*Record`, `*Case`,
`*Func`, `*Chan`, `*Task`. Tasks run on goroutines that hand control to each other explicitly
(only one runs at a time), so the scheduler of docs/semantics.md section 6 is exact. Prelude
functions are one switch (`builtins.go`), overloads chosen by the runtime type of the first
argument.

**Type checker.** `types.Check` takes every module of a run at once: it declares all types,
enums and functions, resolves `use` lines, then signatures, then bodies, so modules may refer to
each other in any order. The prelude is a Beak-syntax table (`internal/types/prelude.txt`)
parsed once with the ordinary parser. Inference is local and bidirectional with unification over
type variables (docs/types.md section 3); refinements are checked apart from unification, and
values the checker cannot prove get an entry in `Info.Checks` (a side table keyed by AST node, so
the tree stays as parsed) for the interpreter and the emitters. Exhaustiveness uses the
usefulness algorithm over pattern matrices. A diagnostic's `at` is the innermost line-level node
with an id; fixes replace that node's source text (written at indentation 0, as `beak edit`
wants) or insert or delete arms. An error type absorbs later mismatches, so one mistake gives one
diagnostic. A panic in the checker becomes E901.

**Effects** (docs/effects.md) ride on type checking, because only typing knows which function a
call resolves to (overloads, module functions, `Fn` values). While it checks a body, `fnCtx`
records each effect use (`useEff`: the effect, the position, the innermost id, whether it is in
a `spawn` or a contract); a stack of sets gives each lambda's `Fn` type the effects its body
uses, and `effFlow` compares a function value's effects with the `Fn` type it flows into. After
the body, if it had no type error, `checkEffects` compares the uses with the signature (E301,
E304, W305, E401) and `checkContracts` runs the constant analysis for E404. `checkNeeds`
compares signatures with the module's `needs` line (E302) before the bodies. `diag.Phase` maps
each code to its group, and `List.Sort` orders a file's diagnostics by group, then position.
The E301 fix replaces the function node (its whole text, signature edited), which `beak edit`
applies with the body unchanged.

**Formatter.** One pass over the tree into a list of lines. The writer adds the only spaces the
tight format keeps (between word characters, `- -`, `> =`); keywords add their own. String
literals are copied from the source spelling, with the expressions inside `{...}` reprinted (the
parser records their offsets in `ast.StrPart`). `ast.Equal` compares trees for the round-trip
tests.

**Ids.** The sidecar describes the canonical text; its `sum` is the SHA-256 prefix of that text,
so a sidecar is valid exactly when the sum of the file's canonical text equals it. Matching rules
and the file format are in docs/ids.md. `beak edit` splices the canonical text at node line
ranges, reparses, reformats and carries ids over through a line map, so untouched nodes keep
their ids exactly.

**Lexer.** One pass over the bytes, no regular expressions. It emits `NEWLINE`, `INDENT` and
`DEDENT` like Python's tokenizer (grammar.md section 2.6): blank and note-only lines emit
nothing; newlines inside `(`, `[`, `{` are ignored; a line starting with `|>` continues the
previous one. A string literal is one token whose `Parts` hold decoded text and the source text
of each `{expr}`; the parser parses those expressions with a second lexer over the same source
(`LexRange`), so their positions are real file positions. Raw block strings apply the dedent
rule in the lexer.

**Notes.** A `--` note is trivia, never a token in the stream. The lexer attaches it to a token:
a note on its own line goes to the next token; a note after code goes to the first token of that
line; a note deeper than the line after it ends a block and goes, marked `After`, to the `DEDENT`.
The parser moves notes from the first token of a line-level node (definition, field, case,
statement, arm, row, `intent`, `req`, `ens`, `given`, `expect`) into that node's `Notes`; notes
it passes inside an expression wait for the next line-level node, and notes left at the end go to
the last definition. So no note is ever dropped (`TestNotesKept`).

**Parser.** Recursive descent with one function per precedence level (grammar.md section 4.5).
The only lookahead beyond one token is the bounded lambda check (section 6). Block `if`, block
`match` and tables are *line-ending*: after one of them the parser shows a virtual `NEWLINE`, so
every operator loop stops and the statement ends there. `>=` after a type argument list is split
into `>` and `=` in place.

**Error recovery.** Each line-level item runs inside `item`: on a syntax error the parser
records one diagnostic, abandons the item (an internal `bailout` panic that `item` recovers) and
skips to the end of the line, including any block that belongs to it. A broken top-level
definition skips to the next definition keyword in column 1. The lexer closes an unclosed bracket
when a definition keyword appears in column 1 and silences the follow-on errors. The parser stops
after 50 errors or 500 levels of nesting. Any other panic becomes `E901`, so `beak check` cannot
crash on input (the fuzz target checks this).

**AST.** Every node embeds `ast.Base`: `Sp` (start position and end offset), `ID` (empty until
the M1b sidecar fills it) and `Notes`. `ast.Dump(file, spans)` prints the tree as an indented
S-expression; golden tests and `beak check --dump-ast` use it, so changing its format means
updating every golden file.

## Diagnostics

`diag.Diagnostic` has `Code`, `File`, `Pos` (offset, line, column in characters), `ID`, `Msg`,
`Expected`, `Got`, `Fix` and `Sum`. `Text()` gives `E107 path:line:col message`; `JSON()` gives the
object of spec.md section 13 with `at` set to `#id` when the node has an id and `line:col`
otherwise. A `List` drops a second error at the same position and anything after 50 errors.

### Adding an error code

1. Pick the next free number in the right range (spec.md section 13) and add it to the table
   there; codes never change meaning once released.
2. Add an `Info` entry in `internal/diag/codes_eNxx.go` (one file per range) with the title, the
   milestone that checks it (`Checked`), and for a checked code an explanation and a tiny wrong and
   right example. `TestCodes` checks the entries.
3. Report it where it is detected (`l.errorf` in the lexer, `p.report` or `p.fail` in the parser).
4. Add a case to `testdata/parser/invalid/` and run `go test ./internal/parser -update`; review the
   new `.json` golden file.

## Tests

`go test ./...` runs: lexer goldens (`testdata/lexer/*.tokens`) and layout, literal, string and
note tests; parser goldens for valid programs (`testdata/parser/valid/*.ast`), invalid programs
(`testdata/parser/invalid/*.json`) and every example (`testdata/parser/examples/*.ast`); a check
that every example parses with zero errors; note, span, dump-stability, CRLF and deep-nesting
tests; CLI exit codes. M1b adds: formatter round-trip and idempotence over every example and
valid test program, a golden file for the spacing rules (`testdata/format/`), sidecar and sync
tests (add, remove, rename, move, insert plus edit, never reusing an id, determinism, corrupt
files), edit tests and a CLI flow test in a temporary project. M2a adds: golden diagnostics (JSON,
with fixes) for invalid programs per rule (`testdata/types/invalid/`), type dumps of valid
programs and of every example (`testdata/types/valid/`, `testdata/types/examples/`), a two-module
test, a check that every example type-checks with no diagnostics, and a property test that types
and diagnostics do not change under `beak fmt`. M2b adds: golden diagnostics for the effect,
needs, purity, task and spec rules, a valid effects program, a check that every example uses
exactly the effects it declares, and a property test (`cmd/beak`, `TestE301FixProperty`) that
adds an undeclared effect to a function in many ways and checks that the E301 fix, applied
through `beak edit`, leaves a clean file. `docs/errors.md` is generated from the code table
(`go test ./internal/diag -update`) and `TestErrorsDoc` fails when it drifts. `-update` rewrites
goldens. M3 adds: interpreter unit tests (Float text, Dec rounding, SplitMix64 outputs, text
form, regex dialect, spec seeds and shrinking), a check that every example passes, the
conformance suite against its manifest (`testdata/conformance`, docs/conformance.md) run twice
for determinism, and CLI tests for `beak test` and `beak run`.
Fuzzing (`FuzzParse`, `FuzzFormat`, `FuzzSync`, `FuzzCheck`, `FuzzRun`) and benchmarks: see CLAUDE.md.
