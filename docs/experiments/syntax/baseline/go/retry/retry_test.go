package retry

import "testing"

var policy = Policy{MaxAttempts: 3, BaseMs: 100, CapMs: 1000}

func TestSucceedsOnThirdTry(t *testing.T) {
	s, err := Run(policy, []Event{Fail, TimerFired, Fail, TimerFired, Ok})
	if err != nil || s != (State{Kind: Succeeded, Attempt: 3}) {
		t.Errorf("got %v, %v", s, err)
	}
}

func TestBadEvent(t *testing.T) {
	_, err := Run(policy, []Event{Fail, Ok})
	if err == nil || err.Error() != "bad event Ok in state Waiting" {
		t.Errorf("got %v", err)
	}
}
