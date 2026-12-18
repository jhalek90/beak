# The four experiment programs

All four are invented, generic and use made-up data. Every version (Go, Python and the five
candidate syntaxes) implements exactly the same behaviour and carries exactly the same two
examples (tests), so token counts compare like with like.

## (a) `order_events`: group events per order and give a verdict

- `Step` enum, in this order: `Placed`, `Packed`, `Shipped`, `Delivered`.
- `Event` record: `order` (non-empty string), `step` (Step), `at` (int >= 0, seconds).
- `Verdict` enum: `Complete`, `Missing(steps)`, `Duplicates(steps)`; `steps` are listed in Step order.
- `Report` record: `order`, `verdict`, `events` (count).
- `verdict(steps)`: any step seen more than once gives `Duplicates` (duplicates win);
  otherwise any step never seen gives `Missing`; otherwise `Complete`.
- `summarize(events)`: group by order, one report per order, sorted by order.
  Contract: `len(result) <= len(events)`.
- Example 1: ORD-1001 has all four steps, ORD-1002 has Placed, Packed
  -> [ORD-1001 Complete 4, ORD-1002 Missing[Shipped, Delivered] 2].
- Example 2: ORD-1003 has Placed, Placed, Packed -> Duplicates[Placed] 3.

## (b) `retry`: retry-with-backoff state machine

- `Policy` record: `max_attempts` (int >= 1), `base_ms` (int >= 1), `cap_ms` (int >= base_ms).
- `State` enum: `Ready(attempt)`, `Waiting(attempt, delay_ms)`, `Succeeded(attempts)`, `GaveUp(attempts)`.
- `Event` enum: `Ok`, `Fail`, `TimerFired`.
- `backoff(p, attempt)` = min(cap_ms, base_ms * 2^(attempt-1)). Requires attempt >= 1; ensures result <= cap_ms.
- `step(p, state, event)` returns a result:
  `Ready(a)+Ok -> Succeeded(a)`; `Ready(a)+Fail -> GaveUp(a)` if `a >= max_attempts`, else `Waiting(a, backoff(p, a))`;
  `Waiting(a, _)+TimerFired -> Ready(a+1)`; any other pair is an error `"bad event <event> in state <state>"`.
- `run(p, events)`: start at `Ready(1)`, fold `step` over events, stop at the first error.
- Example 1: policy (3, 100, 1000), events Fail, TimerFired, Fail, TimerFired, Ok -> `Succeeded(3)`.
- Example 2: same policy, events Fail, Ok -> error `"bad event Ok in state Waiting"`.

## (c) `ingest`: JSON ingest handler with idempotency by key (effects: http, db.read, db.write)

- `Reading` record: `key` (string, length 1..64), `sensor` (non-empty string), `value` (float), `at` (int >= 0).
- `handle(request)`: only `POST`, else 405. Body is a JSON array of readings; a body that does not
  decode gives 400 with `{"error": "<message>"}`. For each reading in order: if the store already
  has the key, count it as skipped; else insert it and count it as written. Reply 200 with
  `{"written": n, "skipped": m}`. Contract: `written + skipped == len(readings)`.
- The store is a key-value table `readings` with `has(key)` and `insert(key, reading)`.
- Example 1: empty store, two readings with keys k1, k2 -> 200 written 2 skipped 0.
- Example 2: store already holds k1, body has k1 and k3 -> 200 written 1 skipped 1.

## (d) `plan`: diff desired keys against current keys and emit a plan

- Input: `desired` and `current`, both maps from bin key (string) to quantity (int >= 0).
- `Action` enum: `Create(key, qty)`, `Update(key, from, to)`, `Delete(key)`.
- `plan(desired, current)`: Create for keys only in desired, Update for keys in both with a
  different quantity, Delete for keys only in current; nothing for equal quantities.
  Result sorted by key. Contract: `len(result) <= len(desired) + len(current)`.
- `counts(actions)`: a summary string `"create=<n> update=<n> delete=<n>"`.
- Example 1: desired {A1:5, B2:3, C3:0}, current {B2:3, C3:2, D4:1}
  -> [Create(A1, 5), Update(C3, 2, 0), Delete(D4)].
- Example 2: counts of that plan == `"create=1 update=1 delete=1"`.
