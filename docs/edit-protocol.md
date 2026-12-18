# Edit protocol (`beak edit`)

Status: *proposed* (spec.md section 5.4). M1b implements `replace`, `insert_before`,
`insert_after` and `delete`; `append`, `move` and `rename` are specified in spec.md 5.4 and come in
M7. This page is the exact contract of what exists today.

An agent edits a file by node id instead of re-emitting it: read the edit view, send a small batch
of operations naming ids and the checksum it read, get back the new checksum and the new ids.

## 1. Flow

```
beak show --ids src/shop.beak          # header "-- src/shop.beak sum 5c0e2f1a", ids as " #id"
beak edit < batch.json                 # or: beak edit batch.json
beak show --ids src/shop.beak          # read again before the next batch
```

`beak edit` runs in the project: it finds `beak.toml` at or above the current directory, and the
batch's `file` is relative to that directory.

## 2. Batch

One JSON object:

```json
{"file":"src/shop.beak","sum":"5c0e2f1a","ops":[
  {"op":"replace","id":"6","text":"let n=qs|>sum|>abs"},
  {"op":"insert_after","id":"6","text":"-- checked\nlet m=len(qs)"},
  {"op":"insert_before","id":"j","text":"Large(0)->\"none\""},
  {"op":"delete","id":"7"}]}
```

| field | meaning |
|---|---|
| `file` | the source file, relative to the project root, as in the edit view header |
| `sum` | the checksum from the edit view header the agent read |
| `ops` | one or more ops, applied together |

| op | fields | effect |
|---|---|---|
| `replace` | `id`, `text` | replace the node and its children with `text`; the node's notes stay above it |
| `insert_before` | `id`, `text` | insert `text` as siblings before the node (before its notes) |
| `insert_after` | `id`, `text` | insert `text` as siblings after the node (and after its children and trailing notes) |
| `delete` | `id` | remove the node, its children and its notes |

- `text` is Beak source for one or more nodes, notes allowed, written at indentation 0; the tool
  indents it to the node's level. It may span lines (`\n`). It need not be canonical: the whole
  file is reformatted after the edit.
- Unknown fields, unknown ops, a missing `id`, `text` on `delete` or no `text` on the others make
  the batch malformed: exit code 2, nothing read or written. `append`, `move` and `rename` are
  refused the same way until M7.

## 3. Semantics

- **Atomic.** All ops refer to ids of the base version named by `sum`. They are applied together;
  if one fails, nothing is written.
- **Checks**, each rejecting the whole batch with one diagnostic (JSON, exit code 3):
  - `E501` stale checksum: `sum` is not the file's current checksum, or the file was edited since
    its last `beak sync` (run `beak sync`, read the edit view again).
  - `E502` unknown id.
  - `E505` the sidecar is missing or corrupt.
  - `E506` two ops touch overlapping lines (one op per node; a node and a node inside it count as
    overlapping), or the op does not fit the node: the module header cannot be deleted, and an
    inline node (a case of a one-line enum, an arm of an inline match) cannot be the target of an
    op, since ops work on whole lines; the message names the node its line belongs to, replace
    that one. Untouched inline nodes keep their ids, and inside a replaced line an inline node
    whose text is unchanged keeps its id too.
  - `E504` the file does not parse after the edit, or did not parse before it.
- **Order.** Inserts at the same place keep the batch order. An `insert_before` and a `replace` of
  the same node both apply.
- **Ids.** Every node the batch did not touch keeps its id, exactly. A replaced node keeps its id
  when the first node of the new text has the same kind; inside a replaced node, a new node whose
  kind and first line equal those of an old child keeps that child's id (in order). Every other
  new node gets a fresh id from the sidecar's `next`, in source order. Ids of deleted nodes, and of
  old children a replacement dropped, are retired and never reused.
- **After the edit** the file is written in canonical form and its sidecar updated.

## 4. Reply

On success (exit code 0) one JSON object:

```json
{"file":"src/shop.beak","sum":"8d1f0a3b","new_ids":{"0":[],"1":["f"],"2":["g"],"3":[]},"lost":["7"]}
```

| field | meaning |
|---|---|
| `sum` | the new checksum; the next batch must name it |
| `new_ids` | for every op index, the ids of the nodes it created (empty for `delete`, and for a `replace` that kept every id) |
| `lost` | ids retired by the batch |

Type errors and other checks after the edit will follow the reply as diagnostic lines once the
checker exists (M2); they do not undo the edit (spec.md 5.4). In M1b a successful edit has no
diagnostics.

## 5. Implementation

`internal/edit`: the batch is turned into splices of the canonical text's lines, using the line
range of every node that the formatter records (`format.Result.Lines`) and the number of note
lines above and below it. The spliced text is parsed and reformatted; ids carry over through a map
from new lines to the base lines they came from. `cmd/beak/editcmd.go` reads the batch, checks the
sidecar and writes the file and the sidecar.

Next steps (M7): `append` (last child of a block node), `move` (keep the id, new place),
`rename` (needs name resolution, M2), edits spanning several files, and `beak merge`.
