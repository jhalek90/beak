# The canonical format

Status: **decided** where it restates D6, D7 and D10 (grammar.md section 2.7); the details marked
*(proposed)* were fixed while building the formatter (M1b) and stand until the owner changes them.

`beak fmt` prints every program in exactly one form. The formatter (`internal/format`) works on
the syntax tree, never on the source text, so the output depends only on the program: two
spellings of one program format to the same bytes. It is deterministic and idempotent
(`fmt(fmt(x)) == fmt(x)`), and formatting never changes the tree (parse, format, parse gives the
same tree, spans aside). The tests check both on every example and test program, and a fuzz
target checks them on any input the parser accepts.

## 1. Lines and blank lines

- Lines end with `\n`; the file ends with exactly one `\n`. No tabs. No trailing spaces, except
  inside a multi-line raw string (its content is kept byte for byte).
- Indentation is 2 spaces per block level. Block children (fields, block enum cases, `intent`,
  `req`, `ens`, statements, `given`, `expect`, `forall`, arms, table rows) sit at their parent's
  indentation + 2.
- One blank line after the module header, one blank line between the `use` lines and the first
  definition, one blank line between top-level definitions. `use` lines follow each other with no
  blank line. No blank lines inside a definition.
- Order in a file: module header (`module`, `intent`, `needs`), `use` lines, definitions in the
  author's order. Order in a function: signature, `intent`, `req` lines, `ens` lines, body.

## 2. Tight spacing

No space around operators (`+ - * / % == != < <= > >= = => -> |> |`), after `,` or `:`, or
inside brackets. Exactly one space stays in these places and nowhere else:

| where | example |
|---|---|
| after a keyword that something follows | `let x`, `fn f`, `return x`, `not a`, `spawn w(1)`, `needs none`, `for x`, `expect f(x)` |
| around the word operators `and`, `or`, `in`, `is` | `a and b`, `k in m`, `x is Red` |
| around `then` and `else` in an inline if | `if c then a else b` |
| before the `if` of a guard | `Some(v) if v>0->v` |
| in `for` between the binders and `in` | `for k,v in m` |
| between `len` and a range, and after `re`, in a refinement | `Str{len 3..8,re r"[A-Z]+"}` but `Str{len>=1}` |
| between two minus signs | `a- -b`, `- -x` (`--` would start a note) |
| between a closing `>` and `=` | `let m:Map<Str,Int> ={}`, `type Box<T> =List<T>` (no `>=`) |

A keyword followed by `(` keeps its space: `not (a or b)` *(proposed)*. A keyword with nothing
after it on the line has no space: `return`, `break`, `select`, `else`; and `else->` in a select
arm.

## 3. Line breaking

- One statement per line. Lists, maps, records, calls, lambdas, inline `if` and inline `match` stay
  on one line however long they are. There is **no line-width limit** (grammar.md 2.7, D10); see
  open item 12 in spec.md section 19.
- **Pipelines** (D6, D10): a chain of three or more `|>` stages that is a whole statement, or the
  whole right side of `let`, `var`, an assignment or `return`, puts each stage on its own line at
  the statement's indentation + 2, starting with `|>`. The head stays on the statement's line.
  Pipelines with fewer stages, pipelines inside other expressions (call arguments, operands,
  `given`, `expect`, `req`, `ens`, arm values) stay on one line.

  ```
  let three=xs
    |>filter(x=>x>0)
    |>map(x=>x*2)
    |>sum
  let two=xs|>filter(x=>x>0)|>sum
  f(xs|>a|>b|>c)
  ```

- **Line-ending expressions** (block `if`, block `match`, tables) end their line; their blocks sit
  at the indentation of the line where they start + 2. `else if` and `else` lines of a block `if`
  sit at that line's indentation:

  ```
  let grade=if total>50
    "high"
  else
    "low"
  ```

- **Enums** (D10): an enum without payloads is one line, `enum Step=A|B|C`. An enum with any
  payload is one case per line with a leading `|`. An enum without payloads whose cases carry notes
  is also one case per line, because the notes must stay with their cases (D7) *(proposed)*.
- A block arm or select arm whose body is a block puts `->` at the end of its line and the block
  below it; an arm with an expression body keeps it on the line: `None->0`.

## 4. Notes

- Every note is on its own line, directly above the node it belongs to, at that node's
  indentation (D7). A note written after code on the same line moves above that line's node.
- A note at the end of a block (no node after it) is printed after the block's last node, at that
  node's indentation, and stays attached to it.
- Note text is kept as written, without trailing spaces.

## 5. Parentheses, shorthand and what is kept

### Parentheses

The formatter drops the parentheses the author wrote and prints exactly the ones the precedence
rules need (grammar.md section 4.5): an operand whose operator binds looser than its position gets
parentheses, every other operand none. So `((a+b))*(c)` becomes `(a+b)*c`, `a-(b-c)` keeps its
parentheses, `not (a)` becomes `not a`, `-(-x)` becomes `- -x` and `f((x=>x),(y))` becomes
`f(x=>x,y)`. A few places need parentheses for another reason, and keep them:

- comparisons do not chain: `(a<b)==c`;
- a lambda, inline `if`, inline `match` or `spawn` reaches as far right as it can, so as an operand
  it is parenthesized: `(if c then 1 else 2)+1`, `(x=>x)(1)`;
- an inline match that is not the last thing before a `|` or `,` of an enclosing inline match takes
  the arms after it, so it is parenthesized: `match x|A->(match y|B->1|C->2)|D->3`;
- before a call or a field, a case without payload (`(Red).x`, `(Red)(1)`) and a field shorthand
  (`(.a).b`) keep them, since `Red(1)` would be a case with payload and `.a.b` one shorthand;
- an expression in a string interpolation that starts with `{` (a map literal) is parenthesized,
  since `{{` is a literal brace;
- types: written parentheses go, except around a function type that is followed by effects that
  are not its own: `fn f()->(Fn(Int)->Int)!{db}` (effects after a function type always belong to
  it).

### Field shorthand

A record field whose value is the variable of the same name is always written in shorthand:
`Report{order:order,n:(n),m:k}` becomes `Report{order,n,m:k}`.

### What the formatter keeps

The formatter keeps the other choices the tree records, so these are part of the program text, not
of the layout *(proposed; spec.md section 19, item 13)*:

- number spelling (`1_000`, `0x1F`, `12.50d`);
- string form (plain, raw, raw block) and escapes; inside a plain string only the expressions in
  `{...}` are reprinted (`"{ a + 1 }"` becomes `"{a+1}"`); a raw block string keeps its lines
  byte for byte, including the indentation of its content and closing line;
- qualified (`Signal.Success`) versus bare case names.

A lambda with one parameter is written without parentheses (`a=>a`); with none or several, with
them (`()=>1`, `(a,b)=>a`).

## 6. Line endings and `--check`

The formatter writes `\n`. A file whose only difference from the canonical text is `\r\n` line
endings counts as canonical: `beak fmt --check` accepts it and `beak fmt` does not rewrite it (a
Windows checkout with `core.autocrlf` stays clean). The checksum in the id sidecar is computed on
the canonical (`\n`) text, so it is the same on every checkout.

## 7. Implementation notes

`format.File(tree)` returns the text and, for every line-level node, the range of output lines it
covers (`Result.Lines`); the id sidecar and the edit view use that map. `format.Source(name, src)`
parses and formats. `ast.Equal` compares two trees the way the round-trip test does: spans, ids,
note positions, written parentheses, the field shorthand and the layout flags the formatter decides
(`EnumDecl.Block`, `Lambda.Parens`) are ignored.

Performance (`go test ./internal/format -run '^$' -bench .`): the biggest example repeated 200
times (about 420 KB) formats in about 6 ms, and parses and formats in about 20 ms (one run on a
desktop CPU under about 80% load from other work, so the numbers are rough).
