// Package plan diffs desired stock levels per bin against current ones and emits a plan.
package plan

import (
	"fmt"
	"sort"
)

type Kind int

const (
	Create Kind = iota
	Update
	Delete
)

type Action struct {
	Kind Kind
	Key  string
	From int
	To   int
}

// Plan returns Create, Update and Delete actions that turn current into desired, sorted by key.
func Plan(desired, current map[string]int) []Action {
	var actions []Action
	for key, qty := range desired {
		cur, ok := current[key]
		if !ok {
			actions = append(actions, Action{Kind: Create, Key: key, To: qty})
		} else if cur != qty {
			actions = append(actions, Action{Update, key, cur, qty})
		}
	}
	for key := range current {
		if _, ok := desired[key]; !ok {
			actions = append(actions, Action{Kind: Delete, Key: key})
		}
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i].Key < actions[j].Key })
	return actions
}

// Counts summarizes a plan as "create=n update=n delete=n".
func Counts(actions []Action) string {
	n := map[Kind]int{}
	for _, a := range actions {
		n[a.Kind]++
	}
	return fmt.Sprintf("create=%d update=%d delete=%d", n[Create], n[Update], n[Delete])
}
