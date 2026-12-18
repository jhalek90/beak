// Package retry is a retry-with-backoff state machine.
package retry

import "fmt"

type Policy struct {
	MaxAttempts int
	BaseMs      int
	CapMs       int
}

type Kind int

const (
	Ready Kind = iota
	Waiting
	Succeeded
	GaveUp
)

func (k Kind) String() string {
	return [...]string{"Ready", "Waiting", "Succeeded", "GaveUp"}[k]
}

type State struct {
	Kind    Kind
	Attempt int
	DelayMs int
}

type Event int

const (
	Ok Event = iota
	Fail
	TimerFired
)

func (e Event) String() string {
	return [...]string{"Ok", "Fail", "TimerFired"}[e]
}

// Backoff returns the delay before the next try: base doubled per attempt, capped.
func Backoff(p Policy, attempt int) int {
	if attempt < 1 {
		panic("attempt must be >= 1")
	}
	return min(p.CapMs, p.BaseMs<<(attempt-1))
}

// Step applies one event to a state and returns the next state.
func Step(p Policy, s State, e Event) (State, error) {
	switch {
	case s.Kind == Ready && e == Ok:
		return State{Kind: Succeeded, Attempt: s.Attempt}, nil
	case s.Kind == Ready && e == Fail && s.Attempt >= p.MaxAttempts:
		return State{Kind: GaveUp, Attempt: s.Attempt}, nil
	case s.Kind == Ready && e == Fail:
		return State{Waiting, s.Attempt, Backoff(p, s.Attempt)}, nil
	case s.Kind == Waiting && e == TimerFired:
		return State{Kind: Ready, Attempt: s.Attempt + 1}, nil
	}
	return s, fmt.Errorf("bad event %v in state %v", e, s.Kind)
}

// Run starts at Ready(1) and applies events in order, stopping at the first error.
func Run(p Policy, events []Event) (State, error) {
	s := State{Kind: Ready, Attempt: 1}
	for _, e := range events {
		var err error
		if s, err = Step(p, s, e); err != nil {
			return s, err
		}
	}
	return s, nil
}
