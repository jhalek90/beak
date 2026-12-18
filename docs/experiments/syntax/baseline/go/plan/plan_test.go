package plan

import (
	"reflect"
	"testing"
)

var (
	desired = map[string]int{"A1": 5, "B2": 3, "C3": 0}
	current = map[string]int{"B2": 3, "C3": 2, "D4": 1}
)

func TestPlan(t *testing.T) {
	want := []Action{{Kind: Create, Key: "A1", To: 5}, {Update, "C3", 2, 0}, {Kind: Delete, Key: "D4"}}
	if got := Plan(desired, current); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCounts(t *testing.T) {
	if got := Counts(Plan(desired, current)); got != "create=1 update=1 delete=1" {
		t.Errorf("got %q", got)
	}
}
