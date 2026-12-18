"""Diff desired stock levels per bin against current ones and emit a plan."""
from collections import Counter
from dataclasses import dataclass


@dataclass(frozen=True)
class Create:
    key: str
    qty: int


@dataclass(frozen=True)
class Update:
    key: str
    old: int
    new: int


@dataclass(frozen=True)
class Delete:
    key: str


Action = Create | Update | Delete


def plan(desired: dict[str, int], current: dict[str, int]) -> list[Action]:
    """Actions that turn current into desired, sorted by key."""
    actions: list[Action] = []
    for key in sorted(desired.keys() | current.keys()):
        if key not in current:
            actions.append(Create(key, desired[key]))
        elif key not in desired:
            actions.append(Delete(key))
        elif desired[key] != current[key]:
            actions.append(Update(key, current[key], desired[key]))
    assert len(actions) <= len(desired) + len(current)
    return actions


def counts(actions: list[Action]) -> str:
    """Summarize a plan as 'create=n update=n delete=n'."""
    n = Counter(type(a) for a in actions)
    return f"create={n[Create]} update={n[Update]} delete={n[Delete]}"


DESIRED = {"A1": 5, "B2": 3, "C3": 0}
CURRENT = {"B2": 3, "C3": 2, "D4": 1}


def test_plan():
    assert plan(DESIRED, CURRENT) == [Create("A1", 5), Update("C3", 2, 0), Delete("D4")]


def test_counts():
    assert counts(plan(DESIRED, CURRENT)) == "create=1 update=1 delete=1"


if __name__ == "__main__":
    test_plan()
    test_counts()
    print("ok")
