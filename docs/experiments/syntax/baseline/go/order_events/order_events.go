// Package order_events checks each order's event trail and gives a verdict.
package order_events

import "sort"

type Step int

const (
	Placed Step = iota
	Packed
	Shipped
	Delivered
)

var AllSteps = []Step{Placed, Packed, Shipped, Delivered}

type Event struct {
	Order string
	Step  Step
	At    int
}

type VerdictKind int

const (
	Complete VerdictKind = iota
	Missing
	Duplicates
)

type Verdict struct {
	Kind  VerdictKind
	Steps []Step
}

type Report struct {
	Order   string
	Verdict Verdict
	Events  int
}

// verdict returns Duplicates if any step repeats, else Missing if any step is absent, else Complete.
func verdict(steps []Step) Verdict {
	seen := map[Step]int{}
	for _, s := range steps {
		seen[s]++
	}
	var dups, missing []Step
	for _, s := range AllSteps {
		if seen[s] > 1 {
			dups = append(dups, s)
		} else if seen[s] == 0 {
			missing = append(missing, s)
		}
	}
	if len(dups) > 0 {
		return Verdict{Duplicates, dups}
	}
	if len(missing) > 0 {
		return Verdict{Missing, missing}
	}
	return Verdict{Kind: Complete}
}

// Summarize groups events by order and returns one report per order, sorted by order.
func Summarize(events []Event) []Report {
	byOrder := map[string][]Step{}
	for _, e := range events {
		byOrder[e.Order] = append(byOrder[e.Order], e.Step)
	}
	reports := make([]Report, 0, len(byOrder))
	for order, steps := range byOrder {
		reports = append(reports, Report{order, verdict(steps), len(steps)})
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].Order < reports[j].Order })
	return reports
}
