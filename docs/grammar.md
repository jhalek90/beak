# Beak grammar, syntax A (v0.2)

Status: **decided**. It writes down decisions D4 (style A), D6 (tight canonical format), D7
(comments), D9 (literals) and D10 (the answers to the v0.2 open items) from
[decisions.md](decisions.md) as a formal grammar. A few details no decision covers are still marked
*(proposed)*; they stand until the owner changes them.

The grammar is meant for a hand-written recursive-descent parser in Go. It is LL(1) except at the
few places listed in [section 6](#6-lookahead). The lexer produces `NEWLINE`, `INDENT` and
`DEDENT` tokens the way Python's does, so the parser never looks at whitespace.

Notation (EBNF, ISO-ish): `=` defines, `|` separates alternatives, `[ x ]` is optional, `{ x }`
repeats zero or more times, `"x"` is a literal token, `UPPER_CASE` names come from the lexer, `(* *)`
is a remark. The plain EBNF, without the prose, is in [grammar.ebnf](grammar.ebnf).

## 1. Source files

- A source file is UTF-8 without a byte-order mark. Its extension is `.beak`. One file holds one
  module.
- Lines end with `\n`. The lexer also accepts `\r\n` and treats it as `\n`; a lone `\r` is
  whitespace. The formatter writes `\n`.
- Tabs are an error outside string literals (`E101`). Indentation is spaces only.
- The canonical file ends with exactly one `\n` and has no trailing spaces.

## 2. Lexical rules

### 2.1 Identifiers

```
LOWER = ( "a".."z" | "_" ) { "a".."z" | "0".."9" | "_" } ;   (* values, functions, fields, modules, effects *)
UPPER = "A".."Z" { "a".."z" | "A".."Z" | "0".."9" } ;       (* types and enum cases *)
```

- Identifiers are ASCII. The case of the first letter is part of the grammar: types and enum cases
  start with an upper-case letter, everything else starts with a lower-case letter or `_`. This keeps
  the parser LL(1) where a name could start either a type or a value.
- `_` on its own is the wildcard (`WILD`), not an identifier. A name that starts with `_` is private
  to its module *(proposed)*.
- Keywords are reserved everywhere and cannot be used as names. The built-in type names (`Int Big
  Float Dec Str Bool Unit List Map Opt Result Chan Task Fn Entry Request Response`) are predeclared
  and cannot be redefined (`E207`).

### 2.2 Keywords

```
module  intent  needs  use  type  enum  fn  req  ens  result
let  var  if  then  else  match  for  in  while  break  continue  return
and  or  not  is  true  false
spawn  select
example  spec  given  expect  forall
```

35 keywords. `req`, `ens` and `result` are reserved by D8, so no parameter or variable can be named
`req` (the clash the experiment found is solved by reservation). Some other words are **contextual**:
they mean something only in one place and are ordinary names elsewhere: `none` (after `needs`), `len`
and `re` (inside a refinement), `all` (after a type name: `Step.all`), `recv` (in a `select` arm).

### 2.3 Literals (D9)

```
DIGITS   = digit { [ "_" ] digit } ;                 (* "_" only between digits: 1_000 *)
HEXDIGS  = hexdigit { [ "_" ] hexdigit } ;
INT      = DIGITS | "0x" HEXDIGS ;                   (* Int, 64-bit signed *)
BIG      = INT "n" ;                                 (* Big: 123n, 0xFFn *)
FLOAT    = DIGITS "." DIGITS [ EXP ] | DIGITS EXP ;  (* Float: 1.5, 1e3, 2.5e-3 *)
EXP      = ( "e" | "E" ) [ "+" | "-" ] DIGITS ;
DEC      = DIGITS [ "." DIGITS ] "d" ;               (* Dec: 12.50d, 5d; keeps its scale *)
```

- A number has digits on both sides of a `.`: `1.` and `.5` are errors. So `1..10` lexes as
  `1` `..` `10`, never as a float.
- The suffixes `n` and `d` follow the digits with no space. `d` is only a suffix on decimal digits:
  `0x1Fd` is the hex number `0x1FD`.
- There are no negative literals. `-1` is unary minus applied to `1`; the checker folds it.
- An `INT` literal must fit in a signed 64-bit integer (`E104`); write bigger values with the `n`
  suffix. The check runs after a unary minus is folded into the literal, so the minimum
  `-9223372036854775808` can be written. Hex literals are signed too: `0x7FFFFFFFFFFFFFFF` is the
  largest. A malformed number (`1.`, `1_`, `0x`) is also `E104`.

Strings:

```
STRING     = '"' { char | escape | "{{" | "}}" | "{" expr "}" } '"' ;
escape     = "\" ( '"' | "\" | "n" | "t" | "r" | "0" | "u{" hexdigit { hexdigit } "}" ) ;
RAW        = 'r"' { any char except '"' and newline } '"' ;
RAW_BLOCK  = 'r"""' { any char } '"""' ;
```

- A plain string is one line. `{expr}` interpolates the value's text form (`str`); `{{` and `}}` are
  literal braces. Inside `{...}` the lexer counts brace depth to find the closing `}` (so
  `{Tally{written:1}}` works; `}}` is not an escape there). The expression may not contain a string
  literal, a note or a newline, and cannot start with `{` (that would be the `{{` escape) (`E105`).
  An unescaped `}` on its own, and an unterminated string, are `E105` too. Interpolation is not
  allowed in `intent`, literal patterns or refinement predicates (`E105`).
- `r"..."` is raw: no escapes, no interpolation, and it cannot contain `"`. Use it for regexes.
- `r"""..."""` is raw and may span lines (JSON samples, text fixtures). If the opening `r"""` is
  followed directly by a newline, that newline is not part of the value. The indentation of the line
  holding the closing `"""` is removed from the start of every content line, and the newline before
  that line is not part of the value either (the C# raw-string rule) *(proposed)*. A content line
  indented less than the closing `"""` is `E105`. The lexer reads a
  string as one token, so newlines inside it never produce `NEWLINE`, `INDENT` or `DEDENT`.

`true` and `false` are keywords. There is no `null` literal.

### 2.4 Operators and punctuation

```
|>  ->  =>  ==  !=  <=  >=  ..  !{
+  -  *  /  %  <  >  =  |  .  ,  :  ?  (  )  [  ]  {  }
```

The lexer takes the longest match (`|>` before `|`, `!=` and `!{` before `!`; a lone `!` is an
error (`E107`), since negation is `not`). There is no `>>` token, so `List<List<Int>>` needs no special case.
One case does need the parser: when a type or type-parameter list closing with `>` is followed by
`=`, as in `let m:Map<Str,Int>={}`, `type Box<T>=...` or `enum Pair<T>=...`, the lexer sees `>=`.
When the parser expects the `>` that closes a `<...>` list and finds `>=`, it takes the `>` and
leaves `=` (the way Java and Rust split `>>`). The formatter writes a space between any closing `>`
and a following `=` (`let m:Map<Str,Int> ={}`, `type Box<T> =List<T>`) so the text never reads as a
comparison (D10).

### 2.5 Agent notes (D7)

```
NOTE = "--" { any char except newline } ;
```

- `--` starts a note anywhere outside a string, and the note runs to the end of the line. There are
  no block comments, doc comments or other comment forms. `#` is not a token in canonical text
  (`E102`); see section 2.8 for the edit view.
- A note is a token the parser keeps beside the tree (trivia): it is attached to the **next** node.
  A note after code on the same line is accepted, and the formatter moves it to its own line above
  that line's node, at the node's indentation. Several note lines in a row attach together.
- A note at the end of a block, with no node after it, attaches to the block's last node.
- Because `--` always starts a note, `a - -b` must keep its space; the formatter never writes `--`
  inside an expression.

### 2.6 Lines, indentation and continuation

The lexer turns physical lines into logical lines and emits `NEWLINE` at the end of each logical
line. Indentation works like Python's, with these rules:

1. Blank lines and lines holding only a note do not produce `NEWLINE`, `INDENT` or `DEDENT`.
2. Indentation is a multiple of 2 spaces (`E103` otherwise). Each logical line's indentation is
   compared with a stack: deeper by exactly 2 pushes and emits `INDENT`; equal emits nothing;
   shallower pops and emits one `DEDENT` per level and must land on a level on the stack (`E103`).
   Deeper by more than 2 is `E103`, except on a continuation line (rule 4).
3. **Brackets join lines.** While a `(`, `[` or `{` is open, newlines and indentation are ignored.
   The canonical formatter never breaks a line inside brackets, but the parser accepts it.
4. **A line that starts with `|>` continues the previous line.** The lexer looks at the first
   non-blank characters of the next line; if they are `|>`, it emits no `NEWLINE` and no indent
   token. Blank lines and note lines may sit between the two lines. The continuation line must be
   indented deeper than the line that started the statement, by a multiple of 2 (`E103`);
   canonical form is exactly +2 (D6).
5. There is no other continuation: no backslash, and no trailing operator. Wrap a long condition in
   parentheses.
6. At the end of the file the lexer emits `NEWLINE` (if the last line had content) and then a
   `DEDENT` for every open level.

### 2.7 Canonical tight format (D6)

`beak fmt` writes exactly one spelling of every program. [format.md](format.md) states every rule
in full, with examples, and lists what the formatter keeps as written (spec.md section 19, items
12 and 13):

- 2-space indentation, one statement per line, no trailing spaces, one blank line between top-level
  definitions, no blank lines inside a definition, notes kept on their own lines (D7).
- **Tight spacing:** no space around operators (`+ - * / % == != < <= > >= = => -> |> |`), after
  `,` or `:`, or inside brackets. A space stays only where two words would otherwise merge: after a
  keyword (`let x`, `fn f`, `needs none`, `not x`, `a and b`, `x is Create`, `k in m`,
  `if c then a else b`), and between `len`/`re` and their argument in a refinement. There is no
  space before `!{`. Two more exceptions: `- -x` keeps a space (section 2.5) and a closing `>` of a `<...>` list
  keeps a space before `=` (section 2.4). A keyword keeps its space before `(`: `not (a or b)`
  *(proposed)*.
- **Parentheses and shorthand:** the formatter prints exactly the parentheses precedence needs
  (section 4.5), never redundant ones (`not (a)` becomes `not a`), and writes a field whose value
  is the variable of the same name in shorthand (`Report{order}`).
- **Pipelines:** a pipeline with three or more `|>` stages that is a whole statement, or the whole
  right side of `let`, `var`, an assignment or `return`, puts each stage on its own line, starting
  with `|>`, at the statement's indentation +2. Shorter pipelines, and pipelines inside other
  expressions, stay on one line (D10).
- **Enums:** an enum whose cases have no payload is written on one line (`enum Step=A|B|C`); an enum
  with any payload is written one case per line with a leading `|` (D10, the rule for D6's "long
  enums"). An enum without payloads whose cases carry notes keeps one case per line, so the notes
  stay with their cases *(proposed)*.
- **Tables** (section 4.9) are written one row per line. Nothing else spans lines: lists, maps,
  records and calls stay on one line however long they are (there is no line-width limit).
- Order inside a function: `intent`, then `req` lines, then `ens` lines, then the body. Order in a
  file: `module` header, `use` lines, then definitions in the author's order (the formatter does not
  reorder definitions).
- Number literals keep the author's spelling (`1_000`, `0x1F`); string literals keep their form
  (plain or raw).

### 2.8 Edit view (D5)

The canonical text carries no ids. `beak show --ids` prints an **edit view**: the same text with
` #<id>` appended to the first line of every node that has an id (section 5.2 of `spec.md` lists the
node kinds; [ids.md](ids.md) the exact list). An id is 1 to 3 base-36 characters (`#7`, `#1k`).
A node whose first line ends inside a multi-line raw string gets its id on the line that closes the
string *(proposed)*. The cases of a one-line enum and the arms of an inline match have ids too; when
several nodes share a line, their ids follow in source order, the line's own node first
(`enum Step=A|B #2 #3 #4`). The first line of the view is a note `-- <file> sum <checksum>`. The edit view
is for reading only; the parser accepts it only in `beak sync --from-view` (*proposed*, not built
yet), and everywhere else `#` is `E102`.

## 3. Modules, imports and top-level definitions

```
file        = module_head { use_line } { top_def } ;
module_head = "module" LOWER NEWLINE INDENT intent_line [ needs_line ] DEDENT ;
intent_line = "intent" STRING NEWLINE ;              (* a plain string; interpolation not allowed *)
needs_line  = "needs" ( "none" | effect { "," effect } ) NEWLINE ;
effect      = LOWER [ "." LOWER ] ;                  (* db, db.read, http *)
use_line    = "use" LOWER NEWLINE ;
top_def     = type_def | enum_def | fn_def | example_def | spec_def ;
```

- The module name equals the file name without `.beak` (`E801` otherwise).
- `intent` is required on the module (D7: intent strings describe modules and functions).
- `needs` is optional (D8): when present it caps the effects of every function in the module;
  when absent the toolchain infers the union and `beak show` prints it.
- `use orders` makes the module `orders` of the same project visible as `orders.name`. Prelude
  modules (`json`, `http`, `db`, `clock`, `random`, `env`, `fs`, `log`) need no `use`.

## 4. Grammar

### 4.1 Types

```
type_def    = "type" UPPER [ type_params ] ( "=" type NEWLINE | NEWLINE INDENT field { field } DEDENT ) ;
field       = LOWER ":" type NEWLINE ;
enum_def    = "enum" UPPER [ type_params ]
              ( "=" case { "|" case } NEWLINE
              | NEWLINE INDENT "|" case NEWLINE { "|" case NEWLINE } DEDENT ) ;
case        = UPPER [ "(" field_decl { "," field_decl } ")" ] ;
field_decl  = LOWER ":" type ;
type_params = "<" UPPER { "," UPPER } ">" ;

type        = base_type [ refinement ] | fn_type | "(" type ")" ;
base_type   = [ LOWER "." ] UPPER [ "<" type { "," type } ">" ] ;   (* Int, List<T>, orders.Event *)
fn_type     = "Fn" "(" [ type { "," type } ] ")" "->" type [ effects ] ;
refinement  = "{" pred { "," pred } "}" ;            (* all predicates must hold *)
pred        = cmp_op literal
            | literal ".." literal                   (* inclusive range *)
            | "len" ( cmp_op INT | INT ".." INT )
            | "re" ( RAW | STRING ) ;                (* full match; STRING must not interpolate *)
cmp_op      = "==" | "!=" | "<" | "<=" | ">" | ">=" ;
literal     = [ "-" ] ( INT | BIG | FLOAT | DEC ) | STRING | RAW | "true" | "false" ;
effects     = "!{" effect { "," effect } "}" ;
```

- `type Name` followed by an indented field list is a **record**. `type Name=T` is an **alias**; an
  alias of a refined type is a **refinement type** (`type Qty=Int{>=0}`).
- `Fn` is a reserved type name (like `Int`); function types are the only types that can carry effects.
  Effects after a `Fn` type always belong to it (greedy). A function that returns a function and has
  effects of its own parenthesizes the return type: `fn f()->(Fn(Int)->Int)!{db}`.
- **Refinement braces versus record braces:** a `{` directly after a type, in a type position
  (after `:`, `->`, inside `<...>`, after `type X=`), is always a refinement. A record literal is
  always `UPPER{` in an expression position. The parser always knows which position it is in, so
  there is no ambiguity, and refinements never contain field names.
- Built-in types: `Int Big Float Dec Str Bool Unit List<T> Map<K,V> Opt<T> Result<T,E> Chan<T>
  Task<T> Fn(...)`, plus prelude records `Entry<K,V>` (`key`, `value`), `Request`, `Response`.
- Refinements apply to `Int Big Float Dec` (comparisons and ranges), `Str` (`len`, `re`) and
  `List`/`Map` (`len`). Anything else is `E203`.

### 4.2 Functions

```
fn_def   = "fn" LOWER [ type_params ] "(" [ param { "," param } ] ")" [ "->" type ] [ effects ]
           NEWLINE INDENT [ intent_line ] { "req" expr NEWLINE } { "ens" expr NEWLINE }
           stmt { stmt } DEDENT ;
param    = LOWER ":" type ;
```

- No `-> T` means the function returns `Unit`. Effects come last on the signature line (D8):
  `fn handle(r:Request)->Response!{db.read,db.write}`.
- `intent` is required on every function whose name does not start with `_`, and optional on
  private ones (D10, `E220`, a check after parsing). The formatter keeps it first.
- In `ens`, the name `result` is the return value. Contracts may call only pure functions (D8).

### 4.3 Statements

```
stmt        = let_stmt | var_stmt | assign_or_expr | if_stmt | for_stmt | while_stmt
            | match_stmt | select_stmt | "break" NEWLINE | "continue" NEWLINE
            | "return" [ expr_line ] NEWLINE ;
let_stmt    = "let" binder [ ":" type ] "=" expr_line NEWLINE ;
var_stmt    = "var" LOWER [ ":" type ] "=" expr_line NEWLINE ;
binder      = LOWER | WILD ;                         (* let _=f(x) discards a value on purpose *)
assign_or_expr = expr_line [ "=" expr_line ] NEWLINE ;  (* if "=" follows, the left side must be a LOWER name *)
if_stmt     = "if" expr block { "else" "if" expr block } [ "else" block ] ;
for_stmt    = "for" binder [ "," binder ] "in" expr block ;
while_stmt  = "while" expr block ;
block       = NEWLINE INDENT stmt { stmt } DEDENT ;
expr_line   = expr | block_if | block_match ;
```

- `for x in xs` walks a `List` in order; `for k,v in m` walks a `Map` in sorted key order (D3);
  `for x in ch` receives from a `Chan` until it is closed (D1).
- An **expression statement** must have type `Unit`. A value you do not want is discarded with
  `let _=...`. Ignoring a `Result` silently is therefore impossible (`E210`).
- The last statement of a function body, if it is an expression, is the return value; `return`
  leaves early.
- `block_if` and `block_match` (below) are the block forms used as values: on the right of `let`,
  `var`, `=` and `return`, or as the last statement of a body.
- A statement that starts with `if`, `match` or `select` is parsed by `if_stmt`, `match_stmt` or
  `select_stmt`, never by `assign_or_expr`. At statement level `else` is optional; where the `if` is
  a value it is required (`E202`). After an `if` condition, `then` chooses `inline_if` and `NEWLINE`
  the block form.
- **Line-ending expressions.** `block_if`, `block_match` and tables (section 4.9) end with an
  indented block, so they consume the end of their line. When an expression ends with one of them,
  the `NEWLINE` that the enclosing rule expects has already been read and is skipped, and the
  expression ends there: no operator, postfix, `,` or argument after the closing `DEDENT` continues
  it, even if the next line starts with `-` or `(`. A line-ending expression must be the last thing
  on its line: `let x=match y` is fine, `f(match y` + arms is not (`E109`).

### 4.4 If and match

```
block_if    = "if" expr block { "else" "if" expr block } "else" block ;  (* as a value, else is required *)
inline_if   = "if" expr "then" expr "else" expr ;

match_stmt  = block_match ;
block_match = "match" expr { "," expr } NEWLINE INDENT arm { arm } DEDENT ;
arm         = patterns [ "if" expr ] "->" ( expr_line NEWLINE | block ) ;
inline_match = "match" expr { "," expr } "|" inline_arm { "|" inline_arm } ;
inline_arm  = patterns [ "if" expr ] "->" expr ;

patterns    = pattern { "," pattern } ;              (* one pattern per scrutinee *)
pattern     = WILD | LOWER | literal | case_pat ;
case_pat    = [ UPPER "." ] UPPER [ "(" pattern { "," pattern } ")" ] ;
```

- After the scrutinees, `NEWLINE` starts block arms and `|` starts inline arms (LL(1)).
- A block arm's body is an expression on the same line or an indented block under `pat ->`.
- Inline arms are for one-line uses such as lambdas: `match get(m,k)|Some(v)->v|None->0`. An inline
  arm's body runs to the next `|` at the same bracket depth, or to the end of the enclosing
  expression. A nested inline match takes all the arms that follow it, so parenthesize it.
- Guards: `Ready(a),Failure if a>=p.max_attempts->...`. Arms are tried top to bottom.
- Matches must be exhaustive (`E211`). There are no or-patterns, record patterns or list patterns
  in v1 (use `_`, guards or nested matches).
- Payload patterns are positional, in declaration order.

### 4.5 Expressions and precedence

From loosest to tightest:

| level | operators | associativity |
|---|---|---|
| 1 | lambda `=>`, `inline_if`, `inline_match`, `spawn` | extend as far right as possible |
| 2 | `or` | left |
| 3 | `and` | left |
| 4 | `not` (prefix) | right |
| 5 | `== != < <= > >=`, `in`, `is` | **none**: `a<b<c` is `E106` |
| 6 | `\|>` | left |
| 7 | `+ -` | left |
| 8 | `* / %` | left |
| 9 | unary `-` | right |
| 10 | postfix: call `f(x)`, field `.x`, `?` | left |

`|>` sits between arithmetic and comparison (as in Elixir): `a+b|>f` is `f(a+b)` and
`xs|>len==0` is `len(xs)==0`.

```
expr        = lambda | inline_if | inline_match | spawn_expr | or_expr ;
spawn_expr  = "spawn" postfix ;                      (* the postfix must end in a call *)
or_expr     = and_expr { "or" and_expr } ;
and_expr    = not_expr { "and" not_expr } ;
not_expr    = "not" not_expr | cmp_expr ;
cmp_expr    = pipe_expr [ ( cmp_op | "in" ) pipe_expr | "is" case_ref ] ;
pipe_expr   = add_expr { "|>" pipe_target } ;
pipe_target = name_ref [ "(" [ args ] ")" ] [ "?" ] ;   (* a|>f(b) is f(a,b); a|>f is f(a); a|>f? is f(a)? *)
add_expr    = mul_expr { ( "+" | "-" ) mul_expr } ;
mul_expr    = unary { ( "*" | "/" | "%" ) unary } ;
unary       = "-" unary | postfix ;
postfix     = primary { "(" [ args ] ")" | "." LOWER | "." UPPER upper_tail | "?" } ;
              (* "." UPPER only after a module name: orders.Event{...}, orders.Status.Open *)
args        = expr { "," expr } ;
name_ref    = LOWER [ "." LOWER ] ;                  (* f, json.decode, orders.summarize *)
case_ref    = [ UPPER "." ] UPPER ;

primary     = LOWER                                  (* a name; a following "=>" makes it a lambda, see 6 *)
            | literal_expr
            | "result"                               (* only inside ens *)
            | "(" expr ")"
            | "[" [ args ] "]"                       (* list *)
            | "{" [ map_entry { "," map_entry } ] "}"   (* map; {} is the empty map *)
            | "." LOWER { "." LOWER }                (* field shorthand: .order is x=>x.order *)
            | UPPER upper_tail ;
upper_tail  = "{" [ field_init { "," field_init } ] "}"   (* record literal *)
            | "[" LOWER { "," LOWER } "]" NEWLINE INDENT row { row } DEDENT   (* table, 4.9 *)
            | "(" args ")"                           (* case with payload: Some(x), Update(k,1,2) *)
            | "." UPPER [ "(" args ")" ]             (* qualified case: Signal.Success *)
            | "." "all"                              (* every case of a payload-free enum, in order *)
            | (* nothing *) ;                        (* bare case: None, Placed *)
map_entry   = expr ":" expr ;
field_init  = LOWER [ ":" expr ] ;                   (* Report{order} is Report{order:order} *)
literal_expr = INT | BIG | FLOAT | DEC | STRING | RAW | RAW_BLOCK | "true" | "false" | "(" ")" ;
lambda      = lambda_params "=>" expr ;
lambda_params = LOWER | WILD | "(" [ binder { "," binder } ] ")" ;
```

- `()` is the `Unit` value.
- A pipe stage is a name or a call, optionally followed by `?`; nothing else. `xs|>len+1` is a
  syntax error because `|>` binds looser than `+`: write `len(xs)+1` or `(xs|>len)+1`.
- Records and cases of an imported module are qualified with the module name: `orders.Event{...}`,
  `orders.Status.Open`. The parser accepts `.UPPER` after any postfix expression; name resolution
  rejects it unless the left side is a module name (`E201`).
- `x?` unwraps `Ok(v)` or `Some(v)`; on `Err(e)` or `None` it returns that from the enclosing
  function, whose return type must be the same family with the same error type (`E212`). There is
  no other propagation operator and no implicit conversion between `Opt` and `Result`.
- `a is Create` is true when `a` is that case. `x in xs` tests membership: an element of a `List`,
  a key of a `Map`, a substring of a `Str`.
- `.name` on an enum value is the case name as `Str` (D9). Field access on an enum value works when
  every case has that field with the same type (`a.key` on `Action`).
- **No explicit type arguments in expressions** (D10): `json.decode<List<Reading>>(s)` from the
  experiment is not valid, because `name<Upper` would need unbounded lookahead to tell from a
  comparison. Generic calls take their type from the arguments or from the expected type; give one
  with a typed `let`: `let parsed:Result<List<Reading>,Str>=json.decode(body)`. The same applies to
  `chan`: `let jobs:Chan<Batch>=chan(8)`.
- Enum cases are written bare when the name is unambiguous among all visible cases (including the
  prelude's `Some None Ok Err`); otherwise they must be qualified, `Signal.Success` (`E213`).
- Lambdas take a single expression. Bodies that need statements go in a named function. A lambda
  cannot assign to anything and cannot refer to a `var` of its enclosing function (`E214`); read it
  into a `let` first. The same rule holds for the arguments of `spawn`.

### 4.6 Tasks and channels (D1)

```
spawn_expr  = "spawn" postfix ;                      (* gives Task<T> *)
select_stmt = "select" NEWLINE INDENT sel_arm { sel_arm } DEDENT ;
sel_arm     = ( binder "=" "recv" "(" expr ")" | "else" ) "->" ( expr_line NEWLINE | block ) ;
```

The rest is prelude functions, not syntax: `chan(cap)` makes a `Chan<T>` (cap 0 is unbuffered),
`send(ch,v)`, `recv(ch)` gives `Opt<T>` (`None` once the channel is closed and empty), `close(ch)`,
`wait(t)` gives the task's value, and `for x in ch` receives until close. Every one of these, and
`spawn` and `select`, needs the `task` effect. Semantics are in `spec.md` section 9.

- `select` waits until one of its `recv` arms can proceed and runs that arm with the binder set to
  the received `Opt<T>`. If several are ready, the first in source order wins. `else` runs at once
  when no arm is ready. There are no `send` arms and no timeouts in v1 (they do not map cleanly to all
  three targets, so D1 keeps them out).

### 4.7 Examples and specs

```
example_def = "example" STRING NEWLINE INDENT { given_line } expect_line { expect_line | given_line } DEDENT ;
spec_def    = "spec" STRING NEWLINE INDENT forall_line { given_line } expect_line { expect_line } DEDENT ;
given_line  = "given" LOWER [ ":" type ] "=" expr_line NEWLINE ;
expect_line = "expect" expr_line NEWLINE ;
forall_line = "forall" param { "," param } NEWLINE ;
```

- An example's name is unique in its file, so test output and `beak test --filter` can name it.
- `given db=memdb(...)`, `given clock=fixed_clock(...)` and the like bind a **fake** for an effect:
  a `given` whose name is a prelude effect module installs that fake for the example (D10).
- An `expect` is a `Bool` expression. When it is a comparison, a failure reports both sides as
  `expected` and `got`.

### 4.8 Intent strings and notes

`intent "..."` appears only as the first line under `module` (required) and under `fn` (required
unless the name starts with `_`). It is a
plain string without interpolation. Notes (`-- ...`) may appear before any node, see section 2.5.

### 4.9 Tables (positional record rows, D9)

```
table       = UPPER "[" LOWER { "," LOWER } "]" NEWLINE INDENT row { row } DEDENT ;  (* a primary, see upper_tail *)
row         = expr { "," expr } NEWLINE ;
```

`Event[order,step,at]` followed by indented rows builds a `List<Event>`. The header names the fields
and each row gives their values in that order. There are no default values, so the header must name
every field of the record, and every row must have one value per field (`E215`). A table is a
line-ending expression (section 4.3), so it can only be the last thing on its line. Tables are
allowed only in `given` and `expect` lines (`E216` elsewhere) (D10; a cheat-sheet guess test on
tables is still recommended before v1 is frozen).

```
given evs=Event[order,step,at]
  "ORD-1001",Placed,10
  "ORD-1001",Packed,20
```

## 5. Not in v1

`null` or `nil` (use `Opt`), exceptions and `try`/`catch` (use `Result` and `?`; traps such as
overflow stop the program, see `spec.md` section 7.6), macros, inheritance, classes and interfaces,
operator overloading, implicit conversions, shared mutable state (values are immutable; only
channels are shared between tasks), tuples (use records; `entries` gives `Entry` records), user
type classes or traits, explicit type arguments in expressions, or-patterns, list and record
patterns, `send` arms and timeouts in `select`, default parameter values, varargs, global
variables (top-level definitions are types, enums, functions, examples and specs only), and
block, doc or trailing-prose comments.

## 6. Lookahead

The grammar is LL(1) with these exceptions, each bounded and cheap in a hand-written parser:

1. **Lambda with one bare parameter** (`x=>...`, `_=>...`): when an `expr` (level 1, not a
   `primary`, so `a+x=>x` stays an error) starts with `LOWER` or `_`, peek one more token; `=>`
   makes it a lambda. LL(2).
2. **Lambda with parenthesized parameters** (`(a,b)=>`, `(a)=>`, `()=>`): after `(`, a `LOWER` or `_`
   followed by `,` is a parameter list at once. For `(x)` and `()`, the parser reads the group and
   then checks for `=>` after `)`: if found, it re-reads the group as parameters (a "cover grammar":
   the group must be a single name, or empty). Without the cover grammar this is a peek of up to 4
   tokens (`(`, name, `)`, `=>`); either way it is bounded.
3. **Assignment** (`x=e`): parse an expression; if the next token is `=`, the expression must be a
   plain `LOWER` name and the statement is an assignment. No extra lookahead, one check after the fact.
   (`select` arms need no such check: `sel_arm` is plain LL(1), since a binder and `=` always come
   first.)
4. **Continuation lines** starting with `|>`: the lexer peeks at the first non-blank characters of the
   next physical line (section 2.6). The parser never sees it.
5. **`>=` split** after a type argument list (section 2.4): a token split, not lookahead.

Everything else is decided by the current token: an upper-case name starts a type or a case, a
lower-case name starts a value; after a `match` scrutinee, `NEWLINE` or `|` chooses the arm form;
after `type X`, `=` or `NEWLINE` chooses alias or record; after `enum X`, `=` or `NEWLINE` chooses
the one-line or the block form; after `UPPER` in an expression, `{`, `[`, `(`, `.` or anything
else chooses record, table, case with payload, qualified case or bare case; after `UPPER .`, the
next token (`UPPER` or `all`) chooses a qualified case or the case list.

## 7. Resolved ambiguities from the experiment

| experiment finding | resolution |
|---|---|
| `req` contract keyword versus a `req` parameter | `req`, `ens` and `result` are reserved keywords (D8). |
| refinement `{}` versus record braces | refinements only in type positions, records only as `UPPER{` in expression positions (section 4.1). |
| `#` as an id marker | not a token in canonical text; ids live in the sidecar and appear as ` #id` only in the edit view (D5, section 2.8). |
| a `match` inside a lambda spanning lines inside brackets | brackets join lines and ignore indentation, so multi-line arms cannot sit inside brackets; one-line inline arms with `|` can (section 4.4). |
| `Ok` as both a `Result` case and a user enum case | a bare case must be unambiguous among visible cases, prelude included; otherwise qualify it (section 4.5). |
| `filter`/`map` on a `Map` | they return a `Map`: `filter` keeps entries, `map` maps values with a `(k,v)=>` lambda (D9). |
| example data costing 37% of tokens | tables (section 4.9). |
| escaped JSON in examples | `r"""..."""` (section 2.3). |
| `json.decode<T>(...)` | no explicit type arguments in expressions; use a typed `let` (section 4.5). |
