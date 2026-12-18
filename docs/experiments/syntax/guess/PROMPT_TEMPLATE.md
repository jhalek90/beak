You are testing how guessable a NEW programming language is. You know nothing about it except the
cheat sheet below. Do not use any tools and do not read any files: answer from the cheat sheet only.
Write code that follows the cheat sheet's syntax exactly. Keep answers short.

===== CHEAT SHEET =====
{{CHEATSHEET}}
===== END CHEAT SHEET =====

TASK 1 (write). Write two new programs in this language, each a complete module file. Leave node ids out.
W1 `stock`: a record `Move` (sku: string of length 1..12, delta: Int). A function `levels(moves)`
  that returns a Map from sku to the sum of its deltas (use a pipeline). A function
  `low(levels, threshold: Int{>=0})` that returns the skus whose level is below the threshold,
  sorted. Each module and function has an intent. Add one example for `low`.
W2 `codes`: an enum `Priority` = Low | High(reason: Str). A function `register(code, prio)`, where
  code is a string of length 1..16, with effects db.read and db.write: if table "codes" already has
  the code it returns Ok(false); otherwise, for High it inserts the code with value the reason,
  for Low it inserts the code with value "low", and returns Ok(true). Use a match on prio. It
  ensures nothing extra (no ens), but requires the code not to start with a space (use a `req`
  with a call `starts_with(code, " ")`). Add one example with a fake db.

TASK 2 (read). Here is a program:
```
{{READ_PROGRAM}}
```
Answer in one line each:
Q1. With p = max_attempts 3, base_ms 100, cap_ms 1000, what does run(p, [Fail, TimerFired, Fail, Fail]) return?
Q2. With the same p, what is backoff(p, 5)?
Q3. Which effects does `step` declare?
Q4. What is the node id of the match arm (or case) that handles TimerFired?
Q5. What does the contract on `backoff` promise?

TASK 3 (fix). In this program, the example "create, update and delete" fails: the plan contains
an unexpected Delete. Find the bug and fix it.
```
{{BUG_PROGRAM}}
```
Answer as an edit: "replace #<id> with:" followed by the corrected line(s), nothing else.

OUTPUT FORMAT: exactly these sections, in order:
### W1
```
<code>
```
### W2
```
<code>
```
### READ
Q1: ...
Q2: ...
Q3: ...
Q4: ...
Q5: ...
### FIX
replace #<id> with:
```
<code>
```
### NOTES
One to three lines: what in the cheat sheet was unclear or missing.
