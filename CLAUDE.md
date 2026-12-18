# CLAUDE.md: rules for agents working on Beak

Beak is an agent-first language whose toolchain compiles `.beak` to Go, Python and C#. See `spec.md`. Status: spec draft, no code yet.

## Public-repo rule (most important)

This repo is PUBLIC. Nothing in it may be derived from the project owner's job or any employer, customer or vendor:

- no real code, schemas, table/column names, internal system names;
- no real hostnames, IPs, GUIDs/UUIDs, phone numbers, account or transaction ids;
- no customer, vendor, carrier or employer names;
- no step-by-step copies or close paraphrases of real tasks.

Benchmark tasks, examples and tests are generic and synthetic: invented names (orders, shipments, sensor readings) and made-up data. Ask on the board before adding any real-world dataset. If unsure whether something is job-derived, leave it out and ask.

Mentioning Corvid (the public dashboard this is built with) is fine.

## Project facts

- License: Apache-2.0 (`LICENSE`, `NOTICE`). Do not add code under another license.
- The toolchain is written in Go (version pinned later).
- Layout: `spec.md`; `docs/`; `cmd/beak/` (planned); `internal/` (planned); `dist/` (generated per target, COMMITTED, never hand-edited); `tests/`; `beak.toml` and `src/*.beak` in Beak projects; `.beak/` is a local cache and ignored.

## Commit hygiene

- Small commits, one concern each, clear messages.
- No secrets, tokens, `.env` files or personal data. Do not push; the owner pushes.

## Pre-commit self-check

Run over the staged changes (`git diff --cached`) before every commit and fix or justify any hit:

1. IPv4 addresses: `git diff --cached | grep -nE '\b([0-9]{1,3}\.){3}[0-9]{1,3}\b'`
2. GUID/UUID-like strings: `git diff --cached | grep -niE '[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}'`
3. Digit runs of 10 or more: `git diff --cached | grep -nE '[0-9]{10,}'`
4. Banned words (job-derived categories; extend this list when told new names): telecom, carrier, vendor, SIP, CDR, trunk, SingleStore, Lambda, customer or employer names, any real company or internal system name. Also check hostnames and emails.
5. No real-world datasets or copied real code.

Legitimate hits (for example this list, or the word "vendor" in a rule) are fine only when they are clearly not data.

## Project notes

- Syntax experiment results are in `docs/experiments/syntax/REPORT.md` (recommends style A, not yet decided by the owner). Its token counts use tiktoken as an offline proxy, installed in a venv outside the repo; never commit a venv or `go.mod` there.
