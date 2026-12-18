package order_events

import (
	"reflect"
	"testing"
)

func TestCompleteAndMissing(t *testing.T) {
	events := []Event{
		{"ORD-1001", Placed, 10}, {"ORD-1001", Packed, 20},
		{"ORD-1001", Shipped, 30}, {"ORD-1001", Delivered, 40},
		{"ORD-1002", Placed, 15}, {"ORD-1002", Packed, 25},
	}
	want := []Report{
		{"ORD-1001", Verdict{Kind: Complete}, 4},
		{"ORD-1002", Verdict{Missing, []Step{Shipped, Delivered}}, 2},
	}
	if got := Summarize(events); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDuplicates(t *testing.T) {
	events := []Event{{"ORD-1003", Placed, 10}, {"ORD-1003", Placed, 11}, {"ORD-1003", Packed, 20}}
	want := []Report{{"ORD-1003", Verdict{Duplicates, []Step{Placed}}, 3}}
	if got := Summarize(events); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
