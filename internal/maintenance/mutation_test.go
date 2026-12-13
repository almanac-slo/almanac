package maintenance

import (
	"slices"
	"testing"
	"time"
)

func TestMutationChanges(t *testing.T) {
	a, b, c, d := time.Unix(1, 0), time.Unix(2, 0), time.Unix(3, 0), time.Unix(4, 0)
	m := Mutation{Operation: "edit", Before: Exclusion{Start: b, End: d, SloIDs: []string{"b", "c"}}, After: Exclusion{Start: a, End: c, SloIDs: []string{"a", "b"}}}
	want := []Change{
		{SloID: "a", Included: true, CoverageChanged: true, Start: a, End: c},
		{SloID: "b", Included: true, CoverageChanged: true, Start: a, End: d},
		{SloID: "c", CoverageChanged: true, Start: b, End: d},
	}
	if got := m.Changes(); !slices.Equal(got, want) {
		t.Fatalf("scope edit: %+v", got)
	}
	m.After = m.Before
	if got := m.Changes(); !slices.Equal(got, []Change{{SloID: "b", Included: true}, {SloID: "c", Included: true}}) {
		t.Fatalf("metadata edit: %+v", got)
	}
	m.Operation, m.After.Tombstone = "cancel", true
	if got := m.Changes(); !slices.Equal(got, []Change{{SloID: "b", CoverageChanged: true, Start: b, End: d}, want[2]}) {
		t.Fatalf("cancel: %+v", got)
	}
}

func TestMutationPermission(t *testing.T) {
	start := time.Unix(100, 0)
	old := Exclusion{Start: start, End: start.Add(time.Hour)}
	m := Mutation{Operation: "cancel", Before: old, After: old}
	if m.Permission(false, start.Add(-time.Second)) != Allowed || m.Permission(true, start) != Forbidden {
		t.Fatal("cancel must be future even after a lock wait")
	}
	m.Operation = "withdraw"
	if m.Permission(true, start.Add(-time.Second)) != Invalid || m.Permission(false, start) != Forbidden || m.Permission(true, start) != Allowed {
		t.Fatal("withdraw requires started maintenance and administrator")
	}
	m.Operation, m.After.End = "end", start.Add(time.Minute)
	if m.Permission(false, start) != Allowed || m.Permission(true, m.After.End) != Forbidden {
		t.Fatal("early end must shorten an active interval and remain in the future")
	}
}
