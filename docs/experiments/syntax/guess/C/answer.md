### W1
```
(module stock
  (intent "Track stock levels per sku from movements")
  (needs))

(type Move (sku (Str (len 1 12))) (delta Int))

(fn levels ((moves (List Move))) (Map Str Int)
  (intent "Sum of deltas per sku")
  (-> moves
    (group_by .sku)
    (map (lambda (k v) (fold (map v .delta) 0 (lambda (acc x) (+ acc x)))))))

(fn low ((levels (Map Str Int)) (threshold (Int (>= 0)))) (List Str)
  (intent "Skus whose level is below the threshold, sorted")
  (-> levels
    (filter (lambda (k v) (< v threshold)))
    (keys)
    (sort_by (lambda (s) s))))

(example "below threshold"
  (given m {"a1" 1 "b2" 5 "c3" 0})
  (expect (== (low m 2) ["a1" "c3"])))
```
### W2
```
(module codes
  (intent "Register codes once, with a priority-dependent value")
  (needs db.read db.write))

(enum Priority Low (High (reason Str)))

(fn register ((code (Str (len 1 16))) (prio Priority)) (Result Bool Str)
  (intent "Insert the code unless already present; true if newly inserted")
  (effects db.read db.write)
  (req (not (starts_with code " ")))
  (if (try (db.has "codes" code))
    (Ok false)
    (do
      (match prio
        (Low (try (db.insert "codes" code "low")))
        ((High r) (try (db.insert "codes" code r))))
      (Ok true))))

(example "new and duplicate"
  (given db (memdb {"codes" ["k1"]}))
  (expect (== (register "k2" Low) (Ok true)))
  (expect (== (register "k1" Low) (Ok false))))
```
### READ
Q1: (Err "bad event Fail in state Waiting"), because the last Fail arrives while in Waiting and no arm handles that pair.
Q2: 1000 (100*2^4 = 1600, capped at cap_ms).
Q3: None. `step` has no effects line and the module has `(needs)`, so it is pure.
Q4: #bgqv
Q5: The result of backoff is always <= p.cap_ms.
### FIX
replace #mp6x with:
```
(let #mp6x removals (-> current (filter (lambda (k _) (not (contains (keys desired) k)))) (map (lambda (k _) (Delete k)))))
```
### NOTES
Unclear: whether `filter` on a Map returns a Map, and how `sort_by` should take an identity key. The sheet also doesn't say how to write several `expect`s or a bare enum case with no payload in `match`. `(if c a b)` with `try` inside the condition and the `do` form's value were guessed.
