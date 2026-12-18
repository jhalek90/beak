"""Build the guessability prompt for each style: guess/<style>/prompt.md.

Usage: python make_guess_prompts.py
The read test uses <style>/retry.beak (with its inline ids). The fix test uses <style>/plan.beak
with one seeded bug: the `not` (or `!`) that keeps only removed keys is dropped, so every key
in current gets a Delete. Each style lists the exact text to change in BUGS.
"""
import os

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
STYLES = {"A": "A-indent", "B": "B-braces", "C": "C-sexpr", "D": "D-terse", "E": "E-lines"}

# style -> (text in plan.beak, buggy replacement); each must occur exactly once.
BUGS = {
    "A": ("filter((k, _) => not contains(keys(desired), k))", "filter((k, _) => contains(keys(desired), k))"),
    "B": ("filter((k, _) => not contains(keys(desired), k))", "filter((k, _) => contains(keys(desired), k))"),
    "C": ("(not (contains (keys desired) k))", "(contains (keys desired) k)"),
    "D": ("!contains(keys(desired),k)", "contains(keys(desired),k)"),
    "E": ("not ", ""),  # E: the helper's `let ... = not ...` line; checked to occur once below
}


def read(*parts):
    with open(os.path.join(ROOT, *parts), encoding="utf-8") as f:
        return f.read()


def main():
    template = read("guess", "PROMPT_TEMPLATE.md")
    for style, folder in STYLES.items():
        plan = read(folder, "plan.beak")
        old, new = BUGS[style]
        if plan.count(old) != 1:
            raise SystemExit(f"{style}: bug anchor occurs {plan.count(old)} times")
        prompt = (template.replace("{{CHEATSHEET}}", read(folder, "CHEATSHEET.md").strip())
                  .replace("{{READ_PROGRAM}}", read(folder, "retry.beak").strip())
                  .replace("{{BUG_PROGRAM}}", plan.replace(old, new).strip()))
        os.makedirs(os.path.join(ROOT, "guess", style), exist_ok=True)
        with open(os.path.join(ROOT, "guess", style, "prompt.md"), "w", encoding="utf-8", newline="\n") as f:
            f.write(prompt)
        print(style, "prompt written,", len(prompt), "chars")


if __name__ == "__main__":
    main()
