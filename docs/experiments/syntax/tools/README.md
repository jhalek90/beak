# Syntax experiment tools

Throwaway helpers for the syntax experiment in `docs/experiments/syntax/`. They are not part of
the Beak toolchain. They need no secrets, keys or network access, except that tiktoken downloads
its encoding files once when you first use it.

## Setup (outside the repo)

```
python -m venv <some-folder-outside-the-repo>/tokvenv
<that-folder>/tokvenv/Scripts/python -m pip install tiktoken      # Windows; bin/python elsewhere
```

The numbers in `results.md` were made with Python 3.10 and tiktoken 0.14.0.

## Scripts

| script | what it does |
|---|---|
| `assign_ids.py FILE...` | Replaces ` #@` node markers with stable 4-char base-36 ids (`#k3a9`), in place. |
| `count_tokens.py > ../results.md` | Counts tokens, chars and lines for every program in every style and for the Go and Python baselines. It strips the ids for the plain numbers, re-spells them for the 3-char and sequential variants, builds the sidecar map and measures the cheat sheets. |
| `check.py STYLE FILE...` | Runs the structural checker for one style (`a` to `e`, in `checkers/`). It is a parser-level check only: no types or names are resolved. |
| `make_guess_prompts.py` | Builds `guess/<style>/prompt.md` from `guess/PROMPT_TEMPLATE.md`, the style's cheat sheet, its `retry.beak` (read test) and its `plan.beak` with one seeded bug (fix test). |

## Rerun everything

```
python tools/check.py a A-indent/*.beak      # likewise b B-braces, c C-sexpr, d D-terse, e E-lines
<venv-python> tools/count_tokens.py > results.md
python tools/make_guess_prompts.py
```

Run them from `docs/experiments/syntax/`. To repeat the guessability test, give each
`guess/<style>/prompt.md` to a fresh agent with no other context. Save the answer as
`guess/<style>/answer.md`, put the W1 and W2 code blocks in `w1.beak` and `w2.beak`, and run the
checker on them.

## Limits of the tokenizer proxy

Claude's tokenizer is not available offline, so these counts come from OpenAI's open
`o200k_base` and `cl100k_base` BPE encodings. Absolute numbers will differ for Claude. The
ratios between styles are the useful part, and they agree between the two encodings to within
a few percent. They could still shift for a different vocabulary, mostly for sigil-heavy text
(style D) and random ids, where BPE merges matter most.
