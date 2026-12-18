"""Structural (parse-level) checker for the five candidate syntaxes. Not a typechecker.

Usage: python check.py STYLE FILE...     STYLE is one of a b c d e
Exit code 1 if any file has errors.
"""
import importlib
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

if __name__ == "__main__":
    style, files = sys.argv[1].lower(), sys.argv[2:]
    checker = importlib.import_module(f"checkers.{style}")
    bad = 0
    for path in files:
        with open(path, encoding="utf-8") as f:
            errors = checker.check(f.read())
        print(f"{path}: {'OK' if not errors else str(len(errors)) + ' error(s)'}")
        for e in errors:
            print("   ", e)
        bad += bool(errors)
    sys.exit(1 if bad else 0)
