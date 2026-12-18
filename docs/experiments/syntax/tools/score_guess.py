"""Score the guessability answers: guess/<style>/answer.md -> parse checks and answer key.

Usage: python score_guess.py          (prints a markdown table; writes w1.beak, w2.beak, fixed_plan.beak)
W1/W2 go through the style's structural checker. The FIX answer ("replace #id with: ...") is
applied to the seeded-bug plan.beak: the line carrying that id is replaced, then the result is
checked and compared with the reference plan.beak (ids and whitespace ignored).
READ answers are compared with the key by hand (see REPORT.md); KEY is printed alongside.
"""
import importlib
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(HERE)
sys.path.insert(0, HERE)
sys.path.insert(0, ROOT)
STYLES = {"A": "A-indent", "B": "B-braces", "C": "C-sexpr", "D": "D-terse", "E": "E-lines"}
from make_guess_prompts import BUGS  # noqa: E402

KEY = {
    "Q1": 'Err("bad event Fail in state Waiting")',
    "Q2": "1000",
    "Q3": "none (pure)",
    "Q4": {"A": "#bgqv", "B": "#bgqv", "C": "#bgqv", "D": "#bgqv", "E": "#lzkl"},
    "Q5": "result <= cap_ms",
    "FIX": {"A": "#mp6x", "B": "#mp6x", "C": "#mp6x", "D": "#mp6x", "E": "#rgc0"},
}


def section(text, name):
    m = re.search(rf"^### {name}\s*$(.*?)(?=^### |\Z)", text, re.S | re.M)
    return m.group(1) if m else ""


def code(block):
    m = re.search(r"```[a-z]*\n(.*?)```", block, re.S)
    return m.group(1) if m else ""


def norm(text):
    text = re.sub(r"(?<![\w#])#[a-z0-9]{1,4}\b", "", text)
    return re.sub(r"\s+", " ", text).strip()


def main():
    print("| style | W1 parses | W2 parses | fix id | fix parses | fix restores reference |")
    print("|---|---|---|---|---|---|")
    for style, folder in STYLES.items():
        path = os.path.join(ROOT, "guess", style, "answer.md")
        if not os.path.exists(path):
            print(f"| {style} | (no answer) | | | | |")
            continue
        answer = open(path, encoding="utf-8").read()
        checker = importlib.import_module(f"checkers.{style.lower()}")
        cells = []
        for w in ("W1", "W2"):
            src = code(section(answer, w))
            with open(os.path.join(ROOT, "guess", style, f"{w.lower()}.beak"), "w", encoding="utf-8", newline="\n") as f:
                f.write(src)
            errs = checker.check(src)
            cells.append("yes" if not errs else f"no: {errs[0]}".replace("|", "\\|"))
        fix = section(answer, "FIX")
        m = re.search(r"replace\s+(#[a-z0-9]+)", fix)
        fid = m.group(1) if m else "?"
        ref = open(os.path.join(ROOT, folder, "plan.beak"), encoding="utf-8").read()
        old, new = BUGS[style]
        buggy = ref.replace(old, new)
        lines = buggy.splitlines()
        hit = [i for i, ln in enumerate(lines) if re.search(rf"{re.escape(fid)}\b", ln)]
        if hit:
            indent = re.match(r"\s*", lines[hit[0]]).group(0)
            repl = [ln if ln.startswith(indent) else indent + ln.lstrip() for ln in code(fix).rstrip("\n").splitlines()]
            fixed = "\n".join(lines[: hit[0]] + repl + lines[hit[0] + 1:]) + "\n"
            with open(os.path.join(ROOT, "guess", style, "fixed_plan.beak"), "w", encoding="utf-8", newline="\n") as f:
                f.write(fixed)
            errs = checker.check(fixed)
            parses = "yes" if not errs else f"no: {errs[0]}".replace("|", "\\|")
            restores = "yes" if norm(fixed) == norm(ref) else "no (differs from reference; review by hand)"
        else:
            parses, restores = "id not found", "no"
        ok = "right" if fid == KEY["FIX"][style] else "wrong"
        print(f"| {style} | {cells[0]} | {cells[1]} | {fid} ({ok}) | {parses} | {restores} |")
    print()
    print("Answer key for READ:", {k: v for k, v in KEY.items() if k != "FIX"})


if __name__ == "__main__":
    main()
