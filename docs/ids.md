# Node ids and the sidecar

Status: **decided** where it restates D2 and D5 (spec.md section 5.1); the representation below
is *proposed* (spec.md 5.3, built in M1b) and stands until the owner changes it.

Every definition and statement of a `.beak` file has a short id, so agents can edit by id
(`beak edit`) instead of re-emitting files. Ids are **not** in the canonical text (D5): they live in
a committed sidecar file, one per source file, and appear inline only in the edit view printed by
`beak show --ids`.

**Never edit a sidecar by hand.** `beak sync`, `beak fmt` and `beak edit` write it. A corrupt
sidecar is `E505`; delete it and run `beak sync` to start over (every node then gets a fresh id).

## 1. Ids

- An id is a positive number written in base 36 with digits `0-9a-z`: `1`, `a`, `z`, `10`, `1k`,
  `2c3`. Ids are per file and sequential: the first sync numbers the nodes from `1` in source
  order. 3 characters cover 46 655 ids per file; after that ids simply grow longer.
- An id is assigned once, when its node first appears, and **never reused** in that file: the
  sidecar keeps the next free number (`next`), which only grows. An id whose node is deleted is
  retired.
- Ids are not derived from content, so a node keeps its id when its text changes.

## 2. Which nodes have ids

These node kinds, with the `kind` word the sidecar uses:

| kind | node |
|---|---|
| `module` | the module header line |
| `use` | a `use` line |
| `type`, `enum`, `fn`, `example`, `spec` | a top-level definition |
| `field` | a record field (one line of a `type` block) |
| `case` | an enum case, in the one-case-per-line form or inline in a one-line enum (`enum Step=A\|B`) |
| `intent` | an `intent` line: the module's (the first child of `module`) or a function's (the first child of its `fn`) |
| `needs` | the module's `needs` line (a child of `module`, after its intent) |
| `req`, `ens` | a contract line |
| `let`, `var`, `set` (assignment), `expr` (expression statement, inline `if`/`match` included), `if` (block if statement), `match` (block match statement), `for`, `while`, `select`, `return`, `break`, `continue` | a statement, at any depth |
| `arm` | a `match` arm, block or inline (`match x\|A->1\|B->2`), or a `select` arm |
| `given`, `expect`, `forall` | a line of an example or spec |
| `row` | a table row |

`else`/`else if` lines and notes have no ids. A note belongs to the next
node (D7) and moves with it.

## 3. Structural path

A node's **path** is the list of child indexes from the file root, counting only nodes that have
ids, written with dots. The root's children are the module header (`0`), the `use` lines and the
definitions. A node's children are the id-bearing nodes directly below it in source order, whatever
syntax sits between: a function's children are its `req` and `ens` lines, then its body
statements; a block `if` statement's children are the statements of all its branches in order; a
`let` whose value is a block `match` has the arms as children; a `given` with a table has the rows.

```
0        module
3        fn store_all
3.4      for r in rows
3.4.0    if r.at>now
3.4.0.2  db.insert(...)?   (third statement across the if's branches)
```

## 4. Sidecar file

Path: `.beak/ids/<source path relative to the project root>.ids`, for example
`.beak/ids/src/plan.beak.ids`. The project root is the nearest directory at or above the source
file that holds `beak.toml`. A file outside any project has no sidecar: `beak fmt` only formats it,
and `beak sync`, `beak show --ids` and `beak edit` refuse it (exit 4).

Format (text, `\n` line endings, deterministic, diff-friendly):

```
beak-ids 1
sum 10ee14af
next 1f
1 0 module 14bc ingest
2 0.0 intent 8845
3 0.1 needs 60bd
4 1 type 00a5 Reading
5 1.0 field 71b9 key
...
d 3 fn 2599 store_all
e 3.0 intent 45d0
f 3.1 ens 973f
g 3.2 var 3528 written
```

- Line 1: format version. Line 2: `sum`, the file checksum: the first 8 hex digits of the SHA-256
  of the file's **canonical** text (so spacing changes and CRLF checkouts do not change it).
  Line 3: `next`, the next free id number, in base 36.
- Then one row per node, sorted by path (which is source order):
  `<id> <path> <kind> <fp> [<name>]`.
  - `fp`, the fingerprint: the first 4 hex digits of the SHA-256 of the node's first line in
    canonical form, without its indentation. An inline node (a case of a one-line enum, an arm of
    an inline match) shares its line, so its fingerprint is taken over its own text as it would
    stand on a line of its own: `|Red` for a case, `Some(v)->v` for an arm. A node that switches
    between the inline and the block form therefore keeps its fingerprint, and its id.
  - `name`, optional: the name the node defines or binds (definition, field, case, `let`, `var`,
    assignment target, `given`, the first `for` binder, `use`, `module`); absent for the others
    and for `_`. This fifth column is an addition to spec.md 5.3 (see open item 14 there): it lets
    a node that both moved and changed its first line keep its id.
- A row's parent row (its path minus the last index) always comes before it. Ids are unique and
  below `next`; paths are unique. `beak` checks all of this when it reads a sidecar (`E505`).

The sidecar is valid for a file when its `sum` equals the checksum of the file's canonical text.
For files in a project, `beak check` reports a missing sidecar as a warning (`W509`, which does
not change the exit code, so a new file passes until its first sync), and a corrupt (`E505`) or
stale (`E501`) one as an error. `beak show --ids` and `beak edit` refuse to work without a sidecar
(`E505`) or with stale ids (`E501`).

## 5. Re-attaching ids after a text edit (`beak sync`)

When an agent or a person edits the text directly, `beak sync` (and `beak fmt`, which runs it)
parses the new text, lists its nodes and matches them against the old sidecar's rows. Each new
node takes the id of the first old row that matches, by these rules in order; each old row is
used at most once:

1. **same**: same path, kind and fingerprint (nothing changed there).
2. **moved**: same kind and fingerprint at another path, when the pairing is unambiguous: the
   unmatched old rows and unmatched new nodes with that kind and fingerprint are equally many
   (then they pair in source order).
3. **name**: same kind and name at any path, under the same rule (a definition or binding that
   moved and whose first line changed, for example a function whose signature changed).
4. **edited**: top-down, for every node that has an id from an old row (and for the file root):
   its unmatched children are lined up with the old row's unmatched children. The children that
   are already matched, and keep their order, split both lists into gaps; inside a gap, children of
   the same kind pair in order. This keeps the id of a node edited in place, even when other
   siblings were added or removed around it.

Every new node left over gets a fresh id from `next`, in source order. Every old row left over is
**lost**: its id is retired (never reused) and reported as warning `W508`.

The report says, per file, how many ids stayed, which were re-attached and how (`moved`, `name`,
`edited`, with old and new path), which ids are new (with their line) and which were lost. `--json`
prints one object per file:

```json
{"file":"src/shop.beak","sum":"5c0e2f1a","first":false,"unchanged":12,
 "reattached":[{"id":"8","kind":"fn","name":"count","path":"2","old_path":"3","how":"moved","line":10}],
 "new":[{"id":"f","kind":"let","name":"n","path":"3.0","line":15}],
 "lost":[{"id":"7","kind":"expr","old_path":"2.1","code":"W508"}]}
```

Matching is a best effort: when a statement is deleted and its neighbour edited in the same
change, rule 4 cannot tell which of the two was deleted and may keep the wrong one's id. Editing
through `beak edit` keeps ids exactly.

## 6. Edit view

`beak show --ids FILE` prints:

```
-- src/ingest.beak sum 10ee14af
module ingest #1
  intent "Accept sensor readings as JSON, store each key once, refuse readings from the future" #2
  needs db,clock #3

type Reading #4
  key:Str{len 1..64} #5
...
fn store_all(rows:List<Reading>,now:Int{>=0})->Result<Tally,Str>!{db.read,db.write} #d
  intent "Insert new keys, skip known keys, reject readings stamped after now" #e
  -- on Ok, result is the Tally; on Err the contract does not apply
  ens result.written+result.skipped+result.rejected==len(rows) #f
  var written=0 #g
...
  for r in rows #j
    if r.at>now #k
      rejected=rejected+1 #l
    else if db.has("readings",r.key)?
      skipped=skipped+1 #m
```

- The first line is a note naming the project-relative file and its checksum; an edit batch
  quotes that `sum`.
- ` #<id>` goes at the end of the first line of every node that has an id (grammar.md 2.8). A node
  whose first line ends inside a multi-line raw string (`given body=r"""`) gets its id at the end
  of the line that closes the string instead, so the id never reads as string content.
- When several nodes share a line, their ids follow in source order: the node the line belongs to
  first, then the inline cases or arms left to right. `enum Step=Placed|Packed #2 #3 #4` is the
  enum `#2` with cases `#3` and `#4`; in `let n=match c|Red->1|Blue->2 #7 #8 #9` the `let` is `#7`
  and the arms are `#8` and `#9`.
- Removing every ` #id` suffix and the header gives the canonical text back.
- `beak show FILE --node ID` prints the header and only that node's lines (with its children); for
  an inline node, its whole line.
- The edit view is for reading; `#` in a `.beak` file is `E102`.

Cost: on the biggest example (`examples/ingest.beak`, 50 ids) the edit view is 826 tokens against
674 for the plain text, 23% more (o200k_base, `docs/experiments/syntax/tools/count_tokens.py`);
over all five examples 3997 against 3206 tokens, 25% more. Reading without ids costs nothing
extra, which is why the ids live in a sidecar (D5).

## 7. Code

`internal/ids`: `Collect` lists the id-bearing nodes of a formatted file (path, kind, name,
fingerprint, line range); `Reconcile` matches them against an old sidecar and gives the new one
plus a report; `Parse` and `Sidecar.Text` read and write the file; `Attach` gives the nodes the
ids of a sidecar whose sum matches; `EditView` and `NodeView` print the edit view. Tests cover
fresh ids, determinism, add, remove, rename, move, insert plus edit, never reusing an id,
checksums, corrupt sidecars and the edit view; `FuzzSync` checks the invariants on any two
programs.
