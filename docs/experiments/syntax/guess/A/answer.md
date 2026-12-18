### W1
```
module stock
  intent "Track stock moves per sku and find low levels"
  needs none

type Move
  sku: Str{len 1..12}
  delta: Int

fn levels(moves: List<Move>) -> Map<Str, Int>
  intent "Sum of deltas per sku"
  moves |> group_by(.sku) |> map((k, v) => fold(v, 0, (acc, m) => acc + m.delta))

fn low(levels: Map<Str, Int>, threshold: Int{>=0}) -> List<Str>
  intent "Skus whose level is below the threshold, sorted"
  levels |> filter((k, v) => v < threshold) |> keys() |> sort_by(s => s)

example "low skus"
  given levels = {"A1": 5, "B2": 1, "C3": 2}
  expect low(levels, 3) == ["B2", "C3"]
```
### W2
```
module codes
  intent "Register codes once, with a value taken from their priority"
  needs db.read, db.write

enum Priority = Low | High(reason: Str)

fn register(code: Str{len 1..16}, prio: Priority) -> Result<Bool, Str> !{db.read, db.write}
  intent "Insert the code unless it exists; Ok(true) when newly inserted"
  req not starts_with(code, " ")
  let seen = db.has("codes", code)?
  if seen
    return Ok(false)
  let value = match prio
    Low -> "low"
    High(r) -> r
  db.insert("codes", code, value)?
  Ok(true)

example "new and existing codes"
  given db = memdb({"codes": ["k1"]})
  expect register("k2", Low) == Ok(true)
  expect register("k1", High("urgent")) == Ok(false)
```
### READ
Q1: Err("bad event Fail in state Waiting")
Q2: 1000
Q3: None (it is pure; `needs none`, no `!{...}` on its signature)
Q4: #bgqv
Q5: The returned delay is never more than p.cap_ms (result <= p.cap_ms).
### FIX
replace #mp6x with:
```
  let removals = current |> filter((k, _) => not contains(keys(desired), k)) |> map((k, _) => Delete(k)) #mp6x
```
### NOTES
The cheat sheet doesn't say whether `filter` on a Map returns a Map or whether `keys` takes parentheses in a pipeline. It also doesn't say how `starts_with` is declared, whether `expect` can repeat, or whether `given` can bind function parameters like `prio`.
