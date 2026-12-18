### W1
```
module stock
intent "Track stock levels from stock movements"
needs none

record Move
  field sku Str len 1 12
  field delta Int
end

fn sum_deltas
  intent "Sum the deltas of one sku's moves"
  param k Str
  param ms List Move
  returns Int
  effects none
  var total = 0
  for m in ms
    set total = total + m.delta
  end
  return total
end

fn levels
  intent "Level per sku: the sum of its deltas"
  param moves List Move
  returns Map Str Int
  effects none
  let out = pipe moves
    group_by .sku
    map sum_deltas
  end
  return out
end

fn low
  intent "Skus whose level is below the threshold, sorted"
  param levels Map Str Int
  param threshold Int min 0
  returns List Str
  effects none
  var out = list
  let ks = call keys levels
  for k in ks
    let lv = call get levels k
    match lv
      case Some x
        if x < threshold
          let one = list k
          set out = out + one
        end
      case _
    end
  end
  return out
end

example "low stock"
  given lv = dict "A1" 5 "B2" 1
  let got = call low lv 3
  expect got == list "B2"
end
```
### W2
```
module codes
intent "Register unique codes with a priority"
needs db.read db.write

enum Priority
  case Low
  case High reason Str
end

fn register
  intent "Insert the code unless it already exists; true if newly inserted"
  param code Str len 1 16
  param prio Priority
  returns Result Bool Str
  effects db.read db.write
  req not call starts_with code " "
  let seen = try call db.has "codes" code
  if seen
    return Ok false
  end
  match prio
    case High r
      do call db.insert "codes" code r
    case Low
      do call db.insert "codes" code "low"
  end
  return Ok true
end

example "new code"
  given db = call memdb "codes"
  given p = High "urgent"
  let got = call register "X1" p
  expect got == Ok true
end
```
### READ
Q1: Err "bad event Fail in state Waiting"
Q2: 1000 (100*2^4=1600, capped at cap_ms 1000)
Q3: none
Q4: #lzkl
Q5: the result is always <= p.cap_ms
### FIX
replace #rgc0 with:
```
    if not kept #rgc0
```
### NOTES
Unclear: whether `req` accepts `not call ...` (one operator/call per expression); whether `try call` / `do call` on db.insert is needed in a Result fn (I used `do`); how to sort a List Str (sort_by needs a .field, so I relied on keys order); zero-payload enum cases and empty `case _` bodies; whether `expect got == list "B2"` is a legal expr. Also unclear: `given` for a pre-built value, and whether `memdb` binds `db` implicitly.
