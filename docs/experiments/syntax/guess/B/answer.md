### W1
```
module stock {
  intent "Track stock moves per sku and find low levels"
  needs none
}

type Move { sku: Str{len 1..12}, delta: Int }

fn levels(moves: List<Move>) -> Map<Str, Int> {
  intent "Sum of deltas per sku"
  moves |> group_by(.sku) |> map((k, v) => fold(v, 0, (acc, m) => acc + m.delta))
}

fn low(levels: Map<Str, Int>, threshold: Int{>=0}) -> List<Str> {
  intent "Skus whose level is below the threshold, sorted"
  levels |> filter((k, v) => v < threshold) |> keys |> sort_by(s => s)
}

example "low levels" {
  given lv = {"A1": 2, "B2": 9, "C3": 4}
  expect low(lv, 5) == ["A1", "C3"]
}
```
### W2
```
module codes {
  intent "Register codes once, each with a priority"
  needs db.read, db.write
}

enum Priority { Low, High(reason: Str) }

fn register(code: Str{len 1..16}, prio: Priority) -> Result<Bool, Str> !{db.read, db.write} {
  intent "Insert the code unless already present; Ok(true) if newly registered"
  req not starts_with(code, " ")
  if db.has("codes", code)? {
    return Ok(false)
  }
  match prio {
    High(reason) -> db.insert("codes", code, reason)?
    Low -> db.insert("codes", code, "low")?
  }
  Ok(true)
}

example "new code is registered" {
  given db = memdb({"codes": ["k1"]})
  expect register("k2", Low) == Ok(true)
}
```
### READ
Q1: Err("bad event Fail in state Waiting")
Q2: 1000 (100 * 2^4 = 1600, capped at 1000)
Q3: None. It is pure, with no `!{...}` after its return type.
Q4: #bgqv
Q5: The returned delay is never more than p.cap_ms (`result <= p.cap_ms`).
### FIX
replace #mp6x with:
```
  let removals = current |> filter((k, _) => not contains(keys(desired), k)) |> map((k, _) => Delete(k)) #mp6x
```
### NOTES
Unclear: whether `filter` and `map` on a Map return a Map or a List, and whether `starts_with` and `memdb` are in the prelude. The sheet doesn't say how to write a unit return, or whether a `match` used as a statement needs its arms to have the same type.
