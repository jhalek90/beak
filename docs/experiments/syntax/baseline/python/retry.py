"""A retry-with-backoff state machine."""
from dataclasses import dataclass
from enum import Enum


@dataclass(frozen=True)
class Policy:
    max_attempts: int
    base_ms: int
    cap_ms: int


@dataclass(frozen=True)
class Ready:
    attempt: int


@dataclass(frozen=True)
class Waiting:
    attempt: int
    delay_ms: int


@dataclass(frozen=True)
class Succeeded:
    attempts: int


@dataclass(frozen=True)
class GaveUp:
    attempts: int


State = Ready | Waiting | Succeeded | GaveUp


class Event(Enum):
    OK = "Ok"
    FAIL = "Fail"
    TIMER_FIRED = "TimerFired"


def backoff(p: Policy, attempt: int) -> int:
    """Delay before the next try: base doubled per attempt, capped."""
    assert attempt >= 1
    return min(p.cap_ms, p.base_ms * 2 ** (attempt - 1))


def step(p: Policy, state: State, event: Event) -> State:
    """Apply one event to a state; raise ValueError for an event the state does not accept."""
    match state, event:
        case Ready(a), Event.OK:
            return Succeeded(a)
        case Ready(a), Event.FAIL:
            return GaveUp(a) if a >= p.max_attempts else Waiting(a, backoff(p, a))
        case Waiting(a, _), Event.TIMER_FIRED:
            return Ready(a + 1)
    raise ValueError(f"bad event {event.value} in state {type(state).__name__}")


def run(p: Policy, events: list[Event]) -> State:
    """Start at Ready(1) and apply events in order; the first bad event raises."""
    state: State = Ready(1)
    for e in events:
        state = step(p, state, e)
    return state


POLICY = Policy(max_attempts=3, base_ms=100, cap_ms=1000)


def test_succeeds_on_third_try():
    events = [Event.FAIL, Event.TIMER_FIRED, Event.FAIL, Event.TIMER_FIRED, Event.OK]
    assert run(POLICY, events) == Succeeded(3)


def test_bad_event():
    try:
        run(POLICY, [Event.FAIL, Event.OK])
    except ValueError as e:
        assert str(e) == "bad event Ok in state Waiting"
    else:
        raise AssertionError("expected ValueError")


if __name__ == "__main__":
    test_succeeds_on_third_try()
    test_bad_event()
    print("ok")
