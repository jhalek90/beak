# Beak runtime semantics (M3)

Status: implemented by the reference interpreter (`internal/interp`, milestone M3). Where
spec.md leaves a runtime detail open, this document fixes it; items that need the owner's
decision are open items in spec.md section 19 (41 onwards). Every emitter (M4 to M6) MUST match
this document, and the conformance suite (`testdata/conformance`, [conformance.md](conformance.md))
is its executable form.

## 1. Running code

The interpreter runs a type-checked program directly from its syntax tree and the checker's
types (`types.Info`): the types of expressions (to pick a record, enum case, `json.decode`
target or the zero of `sum`) and the runtime-check marks (`Info.Checks`, section 5). Type
arguments are erased: a generic function runs once for every instantiation.

- `beak test [PATH...]` checks first; a file with check errors does not run. Then every
  `example` and `spec` runs, each in a fresh interpreter with fresh default fakes.
- `beak run FILE FN ARG...` checks and calls one function with literal arguments (Beak
  expressions), default fakes, and prints the text form of the result.

**Evaluation order.** Left to right, depth first: operands before the operator, arguments
before the call (including `spawn` arguments, which the spawner evaluates), record fields and
list elements in source order, map literal entries in source order (a later duplicate key
replaces an earlier one). `and` and `or` short-circuit. A `match` evaluates its subjects once,
then tries arms in order; a guard runs only when the patterns match. Lines of an example or spec
run in order; a `given` binds its name for the lines after it.

**Calls.** A call to a named function: bind the parameters, check every `req` in order (a false
one traps `E613`), run the body, wait for the tasks the call spawned (section 6), then check
every `ens` in order with `result` bound (a false one traps `E614`). For a function whose
declared return type is `Opt<T>` or `Result<T,E>`, `result` is the `Some`/`Ok` payload, and the
`ens` lines are skipped on `None`/`Err` (D10). `x?` on `Some(v)`/`Ok(v)` gives `v`; on
`None`/`Err(e)` the enclosing function returns that value at once (no `ens` change: the `ens`
lines still run on the returned value as above). `return` inside a loop or a block `if`/`match`
leaves the function.

## 2. Numbers

**Int** is a signed 64-bit integer. `+ - *`, unary `-`, `abs` and `pow` trap `E611` when the
exact result leaves [-2^63, 2^63-1]. `/` truncates toward zero, `%` has the sign of the dividend
(`-7%3==-1`, `7%-3==1`). Division or remainder by zero traps `E612`. `-2^63/-1` traps `E611`;
`-2^63%-1` is `0`. Comparison is numeric.

**Big** is an arbitrary-precision integer: `/` truncates toward zero, `%` has the sign of the
dividend, by zero traps `E612`; nothing overflows.

**Float** is IEEE-754 binary64 with round-to-nearest-even. Division by zero gives `Inf`, `-Inf`
or `NaN`; nothing traps. `%` is the IEEE `fmod` (sign of the dividend). `==` and the order
operators follow IEEE (`NaN!=NaN`, every comparison with `NaN` is false). For sorting, map keys
and `min`/`max` over lists the order is total: `-Inf < ... < Inf < NaN`, all NaNs equal.

**Dec** is a decimal: an integer `u` and a scale `s >= 0`, the value `u * 10^-s`.

- A literal keeps its written scale (`12.50d` has scale 2; `1e3d` is `1000`, scale 0).
- `a+b` and `a-b` have scale `max(sa,sb)`; `a*b` has scale `sa+sb`. No rounding happens.
- Every result (and literal, `dec(x)`, `pow`, `div`) with more than 28 significant digits in `u`
  (the digits of `|u|`, `0` counting as one) traps `E611`.
- `div(a,b,places)` is `a/b` rounded half to even to exactly `places` digits after the point;
  `b==0` traps `E612`. (`div(2.5d,1d,0)==2d`, `div(3.5d,1d,0)==4d`, `div(-2.5d,1d,0)==-2d`.)
- `==` and the order compare values, not scales: `1.0d==1.00d`. A map keyed by `Dec` therefore
  treats them as one key (the first one stored keeps its scale, a later `put` replaces the value).

**Conversions** (`E617` = conversion out of range):

| call | result |
|---|---|
| `int(Float)` | truncates toward zero; `NaN`, infinities and values outside the Int range trap `E617` |
| `int(Dec)`, `int(Big)` | truncates toward zero; outside the Int range traps `E617` |
| `float(Int)`, `float(Big)`, `float(Dec)` | the nearest double (ties to even) |
| `dec(Int)`, `dec(Big)` | scale 0; more than 28 digits traps `E617` |
| `dec(Float)` | the shortest decimal that reads back to the same double, as in the Float text form but never in exponent form (`dec(0.1)` is `0.1`, `dec(2.50)` is `2.5`); `NaN`/infinities or more than 28 digits trap `E617` |
| `big(Float)` | truncates toward zero; `NaN`/infinities trap `E617` |
| `big(Dec)` | truncates toward zero |

**Parsing** gives `None` for anything but the exact syntax: `parse_int` takes
`[+-]?[0-9]+` within the Int range (no spaces, no `_`, no hex); `parse_float` takes
`[+-]?(digits[.digits]|.digits)([eE][+-]?digits)?` or exactly `NaN`, `Inf`, `-Inf` (a value too
large for a double gives an infinity); `parse_dec` takes `[+-]?[0-9]+(\.[0-9]+)?` with at most 28
significant digits, keeping the written scale.

`min(a,b)` gives `a` unless `b<a`; `max(a,b)` gives `a` unless `a<b`. Over a list, `min` and
`max` give the first of equal extremes, `None` for an empty list. `sum` of an empty list is the
zero of its element type (`0`, `0n`, `0.0`, `0d`).

## 3. Text form

`str(x)` and interpolation use the text form of spec.md 7.5; all forms are tight Beak literals.

| value | text |
|---|---|
| Int, Big | decimal digits with a leading `-` when negative |
| Float | see below |
| Dec | `u` with the point inserted `s` digits from the right, zero-padded (`0.05`, `-1.50`, `12`) |
| Str | as is at the top level; quoted inside lists, maps, records and cases |
| Bool, Unit | `true` `false`, `()` |
| List, Map | `[1,2]`, `{"a":1,"b":2}` in key order, `{}` |
| record | `Name{f:1,g:"a"}`, fields in declaration order, the unqualified type name |
| case | `Name` or `Name(1,"a")` (also `Some(1)`, `None`, `Ok(x)`, `Err(e)`) |
| Fn, Chan, Task | `<fn>`, `<chan>`, `<task>` (they have no literal; never compared) |

**Float text**: `NaN`, `Inf`, `-Inf`; `0.0` and `-0.0`; otherwise the shortest decimal digits
that read back to the same double (as by Go's `strconv.FormatFloat(x,'g',-1,64)` digit choice).
When `1e-6 <= |x| < 1e21` the plain form is used and an integral value gets `.0` (`3.0`,
`100000000000000000000.0`). Otherwise the exponent form `d[.ddd]e+N` / `d[.ddd]e-N`, with the sign
always written and no leading zeros in the exponent (`1e+21`, `1.5e+300`, `1e-7`, `1.25e-7`).

**Quoted strings** escape `"` as `\"`, `\` as `\\`, newline `\n`, tab `\t`, carriage return
`\r`, NUL `\0`, other control characters (below U+0020 and U+007F) as `\u{hex}` in lower case,
and `{` `}` as `{{` `}}`. Everything else is written as is (UTF-8).

## 4. Strings and collections

- `len(s)` counts code points; `at(s,i)` gives the code point at `i` as a one-character string,
  `None` when `i<0` or `i>=len(s)`; `slice(s,a,b)` gives code points `[a,b)` after clamping both
  ends to `[0,len(s)]`, and `""` when `a>=b`. `find(s,part)` gives the code-point index of the
  first occurrence (`Some(0)` for an empty part). No normalization is applied (D10).
- Comparison and sorting of strings are ordinal by code point (= UTF-8 byte order).
- `split(s,sep)` splits at every occurrence of `sep` (empty parts kept); an empty `sep` splits
  into code points. `join` puts `sep` between elements. `replace(s,old,new)` replaces every
  non-overlapping occurrence from the left; an empty `old` gives `s` unchanged.
- `lower` and `upper` change the ASCII letters `A-Z`/`a-z` only; `trim` removes ASCII whitespace
  (space, `\t \n \r \v \f`) at both ends. Other characters are kept as they are, so every target
  agrees regardless of its Unicode tables (open item 43).
- `x in xs` on a list is membership by `==`; `k in m` on a map is key membership.
- Lists: `slice(xs,a,b)` clamps like strings; `at(xs,i)` gives `None` outside `[0,len)`;
  `range(a,b)` is `[a,b)` and empty when `a>=b`; `reverse`, `first`, `last` as named; `sort` is
  stable ascending; `sort_by(xs,f)` is stable by `f`'s key; `distinct` keeps the first of equal
  elements in order; `count(xs,x)` counts elements `==x`; `fold(xs,init,f)` goes left to right;
  `any`/`all` stop at the first deciding element; `find` gives the first match; `flat_map`
  concatenates in order; `+` concatenates (lists and `Str`).
- Maps are kept sorted by key (spec.md 7.4); every walk (`for k,v in m`, `keys`, `values`,
  `entries`, text, JSON) is in ascending key order. Keys order as section 2 (numbers), strings
  ordinal, `false<true`, payload-free enum cases by declaration. `put` adds or replaces,
  `remove` of a missing key gives the map unchanged, `filter((k,v)=>...)` and `map((k,v)=>...)`
  keep keys and give a map. `group_by(xs,f)` gives a map from key to the elements with that key,
  in their list order.
- `==` is structural (records by type name and fields, cases by name and payload, lists in
  order, maps by keys and values); Dec by value, Float by IEEE.

## 5. Refinements and traps

The checker marks every expression whose value flows into a refinement type it could not prove
(`Info.Checks`, spec.md 10.2). After evaluating a marked expression the interpreter checks the
value against the target type: the top-level predicates, then inside it (list elements, map keys
and values, record fields and case payloads with the type arguments substituted). A violated
predicate traps `E615`; the diagnostic's `expected` is the target type and `got` the value.
`json.decode` checks the same way but gives `Err` (section 10).

A trap stops the example or spec case at once; code cannot observe or catch it. `beak test`
reports it with its code, the position of the expression (or of the line), and the node id of
the innermost line when the file has an id sidecar:

| code | trap |
|---|---|
| `E611` | Int overflow; Dec beyond 28 digits |
| `E612` | Int, Big or Dec (`div`) division or remainder by zero |
| `E613` / `E614` | a `req` / `ens` line was false |
| `E615` | a runtime refinement check failed |
| `E616` | `send` on a closed channel; `close` of a closed channel |
| `E617` | a conversion out of range |
| `E604` | deadlock: every task is blocked |
| `E901` | internal error in beak (a bug), or the step limit used by fuzzing |

## 6. Tasks, channels and the scheduler

Beak tasks are cooperative: exactly one runs at a time, and control passes only at the points
below, so a run is deterministic for a given schedule.

- `spawn f(args)` evaluates `f` and the arguments in the spawning task, creates the task (not yet
  running, appended to the task list) and records it in the innermost running named-function
  call (a lambda does not count as a call). The spawner goes on.
- **Blocking points**: `send` while the channel holds `max(cap,1)` values (an unbuffered channel
  also blocks the sender after the value is queued until a receiver took it); `recv` and
  `for x in ch` while the channel is empty and open; `wait(t)` until `t` ended; a `select`
  without `else` while no arm is ready; and the **structured wait** when a named function
  returns: it waits, in spawn order, for every task its call spawned (D10). An example or spec
  waits the same way for tasks spawned directly in it.
- A channel is a FIFO queue. `recv` gives `Some(v)` for the oldest value, or `None` once the
  channel is closed and empty (values sent before `close` are still received). `close` on a
  closed channel and `send` on a closed one trap `E616` (a sender blocked on a full channel that
  gets closed traps when it resumes).
- `select` evaluates the channel of every `recv` arm in source order, then takes the first ready
  arm in source order (a channel is ready when it holds a value or is closed); otherwise `else`
  runs; otherwise it blocks until an arm is ready and takes the first ready one.
- **Choosing the next task.** When the running task blocks or ends, the scheduler looks at all
  tasks in creation order (the example or spec itself is task 0), starting just after the current
  one and wrapping around, and collects those that are runnable (not ended, and not blocked or
  blocked on a condition that now holds). Under **schedule 0** it runs the first of them (round
  robin). Under **schedule k > 0** it draws one with a SplitMix64 generator seeded with `k`
  (index = `next() mod count`), and every task operation (`spawn`, `send`, `recv`, `close`,
  `select`, `wait`) also yields before it acts, so other interleavings are explored.
- **Deadlock.** When the running task blocks (or ends) and no task is runnable while some are
  blocked, the run traps `E604`.
- A trap inside any task ends the whole run with that trap (spec.md 9).
- **Schedule independence (E606).** An example that made a task or channel runs under
  schedules 0, 1, ..., S-1 (S = 3, `--schedules`); if the expect results, their `got` values or
  the trap differ from schedule 0, it fails with `E606`. Specs run under schedule 0 only.

## 7. Effect fakes

Every example and spec case starts with these fakes (spec.md 10.4); a `given` line whose name is
an effect module (`db`, `clock`, `random`, `env`, `fs`, `log`, `http`, `task`) and whose value is
a `Fake` installs it from that line on.

| effect | default | replaced by |
|---|---|---|
| `db` | an empty in-memory store | `memdb(tables)`: each table lists keys that exist but hold no value |
| `clock` | `clock.now()` is `0` | `fixed_clock(n)` |
| `random` | SplitMix64 seeded with `0` | `seeded(n)`: seeded with `n` (two's complement as unsigned) |
| `env` | empty: `env.get` gives `None` | (none yet, open item 39) |
| `fs` | an empty in-memory file system | `mem_fs(files)`: path to text |
| `log` | `log.info` appends the line to a capture (printed by `beak run`) | - |
| `http` | `http.get` gives `Err("http: no network in beak test (URL)")` | - |
| `task` | the scheduler of section 6 | - |

Store semantics: `db.has(t,k)` is `Ok(true)` when the key exists in table `t` (an unknown table
is empty); `db.insert(t,k,v)` stores `v`, replacing any value, and gives `Ok(())`;
`db.get(t,k)` gives `Ok(Some(v))` for a stored value, `Ok(None)` for a missing key, and
`Err(...)` for a key listed by `memdb` that holds no value; `db.delete` removes the key (`Ok(())`
also when it was missing). `fs.read(p)` gives `Ok(text)` or `Err("fs: no such file: p")`;
`fs.write(p,t)` replaces the file and gives `Ok(())`. Fakes never touch real files, databases,
clocks or networks. `http.reply(status,value)` is pure, not a fake: it gives
`Response{status,body:json.encode(value)}`.

## 8. The random generator: SplitMix64

`random.int`, schedules k > 0 and spec generators all use SplitMix64 (64-bit unsigned arithmetic
modulo 2^64):

```
state = state + 0x9e3779b97f4a7c15
z = state
z = (z xor (z >> 30)) * 0xbf58476d1ce4e5b9
z = (z xor (z >> 27)) * 0x94d049bb133111eb
next() = z xor (z >> 31)
```

Seed 0 gives `0xe220a8397b1dcdaf`, `0x6e789e6aa1b965f4`, `0x06c45d188009454f` first.
`random.int(from,to)` gives `from + (next() mod (to-from))` for `from < to` (the interval is
`[from,to)`, like `range`; the subtraction is taken as unsigned), and `from` when `to <= from`
without drawing (open item 42).

## 9. Regex dialect

`matches(s,p)` and `re` refinements are **full matches**: the pattern must match the whole string
(it is wrapped as `^(?:p)$`). Patterns use the common subset of RE2, Python `re` and .NET:

- literals and escapes `\. \\ \( \[ \{ \* \+ \? \| \^ \$ \t \n \r`, `.` (any character but
  newline), classes `[a-z0-9_]`, `[^...]`, `\d \D \w \W \s \S` (**ASCII only**: `\d` is `[0-9]`,
  `\w` is `[0-9A-Za-z_]`, `\s` is `[\t\n\v\f\r ]`), groups `(...)` and `(?:...)`, alternation `|`,
  greedy quantifiers `* + ? {n} {n,} {n,m}`.
- Not in the dialect: flags and named groups (`(?i)`, `(?P<n>...)`, any `(?` but `(?:`), Unicode
  classes `\p{..}`/`\P{..}`, `\Q...\E`, `\C`, `\A`, `\z`, POSIX classes `[[:alpha:]]`,
  backreferences and lookaround (RE2 rejects these anyway).

A pattern outside the dialect, or one that does not compile, never matches: `matches` gives
`false`. When the pattern is a string literal this is the check error `E223` (D11); only a
computed pattern reaches the runtime rule. Emitters must use ASCII-only classes (Python:
`re.ASCII` with `fullmatch`; .NET: `RegexOptions.ECMAScript` or explicit classes; Go: `regexp`
as is).

## 10. JSON

`json.encode(x)` is compact JSON (no spaces) with object members in the order below and strings
escaped as JSON requires (`"` `\` and control characters; `<`, `>` and `&` are not escaped;
non-ASCII is written as UTF-8):

| value | JSON |
|---|---|
| Int, Big | a number with all digits |
| Float | the Float text form (`1.0`, `1e+21`); `NaN` and infinities as `null` |
| Dec | a number with its scale (`12.50`) |
| Str, Bool | a string, `true`/`false` |
| Unit | `null` |
| List | an array |
| Map | with `Str` keys an object in key order; otherwise an array of `[key,value]` pairs in key order |
| record | an object with the fields in declaration order |
| `Opt` | the value for `Some(x)`, `null` for `None` |
| `Result` | `{"ok":x}` or `{"err":e}` |
| other case | `"Name"` without payload; `{"Name":[fields...]}` with one |

`json.decode(text)` parses one JSON value (surrounding whitespace allowed, nothing after it) and
builds the target type, the `T` of `Result<T,Str>` the checker inferred, with the same mapping.
Numbers must fit: Int needs an integer in range (no fraction or exponent), Float any number, Dec
at most 28 digits (exponents allowed; the scale follows the text). A record needs every field
except `Opt` fields (missing means `None`); unknown members are ignored. Every refinement is
checked. Any problem gives `Err("json: PATH: ...")`, never a trap.

## 11. Specs: generators and shrinking

A spec runs `N` cases (100; `--cases N` or `cases=N` under `[test]` in `beak.toml`). The seed is
`--seed N` or, by default, FNV-1a 64 of the module name, a zero byte and the spec name; it is
printed with every failure. One SplitMix64 stream serves the whole spec; case `c` (0-based)
draws its parameters in `forall` order with size `c`:

- **Int and Big**: a window `[-(2+10c), 2+10c]`, intersected with the comparison and range
  predicates (a bound `>a` is `>=a+1`); when the predicates lie outside the window the window
  moves to their near end. Then `next() mod 8`: 0 gives the low end, 1 the high end, otherwise
  `low + next() mod (high-low+1)`.
- **Float**: an Int draw as above, then with `next() mod 2 == 0` plus `(next() mod 100)/100`
  (capped at the high end). **Dec**: an Int draw over the window times 100, scale 2.
  **Bool**: `next() mod 2 == 1`. **Unit**: `()`.
- **Str**: with an `re` predicate, a random string of the pattern's syntax tree (Go
  `regexp/syntax`, simplified: alternatives and class members uniform, a surrogate becomes `a`,
  `.` one of `abcxyz019`, `*` 0 to 4 repeats, `+` 1 to 4, `?` 0 or 1, `{n,}` n to n+4); otherwise
  a length drawn from the window `[0, min(8, 1+c/4)]` (or the `len` predicates) and characters
  drawn from `abcxyzABZ019 _-.é€`.
- **List, Map**: a length drawn like a Str length, then elements (maps: keys until that many are
  distinct, at most `10n+10` tries).
- **Records**: fields in order. **Enums**: a case `next() mod count` (deeper than 3 levels, the
  first case without fields); `Opt`: `None` when `next() mod 4 == 0`.
- A drawn value that violates its refinements (`!=`, `re` with `len`, nested predicates) is
  drawn again, up to 100 times; then the spec fails with `E603` "cannot generate".

**Shrinking.** On the first failing case (an expect false or any trap) the input shrinks
greedily: for each parameter in order, try its candidates in order and accept the first that
still satisfies the refinements and still fails with the same code; repeat until no candidate
is accepted (at most 1000 accepted steps). Candidates, simplest first:

- Int, Big: the target (0, or the refinement's bound nearest to 0), then halfway toward it, then
  one step toward it. Float: `0.0`, the truncated value, half of it truncated. Dec: zero at the
  same scale, the truncated value. Bool: `false`.
- Str: `""`, the first half, the second half, each string with one code point removed, each
  with one code point replaced by `a`.
- List: `[]`, the halves, each list with one element removed, then each element shrunk.
- Map: `{}`, each map with one entry removed, each value shrunk.
- Record: each field shrunk. Case: each earlier case without fields, then each payload field
  shrunk.

The failure is `E603` with the shrunk input in text form (`n=10`, `p=Pt{x:5,y:0}`), the seed,
the case number, the number of shrink steps and the failing line's own code and message.

## 12. Examples

An `expect` line that is false is `E601`; when it is a comparison, both sides are evaluated
once, `got` is the left side and `expected` the right side, in text form (strings quoted). An
example keeps running after a failed `expect` (every failure is reported); a trap ends it.
`beak test` prints the diagnostics, one summary line per file and a total, and exits 1 when
anything failed (spec.md 12).
