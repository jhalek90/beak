"""Accept sensor readings as JSON and store each key once."""
import json
from dataclasses import dataclass
from typing import Protocol


@dataclass(frozen=True)
class Reading:
    key: str
    sensor: str
    value: float
    at: int

    def __post_init__(self):
        if not 1 <= len(self.key) <= 64 or not self.sensor or self.at < 0:
            raise ValueError(f"invalid reading {self.key!r}")


class Store(Protocol):
    def has(self, key: str) -> bool: ...
    def insert(self, key: str, reading: Reading) -> None: ...


def handle(method: str, body: bytes, store: Store) -> tuple[int, dict]:
    """Write each new reading once and skip keys the store already has."""
    if method != "POST":
        return 405, {}
    try:
        readings = [Reading(**item) for item in json.loads(body)]
    except (ValueError, TypeError) as e:
        return 400, {"error": str(e)}
    written = skipped = 0
    for r in readings:
        if store.has(r.key):
            skipped += 1
        else:
            store.insert(r.key, r)
            written += 1
    assert written + skipped == len(readings)
    return 200, {"written": written, "skipped": skipped}


class MemStore(dict):
    def has(self, key):
        return key in self

    def insert(self, key, reading):
        self[key] = reading


def test_writes_new_keys():
    body = b'[{"key":"k1","sensor":"s-a","value":1.5,"at":10},{"key":"k2","sensor":"s-a","value":2.5,"at":20}]'
    assert handle("POST", body, MemStore()) == (200, {"written": 2, "skipped": 0})


def test_skips_known_keys():
    store = MemStore(k1=Reading("k1", "s-a", 1.5, 10))
    body = b'[{"key":"k1","sensor":"s-a","value":1.5,"at":10},{"key":"k3","sensor":"s-b","value":0.5,"at":30}]'
    assert handle("POST", body, store) == (200, {"written": 1, "skipped": 1})


if __name__ == "__main__":
    test_writes_new_keys()
    test_skips_known_keys()
    print("ok")
