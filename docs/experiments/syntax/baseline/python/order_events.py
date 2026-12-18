"""Check each order's event trail and give a verdict."""
from collections import Counter, defaultdict
from dataclasses import dataclass, field
from enum import Enum


class Step(Enum):
    PLACED = 1
    PACKED = 2
    SHIPPED = 3
    DELIVERED = 4


class Kind(Enum):
    COMPLETE = "complete"
    MISSING = "missing"
    DUPLICATES = "duplicates"


@dataclass(frozen=True)
class Event:
    order: str
    step: Step
    at: int


@dataclass(frozen=True)
class Verdict:
    kind: Kind
    steps: list[Step] = field(default_factory=list)


@dataclass(frozen=True)
class Report:
    order: str
    verdict: Verdict
    events: int


def verdict(steps: list[Step]) -> Verdict:
    """Duplicates if any step repeats, else Missing if any step is absent, else Complete."""
    seen = Counter(steps)
    dups = [s for s in Step if seen[s] > 1]
    if dups:
        return Verdict(Kind.DUPLICATES, dups)
    missing = [s for s in Step if seen[s] == 0]
    if missing:
        return Verdict(Kind.MISSING, missing)
    return Verdict(Kind.COMPLETE)


def summarize(events: list[Event]) -> list[Report]:
    """Group events by order and return one report per order, sorted by order."""
    by_order: dict[str, list[Step]] = defaultdict(list)
    for e in events:
        by_order[e.order].append(e.step)
    reports = [Report(o, verdict(s), len(s)) for o, s in sorted(by_order.items())]
    assert len(reports) <= len(events)
    return reports


def test_complete_and_missing():
    events = [
        Event("ORD-1001", Step.PLACED, 10), Event("ORD-1001", Step.PACKED, 20),
        Event("ORD-1001", Step.SHIPPED, 30), Event("ORD-1001", Step.DELIVERED, 40),
        Event("ORD-1002", Step.PLACED, 15), Event("ORD-1002", Step.PACKED, 25),
    ]
    assert summarize(events) == [
        Report("ORD-1001", Verdict(Kind.COMPLETE), 4),
        Report("ORD-1002", Verdict(Kind.MISSING, [Step.SHIPPED, Step.DELIVERED]), 2),
    ]


def test_duplicates():
    events = [Event("ORD-1003", Step.PLACED, 10), Event("ORD-1003", Step.PLACED, 11),
              Event("ORD-1003", Step.PACKED, 20)]
    assert summarize(events) == [Report("ORD-1003", Verdict(Kind.DUPLICATES, [Step.PLACED]), 3)]


if __name__ == "__main__":
    test_complete_and_missing()
    test_duplicates()
    print("ok")
