### W1
```
@stock "Track stock levels per sku" !{}
$Move{sku:S{1..12},delta:I}

&levels(moves:[Move]){S:I} "Sum of deltas per sku"
  moves|group_by(.sku)|map(\(k,v)->v|map(.delta)|fold(0,\(acc,x)->acc+x))

&low(levels:{S:I},threshold:I{>=0})[S] "Skus whose level is below the threshold, sorted"
  levels|filter(\(k,v)->v<threshold)|keys|sort_by(\k->k)

=:"low skus"
  lv={"a":1,"b":5,"c":0}
  =low(lv,2)==["a","c"]
```
### W2
```
@codes "Register unique codes with a priority" !{db.read,db.write}
%Priority=Low|High(reason:S)

&register(code:S{1..16},prio:Priority)B!S!{db.read,db.write} "Insert the code once; Ok(false) if it already exists"
  < !starts_with(code," ")
  seen=db.has("codes",code)?
  ?seen
    Ok(false)
  :
    v=??prio
      Low->"low"
      High(r)->r
    db.insert("codes",code,v)?
    Ok(true)

=:"new code is inserted"
  db=memdb({"codes":["k1"]})
  =register("k2",Low)==Ok(true)
```
### READ
Q1: Err("bad event Fail in state Waiting")
Q2: 1000 (100*2^4 = 1600, capped at cap_ms)
Q3: None. `step` has no effect annotation, and the module is `!{}`.
Q4: #bgqv
Q5: The returned delay is never more than p.cap_ms.
### FIX
replace #mp6x with:
```
  removals=current|filter(\(k,_)->!contains(keys(desired),k))|map(\(k,_)->Delete(k))
```
### NOTES
Unclear: how a function reaches the db (a parameter, or an implicit one that `memdb` fills in), and whether `filter`, `map` and `keys` on maps return maps or lists. The cheat sheet also doesn't say where the effects go relative to the intent string when a function has both, or give the exact form of a `req` line in D.
