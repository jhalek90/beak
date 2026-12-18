"""Replace `#@` node markers with stable 4-char base-36 ids, in place.

Usage: python assign_ids.py FILE...
Ids are derived from the file name and the node's ordinal, so a rerun gives the same ids.
Files that already carry real ids are left alone.
"""
import hashlib
import sys

ALPHABET = "0123456789abcdefghijklmnopqrstuvwxyz"


def make_id(seed: str, n: int, length: int = 4) -> str:
    h = int(hashlib.sha256(f"{seed}:{n}".encode()).hexdigest(), 16)
    out = ALPHABET[10 + h % 26]  # first char is a letter, so the id never reads as a number
    h //= 26
    for _ in range(length - 1):
        out += ALPHABET[h % 36]
        h //= 36
    return out


def assign(text: str, seed: str) -> str:
    parts = text.split("#@")
    used, out = set(), [parts[0]]
    for i, part in enumerate(parts[1:]):
        n = i
        while (nid := make_id(seed, n)) in used:
            n += 1000
        used.add(nid)
        out.append(f"#{nid}{part}")
    return "".join(out)


if __name__ == "__main__":
    for path in sys.argv[1:]:
        with open(path, encoding="utf-8") as f:
            text = f.read()
        if "#@" not in text:
            continue
        name = path.replace("\\", "/").split("/")[-1]
        with open(path, "w", encoding="utf-8", newline="\n") as f:
            f.write(assign(text, name))
        print("ids assigned:", path)
